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
	"strings"
	"time"
)

type CreatePlanInput struct {
	ProjectID   int                        `json:"project_id"`
	Name        string                     `json:"name"`
	StartedAt   string                     `json:"started_at" jsonschema:"RFC3339 start date and time"`
	DueDate     string                     `json:"due_date" jsonschema:"RFC3339 due date and time, strictly after started_at"`
	ParentID    *int                       `json:"parent_id,omitempty"`
	Description string                     `json:"description,omitempty"`
	Attributes  map[string]json.RawMessage `json:"attributes,omitempty"`
}

func (c *Client) CreateTestPlan(ctx context.Context, in CreatePlanInput) (TestPlan, error) {
	if in.ProjectID <= 0 || strings.TrimSpace(in.Name) == "" {
		return TestPlan{}, errors.New("project_id must be positive and name must not be blank")
	}
	start, e1 := time.Parse(time.RFC3339, in.StartedAt)
	end, e2 := time.Parse(time.RFC3339, in.DueDate)
	if e1 != nil || e2 != nil || !end.After(start) {
		return TestPlan{}, errors.New("started_at and due_date must be RFC3339 timestamps with due_date strictly after started_at")
	}
	if in.ParentID != nil {
		parent, err := c.getPlan(ctx, *in.ParentID)
		if err != nil {
			return TestPlan{}, err
		}
		if parent.IsArchive {
			return TestPlan{}, errors.New("cannot create a child of an archived plan")
		}
		if parent.Project != in.ProjectID {
			return TestPlan{}, errors.New("parent plan belongs to another project")
		}
	}
	body := map[string]any{"project": in.ProjectID, "name": in.Name, "started_at": in.StartedAt, "due_date": in.DueDate, "description": in.Description, "attributes": in.Attributes}
	if in.Attributes == nil {
		body["attributes"] = map[string]any{}
	}
	if in.ParentID != nil {
		body["parent"] = *in.ParentID
	}
	var created []struct {
		ID int `json:"id"`
	}
	if err := c.request(ctx, http.MethodPost, "testplans/", nil, body, &created); err != nil {
		return TestPlan{}, err
	}
	if len(created) != 1 || created[0].ID <= 0 {
		return TestPlan{}, errors.New("TestY accepted creation but returned an invalid plan; inspect plans before retrying")
	}
	plan, err := c.getPlan(ctx, created[0].ID)
	if err != nil {
		return TestPlan{}, fmt.Errorf("created plan %d but could not read it back; inspect that plan before retrying: %w", created[0].ID, err)
	}
	if plan.Project != in.ProjectID {
		return TestPlan{}, errors.New("created plan belongs to another project")
	}
	return plan, nil
}

type AddCasesInput struct {
	PlanID  int   `json:"plan_id"`
	CaseIDs []int `json:"case_ids" jsonschema:"Nonempty explicit case selection; existing executions are preserved and repeated cases are not duplicated"`
}
type AddedCases struct {
	PlanID  int   `json:"plan_id"`
	CaseIDs []int `json:"case_ids"`
}

