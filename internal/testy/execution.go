package testy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
)

type ExecutionRun struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}
type PlanTest struct {
	Runs       []ExecutionRun `json:"test_runs"`
	ID         int            `json:"id"`
	Project    int            `json:"project"`
	CaseID     int            `json:"case"`
	SuiteID    int            `json:"suite"`
	PlanID     int            `json:"plan"`
	Name       string         `json:"name"`
	LastStatus *int           `json:"last_status"`
	StatusName string         `json:"last_status_name"`
	Assignee   *int           `json:"assignee"`
}
type PlanTests struct {
	Results  []PlanTest `json:"results"`
	NextPage *int       `json:"next_page"`
}
type ListPlanTestsInput struct {
	PlanID       int  `json:"plan_id"`
	StatusID     *int `json:"status_id,omitempty"`
	Untested     bool `json:"untested,omitempty"`
	AssigneeID   *int `json:"assignee_id,omitempty"`
	AssignedToMe bool `json:"assigned_to_me,omitempty"`
	Page         *int `json:"page,omitempty"`
	PageSize     *int `json:"page_size,omitempty"`
}

func (c *Client) ListPlanTests(ctx context.Context, in ListPlanTestsInput) (PlanTests, error) {
	if in.PlanID <= 0 {
		return PlanTests{}, errors.New("plan_id must be positive")
	}
	if in.StatusID != nil && (*in.StatusID <= 0 || in.Untested) {
		return PlanTests{}, errors.New("status_id must be positive and cannot be combined with untested")
	}
	if in.AssigneeID != nil && (*in.AssigneeID <= 0 || in.AssignedToMe) {
		return PlanTests{}, errors.New("assignee_id must be positive and cannot be combined with assigned_to_me")
	}
	q, err := paginationParams(in.Page, in.PageSize)
	if err != nil {
		return PlanTests{}, err
	}
	plan, err := c.getPlan(ctx, in.PlanID)
	if err != nil {
		return PlanTests{}, err
	}
	q.Set("ordering", "id")
	if in.Untested {
		q.Set("last_status", "null")
	}
	if in.StatusID != nil {
		q.Set("last_status", strconv.Itoa(*in.StatusID))
	}
	if in.AssignedToMe {
		var me struct{ ID int }
		if err := c.request(ctx, http.MethodGet, "users/me/", nil, nil, &me); err != nil {
			return PlanTests{}, err
		}
		if me.ID <= 0 {
			return PlanTests{}, errors.New("invalid current user")
		}
		in.AssigneeID = &me.ID
	}
	if in.AssigneeID != nil {
		q.Set("assignee", strconv.Itoa(*in.AssigneeID))
	}
	var data upstreamPage[PlanTest]
	if err := c.request(ctx, http.MethodGet, "testplans/"+strconv.Itoa(in.PlanID)+"/tests/", q, nil, &data); err != nil {
		return PlanTests{}, err
	}
	if data.Results == nil {
		return PlanTests{}, errors.New("invalid TestY test list")
	}
	for _, r := range data.Results {
		if r.ID <= 0 || r.PlanID != in.PlanID || r.Project != plan.Project || r.CaseID <= 0 {
			return PlanTests{}, errors.New("TestY returned a test outside the requested plan")
		}
	}
	return PlanTests{data.Results, data.Pages.Next}, nil
}
func (c *Client) execution(ctx context.Context, id int) (PlanTest, error) {
	if id <= 0 {
		return PlanTest{}, errors.New("test_id must be positive")
	}
	var t PlanTest
	if err := c.request(ctx, http.MethodGet, "tests/"+strconv.Itoa(id)+"/", nil, nil, &t); err != nil {
		return t, err
	}
	if t.ID != id || t.Project <= 0 || t.SuiteID <= 0 {
		return t, errors.New("invalid TestY test identifiers")
	}
	if t.Runs == nil {
		t.Runs = []ExecutionRun{}
	}
	return t, nil
}

type ResultStepInput struct {
	Step   int `json:"step"`
	Status int `json:"status"`
}
type ResultStep struct {
	ID        int    `json:"id"`
	Step      int    `json:"step"`
	Status    *int   `json:"status"`
	Name      string `json:"name"`
	SortOrder int    `json:"sort_order"`
}
type TimelineEntry struct {
	User            *int                       `json:"user,omitempty"`
	Username        string                     `json:"username,omitempty"`
	TestRun         *ExecutionRun              `json:"test_run,omitempty"`
	ExecutionTime   *int                       `json:"execution_time,omitempty"`
	TestCaseVersion *int                       `json:"test_case_version,omitempty"`
	ID              int                        `json:"id"`
	Type            string                     `json:"type"`
	CreatedAt       string                     `json:"created_at"`
	Comment         string                     `json:"comment,omitempty"`
	Content         string                     `json:"content,omitempty"`
	Status          *int                       `json:"status,omitempty"`
	StatusText      string                     `json:"status_text,omitempty"`
	Steps           []ResultStep               `json:"steps_results,omitempty"`
	Attributes      map[string]json.RawMessage `json:"attributes,omitempty"`
}
type TestTimeline struct {
	Runs     []ExecutionRun  `json:"test_runs"`
	Results  []TimelineEntry `json:"results"`
	NextPage *int            `json:"next_page"`
}

