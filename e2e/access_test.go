//go:build e2e

package e2e

import (
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func toolError(t *testing.T, s *mcp.ClientSession, name string, args object, expected string) {
	t.Helper()
	r, err := s.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s protocol error: %v", name, err)
	}
	if !r.IsError || !strings.Contains(strings.ToLower(toolText(r)), strings.ToLower(expected)) {
		t.Fatalf("%s: expected a tool error containing %q, got %q", name, expected, toolText(r))
	}
}

func testAccess(t *testing.T, f *fixture, author *mcp.ClientSession, project, suite, caseID int) {
	const username = "case-reader"
	pw := "Aa1!" + rand.Text()
	reader := f.create(t, "users", object{"username": username, "email": "reader@example.com", "password": pw})
	var permissions []struct {
		ID       int
		Codename string
	}
	f.api(t, "GET", "/api/v2/roles/permissions/", nil, &permissions)
	var viewID int
	for _, p := range permissions {
		if p.Codename == "view_project" {
			viewID = p.ID
		}
	}
	if viewID == 0 {
		t.Fatal("missing view_project permission")
	}
	role := f.create(t, "roles", object{"name": "Reader", "permissions": []int{viewID}})
	f.assign(t, reader, project, role)
	dir := f.login(t, username, pw)
	f.cli(t, dir, "wrong-"+rand.Text(), false, "login", "--username", username, "--password-stdin")
	s := f.connect(t, dir)
	var got struct{ ID int }
	call(t, s, "get_test_case", object{"case_id": caseID}, &got)
	if got.ID != caseID {
		t.Fatal("failed login damaged existing session")
	}

	hidden := f.create(t, "projects", object{"name": "Restricted", "is_private": true})
	hiddenSuite := f.create(t, "suites", object{"name": "Hidden suite", "project": hidden})
	hiddenCase := f.create(t, "cases", object{"name": "Hidden case", "project": hidden, "suite": hiddenSuite, "scenario": "Hidden procedure"})
	toolError(t, author, "get_test_case", object{"case_id": hiddenCase}, "access denied")
	toolError(t, author, "search_test_cases", object{"project_id": hidden, "query": "Hidden"}, "access denied")
	toolError(t, author, "get_test_case", object{"case_id": 2147483647}, "404")

	const name = "Denied write"
	testCaseMaintenanceDenied(t, f, s, caseID)
	toolError(t, s, "create_test_case", object{"name": name, "suite_id": suite, "scenario": "Sample"}, "access denied")
	var found struct {
		Count   int
		Results []object
	}
	q := url.Values{"project": {strconv.Itoa(project)}, "name": {name}}
	f.api(t, "GET", "/api/v2/cases/?"+q.Encode(), nil, &found)
	if found.Count != 0 || len(found.Results) != 0 {
		t.Fatal("denied write created a case")
	}

	// Inspect only this fixture user's tokens. Revoke the CLI token through the
	// ordinary account API, leaving an independent REST session for verification.
	account := *f
	account.admin = ""
	var observer struct{ Token string }
	account.api(t, "POST", "/api/token/obtain/", object{"username": username, "password": pw}, &observer)
	account.admin = observer.Token
	var sessions []struct{ Token string }
	account.api(t, "GET", "/api/token/obtain/", nil, &sessions)
	revoked := 0
	for _, item := range sessions {
		if item.Token == observer.Token {
			continue
		}
		req, err := http.NewRequestWithContext(t.Context(), "DELETE", f.base+"/api/token/obtain/"+url.PathEscape(item.Token)+"/", nil)
		if err != nil {
			t.Fatal("could not construct token revocation request")
		}
		req.Header.Set("Authorization", "Token "+observer.Token)
		resp, err := f.client.Do(req)
		if err != nil {
			t.Fatal("could not revoke fixture token")
		}
		resp.Body.Close()
		if resp.StatusCode != 204 {
			t.Fatal("token revocation returned", resp.StatusCode)
		}
		revoked++
	}
	if revoked != 1 {
		t.Fatalf("expected one CLI token, revoked %d", revoked)
	}
	toolError(t, s, "get_test_case", object{"case_id": caseID}, "testy-mcp-server login")
	output := f.cli(t, dir, pw, true, "login", "--username", username, "--password-stdin")
	restored := f.connect(t, dir)
	call(t, restored, "get_test_case", object{"case_id": caseID}, &got)
	if !strings.Contains(output, username) {
		t.Fatal("login did not identify the account")
	}

	account.api(t, "GET", "/api/token/obtain/", nil, &sessions)
	data, err := os.ReadFile(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !json.Valid(data) || strings.Contains(string(data), pw) {
		t.Fatal("invalid or sensitive local config")
	}
	for _, item := range sessions {
		if strings.Contains(string(data), item.Token) || strings.Contains(output, item.Token) {
			t.Fatal("CLI exposed a token")
		}
	}
	f.cli(t, dir, "", true, "init", "https://other-instance.example")
	f.cli(t, dir, "", false)
}
