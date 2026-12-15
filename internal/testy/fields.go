package testy

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
)

type CaseField struct {
	ID         int      `json:"id"`
	Name       string   `json:"name"`
	Type       int      `json:"type"`
	IsRequired bool     `json:"is_required"`
	Choices    []string `json:"choices"`
	Scope      string   `json:"scope"`
}
type CaseFields struct {
	SuiteID   int         `json:"suite_id"`
	ProjectID int         `json:"project_id"`
	Fields    []CaseField `json:"fields"`
}

func (c *Client) GetCaseFields(ctx context.Context, suiteID int) (CaseFields, error) {
	if suiteID <= 0 {
		return CaseFields{}, errors.New("suite_id must be positive")
	}
	var suite struct {
		ID      int `json:"id"`
		Project int `json:"project"`
	}
	if err := c.request(ctx, http.MethodGet, "suites/"+strconv.Itoa(suiteID)+"/", nil, nil, &suite); err != nil {
		return CaseFields{}, err
	}
	if suite.ID != suiteID || suite.Project <= 0 {
		return CaseFields{}, errors.New("invalid suite or project ID in TestY suite")
	}
	// 2.2.1 custom-attributes is unpaginated. The suite filter combines multiple
	// content types, so apply testcase's exact scope ourselves. Ancestors do not
	// confer inheritance; empty/absent suite_ids applies throughout the project.
	var attributes []struct {
		ID        int      `json:"id"`
		Project   int      `json:"project"`
		Name      string   `json:"name"`
		Type      int      `json:"type"`
		Choices   []string `json:"choices"`
		Deleted   bool     `json:"is_deleted"`
		AppliedTo struct {
			Case *struct {
				Required bool  `json:"is_required"`
				Suites   []int `json:"suite_ids"`
			} `json:"testcase"`
		} `json:"applied_to"`
	}
	params := url.Values{"project": {strconv.Itoa(suite.Project)}}
	if err := c.request(ctx, http.MethodGet, "custom-attributes/", params, nil, &attributes); err != nil {
		return CaseFields{}, err
	}
	if attributes == nil {
		return CaseFields{}, errors.New("invalid TestY custom attribute list")
	}
	result := CaseFields{SuiteID: suiteID, ProjectID: suite.Project, Fields: []CaseField{}}
	for _, a := range attributes {
		applicability := a.AppliedTo.Case
		if a.Deleted || applicability == nil || (len(applicability.Suites) > 0 && !slices.Contains(applicability.Suites, suiteID)) {
			continue
		}
		if a.ID <= 0 || a.Project != suite.Project {
			return CaseFields{}, errors.New("invalid attribute or project ID in TestY attributes")
		}
		scope := "project"
		if len(applicability.Suites) > 0 {
			scope = "suite"
		}
		choices := a.Choices
		if choices == nil {
			choices = []string{}
		}
		result.Fields = append(result.Fields, CaseField{a.ID, a.Name, a.Type, applicability.Required, choices, scope})
	}
	sort.Slice(result.Fields, func(i, j int) bool { return result.Fields[i].ID < result.Fields[j].ID })
	return result, nil
}
