package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/v0hmly/testy-mcp/internal/testy"
)

type searchArgs struct {
	ProjectID int    `json:"project_id" jsonschema:"Positive TestY project ID"`
	Query     string `json:"query,omitempty" jsonschema:"Case name text matched case-insensitively. May be blank only with suite_id."`
	SuiteID   *int   `json:"suite_id,omitempty" jsonschema:"Positive suite ID. Restricts to cases directly in this suite."`
	Page      *int   `json:"page,omitempty" jsonschema:"Positive page number. Defaults to 1."`
	PageSize  *int   `json:"page_size,omitempty" jsonschema:"Number of results per page from 1 to 100. Defaults to 25."`
}

func addSearch(server *mcp.Server, api *testy.Client) {
	mcp.AddTool(server, &mcp.Tool{
		Name: "search_test_cases", Description: "Find TestY cases by name in a single project, ordered by case ID.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, func(ctx context.Context, _ *mcp.CallToolRequest, args searchArgs) (*mcp.CallToolResult, testy.CaseSearch, error) {
		result, err := api.SearchCases(ctx, args.ProjectID, args.Query, args.Page, args.PageSize, args.SuiteID)
		return nil, result, err
	})
}
