package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/v0hmly/testy-mcp/internal/testy"
)

type navigationPageArgs struct {
	Query    string `json:"query,omitempty" jsonschema:"Optional case-insensitive project name text"`
	Page     *int   `json:"page,omitempty" jsonschema:"Positive page number. Defaults to 1."`
	PageSize *int   `json:"page_size,omitempty" jsonschema:"Results per page from 1 to 100. Defaults to 25."`
}
type suitesArgs struct {
	Query     string `json:"query,omitempty" jsonschema:"Optional case-insensitive suite name text or suite ID"`
	ProjectID int    `json:"project_id" jsonschema:"Positive TestY project ID"`
	Page      *int   `json:"page,omitempty" jsonschema:"Positive page number. Defaults to 1."`
	PageSize  *int   `json:"page_size,omitempty" jsonschema:"Results per page from 1 to 100. Defaults to 25."`
}

func addNavigation(server *mcp.Server, api *testy.Client) {
	mcp.AddTool(server, &mcp.Tool{
		Name:        "list_projects",
		Description: "List accessible TestY projects, optionally filtered by name. TestY orders favorites first then name; duplicate names have no guaranteed pagination order.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, func(ctx context.Context, _ *mcp.CallToolRequest, args navigationPageArgs) (*mcp.CallToolResult, testy.ProjectPage, error) {
		result, err := api.ListProjects(ctx, args.Page, args.PageSize, args.Query)
		return nil, result, err
	})
	mcp.AddTool(server, &mcp.Tool{
		Name:        "list_suites",
		Description: "List all suites in a TestY project, including nested suites and parent IDs, ordered by ID.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, func(ctx context.Context, _ *mcp.CallToolRequest, args suitesArgs) (*mcp.CallToolResult, testy.SuitePage, error) {
		result, err := api.ListSuites(ctx, args.ProjectID, args.Page, args.PageSize, args.Query)
		return nil, result, err
	})
	mcp.AddTool(server, &mcp.Tool{
		Name:        "get_case_fields",
		Description: "Get custom case fields applicable to a suite, including required flags and choices. Type codes: 0 text, 1 list, 2 JSON, 3 select, 4 multiselect. Project-wide fields apply to all suites; suite-specific fields apply only to explicitly assigned suites, without ancestor inheritance.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, func(ctx context.Context, _ *mcp.CallToolRequest, args struct {
		SuiteID int `json:"suite_id" jsonschema:"Positive TestY suite ID"`
	}) (*mcp.CallToolResult, testy.CaseFields, error) {
		result, err := api.GetCaseFields(ctx, args.SuiteID)
		return nil, result, err
	})
}
