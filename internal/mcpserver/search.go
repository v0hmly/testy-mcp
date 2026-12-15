package mcpserver

import (
	"context"
	"encoding/json"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/v0hmly/testy-mcp/internal/testy"
)

type searchArgs struct {
	testy.CaseFilters
	ProjectID int    `json:"project_id" jsonschema:"Positive TestY project ID"`
	Query     string `json:"query,omitempty" jsonschema:"Case name text matched case-insensitively. May be blank with suite_id, labels or attributes."`
	SuiteID   *int   `json:"suite_id,omitempty" jsonschema:"Positive suite ID. Restricts to cases directly in this suite."`
	Page      *int   `json:"page,omitempty" jsonschema:"Positive page number. Defaults to 1."`
	PageSize  *int   `json:"page_size,omitempty" jsonschema:"Number of results per page from 1 to 100. Defaults to 25."`
}

func addSearch(server *mcp.Server, api *testy.Client) {
	mcp.AddTool(server, &mcp.Tool{
		Name: "search_test_cases", InputSchema: rawJSONSchema[searchArgs](), Description: "Find cases in one project by name, suite, labels, and JSON custom attributes, ordered by case ID.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, func(ctx context.Context, req *mcp.CallToolRequest, args searchArgs) (*mcp.CallToolResult, testy.CaseSearch, error) {
		if err := json.Unmarshal(req.Params.Arguments, &args); err != nil {
			return nil, testy.CaseSearch{}, err
		}
		result, err := api.SearchCasesFiltered(ctx, args.ProjectID, args.Query, args.Page, args.PageSize, args.SuiteID, args.CaseFilters)
		return nil, result, err
	})
}
