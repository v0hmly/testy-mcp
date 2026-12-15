package testy

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestExecutionFiltersTimelineAndOptions(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/testplans/4/":
			w.Write([]byte(`{"id":4,"project":1}`))
		case "/api/v2/users/me/":
			w.Write([]byte(`{"id":9}`))
		case "/api/v2/testplans/4/tests/":
			if r.URL.Query().Get("last_status") != "null" || r.URL.Query().Get("assignee") != "9" {
				t.Errorf("wrong query %v", r.URL.Query())
			}
			w.Write([]byte(`{"results":[{"id":8,"plan":4,"case":2,"suite":3,"project":1}],"pages":{"next":2}}`))
		case "/api/v2/tests/8/":
			w.Write([]byte(`{"id":8,"plan":4,"case":2,"suite":3,"project":1}`))
		case "/api/v2/tests/8/results-union/":
			if r.URL.Query().Get("ordering") != "-created_at" {
				t.Error("timeline ordering")
			}
			w.Write([]byte(`{"results":[{"id":10,"type":"comment","content":"note","user":{"id":9,"username":"alice"}},{"id":11,"type":"result","user":null,"test_run":{},"comment":"failed","steps_results":[{"id":1,"step":20,"status":2}]}],"pages":{"next":null}}`))
		case "/api/v2/statuses/":
			w.Write([]byte(`[{"id":1,"name":"Passed","type":1},{"id":2,"name":"Failed","type":1}]`))
		case "/api/v2/custom-attributes/":
			w.Write([]byte(`[
 {"id":1,"project":1,"name":"global","applied_to":{"testresult":{"is_required":true,"status_specific":[]}}},
 {"id":2,"project":1,"name":"failure","applied_to":{"testresult":{"is_required":true,"suite_ids":[3],"status_specific":[2]}}},
 {"id":3,"project":1,"name":"other","applied_to":{"testresult":{"is_required":true,"suite_ids":[99]}}},
 {"id":4,"project":1,"name":"case","applied_to":{"testcase":{"is_required":true}}},
 {"id":6,"project":1,"name":"inactive optional","applied_to":{"testresult":{"is_required":false,"is_active":false}}},
 {"id":5,"project":1,"name":"optional failure note","applied_to":{"testresult":{"is_required":false,"status_specific":[2]}}} ]`))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer api.Close()
	c := New(api.URL, "token")
	tests, err := c.ListPlanTests(t.Context(), ListPlanTestsInput{PlanID: 4, Untested: true, AssignedToMe: true})
	if err != nil || len(tests.Results) != 1 || tests.NextPage == nil {
		t.Fatalf("list: %+v %v", tests, err)
	}
	timeline, err := c.GetTestTimeline(t.Context(), 8, nil, nil)
	if err != nil || len(timeline.Results) != 2 || timeline.Results[0].Content != "note" || len(timeline.Results[1].Steps) != 1 {
		t.Fatalf("timeline: %+v %v", timeline, err)
	}
	if comment := timeline.Results[0]; comment.User == nil || *comment.User != 9 || comment.Username != "alice" {
		t.Fatalf("comment author: %+v", comment)
	}
	if result := timeline.Results[1]; result.User != nil || result.TestRun != nil {
		t.Fatalf("unexpected result author or run: %+v", result)
	}
	opts, err := c.GetTestResultOptions(t.Context(), 8)
	if err != nil || len(opts.Fields) != 3 {
		t.Fatalf("options: %+v %v", opts, err)
	}
	if len(opts.Fields[0].RequiredStatusIDs) != 2 || len(opts.Fields[1].RequiredStatusIDs) != 1 || opts.Fields[1].RequiredStatusIDs[0] != 2 {
		t.Fatalf("wrong required statuses %+v", opts.Fields)
	}
	optional := opts.Fields[2]
	if len(optional.RequiredStatusIDs) != 0 || len(optional.ApplicableStatusIDs) != 1 || optional.ApplicableStatusIDs[0] != 2 {
		t.Fatalf("incorrect optional field applicability: %+v", optional)
	}

}
func TestSubmitExecutionResult(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			switch r.URL.Path {
			case "/api/v2/tests/8/":
				w.Write([]byte(`{"id":8,"case":2,"suite":3,"project":1,"test_runs":[{"id":6,"name":"run"}]}`))
			case "/api/v2/statuses/":
				w.Write([]byte(`[{"id":2,"name":"Failed"}]`))
			case "/api/v2/cases/2/":
				w.Write([]byte(`{"id":2,"suite":{"id":3},"project":1,"steps":[{"id":20}]}`))
			default:
				t.Errorf("unexpected GET %s", r.URL.Path)
			}
			return
		}
		var body map[string]json.RawMessage
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		for k, v := range map[string]string{"project": "1", "test": "8", "status": "2", "run_id": "6", "steps_results": `[{"step":20,"status":2}]`, "attributes": `{"reason":"broken"}`} {
			if string(body[k]) != v {
				t.Errorf("%s = %s", k, body[k])
			}
		}
		w.WriteHeader(http.StatusCreated)
		w.Write([]byte(`{"id":11,"test":8,"status":2,"comment":"failed"}`))
	}))
	defer api.Close()
	run := 6
	got, err := New(api.URL, "token").SubmitTestResult(t.Context(), SubmitResultInput{TestID: 8, StatusID: 2, RunID: &run, Steps: []ResultStepInput{{Step: 20, Status: 2}}, Attributes: map[string]json.RawMessage{"reason": json.RawMessage(`"broken"`)}})
	if err != nil || got.ID != 11 {
		t.Fatalf("submission: %+v %v", got, err)
	}
}

func TestSubmitRejectsUnrelatedRunStatusAndStepsWithoutWriting(t *testing.T) {
	run := 99
	cases := map[string]SubmitResultInput{
		"unrelated run":           {TestID: 8, StatusID: 2, RunID: &run},
		"unavailable status":      {TestID: 8, StatusID: 99},
		"unavailable step status": {TestID: 8, StatusID: 2, Steps: []ResultStepInput{{Step: 20, Status: 99}}},
		"unrelated step":          {TestID: 8, StatusID: 2, Steps: []ResultStepInput{{Step: 99, Status: 2}}},
	}
	for name, input := range cases {
		t.Run(name, func(t *testing.T) {
			posts := 0
			api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodPost {
					posts++
					w.WriteHeader(500)
					return
				}
				switch r.URL.Path {
				case "/api/v2/tests/8/":
					w.Write([]byte(`{"id":8,"case":2,"suite":3,"project":1,"test_runs":[{"id":6,"name":"run"}]}`))
				case "/api/v2/statuses/":
					if r.URL.Query().Get("project") != "1" {
						t.Error("wrong status scope")
					}
					w.Write([]byte(`[{"id":2,"name":"Failed"}]`))
				case "/api/v2/cases/2/":
					w.Write([]byte(`{"id":2,"suite":{"id":3},"project":1,"steps":[{"id":20}]}`))
				default:
					t.Errorf("unexpected GET %s", r.URL.Path)
					http.NotFound(w, r)
				}
			}))
			defer api.Close()
			if _, err := New(api.URL, "token").SubmitTestResult(t.Context(), input); err == nil {
				t.Fatal("invalid reference accepted")
			}
			if posts != 0 {
				t.Fatal("invalid input posted a result")
			}
		})
	}
}