func (c *Client) GetTestTimeline(ctx context.Context, id int, page, size *int) (TestTimeline, error) {
	if id <= 0 {
		return TestTimeline{}, errors.New("test_id must be positive")
	}
	q, err := paginationParams(page, size)
	if err != nil {
		return TestTimeline{}, err
	}
	test, err := c.execution(ctx, id)
	if err != nil {
		return TestTimeline{}, err
	}
	q.Set("ordering", "-created_at")
	// Result authors are IDs, while comments embed a user object.
	var data upstreamPage[struct {
		TimelineEntry
		Author json.RawMessage `json:"user"`
	}]
	if err := c.request(ctx, http.MethodGet, "tests/"+strconv.Itoa(id)+"/results-union/", q, nil, &data); err != nil {
		return TestTimeline{}, err
	}
	if data.Results == nil {
		return TestTimeline{}, errors.New("invalid TestY timeline")
	}
	entries := make([]TimelineEntry, len(data.Results))
	for i, row := range data.Results {
		r := row.TimelineEntry
		if len(row.Author) > 0 {
			if row.Author[0] == '{' {
				var user struct {
					ID       *int
					Username string
				}
				if err := json.Unmarshal(row.Author, &user); err != nil {
					return TestTimeline{}, errors.New("invalid comment author")
				}
				r.User, r.Username = user.ID, user.Username
			} else if err := json.Unmarshal(row.Author, &r.User); err != nil {
				return TestTimeline{}, errors.New("invalid result author")
			}
		}
		// TestY returns {} when no run is attached.
		if r.TestRun != nil && r.TestRun.ID == 0 {
			r.TestRun = nil
		}
		if r.ID <= 0 || (r.Type != "result" && r.Type != "comment") {
			return TestTimeline{}, errors.New("invalid TestY timeline entry")
		}
		entries[i] = r
	}
	return TestTimeline{Runs: test.Runs, Results: entries, NextPage: data.Pages.Next}, nil
}

type ResultStatus struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
	Type int    `json:"type"`
}
type ResultField struct {
	ID                  int      `json:"id"`
	Name                string   `json:"name"`
	Type                int      `json:"type"`
	Choices             []string `json:"choices"`
	IsRequired          bool     `json:"is_required"`
	ApplicableStatusIDs []int    `json:"applicable_status_ids"`
	RequiredStatusIDs   []int    `json:"required_status_ids"`
	Scope               string   `json:"scope"`
}
type ResultOptions struct {
	TestID    int            `json:"test_id"`
	ProjectID int            `json:"project_id"`
	SuiteID   int            `json:"suite_id"`
	Statuses  []ResultStatus `json:"statuses"`
	Fields    []ResultField  `json:"fields"`
}

func (c *Client) GetTestResultOptions(ctx context.Context, id int) (ResultOptions, error) {
	t, err := c.execution(ctx, id)
	if err != nil {
		return ResultOptions{}, err
	}
	out := ResultOptions{TestID: id, ProjectID: t.Project, SuiteID: t.SuiteID, Fields: []ResultField{}}
	q := url.Values{"project": {strconv.Itoa(t.Project)}}
	if err := c.request(ctx, http.MethodGet, "statuses/", q, nil, &out.Statuses); err != nil {
		return ResultOptions{}, err
	}
	var attrs []struct {
		ID        int
		Name      string
		Type      int
		Project   int
		Choices   []string
		Deleted   bool `json:"is_deleted"`
		AppliedTo struct {
			Result *struct {
				Required bool  `json:"is_required"`
				Active   *bool `json:"is_active"`
				Suites   []int `json:"suite_ids"`
				Statuses []int `json:"status_specific"`
			} `json:"testresult"`
		} `json:"applied_to"`
	}
	if err := c.request(ctx, http.MethodGet, "custom-attributes/", q, nil, &attrs); err != nil {
		return ResultOptions{}, err
	}
	if out.Statuses == nil || attrs == nil {
		return ResultOptions{}, errors.New("invalid TestY result options")
	}
	// TestY 2.2.1 enforces required fields even when their UI flag is inactive.
	for _, a := range attrs {
		r := a.AppliedTo.Result
		if a.Deleted || r == nil || (!r.Required && r.Active != nil && !*r.Active) || (len(r.Suites) > 0 && !slices.Contains(r.Suites, t.SuiteID)) {
			continue
		}
		if a.ID <= 0 || a.Project != t.Project {
			return ResultOptions{}, errors.New("invalid result attribute scope")
		}
		scope := "project"
		if len(r.Suites) > 0 {
			scope = "suite"
		}
		applicable := make([]int, 0, len(out.Statuses))
		for _, status := range out.Statuses {
			if len(r.Statuses) == 0 || slices.Contains(r.Statuses, status.ID) {
				applicable = append(applicable, status.ID)
			}
		}
		required := []int{}
		if r.Required {
			required = applicable
		}
		choices := a.Choices
		if choices == nil {
			choices = []string{}
		}
		out.Fields = append(out.Fields, ResultField{
			ID: a.ID, Name: a.Name, Type: a.Type, Choices: choices, Scope: scope,
			IsRequired: r.Required, ApplicableStatusIDs: applicable, RequiredStatusIDs: required,
		})
	}
	return out, nil
}

