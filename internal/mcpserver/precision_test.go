package mcpserver

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/v0hmly/testy-mcp/internal/testy"
)

func TestExactAttributeNumbers(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/cases/4/":
			fmt.Fprint(w, `{"id":4,"project":2,"suite":{"id":3},"current_version":2,"name":"T","scenario":"Do","attributes":{"id":9007199254740993},"labels":[],"steps":[],"attachments":[]}`)
		case "/api/v2/tests/7/":
			fmt.Fprint(w, `{"id":7,"project":2,"suite":3}`)
		case "/api/v2/tests/7/results-union/":
			fmt.Fprint(w, `{"results":[{"id":81,"type":"result","attributes":{"id":9007199254740993}}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer api.Close()
	for _, tc := range []struct{ name, input string }{
		{"get_test_case", `{"case_id":4}`},
		{"update_test_case", `{"case_id":4,"name":"New"}`},
		{"get_test_timeline", `{"test_id":7}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st, ct := mcp.NewInMemoryTransports()
			ss, err := New(testy.New(api.URL, "dummy")).Connect(t.Context(), st, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer ss.Close()
			// Inspect the wire before the client's default decoding of any into float64.
			var wire strings.Builder
			client := mcp.NewClient(&mcp.Implementation{Name: "fixture", Version: "1"}, nil)
			cs, err := client.Connect(t.Context(), &mcp.LoggingTransport{Transport: ct, Writer: &wire}, nil)
			if err != nil {
				t.Fatal(err)
			}
			result, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: tc.name, Arguments: json.RawMessage(tc.input)})
			cs.Close()
			if err != nil || result.IsError {
				t.Fatalf("call: %v, %v", result, err)
			}
			for line := range strings.SplitSeq(wire.String(), "\n") {
				data, ok := strings.CutPrefix(line, "read: ")
				if !ok {
					continue
				}
				var response struct {
					Result struct{ StructuredContent json.RawMessage }
				}
				if err := json.Unmarshal([]byte(data), &response); err != nil {
					t.Fatal(err)
				}
				raw := response.Result.StructuredContent
				if len(raw) == 0 {
					continue
				}
				if !strings.Contains(string(raw), `"id":9007199254740993`) || result.Content[0].(*mcp.TextContent).Text != string(raw) {
					t.Fatalf("integer lost or mismatched output: %s", raw)
				}
				return
			}
			t.Fatal("missing structured response")
		})
	}
}
