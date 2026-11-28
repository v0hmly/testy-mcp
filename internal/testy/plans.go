package testy

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

type TestPlan struct {
	ID        int    `json:"id"`
	Name      string `json:"name"`
	Project   int    `json:"project"`
	StartedAt string `json:"started_at"`
	DueDate   string `json:"due_date"`
}

type PlanList struct {
	Results  []TestPlan `json:"results"`
	NextPage *int       `json:"next_page"`
}

func (c *Client) ListTestPlans(ctx context.Context, project int, query string, page, size *int) (PlanList, error) {
	if project <= 0 {
		return PlanList{}, errors.New("project_id must be positive")
	}
	params, err := paginationParams(page, size)
	if err != nil {
		return PlanList{}, err
	}
	params.Set("project", strconv.Itoa(project))
	params.Set("ordering", "-started_at,-id")
	if query = strings.TrimSpace(query); query != "" {
		params.Set("search", query)
	}
	var data upstreamPage[TestPlan]
	if err := c.request(ctx, http.MethodGet, "testplans/", params, nil, &data); err != nil {
		return PlanList{}, err
	}
	if data.Results == nil {
		return PlanList{}, errors.New("TestY returned an invalid plan list")
	}
	for _, plan := range data.Results {
		if plan.ID <= 0 || plan.Project != project {
			return PlanList{}, errors.New("TestY returned a plan outside the requested project")
		}
	}
	return PlanList{Results: data.Results, NextPage: data.Pages.Next}, nil
}

func (c *Client) getPlan(ctx context.Context, id int) (TestPlan, error) {
	if id <= 0 {
		return TestPlan{}, errors.New("plan_id must be positive")
	}
	var plan TestPlan
	if err := c.request(ctx, http.MethodGet, "testplans/"+strconv.Itoa(id)+"/", nil, nil, &plan); err != nil {
		return TestPlan{}, err
	}
	if plan.ID != id || plan.Project <= 0 {
		return TestPlan{}, errors.New("TestY returned invalid plan identifiers")
	}
	return plan, nil
}

type StatusCount struct {
	ID    *int   `json:"id"`
	Label string `json:"label"`
	Value int    `json:"value"`
}

type FailedTest struct {
	ID         int    `json:"id"`
	CaseID     int    `json:"case"`
	PlanID     int    `json:"plan"`
	Name       string `json:"name"`
	StatusName string `json:"last_status_name"`
}

type PlanSummary struct {
	Plan     TestPlan      `json:"plan"`
	Total    int           `json:"total"`
	ByStatus []StatusCount `json:"by_status"`
	Failed   []FailedTest  `json:"failed_tests"`
	NextPage *int          `json:"next_page"`
}

func (c *Client) TestPlanSummary(ctx context.Context, id int, failureStatus string, page, size *int) (PlanSummary, error) {
	if id <= 0 {
		return PlanSummary{}, errors.New("plan_id must be positive")
	}
	params, err := paginationParams(page, size)
	if err != nil {
		return PlanSummary{}, err
	}
	path := "testplans/" + strconv.Itoa(id) + "/"
	summary := PlanSummary{Failed: []FailedTest{}}
	summary.Plan, err = c.getPlan(ctx, id)
	if err != nil {
		return PlanSummary{}, err
	}
	// The statistics endpoint includes descendants by default. The tests
	// endpoint defaults to the selected plan only. Keep both scopes identical.
	statsParams := url.Values{"root_only": {"true"}, "is_archive": {"true"}}
	if err := c.request(ctx, http.MethodGet, path+"statistics/", statsParams, nil, &summary.ByStatus); err != nil {
		return PlanSummary{}, err
	}
	if summary.ByStatus == nil {
		return PlanSummary{}, errors.New("TestY returned invalid plan statistics")
	}
	failureStatus = strings.TrimSpace(failureStatus)
	if failureStatus == "" {
		failureStatus = "Failed"
	}
	var failedIDs []string
	for _, status := range summary.ByStatus {
		if status.Label == "" || status.Value < 0 {
			return PlanSummary{}, errors.New("TestY returned an invalid status count")
		}
		summary.Total += status.Value
		if status.ID != nil && strings.EqualFold(status.Label, failureStatus) {
			failedIDs = append(failedIDs, strconv.Itoa(*status.ID))
		}
	}
	if len(failedIDs) == 0 {
		if failureStatus != "Failed" {
			return PlanSummary{}, errors.New("failure_status does not match a TestY result status")
		}
		return summary, nil
	}
	params.Set("last_status", strings.Join(failedIDs, ","))
	params.Set("is_archive", "true")
	params.Set("ordering", "id")
	var tests upstreamPage[FailedTest]
	if err := c.request(ctx, http.MethodGet, path+"tests/", params, nil, &tests); err != nil {
		return PlanSummary{}, err
	}
	if tests.Results == nil {
		return PlanSummary{}, errors.New("TestY returned an invalid test list")
	}
	for _, test := range tests.Results {
		if test.ID <= 0 || test.PlanID != id || test.CaseID <= 0 || !strings.EqualFold(test.StatusName, failureStatus) {
			return PlanSummary{}, errors.New("TestY returned a test outside the requested plan or status")
		}
	}
	summary.Failed, summary.NextPage = tests.Results, tests.Pages.Next
	return summary, nil
}
