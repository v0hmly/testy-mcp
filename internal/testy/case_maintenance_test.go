package testy

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
)

func TestWaitingCaseUpdateCanBeCancelledBeforeItReads(t *testing.T) {
	client := New("http://test.invalid", "")
	reading, release := make(chan struct{}), make(chan struct{})
	var reads atomic.Int32
	client.http.Transport = maintenanceTransport(func(request *http.Request) (*http.Response, error) {
		if reads.Add(1) == 1 {
			close(reading)
			<-release
		}
		return nil, errors.New("fixture read stopped")
	})
	name := "Updated"
	args := UpdateCaseInput{CaseID: 1, Name: &name}
	done := make(chan error, 1)
	go func() {
		_, err := client.UpdateCase(t.Context(), args)
		done <- err
	}()
	<-reading
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := client.UpdateCase(ctx, args)
	close(release)
	if firstErr := <-done; firstErr == nil || !errors.Is(err, context.Canceled) || reads.Load() != 1 {
		t.Fatalf("unexpected concurrent reads=%d first=%v waiting=%v", reads.Load(), firstErr, err)
	}
}

type maintenanceTransport func(*http.Request) (*http.Response, error)

func (f maintenanceTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestCaseMaintenancePreservesServerFields(t *testing.T) {
	const snapshot = `{"id":3,"project":1,"suite":{"id":2},"name":"before","current_version":7,"is_steps":true,"scenario":"","steps":[{"id":9,"name":"s","scenario":"do","expected":"ok","sort_order":1,"attachments":[{"id":22}]}],"attributes":{"large":9007199254740993},"labels":[{"id":4,"name":"keep","color":null}],"attachments":[{"id":21}],"estimate":"10m","description":"keep","setup":"a","teardown":"b","expected":"c"}`
	c := New("http://test.invalid", "")
	puts := 0
	partial := false
	c.http.Transport = maintenanceTransport(func(r *http.Request) (*http.Response, error) {
		if r.Method == http.MethodPut {
			puts++
			var body map[string]json.RawMessage
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			for key, want := range map[string]string{"attributes": `{"large":9007199254740993}`, "attachments": "[21]", "suite": "2", "estimate": `"10m"`, `labels`: `[{"id":4,"name":"keep","color":null}]`} {
				if string(body[key]) != want {
					t.Fatalf("%s: %s", key, body[key])
				}
			}
			var steps []map[string]json.RawMessage
			_ = json.Unmarshal(body["steps"], &steps)
			if partial && (string(steps[0]["name"]) != `"s"` || string(steps[0]["expected"]) != `"ok"` || string(steps[0]["scenario"]) != `"changed"`) {
				t.Fatal("partial step edit lost omitted fields")
			}
			if string(steps[0]["id"]) != "9" || string(steps[0]["attachments"]) != "[22]" {
				t.Fatal("lost step identity or attachments")
			}
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(snapshot)), Header: http.Header{}}, nil
	})
	name := "renamed"
	version := 7
	if _, err := c.UpdateCase(context.Background(), UpdateCaseInput{CaseID: 3, Name: &name, ExpectedVersion: &version}); err != nil {
		t.Fatal(err)
	}
	if puts != 1 {
		t.Fatal("expected one write")
	}
	partial = true
	stepID := 9
	scenario := "changed"
	if _, err := c.UpdateCase(context.Background(), UpdateCaseInput{CaseID: 3, Steps: []UpdateStepInput{{ID: &stepID, Scenario: &scenario}}}); err != nil {
		t.Fatal(err)
	}
	version = 6
	if _, err := c.UpdateCase(context.Background(), UpdateCaseInput{CaseID: 3, Name: &name, ExpectedVersion: &version}); err == nil || puts != 2 {
		t.Fatal("stale update wrote")
	}
}
func TestCaseVersionAndHistory(t *testing.T) {
	c := New("http://test.invalid", "")
	c.http.Transport = maintenanceTransport(func(r *http.Request) (*http.Response, error) {
		body := `{"id":3,"project":1,"suite":{"id":2},"current_version":2}`
		if strings.HasSuffix(r.URL.Path, "history/") {
			if r.URL.Query().Get("page_size") != "1" {
				t.Fatal("pagination missing")
			}
			body = `{"results":[{"version":2,"action":"Updated","history_date":"now","user":null}],"pages":{"next":2}}`
		} else if r.URL.Query().Get("ver") != "2" {
			t.Fatal("version must use ver query")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}, nil
	})
	v := 2
	if _, e := c.GetCase(context.Background(), 3, &v); e != nil {
		t.Fatal(e)
	}
	size := 1
	h, e := c.GetCaseHistory(context.Background(), 3, nil, &size)
	if e != nil || len(h.Results) != 1 || h.NextPage == nil {
		t.Fatal("history decode", e)
	}
	v = 0
	if _, e := c.GetCase(context.Background(), 3, &v); e == nil {
		t.Fatal("invalid version accepted")
	}
}

func TestStepEditsPreserveOtherStepsAndOrder(t *testing.T) {
	const snapshot = `{"id":3,"project":1,"suite":{"id":2},"current_version":1,"is_steps":true,"steps":[{"id":9,"name":"first","scenario":"old","expected":"keep","sort_order":10,"attachments":[{"id":22}]},{"id":8,"name":"second","scenario":"untouched","expected":"ok","sort_order":20,"attachments":[]}],"attributes":{},"labels":[],"attachments":[]}`
	c := New("http://test.invalid", "")
	reads, writes := 0, 0
	c.http.Transport = maintenanceTransport(func(r *http.Request) (*http.Response, error) {
		if r.Method == http.MethodPut {
			writes++
			var body caseUpdateRequest
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			if len(body.Steps) != 2 || body.Steps[0].ID != 9 || body.Steps[0].SortOrder != 10 || body.Steps[0].Scenario != "new" || body.Steps[0].Expected != "keep" || len(body.Steps[0].Attachments) != 1 || body.Steps[1].ID != 8 || body.Steps[1].Scenario != "untouched" || body.Steps[1].SortOrder != 20 {
				t.Fatalf("partial edit changed unrelated step data: %+v", body.Steps)
			}
		} else {
			reads++
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(snapshot)), Header: http.Header{}}, nil
	})
	id := 9
	scenario := "new"
	edits := []UpdateStepInput{{ID: &id, Scenario: &scenario}}
	if _, err := c.UpdateCase(context.Background(), UpdateCaseInput{CaseID: 3, StepEdits: edits}); err != nil {
		t.Fatal(err)
	}
	if reads != 1 || writes != 1 {
		t.Fatalf("expected one snapshot GET and PUT, got %d/%d", reads, writes)
	}
	for _, in := range []UpdateCaseInput{
		{CaseID: 3, StepEdits: edits, Scenario: &scenario},
		{CaseID: 3, StepEdits: []UpdateStepInput{}},
		{CaseID: 3, StepEdits: []UpdateStepInput{{Scenario: &scenario}}},
		{CaseID: 3, StepEdits: []UpdateStepInput{{ID: &id}}},
		{CaseID: 3, StepEdits: append(edits, edits...)},
	} {
		if _, err := c.UpdateCase(context.Background(), in); err == nil {
			t.Fatal("invalid step_edits accepted")
		}
	}
	if writes != 1 {
		t.Fatal("invalid step_edits wrote case")
	}
}
