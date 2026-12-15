package testy

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
)

func TestCreateTextCaseUsesSuiteProjectAndPreservesScenario(t *testing.T) {
	requests := make(chan string, 4)
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests <- r.Method + " " + r.URL.Path
		if r.Header.Get("Authorization") != "Token sample" {
			t.Error("missing TestY authorization")
		}
		if r.Method == http.MethodGet && r.URL.Path == "/api/v2/suites/5/" {
			_, _ = w.Write([]byte(`{"id":5,"project":7,"name":"Root"}`))
			return
		}
		if r.Method != http.MethodPost || r.URL.Path != "/api/v2/cases/" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
			return
		}
		var body map[string]json.RawMessage
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		want := map[string]string{"project": "7", "suite": "5", "name": `"Trace restore"`,
			"scenario": `"  Restore a snapshot\nThen sign in"`, "expected": `"Restored"`,
			"setup": `"Take a snapshot"`, "teardown": `"Remove fixture"`, "is_steps": "false",
			"attributes": `{"metadata":{"source":"trace"}}`}
		for key, value := range want {
			if string(body[key]) != value {
				t.Errorf("%s = %s, want %s", key, body[key], value)
			}
		}
		if _, ok := body["steps"]; ok {
			t.Error("text case sent steps")
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":42,"name":"Trace restore","project":7,"suite":{"id":5,"name":"Root"},"is_steps":false}`))
	}))
	defer api.Close()

	scenario := "  Restore a snapshot\nThen sign in"
	got, err := New(api.URL, "sample").CreateCase(t.Context(), CreateCaseInput{
		SuiteID: 5, Name: "Trace restore", Scenario: &scenario, Expected: "Restored",
		Setup: "Take a snapshot", Teardown: "Remove fixture", Attributes: map[string]json.RawMessage{
			"metadata": json.RawMessage(`{"source":"trace"}`),
		},
	})
	if want := (CreatedCase{ID: 42, Name: "Trace restore", ProjectID: 7, SuiteID: 5}); err != nil || got != want {
		t.Fatalf("create: %+v, %v", got, err)
	}
	if len(requests) != 2 || <-requests != "GET /api/v2/suites/5/" || <-requests != "POST /api/v2/cases/" {
		t.Fatal("expected a suite lookup followed by one creation")
	}
}

func TestCreateStepCasePreservesInputOrder(t *testing.T) {
	var posts atomic.Int32
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/suites/5/":
			_, _ = w.Write([]byte(`{"id":5,"project":7}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v2/cases/":
			posts.Add(1)
			var body struct {
				IsSteps  bool            `json:"is_steps"`
				Scenario json.RawMessage `json:"scenario"`
				Steps    []Step          `json:"steps"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			want := []Step{
				{Name: "Z first", Scenario: "Select a snapshot", Expected: "Ready", SortOrder: 1},
				{Name: "A second", Scenario: "Restore the snapshot", SortOrder: 2},
			}
			if !body.IsSteps || body.Scenario != nil || !reflect.DeepEqual(body.Steps, want) {
				t.Errorf("unexpected step payload %+v", body)
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":43,"name":"Ordered recovery","project":7,"suite":{"id":5},"is_steps":true}`))
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer api.Close()

	got, err := New(api.URL, "sample").CreateCase(t.Context(), CreateCaseInput{
		SuiteID: 5, Name: "Ordered recovery", Steps: []CreateStepInput{
			{Name: "Z first", Scenario: "Select a snapshot", Expected: "Ready"},
			{Name: "A second", Scenario: "Restore the snapshot"},
		},
	})
	if err != nil || got.ID != 43 || !got.IsSteps || posts.Load() != 1 {
		t.Fatalf("create: %+v, posts = %d, error = %v", got, posts.Load(), err)
	}
}

func TestCreateRejectsInvalidInputBeforeRequestingTestY(t *testing.T) {
	scenario := "Restore snapshot"
	blank := " \n\t"
	for _, tc := range []struct {
		name  string
		input CreateCaseInput
		field string
	}{
		{"suite", CreateCaseInput{SuiteID: -1, Name: "Restore", Scenario: &scenario}, "suite_id"},
		{"case name", CreateCaseInput{SuiteID: 1, Name: blank, Scenario: &scenario}, "name"},
		{"neither", CreateCaseInput{SuiteID: 1, Name: "Restore"}, "exactly one"},
		{"both", CreateCaseInput{SuiteID: 1, Name: "Restore", Scenario: &scenario, Steps: []CreateStepInput{}}, "exactly one"},
		{"empty steps", CreateCaseInput{SuiteID: 1, Name: "Restore", Steps: []CreateStepInput{}}, "steps"},
		{"text scenario", CreateCaseInput{SuiteID: 1, Name: "Restore", Scenario: &blank}, "scenario"},
		{"step name", CreateCaseInput{SuiteID: 1, Name: "Restore", Steps: []CreateStepInput{{Name: blank, Scenario: scenario}}}, "steps[0].name"},
		{"step instructions", CreateCaseInput{SuiteID: 1, Name: "Restore", Steps: []CreateStepInput{{Name: "Restore", Scenario: blank}}}, "steps[0].scenario"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := New("not an address", "sample").CreateCase(t.Context(), tc.input)
			if got != (CreatedCase{}) || err == nil || !strings.Contains(err.Error(), tc.field) {
				t.Fatalf("creation = %+v, %v; want validation error for %s", got, err, tc.field)
			}
		})
	}
}

func TestCreateDoesNotFollowPostRedirect(t *testing.T) {
	var posts atomic.Int32
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/suites/5/":
			_, _ = w.Write([]byte(`{"id":5,"project":7}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v2/cases/":
			posts.Add(1)
			http.Redirect(w, r, "/repeated-post", http.StatusTemporaryRedirect)
		default:
			t.Errorf("creation unexpectedly followed a redirect to %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer api.Close()

	scenario := "Select snapshot"
	result, err := New(api.URL, "sample").CreateCase(t.Context(), CreateCaseInput{SuiteID: 5, Name: "Trace", Scenario: &scenario})
	if result != (CreatedCase{}) || err == nil || posts.Load() != 1 {
		t.Fatalf("create: %+v, posts = %d, error = %v", result, posts.Load(), err)
	}
}
