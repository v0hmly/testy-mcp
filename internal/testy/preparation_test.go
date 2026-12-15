package testy

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestAddCasesUsesExplicitAdditiveEndpoint(t *testing.T) {
	writes := 0
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/testplans/8/":
			fmt.Fprint(w, `{"id":8,"project":7}`)
		case "/api/v2/cases/42/":
			fmt.Fprint(w, `{"id":42,"project":7,"is_archive":false}`)
		case "/api/v2/testplans/8/tests/":
			if r.URL.Query().Get("case") != "42" || r.URL.Query().Get("is_archive") != "true" {
				t.Errorf("unexpected query %v", r.URL.Query())
			}
			fmt.Fprint(w, `{"results":[]}`)
		case "/api/v2/cases/add-to-testplans/":
			writes++
			if r.Method != "POST" {
				t.Errorf("method %s", r.Method)
			}
			var body map[string]json.RawMessage
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			want := map[string]json.RawMessage{"project": json.RawMessage(`7`), "current_suite": json.RawMessage(`null`), "included_cases": json.RawMessage(`[42]`), "test_plans": json.RawMessage(`[8]`)}
			if !reflect.DeepEqual(body, want) {
				t.Errorf("body=%s", body)
			}
			w.WriteHeader(204)
		default:
			t.Errorf("unexpected request %s", r.URL)
			w.WriteHeader(404)
		}
	}))
	defer api.Close()
	got, err := New(api.URL, "sample").AddCasesToPlan(context.Background(), AddCasesInput{PlanID: 8, CaseIDs: []int{42, 42}})
	if err != nil || writes != 1 || !reflect.DeepEqual(got.CaseIDs, []int{42}) {
		t.Fatalf("%+v %v writes=%d", got, err, writes)
	}
}
func TestAddCasesRejectsIneligibleSelectionBeforeWriting(t *testing.T) {
	for _, payload := range []string{`{"id":42,"project":9}`, `{"id":42,"project":7,"is_archive":true}`, `{"id":43,"project":7}`} {
		t.Run(payload, func(t *testing.T) {
			api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" {
					t.Error("unexpected write")
					w.WriteHeader(500)
					return
				}
				if strings.Contains(r.URL.Path, "testplans") {
					fmt.Fprint(w, `{"id":8,"project":7}`)
				} else {
					fmt.Fprint(w, payload)
				}
			}))
			defer api.Close()
			if _, err := New(api.URL, "sample").AddCasesToPlan(context.Background(), AddCasesInput{PlanID: 8, CaseIDs: []int{42}}); err == nil {
				t.Fatal("accepted invalid case")
			}
		})
	}
}
func TestCreatedPlanReadbackFailureIncludesID(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			w.WriteHeader(201)
			fmt.Fprint(w, `[{"id":81}]`)
		} else {
			w.WriteHeader(503)
		}
	}))
	defer api.Close()
	_, err := New(api.URL, "sample").CreateTestPlan(context.Background(), CreatePlanInput{ProjectID: 7, Name: "Plan", StartedAt: "2026-01-01T00:00:00Z", DueDate: "2026-01-02T00:00:00Z"})
	if err == nil || !strings.Contains(err.Error(), "created plan 81") {
		t.Fatalf("error=%v", err)
	}
}

func TestArchiveChecksBeforeWrite(t *testing.T) {
	for _, tc := range []struct {
		name                string
		archivedPlan, child bool
		want                string
	}{
		{"archived plan", true, false, "archived plan"},
		{"archived parent", true, true, "archived plan"},
		{"archived execution on second page", false, false, "archived execution"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" {
					t.Errorf("unexpected write: %s", r.URL)
					w.WriteHeader(500)
					return
				}
				switch r.URL.Path {
				case "/api/v2/testplans/8/":
					fmt.Fprintf(w, `{"id":8,"project":7,"is_archive":%t}`, tc.archivedPlan)
				case "/api/v2/cases/42/", "/api/v2/cases/43/":
					fmt.Fprintf(w, `{"id":%s,"project":7}`, strings.Split(r.URL.Path, "/")[4])
				case "/api/v2/testplans/8/tests/":
					switch r.URL.Query().Get("page") {
					case "1":
						fmt.Fprint(w, `{"results":[{"case":42}],"pages":{"next":2}}`)
					case "2":
						fmt.Fprint(w, `{"results":[{"case":43,"is_archive":true}]}`)
					default:
						t.Error("unexpected page")
					}
				default:
					t.Errorf("unexpected request %s", r.URL)
				}
			}))
			defer api.Close()
			c := New(api.URL, "sample")
			var err error
			if tc.child {
				parent := 8
				_, err = c.CreateTestPlan(t.Context(), CreatePlanInput{ProjectID: 7, ParentID: &parent, Name: "Child", StartedAt: "2026-01-01T00:00:00Z", DueDate: "2026-01-02T00:00:00Z"})
			} else {
				_, err = c.AddCasesToPlan(t.Context(), AddCasesInput{PlanID: 8, CaseIDs: []int{42, 43}})
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want %s", err, tc.want)
			}
		})
	}
}

func TestPlanDateValidationMessage(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprint(w, `{"errors":["End date must be greater than start date.","sensitive detail"]}`)
	}))
	defer api.Close()
	_, err := New(api.URL, "sample").CreateTestPlan(t.Context(), CreatePlanInput{ProjectID: 7, Name: "Plan", StartedAt: "2026-01-01T00:00:00Z", DueDate: "2026-01-02T00:00:00Z"})
	if err == nil || !strings.Contains(err.Error(), "due_date must be after started_at") || strings.Contains(err.Error(), "sensitive detail") {
		t.Fatalf("unexpected error: %v", err)
	}
}
