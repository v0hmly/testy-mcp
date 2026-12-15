//go:build e2e

package e2e

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/v0hmly/testy-mcp/internal/testy"
)

func testExecutions(t *testing.T, f *fixture, s *mcp.ClientSession, project, user int) {
	suite := f.create(t, "suites", object{"project": project, "name": "Execution attribute scope"})
	caseID := f.create(t, "cases", object{"project": project, "suite": suite, "name": "Execution steps", "is_steps": true, "steps": []object{{"name": "Check", "scenario": "Observe", "expected": "Ready", "sort_order": 1}}})
	var procedure testy.Case
	call(t, s, "get_test_case", object{"case_id": caseID}, &procedure)
	if len(procedure.Steps) != 1 {
		t.Fatal("missing step fixture")
	}

	var plans []struct{ ID int }
	f.api(t, "POST", "/api/v2/testplans/", object{"project": project, "name": "Execution tools acceptance", "started_at": "2026-01-01T12:00:00Z", "due_date": "2026-12-31T12:00:00Z", "test_cases": []int{caseID}}, &plans)
	if len(plans) != 1 {
		t.Fatal("expected a plan")
	}
	var tests testy.PlanTests
	call(t, s, "list_plan_tests", object{"plan_id": plans[0].ID, "untested": true}, &tests)
	if len(tests.Results) != 1 {
		t.Fatal("expected untested execution")
	}
	id := tests.Results[0].ID
	f.api(t, "PATCH", fmt.Sprintf("/api/v2/tests/%d/", id), object{"assignee": user}, &object{})
	call(t, s, "list_plan_tests", object{"plan_id": plans[0].ID, "assigned_to_me": true}, &tests)
	if len(tests.Results) != 1 || tests.Results[0].ID != id {
		t.Fatal("assigned_to_me did not select execution")
	}
	var opts testy.ResultOptions
	call(t, s, "get_test_result_options", object{"test_id": id}, &opts)
	if opts.ProjectID != project || opts.SuiteID != suite || len(opts.Statuses) == 0 {
		t.Fatal("invalid result options")
	}
	status := opts.Statuses[0].ID

	const attribute = "execution evidence"
	f.create(t, "custom-attributes", object{"project": project, "name": attribute, "type": 2, "applied_to": object{"testresult": object{"is_required": true, "is_active": false, "suite_ids": []int{suite}, "status_specific": []int{status}}}})
	call(t, s, "get_test_result_options", object{"test_id": id}, &opts)
	found := false
	for _, field := range opts.Fields {
		if field.Name == attribute {
			found = field.Scope == "suite" && field.IsRequired && len(field.RequiredStatusIDs) == 1 && field.RequiredStatusIDs[0] == status
		}
	}
	if !found {
		t.Fatal("missing status-specific required field")
	}
	toolError(t, s, "submit_test_result", object{"test_id": id, "status_id": status}, "400")
	run := f.create(t, "testrun", object{"project": project, "name": "Explicit execution run", "included_tests": []int{id}})

	toolError(t, s, "submit_test_result", object{"test_id": id, "status_id": status, "run_id": 2147483647}, "not attached")
	toolError(t, s, "submit_test_result", object{"test_id": id, "status_id": 2147483647}, "not available")
	toolError(t, s, "submit_test_result", object{"test_id": id, "status_id": status, "steps_results": []object{{"step": procedure.Steps[0].ID, "status": 2147483647}}}, "not available")
	toolError(t, s, "submit_test_result", object{"test_id": id, "status_id": status, "steps_results": []object{{"step": 2147483647, "status": status}}}, "does not belong")
	var before testy.TestTimeline
	call(t, s, "get_test_timeline", object{"test_id": id}, &before)
	if len(before.Results) != 0 || len(before.Runs) == 0 {
		t.Fatal("invalid submission wrote a result or run discovery missing")
	}
	var result testy.SubmittedResult
	call(t, s, "submit_test_result", object{"test_id": id, "status_id": status, "comment": "Execution result comment", "run_id": run, "execution_time": 12, "attributes": object{attribute: "observed"}, "steps_results": []object{{"step": procedure.Steps[0].ID, "status": status}}}, &result)
	if result.ID <= 0 || result.TestID != id || result.StatusID != status {
		t.Fatal("invalid submitted result")
	}

	var stored struct {
		Test          int
		Status        int
		Comment       string
		Attributes    map[string]json.RawMessage
		Steps         []testy.ResultStep `json:"steps_results"`
		ExecutionTime int                `json:"execution_time"`
		Run           struct{ ID int }   `json:"test_run"`
	}
	f.api(t, "GET", fmt.Sprintf("/api/v2/results/%d/", result.ID), nil, &stored)
	if stored.Test != id || stored.Status != status || stored.Comment != "Execution result comment" || string(stored.Attributes[attribute]) != `"observed"` || len(stored.Steps) != 1 || stored.Steps[0].Step != procedure.Steps[0].ID || stored.Steps[0].Status == nil || *stored.Steps[0].Status != status || stored.ExecutionTime != 12 || stored.Run.ID != run {
		t.Fatalf("stored result differs: %+v", stored)
	}
	f.create(t, "comments", object{"model": "test", "object_id": id, "content": "Standalone execution comment"})
	var timeline testy.TestTimeline
	call(t, s, "get_test_timeline", object{"test_id": id, "page_size": 1}, &timeline)
	if len(timeline.Results) != 1 || timeline.Results[0].Type != "comment" || timeline.Results[0].Content != "Standalone execution comment" || timeline.NextPage == nil {
		t.Fatal("expected newest standalone comment and next page")
	}
	call(t, s, "get_test_timeline", object{"test_id": id, "page_size": 1, "page": *timeline.NextPage}, &timeline)
	if len(timeline.Results) != 1 || timeline.Results[0].ID != result.ID || timeline.Results[0].Comment != "Execution result comment" || len(timeline.Results[0].Steps) != 1 || timeline.NextPage != nil {
		t.Fatal("expected submitted result on second page")
	}
	entry := timeline.Results[0]
	if entry.User == nil || *entry.User != user || entry.TestRun == nil || entry.TestRun.ID != run || entry.ExecutionTime == nil || *entry.ExecutionTime != 12 || entry.TestCaseVersion == nil || *entry.TestCaseVersion != procedure.Version {
		t.Fatalf("incomplete timeline result: %+v", entry)
	}
	call(t, s, "list_plan_tests", object{"plan_id": plans[0].ID, "status_id": status}, &tests)
	if len(tests.Results) != 1 || tests.Results[0].LastStatus == nil || *tests.Results[0].LastStatus != status {
		t.Fatal("status filter failed")
	}
	call(t, s, "list_plan_tests", object{"plan_id": plans[0].ID, "untested": true}, &tests)
	if len(tests.Results) != 0 {
		t.Fatal("result still untested")
	}
	toolError(t, s, "submit_test_result", object{"test_id": id, "status_id": 0}, "positive")
	hidden := f.create(t, "projects", object{"name": "Private execution project", "is_private": true})
	hiddenSuite := f.create(t, "suites", object{"project": hidden, "name": "Private execution suite"})
	hiddenCase := f.create(t, "cases", object{"project": hidden, "suite": hiddenSuite, "name": "Private procedure", "scenario": "Private"})
	f.api(t, "POST", "/api/v2/testplans/", object{"project": hidden, "name": "Private plan", "started_at": "2026-01-01T12:00:00Z", "due_date": "2026-12-31T12:00:00Z", "test_cases": []int{hiddenCase}}, &plans)
	var privateTests testy.PlanTests
	f.api(t, "GET", fmt.Sprintf("/api/v2/testplans/%d/tests/", plans[0].ID), nil, &privateTests)
	if len(privateTests.Results) != 1 {
		t.Fatal("missing private execution")
	}
	toolError(t, s, "list_plan_tests", object{"plan_id": plans[0].ID}, "access denied")
	toolError(t, s, "get_test_timeline", object{"test_id": privateTests.Results[0].ID}, "access denied")
	toolError(t, s, "get_test_result_options", object{"test_id": privateTests.Results[0].ID}, "access denied")
	toolError(t, s, "submit_test_result", object{"test_id": privateTests.Results[0].ID, "status_id": status}, "access denied")

}
