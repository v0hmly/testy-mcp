//go:build e2e

package e2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func testCaseMaintenance(t *testing.T, f *fixture, s *mcp.ClientSession, project, suite, id int) {
	t.Helper()
	id = f.create(t, "cases", object{
		"project": project, "suite": suite, "name": "Maintenance original", "is_steps": true,
		"setup": "prepare", "teardown": "clean", "expected": "overall",
		"description": "keep description", "estimate": "10m",
		"attributes": object{"metadata": object{"trace": int64(9007199254740993)}},
		"labels":     []object{{"name": "maintenance-preserved", "color": "#123456"}},
		"steps": []object{
			{"name": "First", "scenario": "Do first", "expected": "First done", "sort_order": 1},
			{"name": "Second", "scenario": "Do second", "expected": "Second done", "sort_order": 2},
		},
	})
	read := func() map[string]json.RawMessage {
		var v map[string]json.RawMessage
		f.api(t, "GET", fmt.Sprintf("/api/v2/cases/%d/", id), nil, &v)
		return v
	}
	before := read()
	var version int
	decodeMaintenanceField(t, before, "current_version", &version)
	var result object
	call(t, s, "update_test_case", object{"case_id": id, "expected_version": version, "name": "Maintenance renamed"}, &result)
	after := read()
	for _, k := range []string{"steps", "attributes", "labels", "setup", "teardown", "expected", "description", "estimate", "attachments", "suite", "project"} {
		var a, b any
		decodeMaintenanceField(t, before, k, &a)
		decodeMaintenanceField(t, after, k, &b)
		if !reflect.DeepEqual(a, b) {
			t.Fatalf("update changed omitted field %s", k)
		}
	}
	var old struct {
		Name, Description string
		Version           int `json:"current_version"`
	}
	call(t, s, "get_test_case", object{"case_id": id, "version": version}, &old)
	if old.Description != "keep description" || old.Name != "Maintenance original" || old.Version != version {
		t.Fatal("version read did not retrieve original")
	}
	var history struct {
		Results  []struct{ Version int }
		NextPage *int `json:"next_page"`
	}
	call(t, s, "get_test_case_history", object{"case_id": id, "page_size": 1}, &history)
	if len(history.Results) != 1 || history.Results[0].Version <= version || history.NextPage == nil {
		t.Fatal("history pagination missing updated version")
	}
	call(t, s, "get_test_case_history", object{"case_id": id, "page": *history.NextPage, "page_size": 1}, &history)
	if len(history.Results) != 1 || history.Results[0].Version != version {
		t.Fatal("history second page missing original")
	}
	for _, args := range []object{{"case_id": id, "expected_version": version, "name": "stale"}, {"case_id": id, "steps": []object{}}, {"case_id": id, "steps": []object{{"id": 2147483647, "name": "foreign", "scenario": "wrong"}}}} {
		r, e := s.CallTool(t.Context(), &mcp.CallToolParams{Name: "update_test_case", Arguments: args})
		if e != nil || !r.IsError {
			t.Fatal("invalid update did not return tool error")
		}
	}
	unchanged := read()
	if !reflect.DeepEqual(after, unchanged) {
		t.Fatal("rejected updates changed case")
	}
	var steps []savedStep
	decodeMaintenanceField(t, after, "steps", &steps)
	call(t, s, "update_test_case", object{"case_id": id, "step_edits": []object{{"id": steps[0].ID, "scenario": "Only first revised"}}}, &result)
	edited := read()
	var editedSteps []savedStep
	decodeMaintenanceField(t, edited, "steps", &editedSteps)
	expectedSteps := append([]savedStep(nil), steps...)
	expectedSteps[0].Scenario = "Only first revised"
	if !reflect.DeepEqual(editedSteps, expectedSteps) {
		t.Fatal("single step edit changed another step, identity, or ordering")
	}
	for _, key := range []string{"attributes", "labels", "setup", "teardown", "expected", "description", "estimate", "attachments", "suite", "project"} {
		var a, b any
		decodeMaintenanceField(t, after, key, &a)
		decodeMaintenanceField(t, edited, key, &b)
		if !reflect.DeepEqual(a, b) {
			t.Fatalf("single step edit changed omitted %s", key)
		}
	}
	for _, args := range []object{
		{"case_id": id, "step_edits": []object{{"id": steps[0].ID, "expected": "x"}}, "scenario": "conflict"},
		{"case_id": id, "step_edits": []object{{"id": 2147483647, "expected": "x"}}},
	} {
		toolError(t, s, "update_test_case", args, "step")
	}
	if !reflect.DeepEqual(edited, read()) {
		t.Fatal("rejected step edit changed case")
	}
	call(t, s, "update_test_case", object{"case_id": id, "description": "Updated description", "attributes": object{"extra": "new"}, "steps": []object{{"id": steps[1].ID, "scenario": "Do second revised"}, {"id": steps[0].ID}}}, &result)
	if result["description"] != "Updated description" {
		t.Fatal("missing updated description")
	}
	r, err := s.CallTool(t.Context(), &mcp.CallToolParams{Name: "get_test_case", Arguments: object{"case_id": id}})
	if err != nil || r.IsError || !bytes.Contains([]byte(toolText(r)), []byte("9007199254740993")) || !bytes.Contains([]byte(toolText(r)), []byte("Updated description")) {
		t.Fatal("description or exact integer lost in MCP response")
	}
	final := read()
	var reordered []savedStep
	decodeMaintenanceField(t, final, "steps", &reordered)
	if len(reordered) != 2 || reordered[0].ID != steps[1].ID || reordered[1].ID != steps[0].ID || reordered[0].Name != steps[1].Name || reordered[0].Expected != steps[1].Expected || reordered[0].Scenario != "Do second revised" {
		t.Fatal("step edit did not preserve IDs/order")
	}
	var attrs map[string]json.RawMessage
	decodeMaintenanceField(t, final, "attributes", &attrs)
	if len(attrs) != 2 || string(attrs["metadata"]) == "" {
		t.Fatal("attribute merge lost existing values")
	}
	call(t, s, "update_test_case", object{"case_id": id, "scenario": "Text conversion"}, &result)
	var converted savedCase
	f.api(t, "GET", fmt.Sprintf("/api/v2/cases/%d/", id), nil, &converted)
	if converted.IsSteps || converted.Scenario != "Text conversion" || len(converted.Steps) != 0 {
		t.Fatal("text conversion failed")
	}
}

// Use json.Number to compare metadata without losing large integer precision.
func decodeMaintenanceField(t *testing.T, fields map[string]json.RawMessage, key string, out any) {
	t.Helper()
	raw, ok := fields[key]
	if !ok {
		t.Fatalf("REST response missing %s", key)
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(out); err != nil {
		t.Fatalf("decode REST %s: %v", key, err)
	}
}
func testCaseMaintenanceDenied(t *testing.T, f *fixture, s *mcp.ClientSession, id int) {
	t.Helper()
	path := fmt.Sprintf("/api/v2/cases/%d/", id)
	var before, after map[string]json.RawMessage
	f.api(t, "GET", path, nil, &before)
	toolError(t, s, "update_test_case", object{"case_id": id, "name": "Reader must not edit"}, "access denied")
	f.api(t, "GET", path, nil, &after)
	if !reflect.DeepEqual(before, after) {
		t.Fatal("denied update changed case")
	}
}
