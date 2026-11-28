package mcpserver

import (
	"context"
	"encoding/json"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/v0hmly/testy-mcp/internal/session"
	"github.com/v0hmly/testy-mcp/internal/testy"
)

func addBulkResults(server *mcp.Server, api *testy.Client) {
	mcp.AddTool(server, &mcp.Tool{
		Name:        "submit_test_results_bulk",
		Description: "Publish 1–100 CI results with stable per-test idempotency keys. A receipt marker is appended to each result comment. Inspect complete and each item state. Retry using the same keys and payloads, with the same receipt directory across concurrent runners.",
		InputSchema: rawJSONSchema[testy.BulkResultsInput](),
	}, func(ctx context.Context, req *mcp.CallToolRequest, args testy.BulkResultsInput) (*mcp.CallToolResult, testy.BulkResults, error) {
		var original testy.BulkResultsInput
		if err := json.Unmarshal(req.Params.Arguments, &original); err != nil {
			return nil, testy.BulkResults{}, err
		}
		dir, err := session.ResultReceiptDir()
		if err != nil {
			return nil, testy.BulkResults{}, err
		}
		report, err := api.SubmitTestResultsBulk(ctx, dir, original)
		return nil, report, err
	})
}
