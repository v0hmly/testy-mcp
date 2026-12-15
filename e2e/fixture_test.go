//go:build e2e

package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type object = map[string]any

type fixture struct {
	base, binary, admin string
	client              *http.Client
}

func required(t *testing.T, key string) string {
	t.Helper()
	value := os.Getenv(key)
	if value == "" {
		t.Fatalf("missing %s; run task e2e", key)
	}
	return value
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{base: required(t, "TESTY_E2E_URL"), binary: required(t, "TESTY_E2E_BINARY"), client: &http.Client{Timeout: 30 * time.Second}}
	var login struct{ Token string }
	f.api(t, "POST", "/api/token/obtain/", object{"username": required(t, "TESTY_E2E_ADMIN"), "password": required(t, "TESTY_E2E_PASSWORD")}, &login)
	if login.Token == "" {
		t.Fatal("fixture admin did not receive a token")
	}
	f.admin = login.Token
	return f
}

func (f *fixture) api(t *testing.T, method, path string, in, out any) {
	t.Helper()
	var data []byte
	var err error
	if in != nil {
		data, err = json.Marshal(in)
		if err != nil {
			t.Fatal(err)
		}
	}
	req, err := http.NewRequestWithContext(t.Context(), method, f.base+path, bytes.NewReader(data))
	if err != nil {
		t.Fatal("invalid fixture request")
	}
	req.Header.Set("Accept", "application/json")
	if path == schemaPath {
		req.Header.Set("Accept", "application/openapi+json")
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if f.admin != "" {
		req.Header.Set("Authorization", "Token "+f.admin)
	}
	resp, err := f.client.Do(req)
	if err != nil {
		t.Fatal("fixture request failed:", method, path)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var details map[string]json.RawMessage
		_ = json.NewDecoder(resp.Body).Decode(&details)
		var fields []string
		for field := range details {
			fields = append(fields, field)
		}
		t.Fatalf("fixture %s %s returned %d; fields %v", method, path, resp.StatusCode, fields)
	}
	if out != nil {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			t.Fatalf("decode %s %s: %v", method, path, err)
		}
	}
}

func (f *fixture) create(t *testing.T, resource string, in object) int {
	t.Helper()
	var res struct{ ID int }
	f.api(t, "POST", "/api/v2/"+resource+"/", in, &res)
	if res.ID <= 0 {
		t.Fatalf("no ID in created %s", resource)
	}
	return res.ID
}

func (f *fixture) role(t *testing.T, name string) int {
	t.Helper()
	var res struct {
		Results []struct {
			ID   int
			Name string
		}
	}
	f.api(t, "GET", "/api/v2/roles/", nil, &res)
	for _, role := range res.Results {
		if role.Name == name {
			return role.ID
		}
	}
	t.Fatalf("fixture role %q unavailable", name)
	return 0
}

func (f *fixture) assign(t *testing.T, user, project, role int) {
	t.Helper()
	f.api(t, "POST", "/api/v2/roles/assign/", object{"project": project, "user": user, "roles": []int{role}}, nil)
}

func (f *fixture) cli(t *testing.T, dir, password string, success bool, args ...string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, f.binary, args...)
	cmd.Env = append(os.Environ(), "TESTY_CONFIG_DIR="+dir)
	if password != "" {
		cmd.Stdin = strings.NewReader(password + "\n")
	}
	output, err := cmd.CombinedOutput()
	if password != "" && strings.Contains(string(output), password) {
		t.Fatal("CLI printed supplied password")
	}
	if strings.Contains(string(output), f.admin) {
		t.Fatal("CLI printed admin token")
	}
	if success != (err == nil) {
		t.Fatalf("CLI %v: %v (%s)", args, err, output)
	}
	if ctx.Err() != nil {
		t.Fatal("CLI did not exit before timeout")
	}
	return string(output)
}

func (f *fixture) login(t *testing.T, username, password string) string {
	t.Helper()
	dir := t.TempDir()
	f.cli(t, dir, "", true, "init", f.base)
	f.cli(t, dir, password, true, "login", "--username", username, "--password-stdin")
	return dir
}

func (f *fixture) connect(t *testing.T, dir string) *mcp.ClientSession {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	t.Cleanup(cancel)
	cmd := exec.Command(f.binary)
	cmd.Env = append(os.Environ(), "TESTY_CONFIG_DIR="+dir)
	cmd.Stderr = os.Stderr
	client := mcp.NewClient(&mcp.Implementation{Name: "testy-e2e", Version: "1"}, nil)
	session, err := client.Connect(ctx, &mcp.CommandTransport{Command: cmd}, nil)
	if err != nil {
		t.Fatalf("connect stdio: %v", err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session
}

func call(t *testing.T, s *mcp.ClientSession, name string, args object, out any) {
	t.Helper()
	result, err := s.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatal(name, err)
	}
	if result.IsError {
		t.Fatalf("%s returned error: %s", name, toolText(result))
	}
	data, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, out); err != nil {
		t.Fatalf("%s structured content: %v", name, err)
	}
}

func toolText(r *mcp.CallToolResult) string {
	var lines []string
	for _, c := range r.Content {
		if msg, ok := c.(*mcp.TextContent); ok {
			lines = append(lines, msg.Text)
		}
	}
	return strings.Join(lines, "\n")
}

const schemaPath = "/api/v2/swagger/?format=openapi"

func (f *fixture) checkSchema(t *testing.T) {
	t.Helper()
	var schema struct {
		Swagger, BasePath string
		Paths             map[string]map[string]json.RawMessage
	}
	f.api(t, "GET", schemaPath, nil, &schema)
	if schema.Swagger != "2.0" {
		t.Fatalf("unexpected schema version %q", schema.Swagger)
	}
	for _, op := range []struct{ path, method string }{
		{"/api/v2/cases/{id}/", "get"}, {"/api/v2/cases/{id}/", "put"}, {"/api/v2/cases/{history_id}/history/", "get"},
		{"/api/v2/cases/", "get"}, {"/api/v2/cases/", "post"}, {"/api/v2/projects/", "get"},
		{"/api/v2/suites/{id}/", "get"}, {"/api/v2/suites/", "get"}, {"/api/v2/custom-attributes/", "get"},
		{"/api/v2/testplans/", "get"}, {"/api/v2/testplans/{id}/", "get"}, {"/api/v2/testplans/{id}/tests/", "get"},
		{"/api/v2/testplans/{id}/statistics/", "get"}, {"/api/v2/testplans/", "post"},
		{"/api/v2/labels/", "get"}, {"/api/v2/cases/add-to-testplans/", "post"},
		{"/api/v2/tests/{id}/", "get"}, {"/api/v2/tests/{id}/results-union/", "get"},
		{"/api/v2/statuses/", "get"}, {"/api/v2/results/", "post"}, {"/api/v2/users/me/", "get"},
	} {
		path := strings.TrimPrefix(op.path, strings.TrimSuffix(schema.BasePath, "/"))
		if len(schema.Paths[path][op.method]) == 0 {
			t.Fatal(fmt.Sprintf("schema missing %s %s (basePath %s)", op.method, path, schema.BasePath))
		}
	}
}
