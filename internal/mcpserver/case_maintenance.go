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

func caseOutputSchema() *jsonschema.Schema {
	schema, err := jsonschema.For[testy.Case](&jsonschema.ForOptions{TypeSchemas: map[reflect.Type]*jsonschema.Schema{reflect.TypeFor[json.RawMessage](): {}}})
	if err != nil {
		panic(err)
	}
	return schema
}
func addCaseMaintenance(server *mcp.Server, api *testy.Client) {
	type historyArgs struct {
		CaseID   int  `json:"case_id"`
		Page     *int `json:"page,omitempty"`
		PageSize *int `json:"page_size,omitempty"`
	}
	mcp.AddTool(server, &mcp.Tool{Name: "get_test_case_history", Description: "Read a page of case versions, actions, authors and dates.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}}, func(ctx context.Context, _ *mcp.CallToolRequest, a historyArgs) (*mcp.CallToolResult, testy.CaseHistory, error) {
		r, e := api.GetCaseHistory(ctx, a.CaseID, a.Page, a.PageSize)
		return nil, r, e
	})
	schema, err := jsonschema.For[testy.UpdateCaseInput](&jsonschema.ForOptions{TypeSchemas: map[reflect.Type]*jsonschema.Schema{reflect.TypeFor[json.RawMessage](): {}}})
	if err != nil {
		panic(fmt.Sprintf("update_test_case schema: %v", err))
	}
	mcp.AddTool(server, &mcp.Tool{Name: "update_test_case", Description: "Update selected case fields, preserving omitted fields, labels, attachments and existing step IDs. Attributes merge by name. Use step_edits to change listed existing step IDs while preserving other steps and order. steps replaces the entire ordered procedure; include existing IDs to retain them and omit step fields to preserve their values. expected_version checks the current version before writing, but TestY 2.2.1 provides no atomic concurrent-write protection; avoid simultaneous edits.", InputSchema: schema, OutputSchema: caseOutputSchema()}, func(ctx context.Context, req *mcp.CallToolRequest, a testy.UpdateCaseInput) (*mcp.CallToolResult, testy.Case, error) {
		var original struct {
			Attributes map[string]json.RawMessage `json:"attributes"`
		}
		if err := json.Unmarshal(req.Params.Arguments, &original); err != nil {
			return nil, testy.Case{}, err
		}
		a.Attributes = original.Attributes
		r, e := api.UpdateCase(ctx, a)
		return nil, r, e
	})
}
