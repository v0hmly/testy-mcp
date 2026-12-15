//go:build e2e

package e2e

import (
	"crypto/rand"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestTestYOverStdio(t *testing.T) {
	f := newFixture(t)
	f.checkSchema(t)
	project := f.create(t, "projects", object{"name": "Acceptance", "is_private": true})
	suite := f.create(t, "suites", object{"project": project, "name": "Recovery"})
	password := "Aa1!" + rand.Text()
	user := f.create(t, "users", object{"username": "case-author", "email": "author@example.com", "password": password})
	f.assign(t, user, project, f.role(t, "User"))
	id := f.create(t, "cases", object{"name": "Recover backup", "project": project, "suite": suite, "is_steps": true, "steps": []object{
		{"name": "Restore", "scenario": "Select snapshot", "expected": "Task started", "sort_order": 1},
		{"name": "Inspect", "scenario": "Open restored record", "expected": "Original value", "sort_order": 2},
	}})
	dir := f.login(t, "case-author", password)
	s := f.connect(t, dir)
	list, err := s.ListTools(t.Context(), &mcp.ListToolsParams{})
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, tool := range list.Tools {
		names[tool.Name] = true
	}
	for _, name := range []string{"get_test_case", "search_test_cases", "create_test_case",
		"list_projects", "list_suites", "get_case_fields", "get_test_case_history", "update_test_case",
		"list_test_plans", "get_test_plan_summary", "list_plan_tests", "get_test_timeline", "get_test_result_options",
		"submit_test_result", "create_test_plan", "add_cases_to_plan", "list_labels", "submit_test_results_bulk"} {
		if !names[name] {
			t.Fatalf("missing %s in tools/list", name)
		}
	}
	t.Run("read known steps", func(t *testing.T) {
		var result struct {
			ID, Project, Suite int
			Name               string
			IsSteps            bool `json:"is_steps"`
			Steps              []struct {
				Name, Scenario, Expected string
				SortOrder                int `json:"sort_order"`
			}
		}
		call(t, s, "get_test_case", object{"case_id": id}, &result)
		if result.ID != id || result.Name != "Recover backup" || result.Project != project || result.Suite != suite || !result.IsSteps || len(result.Steps) != 2 {
			t.Fatalf("unexpected case %+v", result)
		}
		first, second := result.Steps[0], result.Steps[1]
		if first.Name != "Restore" || first.Scenario != "Select snapshot" || first.Expected != "Task started" || first.SortOrder != 1 ||
			second.Name != "Inspect" || second.Scenario != "Open restored record" || second.Expected != "Original value" || second.SortOrder != 2 {
			t.Fatalf("unexpected steps %+v", result.Steps)
		}
	})
	t.Run("search within a project", func(t *testing.T) { testSearch(t, f, s, project, suite, id, user) })
	t.Run("interactive login", func(t *testing.T) { testInteractiveLogin(t, f, "case-author", password) })
	t.Run("create text and step cases", func(t *testing.T) { testCreate(t, f, s, project, suite) })
	t.Run("session and project permissions", func(t *testing.T) { testAccess(t, f, s, project, suite, id) })
	t.Run("navigation and fields", func(t *testing.T) { testNavigation(t, f, s, project, suite, id) })
	t.Run("case maintenance", func(t *testing.T) { testCaseMaintenance(t, f, s, project, suite, id) })
	t.Run("plans and results", func(t *testing.T) { testPlans(t, f, s, project, suite, id) })
	t.Run("prepare regression plan", func(t *testing.T) { testPreparation(t, f, s, project, suite, id) })
	t.Run("execute plan tests", func(t *testing.T) { testExecutions(t, f, s, project, user) })
	t.Run("publish CI results", func(t *testing.T) { testBulkResults(t, f, s, project, id, dir) })
}
