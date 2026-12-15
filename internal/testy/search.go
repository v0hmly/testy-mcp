package testy

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// CaseSummary identifies a matching case and the suite it belongs to.
type CaseSummary struct {
	ID      int    `json:"id"`
	Name    string `json:"name"`
	SuiteID int    `json:"suite_id"`
}

// CaseSearch is one page of matches in case ID order.
type CaseSearch struct {
	Results  []CaseSummary `json:"results"`
	NextPage *int          `json:"next_page"`
}

func (c *Client) SearchCases(ctx context.Context, projectID int, query string, page, pageSize *int, suiteIDs ...*int) (CaseSearch, error) {
	if projectID <= 0 {
		return CaseSearch{}, errors.New("project_id must be positive")
	}
	query = strings.TrimSpace(query)
	var suiteID *int
	if len(suiteIDs) > 0 {
		suiteID = suiteIDs[0]
	}
	if suiteID != nil && *suiteID <= 0 {
		return CaseSearch{}, errors.New("suite_id must be positive")
	}
	if query == "" && suiteID == nil {
		return CaseSearch{}, errors.New("query must not be empty")
	}
	number, size := 1, 25
	if page != nil {
		number = *page
	}
	if number <= 0 {
		return CaseSearch{}, errors.New("page must be positive")
	}
	if pageSize != nil {
		size = *pageSize
	}
	if size <= 0 || size > 100 {
		return CaseSearch{}, errors.New("page_size must be between 1 and 100")
	}
	params := url.Values{
		"project":   {strconv.Itoa(projectID)},
		"name":      {query},
		"ordering":  {"id"},
		"page":      {strconv.Itoa(number)},
		"page_size": {strconv.Itoa(size)},
	}
	if suiteID != nil {
		params.Set("suite", strconv.Itoa(*suiteID))
	}
	var response struct {
		Pages struct {
			Next *int `json:"next"`
		} `json:"pages"`
		Results []struct {
			ID    int              `json:"id"`
			Name  string           `json:"name"`
			Suite struct{ ID int } `json:"suite"`
		} `json:"results"`
	}
	if err := c.request(ctx, http.MethodGet, "cases/", params, nil, &response); err != nil {
		return CaseSearch{}, err
	}
	if response.Results == nil {
		return CaseSearch{}, errors.New("invalid TestY case search results")
	}
	result := CaseSearch{Results: make([]CaseSummary, 0, len(response.Results)), NextPage: response.Pages.Next}
	for _, item := range response.Results {
		if item.ID <= 0 || item.Suite.ID <= 0 {
			return CaseSearch{}, errors.New("missing case or suite ID in TestY case search results")
		}
		result.Results = append(result.Results, CaseSummary{ID: item.ID, Name: item.Name, SuiteID: item.Suite.ID})
	}
	return result, nil
}
