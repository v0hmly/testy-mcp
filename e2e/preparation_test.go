//go:build e2e

package e2e

import (
	"fmt"
	"slices"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func testPreparation(t *testing.T, f *fixture, s *mcp.ClientSession, project, suite, caseID int) {
	var created struct {
		ID, Project int
		Name        string
	}
	call(t, s, "create_test_plan", object{"project_id": project, "name": "MCP preparation plan", "started_at": "2026-01-01T00:00:00Z", "due_date": "2026-12-31T00:00:00Z", "description": "Explicit preparation", "attributes": object{"source": "mcp"}}, &created)
	var stored struct {
		ID, Project       int
		Name, Description string
		Attributes        map[string]string
	}
	f.api(t, "GET", fmt.Sprintf("/api/v2/testplans/%d/", created.ID), nil, &stored)
	if created.ID <= 0 || stored.ID != created.ID || stored.Project != project || stored.Name != "MCP preparation plan" || stored.Description != "Explicit preparation" || stored.Attributes["source"] != "mcp" {
		t.Fatal("plan creation readback mismatch")
	}
	label := f.create(t, "labels", object{"project": project, "name": "MCP preparation selected"})
	excluded := f.create(t, "labels", object{"project": project, "name": "MCP preparation excluded"})
	makeCase := func(name, value string, labels []object) int {
		return f.create(t, "cases", object{"project": project, "suite": suite, "name": name, "is_steps": false, "scenario": "Run preparation", "attributes": object{"prep": object{"tier": value}}, "labels": labels})
	}
	selectedLabels := []object{{"id": label, "name": "MCP preparation selected"}}
	selected := makeCase("Preparation chosen", "critical", selectedLabels)
	wrongAttribute := makeCase("Preparation wrong attribute", "low", selectedLabels)
	wrongLabel := makeCase("Preparation wrong label", "critical", []object{})
	excludedCase := makeCase("Preparation excluded", "critical", append(selectedLabels, object{"id": excluded, "name": "MCP preparation excluded"}))
	var labels struct {
		Results []struct {
			ID, Project int
			Name        string
		}
	}
	call(t, s, "list_labels", object{"project_id": project, "page_size": 100}, &labels)
	found := false
	for _, v := range labels.Results {
		if v.Project != project {
			t.Fatal("label escaped project scope")
		}
		if v.ID == label {
			found = true
		}
	}
	if !found {
		t.Fatal("created label missing")
	}
	assertMatches := func(name string, args object, want []int) {
		t.Helper()
		args["project_id"] = project
		args["query"] = "Preparation"
		var got struct{ Results []struct{ ID int } }
		call(t, s, "search_test_cases", args, &got)
		ids := []int{}
		for _, item := range got.Results {
			ids = append(ids, item.ID)
		}
		if !slices.Equal(ids, want) {
			t.Fatalf("%s IDs=%v want=%v", name, ids, want)
		}
	}
	assertMatches("label inclusion", object{"label_ids": []int{label}}, []int{selected, wrongAttribute, excludedCase})
	assertMatches("label exclusion", object{"exclude_label_ids": []int{excluded}}, []int{selected, wrongAttribute, wrongLabel})
	assertMatches("multiple label exclusions", object{"exclude_label_ids": []int{label, excluded}}, []int{wrongLabel})
	assertMatches("attributes", object{"attributes": object{"prep": object{"tier": "critical"}}}, []int{selected, wrongLabel, excludedCase})
	assertMatches("multiple labels any", object{"label_ids": []int{excluded, label}}, []int{selected, wrongAttribute, excludedCase})
	assertMatches("multiple labels and exclusion", object{"label_ids": []int{excluded, label}, "exclude_label_ids": []int{excluded}}, []int{selected, wrongAttribute})
	var first struct {
		Results  []struct{ ID int }
		NextPage *int `json:"next_page"`
	}
	call(t, s, "search_test_cases", object{"project_id": project, "query": "Preparation", "exclude_label_ids": []int{excluded}, "page_size": 2}, &first)
	if len(first.Results) != 2 || first.NextPage == nil || *first.NextPage != 2 {
		t.Fatal("exclusion first-page pagination failed")
	}
	assertMatches("exclusion second page", object{"exclude_label_ids": []int{excluded}, "page_size": 2, "page": 2}, []int{wrongLabel})
	var matches struct{ Results []struct{ ID int } }
	call(t, s, "search_test_cases", object{"project_id": project, "label_ids": []int{label}, "exclude_label_ids": []int{excluded}, "attributes": object{"prep": object{"tier": "critical"}}}, &matches)
	if len(matches.Results) != 1 || matches.Results[0].ID != selected {
		t.Fatalf("combined label/attribute filters: %+v", matches)
	}
	call(t, s, "search_test_cases", object{"project_id": project, "attributes": object{"prep": object{"tier": "missing"}}}, &matches)
	if len(matches.Results) != 0 {
		t.Fatal("attribute exclusion failed")
	}
	var added struct {
		PlanID  int   `json:"plan_id"`
		CaseIDs []int `json:"case_ids"`
	}
	readTests := func() map[int]int {
		var data struct {
			Results []struct{ ID, Case, Plan int }
		}
		f.api(t, "GET", fmt.Sprintf("/api/v2/testplans/%d/tests/?page_size=100", created.ID), nil, &data)
		result := map[int]int{}
		for _, v := range data.Results {
			if result[v.Case] != 0 {
				t.Fatal("duplicate execution")
			}
			result[v.Case] = v.ID
			if v.Plan != created.ID {
				t.Fatal("wrong execution plan")
			}
		}
		return result
	}
	call(t, s, "add_cases_to_plan", object{"plan_id": created.ID, "case_ids": []int{caseID}}, &added)
	before := readTests()
	if len(before) != 1 || before[caseID] <= 0 {
		t.Fatal("first addition readback failed")
	}
	for range 2 {
		call(t, s, "add_cases_to_plan", object{"plan_id": created.ID, "case_ids": []int{selected, selected}}, &added)
		after := readTests()
		if len(after) != 2 || after[caseID] != before[caseID] || after[selected] <= 0 {
			t.Fatal("addition did not preserve existing executions or duplicated cases")
		}
	}
	for _, args := range []object{{"plan_id": created.ID, "case_ids": []int{}}, {"plan_id": created.ID, "case_ids": []int{-1}}} {
		result, err := s.CallTool(t.Context(), &mcp.CallToolParams{Name: "add_cases_to_plan", Arguments: args})
		if err != nil || !result.IsError {
			t.Fatal("invalid case selection accepted")
		}
	}
}
