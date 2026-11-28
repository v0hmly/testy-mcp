//go:build e2e

package e2e

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func testSearch(t *testing.T, f *fixture, s *mcp.ClientSession, project, suite, caseID, userID int) {
	t.Helper()
	similarID := f.create(t, "cases", object{
		"name": "Recover backup copy", "project": project, "suite": suite,
		"is_steps": false, "scenario": "Restore a second copy", "expected": "Copy restored",
	})
	other := f.create(t, "projects", object{"name": "Other backup project", "is_private": true})
	otherSuite := f.create(t, "suites", object{"project": other, "name": "Other recovery suite"})
	f.assign(t, userID, other, f.role(t, "User"))
	otherCase := f.create(t, "cases", object{
		"name": "Recover backup", "project": other, "suite": otherSuite,
		"is_steps": false, "scenario": "Restore a different backup", "expected": "Backup restored",
	})

	var upstream struct {
		Results []struct {
			ID    int
			Suite struct{ ID int }
		}
	}
	f.api(t, "GET", fmt.Sprintf("/api/v2/cases/?project=%d&name=Recover+backup&ordering=id&page=1&page_size=1", project), nil, &upstream)
	if len(upstream.Results) != 1 || upstream.Results[0].ID != caseID || upstream.Results[0].Suite.ID != suite {
		t.Fatalf("unexpected isolated TestY cases list: %+v", upstream)
	}

	type match struct {
		ID      int
		Name    string
		SuiteID int `json:"suite_id"`
	}
	type page struct {
		Results  []match
		NextPage json.RawMessage `json:"next_page"`
	}

	const tool = "search_test_cases"
	var first page
	call(t, s, tool, object{"project_id": project, "query": "rEcOvEr BaCkUp", "page_size": 1}, &first)
	if len(first.Results) != 1 || first.Results[0] != (match{caseID, "Recover backup", suite}) || string(first.NextPage) != "2" {
		t.Fatalf("unexpected first page: %+v, next_page=%s", first.Results, first.NextPage)
	}

	var second page
	call(t, s, tool, object{"project_id": project, "query": "rEcOvEr BaCkUp", "page": 2, "page_size": 1}, &second)
	if len(second.Results) != 1 || second.Results[0] != (match{similarID, "Recover backup copy", suite}) || string(second.NextPage) != "null" {
		t.Fatalf("unexpected second page: %+v, next_page=%s", second.Results, second.NextPage)
	}

	var separate page
	call(t, s, tool, object{"project_id": other, "query": "rEcOvEr BaCkUp"}, &separate)
	if len(separate.Results) != 1 || separate.Results[0] != (match{otherCase, "Recover backup", otherSuite}) {
		t.Fatalf("unexpected matches in the other project: %+v", separate.Results)
	}

	var empty page
	call(t, s, tool, object{"project_id": project, "query": "no-case-named-this"}, &empty)
	if empty.Results == nil || len(empty.Results) != 0 || string(empty.NextPage) != "null" {
		t.Fatalf("unexpected empty page: %+v, next_page=%s", empty.Results, empty.NextPage)
	}

	result, err := s.CallTool(t.Context(), &mcp.CallToolParams{
		Name: tool, Arguments: object{"project_id": project, "query": "Recover", "page": 0},
	})
	if err != nil || !result.IsError || !strings.Contains(toolText(result), "page must be positive") {
		t.Fatalf("explicit page zero: result=%v, err=%v", result, err)
	}
}
