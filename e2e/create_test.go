//go:build e2e

package e2e

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type createdCase struct {
	ID        int    `json:"id"`
	Name      string `json:"name"`
	ProjectID int    `json:"project_id"`
	SuiteID   int    `json:"suite_id"`
	IsSteps   bool   `json:"is_steps"`
}

type savedStep struct {
	ID                       int
	Name, Scenario, Expected string
	SortOrder                int `json:"sort_order"`
}

type savedCase struct {
	ID, Project                               int
	Name, Scenario, Expected, Setup, Teardown string
	Suite                                     struct{ ID int }
	IsSteps                                   bool `json:"is_steps"`
	Attributes                                map[string]json.RawMessage
	Steps                                     []savedStep
}

func readCreatedCase(t *testing.T, f *fixture, s *mcp.ClientSession, args object, want createdCase) savedCase {
	t.Helper()
	var result createdCase
	call(t, s, "create_test_case", args, &result)
	if result.ID <= 0 || result.Name != want.Name || result.ProjectID != want.ProjectID ||
		result.SuiteID != want.SuiteID || result.IsSteps != want.IsSteps {
		t.Fatalf("unexpected create result %+v", result)
	}
	var stored savedCase
	f.api(t, "GET", fmt.Sprintf("/api/v2/cases/%d/", result.ID), nil, &stored)
	if stored.ID != result.ID || stored.Name != want.Name || stored.Project != want.ProjectID ||
		stored.Suite.ID != want.SuiteID || stored.IsSteps != want.IsSteps {
		t.Fatal("independent REST readback does not match the created case")
	}
	return stored
}

func assertCreateError(t *testing.T, s *mcp.ClientSession, args object, parts ...string) {
	t.Helper()
	result, err := s.CallTool(t.Context(), &mcp.CallToolParams{Name: "create_test_case", Arguments: args})
	if err != nil || !result.IsError {
		t.Fatal("create_test_case did not return a tool error")
	}
	message := toolText(result)
	for _, part := range parts {
		if !strings.Contains(message, part) {
			t.Fatalf("creation error does not identify %s", part)
		}
	}
}

func testCreate(t *testing.T, f *fixture, s *mcp.ClientSession, project, suite int) {
	t.Run("text case", func(t *testing.T) {
		const name = "MCP text recovery procedure"
		stored := readCreatedCase(t, f, s, object{
			"suite_id": suite, "name": name, "scenario": "Restore a snapshot\nThen sign in",
			"expected": "The restored data is visible", "setup": "Take a snapshot", "teardown": "Remove fixture",
			"attributes": object{"metadata": object{"source": "trace", "active": true}},
		}, createdCase{Name: name, ProjectID: project, SuiteID: suite})
		if stored.Scenario != "Restore a snapshot\nThen sign in" || stored.Expected != "The restored data is visible" ||
			stored.Setup != "Take a snapshot" || stored.Teardown != "Remove fixture" || len(stored.Steps) != 0 {
			t.Fatal("REST readback did not preserve the full text case")
		}
		var read struct {
			ID, Suite, Project                        int
			Name, Scenario, Expected, Setup, Teardown string
			IsSteps                                   bool `json:"is_steps"`
			Steps                                     []savedStep
		}
		call(t, s, "get_test_case", object{"case_id": stored.ID}, &read)
		if read.ID != stored.ID || read.Project != project || read.Suite != suite || read.Name != name ||
			read.Scenario != stored.Scenario || read.Expected != stored.Expected || read.Setup != stored.Setup ||
			read.Teardown != stored.Teardown || read.IsSteps || read.Steps == nil || len(read.Steps) != 0 {
			t.Fatal("MCP read did not return the saved text procedure")
		}
		var metadata struct {
			Source string
			Active bool
		}
		if len(stored.Attributes) != 1 || json.Unmarshal(stored.Attributes["metadata"], &metadata) != nil ||
			metadata.Source != "trace" || !metadata.Active {
			t.Fatal("REST readback did not preserve structured text-case attributes")
		}
	})

	t.Run("step case and required suite attribute", func(t *testing.T) {
		const attribute = "release evidence"
		mandatorySuite := f.create(t, "suites", object{"project": project, "name": "Required evidence"})
		f.create(t, "custom-attributes", object{
			"project": project, "name": attribute, "type": 2,
			"applied_to": object{"testcase": object{"is_required": true, "suite_ids": []int{mandatorySuite}}},
		})
		assertCreateError(t, s, object{
			"suite_id": mandatorySuite, "name": "Invalid empty step list", "steps": []object{},
		}, "steps")
		assertCreateError(t, s, object{
			"suite_id": mandatorySuite, "name": "Invalid missing evidence",
			"steps": []object{{"name": "Start", "scenario": "Select a snapshot"}},
		}, "400", "attributes")

		const name = "MCP ordered recovery procedure"
		const traceID = int64(9007199254740993)
		stored := readCreatedCase(t, f, s, object{
			"suite_id": mandatorySuite, "name": name, "setup": "Take a snapshot",
			"expected": "Recovery completes", "teardown": "Remove fixture",
			"attributes": object{attribute: object{"trace_id": traceID, "labels": []string{"recovery", "restore"}}},
			"steps": []object{
				{"name": "Z select", "scenario": "Select a snapshot", "expected": "Snapshot selected"},
				{"name": "A restore", "scenario": "Restore the snapshot", "expected": "Record restored"},
			},
		}, createdCase{Name: name, ProjectID: project, SuiteID: mandatorySuite, IsSteps: true})
		if stored.Scenario != "" || stored.Expected != "Recovery completes" ||
			stored.Setup != "Take a snapshot" || stored.Teardown != "Remove fixture" || len(stored.Steps) != 2 {
			t.Fatal("REST readback did not preserve the full step case")
		}
		first, second := stored.Steps[0], stored.Steps[1]
		if first.ID <= 0 || first.Name != "Z select" || first.Scenario != "Select a snapshot" ||
			first.Expected != "Snapshot selected" || first.SortOrder != 1 ||
			second.ID <= 0 || second.ID == first.ID || second.Name != "A restore" ||
			second.Scenario != "Restore the snapshot" || second.Expected != "Record restored" || second.SortOrder != 2 {
			t.Fatal("REST readback did not preserve the steps in input order")
		}
		var evidence struct {
			TraceID int64 `json:"trace_id"`
			Labels  []string
		}
		if len(stored.Attributes) != 1 || json.Unmarshal(stored.Attributes[attribute], &evidence) != nil ||
			evidence.TraceID != traceID || !slices.Equal(evidence.Labels, []string{"recovery", "restore"}) {
			t.Fatal("REST readback did not preserve the required JSON attribute")
		}

		var cases struct {
			Count   int
			Results []struct{ ID int }
		}
		f.api(t, "GET", fmt.Sprintf("/api/v2/cases/?project=%d&suite=%d", project, mandatorySuite), nil, &cases)
		if cases.Count != 1 || len(cases.Results) != 1 || cases.Results[0].ID != stored.ID {
			t.Fatal("invalid create request left an unexpected case in the suite")
		}
	})
}
