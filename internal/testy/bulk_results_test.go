package testy

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Two clients contend for the same CI event while the result is invisible.
// After TestY commits, a third client on a clean runner recovers the ID.
func TestBulkResultsRecoverUnconfirmedWrite(t *testing.T) {
	var posts atomic.Int32
	var published atomic.Bool
	var comment string
	var mu sync.Mutex
	started, release := make(chan struct{}), make(chan struct{})
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/statuses/":
			fmt.Fprint(w, `[{"id":2,"name":"Failed","type":1}]`)
		case "/api/v2/users/me/":
			fmt.Fprint(w, `{"id":5}`)
		case "/api/v2/tests/7/":
			fmt.Fprint(w, `{"id":7,"project":4,"suite":11}`)
		case "/api/v2/tests/7/results-union/":
			if !published.Load() {
				fmt.Fprint(w, `{"pages":{"next":null},"results":[]}`)
				return
			}
			if r.URL.Query().Get("page") == "1" {
				fmt.Fprint(w, `{"pages":{"next":2},"results":[{"id":8,"test":7,"project":4,"user":5,"comment":"prior result"}]}`)
				return
			}
			mu.Lock()
			defer mu.Unlock()
			fmt.Fprintf(w, `{"pages":{"next":null},"results":[{"id":9,"test":7,"project":4,"user":5,"comment":%s}]}`, quotedJSON(t, comment))
		case "/api/v2/results/":
			if r.Method != http.MethodPost || posts.Add(1) != 1 {
				t.Error("duplicate or unexpected write")
				w.WriteHeader(500)
				return
			}
			var body struct{ Comment string }
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			mu.Lock()
			comment = body.Comment
			mu.Unlock()
			close(started)
			<-release
			w.WriteHeader(http.StatusBadGateway)
		default:
			http.NotFound(w, r)
		}
	}))
	defer api.Close()
	dir := t.TempDir()
	batch := BulkResultsInput{Items: []BulkResultItem{{IdempotencyKey: "CI-1", SubmitResultInput: SubmitResultInput{TestID: 7, StatusID: 2}}}}
	out := make(chan BulkResults, 1)
	call := func(dir string) BulkResults {
		res, err := New(api.URL, "sample").SubmitTestResultsBulk(t.Context(), dir, batch)
		if err != nil {
			t.Errorf("bulk submission: %v", err)
		}
		return res
	}
	go func() { out <- call(dir) }()
	select {
	case <-started:
	case r := <-out:
		t.Fatalf("first caller exited before POST: %+v", r)
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for POST")
	}
	concurrent := call(dir)
	close(release)
	first := <-out
	for _, result := range []BulkResults{first, concurrent, call(dir)} {
		if result.Complete || len(result.Items) != 1 || result.Items[0].State != "unconfirmed" {
			t.Fatalf("expected uncertain outcome, got %+v", result)
		}
	}
	published.Store(true)
	remote := call(t.TempDir())
	if !remote.Complete || len(remote.Items) != 1 || remote.Items[0].State != "already_submitted" || remote.Items[0].ResultID != 9 {
		t.Fatalf("failed to reconcile: %+v", remote)
	}
	batch.Items[0].Comment = "changed after publication"
	conflict := call(t.TempDir())
	if conflict.Complete || len(conflict.Items) != 1 || conflict.Items[0].State != "failed" || !strings.Contains(conflict.Items[0].Message, "different") || posts.Load() != 1 {
		t.Fatalf("conflict %+v, posts=%d", conflict, posts.Load())
	}
}

func quotedJSON(t *testing.T, s string) string {
	t.Helper()
	data, err := json.Marshal(s)
	if err != nil {
		t.Error(err)
	}
	return string(data)
}

func TestBulkResultFingerprintPreservesJSONPrecision(t *testing.T) {
	digest := func(value string) string {
		got, err := resultFingerprint(SubmitResultInput{Attributes: map[string]json.RawMessage{"field": json.RawMessage(value)}})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	a := digest(`{"b":2,"a":9007199254740993}`)
	if a != digest(`{"a":9007199254740993, "b":2}`) || a == digest(`{"b":2,"a":9007199254740992}`) {
		t.Fatal("fingerprint lost precision or depends on property order")
	}
}
