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
	addJSONTool(server, &mcp.Tool{
		Name: "get_test_case", Description: "Read a TestY case, including its text scenario or ordered steps.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, func(ctx context.Context, _ *mcp.CallToolRequest, args getCaseArgs) (testy.Case, error) {
		return api.GetCase(ctx, args.CaseID, args.Version)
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

// addJSONTool keeps the SDK's input validation but supplies both output formats
// directly. SDK v1.8 re-encodes typed output through float64 during validation.
// Validate a separate copy so arbitrary JSON attributes retain their exact bytes.
func addJSONTool[In, Out any](server *mcp.Server, tool *mcp.Tool, handler func(context.Context, *mcp.CallToolRequest, In) (Out, error)) {
	schema := rawJSONSchema[Out]()
	resolved, err := schema.Resolve(nil)
	if err != nil {
		panic(err)
	}
	tool.OutputSchema = schema
	mcp.AddTool(server, tool, func(ctx context.Context, req *mcp.CallToolRequest, in In) (*mcp.CallToolResult, any, error) {
		out, err := handler(ctx, req, in)
		if err != nil {
			return nil, nil, err
		}
		data, err := json.Marshal(out)
		if err != nil {
			return nil, nil, err
		}
		var check any
		if err := json.Unmarshal(data, &check); err != nil {
			return nil, nil, err
		}
		if err := resolved.Validate(check); err != nil {
			return nil, nil, err
		}
		return &mcp.CallToolResult{StructuredContent: json.RawMessage(data), Content: []mcp.Content{&mcp.TextContent{Text: string(data)}}}, nil, nil
	})
}
