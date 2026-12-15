package mcpserver

import (
	"context"
	"encoding/json"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/v0hmly/testy-mcp/internal/testy"
)

type labelArgs struct {
	ProjectID int  `json:"project_id"`
	Page      *int `json:"page,omitempty"`
	PageSize  *int `json:"page_size,omitempty"`
}

func addPreparation(server *mcp.Server, api *testy.Client) {
	mcp.AddTool(server, &mcp.Tool{Name: "create_test_plan", InputSchema: rawJSONSchema[testy.CreatePlanInput](), Description: "Create an empty TestY test plan in a project with explicit start and due timestamps.", Annotations: &mcp.ToolAnnotations{DestructiveHint: new(false)}}, func(ctx context.Context, req *mcp.CallToolRequest, args testy.CreatePlanInput) (*mcp.CallToolResult, testy.TestPlan, error) {
		if err := json.Unmarshal(req.Params.Arguments, &args); err != nil {
			return nil, testy.TestPlan{}, err
		}
		result, err := api.CreateTestPlan(ctx, args)
		return nil, result, err
	})
	mcp.AddTool(server, &mcp.Tool{Name: "add_cases_to_plan", Description: "Add explicit cases as executions in an active test plan. Preserves existing executions and results. Repeated additions do not duplicate cases.", Annotations: &mcp.ToolAnnotations{DestructiveHint: new(false), IdempotentHint: true}}, func(ctx context.Context, _ *mcp.CallToolRequest, args testy.AddCasesInput) (*mcp.CallToolResult, testy.AddedCases, error) {
		result, err := api.AddCasesToPlan(ctx, args)
		return nil, result, err
	})
	mcp.AddTool(server, &mcp.Tool{Name: "list_labels", Description: "List available labels in one project, ordered by ID.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}}, func(ctx context.Context, _ *mcp.CallToolRequest, args labelArgs) (*mcp.CallToolResult, testy.LabelList, error) {
		result, err := api.ListLabels(ctx, args.ProjectID, args.Page, args.PageSize)
		return nil, result, err
	})
}
