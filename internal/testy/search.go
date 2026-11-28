package testy

import (
	"context"
	"encoding/json"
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

type CaseFilters struct {
	LabelIDs        []int                      `json:"label_ids,omitempty" jsonschema:"Match any of these positive label IDs"`
	ExcludeLabelIDs []int                      `json:"exclude_label_ids,omitempty" jsonschema:"Exclude cases having any of these label IDs"`
	Attributes      map[string]json.RawMessage `json:"attributes,omitempty" jsonschema:"Case custom attributes matched with JSON containment; all supplied keys must match"`
}

func (c *Client) SearchCases(ctx context.Context, projectID int, query string, page, pageSize *int, suiteIDs ...*int) (CaseSearch, error) {
	var suiteID *int
	if len(suiteIDs) > 0 {
		suiteID = suiteIDs[0]
	}
	return c.SearchCasesFiltered(ctx, projectID, query, page, pageSize, suiteID, CaseFilters{})
}

func (c *Client) SearchCasesFiltered(ctx context.Context, projectID int, query string, page, pageSize, suiteID *int, filters CaseFilters) (CaseSearch, error) {
	if projectID <= 0 {
		return CaseSearch{}, errors.New("project_id must be positive")
	}
	query = strings.TrimSpace(query)
	if suiteID != nil && *suiteID <= 0 {
		return CaseSearch{}, errors.New("suite_id must be positive")
	}
	if query == "" && suiteID == nil && len(filters.LabelIDs) == 0 && len(filters.ExcludeLabelIDs) == 0 && len(filters.Attributes) == 0 {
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
	for key, ids := range map[string][]int{"labels": filters.LabelIDs, "not_labels": filters.ExcludeLabelIDs} {
		values := make([]string, 0, len(ids))
		for _, id := range ids {
			if id <= 0 {
				return CaseSearch{}, errors.New("label IDs must be positive")
			}
			values = append(values, strconv.Itoa(id))
		}
		if len(values) > 0 {
			params.Set(key, strings.Join(values, ","))
		}
	}
	if len(filters.Attributes) > 0 {
		data, err := json.Marshal(filters.Attributes)
		if err != nil {
			return CaseSearch{}, err
		}
		params.Set("case_attributes", string(data))
	}
	if len(filters.ExcludeLabelIDs) > 0 {
		// TestY 2.2.1 applies the same OR/AND operator inside and between
		// inclusion and exclusion groups. Filter exclusions locally to preserve
		// any included label AND none of the excluded labels, then paginate.
		params.Del("not_labels")
		return c.searchExcludingLabels(ctx, params, number, size, filters.ExcludeLabelIDs)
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

func (c *Client) searchExcludingLabels(ctx context.Context, params url.Values, number, size int, excluded []int) (CaseSearch, error) {
	deny := make(map[int]bool, len(excluded))
	for _, id := range excluded {
		deny[id] = true
	}
	params.Set("page_size", "100")
	result := CaseSearch{Results: []CaseSummary{}}
	pagesToSkip, skipped := number-1, 0
	for upstreamPage := 1; ; {
		params.Set("page", strconv.Itoa(upstreamPage))
		var response struct {
			Pages struct {
				Next *int `json:"next"`
			} `json:"pages"`
			Results []struct {
				ID     int
				Name   string
				Suite  struct{ ID int }
				Labels []struct{ ID int }
			} `json:"results"`
		}
		if err := c.request(ctx, http.MethodGet, "cases/", params, nil, &response); err != nil {
			return CaseSearch{}, err
		}
		if response.Results == nil {
			return CaseSearch{}, errors.New("invalid TestY case search results")
		}
		for _, item := range response.Results {
			if item.ID <= 0 || item.Suite.ID <= 0 || item.Labels == nil {
				return CaseSearch{}, errors.New("invalid case identifiers or labels in TestY search results")
			}
			rejected := false
			for _, label := range item.Labels {
				if deny[label.ID] {
					rejected = true
					break
				}
			}
			if rejected {
				continue
			}
			if pagesToSkip > 0 {
				skipped++
				if skipped == size {
					pagesToSkip--
					skipped = 0
				}
				continue
			}
			if len(result.Results) == size {
				next := number + 1
				result.NextPage = &next
				return result, nil
			}
			result.Results = append(result.Results, CaseSummary{ID: item.ID, Name: item.Name, SuiteID: item.Suite.ID})
		}
		if response.Pages.Next == nil {
			return result, nil
		}
		if *response.Pages.Next <= upstreamPage {
			return CaseSearch{}, errors.New("TestY case pagination did not advance")
		}
		upstreamPage = *response.Pages.Next
	}
}
