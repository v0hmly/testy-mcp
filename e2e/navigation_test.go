//go:build e2e

package e2e

import (
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/v0hmly/testy-mcp/internal/testy"
	"strconv"
	"testing"
)

func testNavigation(t *testing.T, f *fixture, s *mcp.ClientSession, project, suite, id int) {
	t.Helper()
	found := false
	for page := 1; ; page++ {
		var result testy.ProjectPage
		call(t, s, "list_projects", object{"page": page, "page_size": 1}, &result)
		for _, p := range result.Results {
			if p.ID == project {
				found = true
			}
		}
		if result.NextPage == nil {
			break
		}
		if *result.NextPage != page+1 {
			t.Fatal("invalid project pagination")
		}
	}
	if !found {
		t.Fatal("known accessible project missing")
	}
	child := f.create(t, "suites", object{"project": project, "parent": suite, "name": "Navigation child"})
	sibling := f.create(t, "suites", object{"project": project, "name": "Navigation sibling"})
	childCase := f.create(t, "cases", object{"project": project, "suite": child, "name": "Navigation nested case", "is_steps": false, "scenario": "Nested procedure"})
	seen := map[int]testy.SuiteSummary{}
	for page := 1; ; page++ {
		var result testy.SuitePage
		call(t, s, "list_suites", object{"project_id": project, "page": page, "page_size": 1}, &result)
		for _, item := range result.Results {
			if item.ProjectID != project {
				t.Fatal("suite project isolation")
			}
			seen[item.ID] = item
		}
		if result.NextPage == nil {
			break
		}
		if *result.NextPage != page+1 {
			t.Fatal("invalid suite pagination")
		}
	}
	if seen[suite].ID != suite || seen[child].ParentID == nil || *seen[child].ParentID != suite {
		t.Fatalf("missing hierarchy: %+v", seen)
	}
	var named testy.SuitePage
	call(t, s, "list_suites", object{"project_id": project, "query": "Navigation child"}, &named)
	if len(named.Results) != 1 || named.Results[0].ID != child {
		t.Fatalf("suite name lookup: %+v", named)
	}
	var cases testy.CaseSearch
	call(t, s, "search_test_cases", object{"project_id": project, "suite_id": suite}, &cases)
	found = false
	for _, c := range cases.Results {
		if c.SuiteID != suite || c.ID == childCase {
			t.Fatal("suite search included descendant")
		}
		if c.ID == id {
			found = true
		}
	}
	if !found {
		t.Fatal("known case missing in suite search")
	}
	var attributeIDs []int
	makeField := func(name string, required bool, suites []int, kind string) int {
		fieldID := f.create(t, "custom-attributes", object{"project": project, "name": name, "type": 3, "choices": []string{"first", "second"}, "applied_to": object{kind: object{"is_required": required, "suite_ids": suites}}})
		attributeIDs = append(attributeIDs, fieldID)
		return fieldID
	}
	global := makeField("Navigation global", true, []int{}, "testcase")
	scoped := makeField("Navigation scoped", false, []int{suite}, "testcase")
	_ = makeField("Navigation sibling only", true, []int{sibling}, "testcase")
	_ = makeField("Navigation execution only", false, []int{}, "testresult")
	var fields testy.CaseFields
	call(t, s, "get_case_fields", object{"suite_id": suite}, &fields)
	if fields.ProjectID != project || fields.SuiteID != suite {
		t.Fatal("field scope identifiers")
	}
	got := map[int]testy.CaseField{}
	for _, field := range fields.Fields {
		got[field.ID] = field
		if field.Name == "Navigation sibling only" || field.Name == "Navigation execution only" {
			t.Fatal("inapplicable field returned")
		}
	}
	if !got[global].IsRequired || got[global].Scope != "project" || got[scoped].Scope != "suite" || got[scoped].IsRequired || len(got[scoped].Choices) != 2 {
		t.Fatalf("invalid applicable metadata: %+v", got)
	}
	call(t, s, "get_case_fields", object{"suite_id": child}, &fields)
	found = false
	for _, field := range fields.Fields {
		if field.ID == scoped {
			t.Fatal("incorrect ancestor attribute inheritance")
		}
		if field.ID == global {
			found = true
		}
	}
	if !found {
		t.Fatal("global field not available in child suite")
	}
	// Avoid changing subsequent creation tests' required attributes.
	for _, attributeID := range attributeIDs {
		f.api(t, "DELETE", "/api/v2/custom-attributes/"+strconv.Itoa(attributeID)+"/", nil, nil)
	}
}
