package testy

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

type upstreamPage[T any] struct {
	Pages struct {
		Next *int `json:"next"`
	} `json:"pages"`
	Results []T `json:"results"`
}

func paginationParams(page, pageSize *int) (url.Values, error) {
	number, size := 1, 25
	if page != nil {
		number = *page
	}
	if pageSize != nil {
		size = *pageSize
	}
	if number <= 0 {
		return nil, errors.New("page must be positive")
	}
	if size <= 0 || size > 100 {
		return nil, errors.New("page_size must be between 1 and 100")
	}
	return url.Values{"page": {strconv.Itoa(number)}, "page_size": {strconv.Itoa(size)}}, nil
}

type ProjectSummary struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}
type ProjectPage struct {
	Results  []ProjectSummary `json:"results"`
	NextPage *int             `json:"next_page"`
}

func (c *Client) ListProjects(ctx context.Context, page, pageSize *int, queries ...string) (ProjectPage, error) {
	params, err := paginationParams(page, pageSize)
	if err != nil {
		return ProjectPage{}, err
	}
	params.Set("ordering", "name")
	if len(queries) > 0 {
		params.Set("name", strings.TrimSpace(queries[0]))
	}
	var response upstreamPage[ProjectSummary]
	if err := c.request(ctx, http.MethodGet, "projects/", params, nil, &response); err != nil {
		return ProjectPage{}, err
	}
	if response.Results == nil {
		return ProjectPage{}, errors.New("invalid TestY project list")
	}
	for _, p := range response.Results {
		if p.ID <= 0 {
			return ProjectPage{}, errors.New("missing project ID in TestY project list")
		}
	}
	return ProjectPage{response.Results, response.Pages.Next}, nil
}

type SuiteSummary struct {
	ID        int    `json:"id"`
	Name      string `json:"name"`
	ProjectID int    `json:"project_id"`
	ParentID  *int   `json:"parent_id"`
}
type SuitePage struct {
	Results  []SuiteSummary `json:"results"`
	NextPage *int           `json:"next_page"`
}

func (c *Client) ListSuites(ctx context.Context, projectID int, page, pageSize *int, queries ...string) (SuitePage, error) {
	if projectID <= 0 {
		return SuitePage{}, errors.New("project_id must be positive")
	}
	params, err := paginationParams(page, pageSize)
	if err != nil {
		return SuitePage{}, err
	}
	params.Set("project", strconv.Itoa(projectID))
	params.Set("ordering", "id")
	if len(queries) > 0 {
		params.Set("search", strings.TrimSpace(queries[0]))
	}
	var response upstreamPage[struct {
		ID      int    `json:"id"`
		Name    string `json:"name"`
		Project int    `json:"project"`
		Parent  *struct {
			ID int `json:"id"`
		} `json:"parent"`
	}]
	if err := c.request(ctx, http.MethodGet, "suites/", params, nil, &response); err != nil {
		return SuitePage{}, err
	}
	if response.Results == nil {
		return SuitePage{}, errors.New("invalid TestY suite list")
	}
	result := SuitePage{Results: make([]SuiteSummary, 0, len(response.Results)), NextPage: response.Pages.Next}
	for _, s := range response.Results {
		if s.ID <= 0 || s.Project != projectID {
			return SuitePage{}, errors.New("invalid suite or project ID in TestY suite list")
		}
		item := SuiteSummary{ID: s.ID, Name: s.Name, ProjectID: s.Project}
		if s.Parent != nil {
			if s.Parent.ID <= 0 {
				return SuitePage{}, errors.New("invalid parent suite ID")
			}
			item.ParentID = &s.Parent.ID
		}
		result.Results = append(result.Results, item)
	}
	return result, nil
}
