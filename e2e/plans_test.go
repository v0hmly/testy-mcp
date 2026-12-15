//go:build e2e

package e2e

import (
	"fmt"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/v0hmly/testy-mcp/internal/testy"
)

func testPlans(t *testing.T, f *fixture, session *mcp.ClientSession, project, suite, firstCase int) {
	t.Helper()
	second := f.create(t, "cases", object{"project": project, "suite": suite, "name": "Payment declined", "scenario": "Decline"})
	third := f.create(t, "cases", object{"project": project, "suite": suite, "name": "Payment cancelled", "scenario": "Cancel"})
	createPlan := func(name, date string, parent *int, cases []int) int {
		t.Helper()
		var created []struct{ ID int }
		f.api(t, "POST", "/api/v2/testplans/", object{
			"project": project, "name": name, "started_at": date, "due_date": "2026-12-31T12:00:00Z", "parent": parent, "test_cases": cases,
		}, &created)
		if len(created) != 1 || created[0].ID <= 0 {
			t.Fatal("plan fixture returned no plan")
		}
		return created[0].ID
	}
	parent := createPlan("Regression release", "2026-03-02T12:00:00Z", nil, []int{firstCase, second, third})
	child := createPlan("Regression smoke", "2026-03-01T12:00:00Z", &parent, []int{firstCase})
	var plans testy.PlanList
	call(t, session, "list_test_plans", object{"project_id": project, "query": "Regression", "page_size": 1}, &plans)
	if len(plans.Results) != 1 || plans.Results[0].ID != parent || plans.NextPage == nil {
		t.Fatal("expected most recent matching plan and next page")
	}
	call(t, session, "list_test_plans", object{"project_id": project, "query": "Regression", "page_size": 1, "page": *plans.NextPage}, &plans)
	if len(plans.Results) != 1 || plans.Results[0].ID != child || plans.NextPage != nil {
		t.Fatal("expected child plan on second page")
	}
	var statuses []testy.StatusCount
	f.api(t, "GET", fmt.Sprintf("/api/v2/testplans/%d/statistics/", parent), nil, &statuses)
	failed := 0
	for _, status := range statuses {
		if status.ID != nil && strings.EqualFold(status.Label, "Failed") {
			failed = *status.ID
		}
	}
	if failed == 0 {
		t.Fatal("missing Failed status fixture")
	}
	wantFailed := map[int]bool{}
	for _, plan := range []int{parent, child} {
		var tests struct{ Results []testy.FailedTest }
		f.api(t, "GET", fmt.Sprintf("/api/v2/testplans/%d/tests/?project=%d", plan, project), nil, &tests)
		for _, item := range tests.Results {
			if item.CaseID == third {
				continue
			}
			f.create(t, "results", object{"project": project, "test": item.ID, "status": failed, "comment": "Acceptance fixture"})
			if plan == parent {
				wantFailed[item.ID] = true
			}
		}
	}
	if len(wantFailed) != 2 {
		t.Fatal("expected two failed test fixtures")
	}
	var summary testy.PlanSummary
	query := object{"plan_id": parent, "page_size": 1}
	for page := 1; page <= 2; page++ {
		query["page"] = page
		call(t, session, "get_test_plan_summary", query, &summary)
		if summary.Total != 3 || summary.Plan.ID != parent || len(summary.Failed) != 1 || !wantFailed[summary.Failed[0].ID] {
			t.Fatal("summary totals or failed tests differ from the plan fixtures")
		}
		counts := make(map[string]int)
		for _, status := range summary.ByStatus {
			counts[strings.ToLower(status.Label)] = status.Value
		}
		if counts["failed"] != 2 || counts["untested"] != 1 || (page == 1) != (summary.NextPage != nil) {
			t.Fatal("status counts or failed-test pagination are incorrect")
		}
		delete(wantFailed, summary.Failed[0].ID)
	}
	toolError(t, session, "get_test_plan_summary", object{"plan_id": 2147483647}, "404")

	archivedID := summary.Failed[0].ID
	archivedCase := summary.Failed[0].CaseID
	f.api(t, "POST", fmt.Sprintf("/api/v2/tests/%d/archive/", archivedID), object{}, nil)
	var active testy.PlanTests
	call(t, session, "list_plan_tests", object{"plan_id": parent}, &active)
	call(t, session, "get_test_plan_summary", object{"plan_id": parent}, &summary)
	if len(active.Results) != 2 || summary.Total != 2 || len(summary.Failed) != 1 || summary.Failed[0].ID == archivedID {
		t.Fatalf("archived execution still counted: %+v, active=%d", summary, len(active.Results))
	}
	toolError(t, session, "add_cases_to_plan", object{"plan_id": parent, "case_ids": []int{archivedCase}}, "archived execution")
	f.api(t, "POST", fmt.Sprintf("/api/v2/testplans/%d/archive/", child), object{}, nil)
	toolError(t, session, "add_cases_to_plan", object{"plan_id": child, "case_ids": []int{second}}, "archived")
	var stored testy.PlanTests
	f.api(t, "GET", fmt.Sprintf("/api/v2/testplans/%d/tests/?is_archive=true", child), nil, &stored)
	if len(stored.Results) != 1 || stored.Results[0].CaseID != firstCase {
		t.Fatal("archived plan membership changed")
	}
	toolError(t, session, "create_test_plan", object{"project_id": project, "name": "Empty interval", "started_at": "2026-03-01T10:00:00Z", "due_date": "2026-03-01T11:00:00+01:00"}, "strictly after")
}
