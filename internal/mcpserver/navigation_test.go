package mcpserver

import (
	"context"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/v0hmly/testy-mcp/internal/testy"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNavigationClientSession(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v2/projects/":
			if r.URL.Query().Get("name") != "Known" {
				t.Error("missing name filter")
			}
			if r.URL.Query().Get("page_size") != "1" {
				t.Error("missing pagination")
			}
			w.Write([]byte(`{"pages":{"next":2},"results":[{"id":7,"name":"Known"}]}`))
		case "/api/v2/suites/":
			if r.URL.Query().Get("search") != "Child" {
				t.Error("missing suite search filter")
			}
			if r.URL.Query().Get("project") != "7" {
				t.Error("missing project scope")
			}
			w.Write([]byte(`{"pages":{"next":null},"results":[{"id":8,"name":"Child","project":7,"parent":{"id":6}}]}`))
		case "/api/v2/suites/8/":
			w.Write([]byte(`{"id":8,"project":7}`))
		case "/api/v2/custom-attributes/":
			w.Write([]byte(`[
 {"id":1,"project":7,"name":"Global","type":0,"applied_to":{"testcase":{"is_required":true}}},
 {"id":2,"project":7,"name":"Scoped","type":3,"choices":["yes","no"],"applied_to":{"testcase":{"is_required":false,"suite_ids":[8]}}},
 {"id":3,"project":7,"name":"Ancestor only","type":0,"applied_to":{"testcase":{"suite_ids":[6]}}},
 {"id":4,"project":7,"name":"Execution","type":0,"applied_to":{"testresult":{"suite_ids":[]}}},
 {"id":5,"project":7,"name":"Deleted","type":0,"is_deleted":true,"applied_to":{"testcase":{}}}
 ]`))
		case "/api/v2/cases/":
			if r.URL.Query().Get("suite") != "8" || r.URL.Query().Get("project") != "7" {
				t.Error("missing scope")
			}
			w.Write([]byte(`{"pages":{"next":null},"results":[{"id":9,"name":"Procedure","suite":{"id":8}}]}`))
		default:
			t.Errorf("unexpected %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer api.Close()
	server := mcp.NewServer(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	clientAPI := testy.New(api.URL, "token")
	addNavigation(server, clientAPI)
	addSearch(server, clientAPI)
	st, ct := mcp.NewInMemoryTransports()
	ss, err := server.Connect(context.Background(), st, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(context.Background(), ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	for _, tc := range []struct {
		name     string
		args     map[string]any
		contains []string
		absent   []string
	}{
		{"list_projects", map[string]any{"page_size": 1, "query": "Known"}, []string{`"id":7`, `"next_page":2`}, nil},
		{"list_suites", map[string]any{"project_id": 7, "query": "Child"}, []string{`"parent_id":6`, `"project_id":7`}, nil},
		{"get_case_fields", map[string]any{"suite_id": 8}, []string{`"name":"Global"`, `"is_required":true`, `"choices":["yes","no"]`}, []string{"Ancestor only", "Execution", "Deleted"}},
		{"search_test_cases", map[string]any{"project_id": 7, "suite_id": 8}, []string{`"id":9`}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: tc.name, Arguments: tc.args})
			if err != nil || result.IsError {
				t.Fatalf("result=%+v error=%v", result, err)
			}
			text := ""
			for _, c := range result.Content {
				if c, ok := c.(*mcp.TextContent); ok {
					text += c.Text
				}
			}
			for _, want := range tc.contains {
				if !strings.Contains(text, want) {
					t.Fatalf("missing %s: %s", want, text)
				}
			}
			for _, bad := range tc.absent {
				if strings.Contains(text, bad) {
					t.Fatalf("unexpected %s: %s", bad, text)
				}
			}
		})
	}
	for _, args := range []map[string]any{{"project_id": 7}, {"project_id": 7, "suite_id": 0}, {"project_id": 7, "suite_id": 8, "page": 0}} {
		r, e := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: "search_test_cases", Arguments: args})
		if e != nil || !r.IsError {
			t.Fatalf("invalid input accepted: %+v %v", r, e)
		}
	}
}
