// Package testy implements the subset of TestY REST API v2 used by the tools.
package testy

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

type Client struct {
	baseURL   string
	token     string
	http      *http.Client
	caseWrite chan struct{}
}

func New(baseURL, token string) *Client {
	return &Client{
		baseURL: strings.TrimRight(baseURL, "/"), token: token, caseWrite: make(chan struct{}, 1),
		http: &http.Client{
			Timeout:       30 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

type Step struct {
	ID        int    `json:"id"`
	Name      string `json:"name"`
	Scenario  string `json:"scenario"`
	Expected  string `json:"expected"`
	SortOrder int    `json:"sort_order"`
}

type Case struct {
	ID         int                        `json:"id"`
	Name       string                     `json:"name"`
	ProjectID  int                        `json:"project"`
	SuiteID    int                        `json:"suite"`
	Setup      string                     `json:"setup"`
	Teardown   string                     `json:"teardown"`
	IsSteps    bool                       `json:"is_steps"`
	Scenario   string                     `json:"scenario"`
	Expected   string                     `json:"expected"`
	Steps      []Step                     `json:"steps"`
	Version    int                        `json:"current_version"`
	Attributes map[string]json.RawMessage `json:"attributes"`
	Labels     []CaseLabel                `json:"labels"`
}

func (c *Client) GetCase(ctx context.Context, id int, version ...*int) (Case, error) {
	if id <= 0 {
		return Case{}, errors.New("case_id must be positive")
	}
	query := url.Values{}
	if len(version) > 0 && version[0] != nil {
		if *version[0] <= 0 {
			return Case{}, errors.New("version must be positive")
		}
		query.Set("ver", strconv.Itoa(*version[0]))
	}
	var detail caseDetail
	err := c.request(ctx, http.MethodGet, "cases/"+strconv.Itoa(id)+"/", query, nil, &detail)
	if err != nil {
		return Case{}, err
	}
	return detail.checked(id)
}

type caseDetail struct {
	Case
	Suite struct{ ID int } `json:"suite"`
}

func (detail caseDetail) checked(id int) (Case, error) {
	result := detail.Case
	result.SuiteID = detail.Suite.ID
	if result.ID != id || result.ProjectID <= 0 || result.SuiteID <= 0 {
		return Case{}, errors.New("TestY returned invalid case, project, or suite identifiers")
	}
	sort.SliceStable(result.Steps, func(i, j int) bool { return result.Steps[i].SortOrder < result.Steps[j].SortOrder })
	if result.Steps == nil {
		result.Steps = []Step{}
	}
	return result, nil
}

func (c *Client) request(ctx context.Context, method, path string, query url.Values, body, out any) error {
	uri := c.baseURL + "/api/v2/" + path
	if len(query) > 0 {
		uri += "?" + query.Encode()
	}
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("encode TestY request: %w", err)
		}
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, uri, reader)
	if err != nil {
		return errors.New("invalid TestY address")
	}
	req.Header.Set("Authorization", "Token "+c.token)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		// Never replay a write automatically on a reused connection.
		req.GetBody = nil
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		if method == http.MethodPut {
			return errors.New("TestY did not confirm the update; read the case and its history before retrying")
		}
		if method == http.MethodPost {
			return errors.New("TestY did not confirm creation; check the suite before retrying")
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errors.New("could not reach TestY; check the configured address and network")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if method == http.MethodPut && resp.StatusCode >= 500 {
			return fmt.Errorf("TestY returned HTTP %d during update; read the case and its history before retrying", resp.StatusCode)
		}
		if method == http.MethodPost && resp.StatusCode >= 500 {
			return fmt.Errorf("TestY returned HTTP %d during creation; check the suite before retrying", resp.StatusCode)
		}
		return apiError(resp)
	}
	if method == http.MethodPost && resp.StatusCode != http.StatusCreated {
		return fmt.Errorf("TestY returned HTTP %d instead of confirming creation (201); check the suite before retrying", resp.StatusCode)
	}
	if method == http.MethodPut && resp.StatusCode != http.StatusOK {
		return fmt.Errorf("TestY did not return the updated case (HTTP %d); read the case before retrying", resp.StatusCode)
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		if method == http.MethodPut {
			return errors.New("TestY accepted the update, but its response could not be read; read the case before retrying")
		}
		if method == http.MethodPost {
			return errors.New("TestY accepted creation, but its response could not be read; check the suite before retrying")
		}
		return fmt.Errorf("invalid TestY JSON response: %w", err)
	}
	return nil
}

func apiError(resp *http.Response) error {
	var fields map[string]json.RawMessage
	_ = json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&fields)
	var detail string
	_ = json.Unmarshal(fields["detail"], &detail)
	switch resp.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		if resp.StatusCode == http.StatusUnauthorized || strings.Contains(strings.ToLower(detail), "token") {
			return errors.New("TestY session is invalid or expired; run testy-mcp-server login")
		}
		return errors.New("access denied by TestY (403); check your project role")
	case http.StatusNotFound:
		return errors.New("TestY resource not found (404)")
	case http.StatusBadRequest:
		keys := make([]string, 0, len(fields))
		for k := range fields {
			keys = append(keys, k)
		}
		for _, field := range []string{"errors", "non_field_errors"} {
			var messages []string
			_ = json.Unmarshal(fields[field], &messages)
			for _, msg := range messages {
				// TestY reports its required custom field names under a generic error key.
				for _, prefix := range []string{"Missing following required attributes:", "Found empty required attributes:"} {
					if names, ok := strings.CutPrefix(msg, prefix); ok {
						keys = append(keys, "attributes "+strings.TrimSpace(names))
					}
				}
			}
		}
		sort.Strings(keys)
		return fmt.Errorf("TestY rejected the request (400), validation fields: %s", strings.Join(keys, ", "))
	default:
		return fmt.Errorf("TestY returned HTTP %d", resp.StatusCode)
	}
}
