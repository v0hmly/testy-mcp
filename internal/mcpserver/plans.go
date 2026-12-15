package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/v0hmly/testy-mcp/internal/testy"
)

type planListArgs struct {
	ProjectID int    `json:"project_id" jsonschema:"Positive TestY project ID"`
	Query     string `json:"query,omitempty" jsonschema:"Optional search by plan title"`
	Page      *int   `json:"page,omitempty"`
	PageSize  *int   `json:"page_size,omitempty" jsonschema:"Page size from 1 to 100 (default 25)"`
}

type planSummaryArgs struct {
	PlanID        int    `json:"plan_id" jsonschema:"Positive TestY plan ID"`
	FailureStatus string `json:"failure_status,omitempty" jsonschema:"Status name for the paginated test list (default Failed)"`
	Page          *int   `json:"page,omitempty"`
	PageSize      *int   `json:"page_size,omitempty" jsonschema:"Number of matching tests per page from 1 to 100 (default 25)"`
}

func addPlans(server *mcp.Server, api *testy.Client) {
	mcp.AddTool(server, &mcp.Tool{
		Name: "list_test_plans", Description: "Find active TestY plans in a project, newest start date first.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, func(ctx context.Context, _ *mcp.CallToolRequest, args planListArgs) (*mcp.CallToolResult, testy.PlanList, error) {
		plans, err := api.ListTestPlans(ctx, args.ProjectID, args.Query, args.Page, args.PageSize)
		return nil, plans, err
	})
	mcp.AddTool(server, &mcp.Tool{
		Name: "get_test_plan_summary", Description: "Read current status counts for active tests directly in one plan and a page of its failed tests. Counts cover all active tests regardless of the requested page.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, func(ctx context.Context, _ *mcp.CallToolRequest, args planSummaryArgs) (*mcp.CallToolResult, testy.PlanSummary, error) {
		summary, err := api.TestPlanSummary(ctx, args.PlanID, args.FailureStatus, args.Page, args.PageSize)
		return nil, summary, err
	})
}
