package mcpserver

import (
	"context"
	"encoding/json"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/v0hmly/testy-mcp/internal/testy"
)

func addExecutions(server *mcp.Server, api *testy.Client) {
	mcp.AddTool(server, &mcp.Tool{Name: "list_plan_tests", Description: "List executions directly in a test plan, with optional status, untested, assignee_id or assigned_to_me filters and pagination.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}}, func(ctx context.Context, _ *mcp.CallToolRequest, a testy.ListPlanTestsInput) (*mcp.CallToolResult, testy.PlanTests, error) {
		r, e := api.ListPlanTests(ctx, a)
		return nil, r, e
	})
	type timelineArgs struct {
		TestID   int  `json:"test_id"`
		Page     *int `json:"page,omitempty"`
		PageSize *int `json:"page_size,omitempty"`
	}
	mcp.AddTool(server, &mcp.Tool{Name: "get_test_timeline", Description: "Read a page of an execution's results and standalone comments, newest first, including result comments, attributes and step results.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}, OutputSchema: rawJSONSchema[testy.TestTimeline]()}, func(ctx context.Context, _ *mcp.CallToolRequest, a timelineArgs) (*mcp.CallToolResult, testy.TestTimeline, error) {
		r, e := api.GetTestTimeline(ctx, a.TestID, a.Page, a.PageSize)
		return nil, r, e
	})
	type optionsArgs struct {
		TestID int `json:"test_id"`
	}
	mcp.AddTool(server, &mcp.Tool{Name: "get_test_result_options", Description: "Read available project statuses and applicable project/suite result attributes for an execution. applicable_status_ids lists where each field is available and required_status_ids where it is mandatory; send attributes keyed by field name.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}}, func(ctx context.Context, _ *mcp.CallToolRequest, a optionsArgs) (*mcp.CallToolResult, testy.ResultOptions, error) {
		r, e := api.GetTestResultOptions(ctx, a.TestID)
		return nil, r, e
	})
	mcp.AddTool(server, &mcp.Tool{Name: "submit_test_result", Description: "Record one execution result with a status, optional comment, step results, attributes by name, execution_time and run_id. This creates a new result on every call; inspect the timeline before retrying an uncertain submission. Use get_test_result_options for required fields.", InputSchema: rawJSONSchema[testy.SubmitResultInput]()}, func(ctx context.Context, req *mcp.CallToolRequest, a testy.SubmitResultInput) (*mcp.CallToolResult, testy.SubmittedResult, error) {
		var original struct {
			Attributes map[string]json.RawMessage `json:"attributes"`
		}
		if err := json.Unmarshal(req.Params.Arguments, &original); err != nil {
			return nil, testy.SubmittedResult{}, err
		}
		a.Attributes = original.Attributes
		r, e := api.SubmitTestResult(ctx, a)
		return nil, r, e
	})
}