func (c *Client) AddCasesToPlan(ctx context.Context, in AddCasesInput) (AddedCases, error) {
	if len(in.CaseIDs) == 0 {
		return AddedCases{}, errors.New("case_ids must not be empty")
	}
	ids := make([]int, 0, len(in.CaseIDs))
	seen := map[int]bool{}
	for _, id := range in.CaseIDs {
		if id <= 0 {
			return AddedCases{}, errors.New("case_ids must be positive")
		}
		if !seen[id] {
			ids = append(ids, id)
			seen[id] = true
		}
	}
	plan, err := c.getPlan(ctx, in.PlanID)
	if err != nil {
		return AddedCases{}, err
	}
	if plan.IsArchive {
		return AddedCases{}, errors.New("cannot add cases to an archived plan")
	}
	for _, id := range ids {
		var item struct {
			ID, Project int
			IsArchive   bool `json:"is_archive"`
		}
		if err := c.request(ctx, http.MethodGet, "cases/"+strconv.Itoa(id)+"/", nil, nil, &item); err != nil {
			return AddedCases{}, err
		}
		if item.ID != id || item.Project != plan.Project || item.IsArchive {
			return AddedCases{}, errors.New("all case_ids must identify active cases in the plan project")
		}
	}
	// TestY silently ignores repeated additions even if the existing
	// execution is archived. Check the selection before changing membership.
	for batch := range slices.Chunk(ids, 100) {
		if err := c.checkArchivedExecutions(ctx, plan.ID, batch); err != nil {
			return AddedCases{}, err
		}
	}
	body := map[string]any{"project": plan.Project, "current_suite": nil, "included_cases": ids, "test_plans": []int{in.PlanID}}
	if err := c.requestStatus(ctx, http.MethodPost, "cases/add-to-testplans/", nil, body, nil, http.StatusNoContent); err != nil {
		return AddedCases{}, err
	}
	return AddedCases{PlanID: in.PlanID, CaseIDs: ids}, nil
}

func (c *Client) checkArchivedExecutions(ctx context.Context, planID int, batch []int) error {
	values := make([]string, len(batch))
	for i, id := range batch {
		values[i] = strconv.Itoa(id)
	}
	q := url.Values{"case": {strings.Join(values, ",")}, "is_archive": {"true"}, "page_size": {"100"}}
	q.Set("ordering", "id")
	for page := 1; ; page++ {
		q.Set("page", strconv.Itoa(page))
		var tests upstreamPage[struct {
			CaseID   int  `json:"case"`
			Archived bool `json:"is_archive"`
		}]
		if err := c.request(ctx, http.MethodGet, "testplans/"+strconv.Itoa(planID)+"/tests/", q, nil, &tests); err != nil {
			return err
		}
		if tests.Results == nil {
			return errors.New("cannot verify existing plan executions")
		}
		for _, test := range tests.Results {
			if test.Archived && slices.Contains(batch, test.CaseID) {
				return fmt.Errorf("case %d already has an archived execution in this plan; restore it in TestY before adding", test.CaseID)
			}
		}
		if tests.Pages.Next == nil {
			return nil
		}
		if *tests.Pages.Next != page+1 || len(tests.Results) == 0 {
			return errors.New("invalid execution pagination")
		}
	}
}

type Label struct {
	ID      int     `json:"id"`
	Name    string  `json:"name"`
	Project int     `json:"project"`
	Color   *string `json:"color"`
}
type LabelList struct {
	Results  []Label `json:"results"`
	NextPage *int    `json:"next_page"`
}

func (c *Client) ListLabels(ctx context.Context, project int, page, size *int) (LabelList, error) {
	if project <= 0 {
		return LabelList{}, errors.New("project_id must be positive")
	}
	params, err := paginationParams(page, size)
	if err != nil {
		return LabelList{}, err
	}
	params.Set("project", strconv.Itoa(project))
	params.Set("ordering", "id")
	// The labels endpoint in TestY 2.2.1 returns the full project list.
	var labels []Label
	if err := c.request(ctx, http.MethodGet, "labels/", params, nil, &labels); err != nil {
		return LabelList{}, err
	}
	if labels == nil {
		return LabelList{}, errors.New("TestY returned invalid labels")
	}
	for _, label := range labels {
		if label.ID <= 0 || label.Project != project {
			return LabelList{}, errors.New("TestY returned a label outside the requested project")
		}
	}
	number, _ := strconv.Atoi(params.Get("page"))
	limit, _ := strconv.Atoi(params.Get("page_size"))
	if len(labels) == 0 || number-1 > (len(labels)-1)/limit {
		return LabelList{Results: []Label{}}, nil
	}
	start := (number - 1) * limit
	end := min(start+limit, len(labels))
	out := LabelList{Results: labels[start:end]}
	if end < len(labels) {
		next := number + 1
		out.NextPage = &next
	}
	return out, nil
}
