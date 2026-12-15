package mcpserver

import (
	"context"
	"encoding/json"
	"reflect"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/v0hmly/testy-mcp/internal/testy"
)

type getCaseArgs struct {
	CaseID  int  `json:"case_id" jsonschema:"Positive TestY case ID"`
	Version *int `json:"version,omitempty" jsonschema:"Positive display version from get_test_case_history (default latest)"`
}

func New(api *testy.Client) *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "testy-mcp-server", Version: "0.1.0"}, nil)
	mcp.AddTool(server, &mcp.Tool{
		Name: "get_test_case", Description: "Read a TestY case, including its text scenario or ordered steps.",
		Annotations:  &mcp.ToolAnnotations{ReadOnlyHint: true},
		OutputSchema: rawJSONSchema[testy.Case](),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, args getCaseArgs) (*mcp.CallToolResult, testy.Case, error) {
		result, err := api.GetCase(ctx, args.CaseID, args.Version)
		return nil, result, err
	})
	addSearch(server, api)
	addCreate(server, api)
	addNavigation(server, api)
	addCaseMaintenance(server, api)
	addPlans(server, api)
	addExecutions(server, api)
	addPreparation(server, api)
	addBulkResults(server, api)
	return server
}

// Custom field values may contain any JSON, including large integer literals.
func rawJSONSchema[T any]() *jsonschema.Schema {
	s, err := jsonschema.For[T](&jsonschema.ForOptions{TypeSchemas: map[reflect.Type]*jsonschema.Schema{reflect.TypeFor[json.RawMessage](): {}}})
	if err != nil {
		panic(err)
	}
	return s
}
