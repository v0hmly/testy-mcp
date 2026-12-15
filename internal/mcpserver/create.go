package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/v0hmly/testy-mcp/internal/testy"
)

func addCreate(server *mcp.Server, api *testy.Client) {
	inputSchema, err := jsonschema.For[testy.CreateCaseInput](&jsonschema.ForOptions{
		TypeSchemas: map[reflect.Type]*jsonschema.Schema{reflect.TypeFor[json.RawMessage](): {}},
	})
	if err != nil {
		panic(fmt.Sprintf("create_test_case input schema: %v", err))
	}
	mcp.AddTool(server, &mcp.Tool{
		Name:        "create_test_case",
		Description: "Create a case in a TestY suite. Provide exactly one nonblank text scenario or a nonempty list of steps in execution order. Include the custom attributes required by the project or suite.",
		InputSchema: inputSchema,
	}, func(ctx context.Context, request *mcp.CallToolRequest, args testy.CreateCaseInput) (*mcp.CallToolResult, testy.CreatedCase, error) {
		// The schema validates arbitrary JSON values. Read those values from the
		// original input to preserve number precision through SDK validation.
		var original struct {
			Attributes map[string]json.RawMessage `json:"attributes"`
		}
		if err := json.Unmarshal(request.Params.Arguments, &original); err != nil {
			return nil, testy.CreatedCase{}, fmt.Errorf("invalid attributes: %w", err)
		}
		args.Attributes = original.Attributes
		created, err := api.CreateCase(ctx, args)
		return nil, created, err
	})
}