type SubmitResultInput struct {
	TestID        int                        `json:"test_id"`
	StatusID      int                        `json:"status_id"`
	Comment       string                     `json:"comment,omitempty"`
	RunID         *int                       `json:"run_id,omitempty"`
	Steps         []ResultStepInput          `json:"steps_results,omitempty"`
	Attributes    map[string]json.RawMessage `json:"attributes,omitempty"`
	ExecutionTime *int                       `json:"execution_time,omitempty"`
}
type SubmittedResult struct {
	ID       int    `json:"id"`
	TestID   int    `json:"test"`
	StatusID int    `json:"status"`
	Comment  string `json:"comment"`
}

func (c *Client) SubmitTestResult(ctx context.Context, in SubmitResultInput) (SubmittedResult, error) {
	if in.TestID <= 0 || in.StatusID <= 0 {
		return SubmittedResult{}, errors.New("test_id and status_id must be positive")
	}
	if in.RunID != nil && *in.RunID <= 0 {
		return SubmittedResult{}, errors.New("run_id must be positive")
	}
	if in.ExecutionTime != nil && *in.ExecutionTime < 0 {
		return SubmittedResult{}, errors.New("execution_time cannot be negative")
	}
	seen := map[int]bool{}
	for _, s := range in.Steps {
		if s.Step <= 0 || s.Status <= 0 || seen[s.Step] {
			return SubmittedResult{}, errors.New("steps_results requires unique positive step IDs and positive statuses")
		}
		seen[s.Step] = true
	}
	t, err := c.execution(ctx, in.TestID)
	if err != nil {
		return SubmittedResult{}, err
	}

	if in.RunID != nil && !slices.ContainsFunc(t.Runs, func(run ExecutionRun) bool { return run.ID == *in.RunID }) {
		return SubmittedResult{}, errors.New("run_id is not attached to this execution")
	}
	var statuses []ResultStatus
	if err := c.request(ctx, http.MethodGet, "statuses/", url.Values{"project": {strconv.Itoa(t.Project)}}, nil, &statuses); err != nil {
		return SubmittedResult{}, err
	}
	available := map[int]bool{}
	for _, status := range statuses {
		if status.ID <= 0 {
			return SubmittedResult{}, errors.New("invalid TestY status identifier")
		}
		available[status.ID] = true
	}
	if !available[in.StatusID] {
		return SubmittedResult{}, errors.New("status_id is not available in this execution's project")
	}
	for _, step := range in.Steps {
		if !available[step.Status] {
			return SubmittedResult{}, errors.New("step status is not available in this execution's project")
		}
	}
	if len(in.Steps) > 0 {
		procedure, err := c.GetCase(ctx, t.CaseID)
		if err != nil {
			return SubmittedResult{}, err
		}
		if procedure.ProjectID != t.Project || procedure.SuiteID != t.SuiteID {
			return SubmittedResult{}, errors.New("case scope does not match this execution")
		}
		for _, step := range in.Steps {
			if !slices.ContainsFunc(procedure.Steps, func(s Step) bool { return s.ID == step.Step }) {
				return SubmittedResult{}, errors.New("step ID does not belong to this execution's current case")
			}
		}
	}
	body := map[string]any{"project": t.Project, "test": in.TestID, "status": in.StatusID, "comment": in.Comment}
	if in.RunID != nil {
		body["run_id"] = *in.RunID
	}
	if in.Steps != nil {
		body["steps_results"] = in.Steps
	}
	if in.Attributes != nil {
		body["attributes"] = in.Attributes
	}
	if in.ExecutionTime != nil {
		body["execution_time"] = *in.ExecutionTime
	}
	var out SubmittedResult
	if err := c.request(ctx, http.MethodPost, "results/", nil, body, &out); err != nil {
		return out, err
	}
	if out.ID <= 0 || out.TestID != in.TestID || out.StatusID != in.StatusID {
		return SubmittedResult{}, fmt.Errorf("%w: TestY did not return the submitted result; inspect the test timeline before retrying", errWriteUnconfirmed)
	}
	return out, nil
}
