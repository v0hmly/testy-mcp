//go:build e2e

package e2e

import (
	"fmt"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/v0hmly/testy-mcp/internal/testy"
)

func testBulkResults(t *testing.T, f *fixture, s *mcp.ClientSession, project, caseID int, dir string) {
	var plans []struct{ ID int }
	f.api(t, "POST", "/api/v2/testplans/", object{"project": project, "name": "CI results", "started_at": "2026-01-01T12:00:00Z", "due_date": "2026-12-31T12:00:00Z", "test_cases": []int{caseID}}, &plans)
	if len(plans) != 1 {
		t.Fatal("expected one CI plan")
	}
	var tests testy.PlanTests
	f.api(t, "GET", fmt.Sprintf("/api/v2/testplans/%d/tests/?project=%d", plans[0].ID, project), nil, &tests)
	if len(tests.Results) != 1 {
		t.Fatal("expected one CI execution")
	}
	id := tests.Results[0].ID
	var statuses []testy.ResultStatus
	f.api(t, "GET", fmt.Sprintf("/api/v2/statuses/?project=%d", project), nil, &statuses)
	if len(statuses) == 0 {
		t.Fatal("missing CI status")
	}
	first := object{"idempotency_key": "pipeline-27/job-1", "test_id": id, "status_id": statuses[0].ID, "comment": "CI execution"}
	invalid := object{"idempotency_key": "pipeline-27/job-2", "test_id": id, "status_id": 0}
	batch := object{"items": []object{first, invalid}}
	var report testy.BulkResults
	call(t, s, "submit_test_results_bulk", batch, &report)
	if report.Complete || len(report.Items) != 2 || report.Items[0].State != "submitted" || report.Items[1].State != "failed" {
		t.Fatalf("expected partial CI outcome: %+v", report)
	}
	resultID := report.Items[0].ResultID
	second := f.connect(t, dir)
	invalid["status_id"] = statuses[0].ID
	call(t, second, "submit_test_results_bulk", batch, &report)
	if !report.Complete || len(report.Items) != 2 || report.Items[0].State != "already_submitted" || report.Items[0].ResultID != resultID || report.Items[1].State != "submitted" {
		t.Fatalf("CI replay after restart: %+v", report)
	}
	first["comment"] = "different payload"
	call(t, second, "submit_test_results_bulk", batch, &report)
	if report.Complete || report.Items[0].State != "failed" || report.Items[1].State != "already_submitted" {
		t.Fatalf("expected CI key conflict: %+v", report)
	}
	var results []struct {
		ID, Test, Status int
		Comment          string
	}
	f.api(t, "GET", fmt.Sprintf("/api/v2/results/?test=%d&project=%d", id, project), nil, &results)
	if len(results) != 2 {
		t.Fatalf("CI REST readback: expected two results, got %d", len(results))
	}
	found := false
	for _, r := range results {
		if r.Test != id || r.Status != statuses[0].ID {
			t.Fatal("wrong persisted CI result")
		}
		if r.ID == resultID && strings.HasPrefix(r.Comment, "CI execution\n\n[testy-mcp:") {
			found = true
		}
	}
	if !found {
		t.Fatal("CI result comment and receipt missing")
	}
}
