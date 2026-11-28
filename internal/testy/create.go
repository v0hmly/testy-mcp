package testy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

type CreateCaseInput struct {
	SuiteID    int                        `json:"suite_id" jsonschema:"Positive TestY suite ID"`
	Name       string                     `json:"name" jsonschema:"Nonblank case name"`
	Scenario   *string                    `json:"scenario,omitempty" jsonschema:"Nonblank text scenario"`
	Steps      []CreateStepInput          `json:"steps,omitempty" jsonschema:"Nonempty ordered steps, used instead of scenario"`
	Expected   string                     `json:"expected,omitempty"`
	Setup      string                     `json:"setup,omitempty"`
	Teardown   string                     `json:"teardown,omitempty"`
	Attributes map[string]json.RawMessage `json:"attributes,omitempty" jsonschema:"Custom attribute names and their JSON values"`
}

type CreateStepInput struct {
	Name     string `json:"name" jsonschema:"Nonblank step name"`
	Scenario string `json:"scenario" jsonschema:"Nonblank step instructions"`
	Expected string `json:"expected,omitempty"`
}

type CreatedCase struct {
	ID        int    `json:"id"`
	Name      string `json:"name"`
	ProjectID int    `json:"project_id"`
	SuiteID   int    `json:"suite_id"`
	IsSteps   bool   `json:"is_steps"`
}

type createCaseRequest struct {
	Project    int                        `json:"project"`
	Suite      int                        `json:"suite"`
	Name       string                     `json:"name"`
	IsSteps    bool                       `json:"is_steps"`
	Scenario   *string                    `json:"scenario,omitempty"`
	Steps      []createStepRequest        `json:"steps,omitempty"`
	Expected   string                     `json:"expected,omitempty"`
	Setup      string                     `json:"setup,omitempty"`
	Teardown   string                     `json:"teardown,omitempty"`
	Attributes map[string]json.RawMessage `json:"attributes,omitempty"`
}

type createStepRequest struct {
	CreateStepInput
	SortOrder int `json:"sort_order"`
}

func (c *Client) CreateCase(ctx context.Context, input CreateCaseInput) (CreatedCase, error) {
	switch {
	case input.SuiteID <= 0:
		return CreatedCase{}, errors.New("suite_id must be positive")
	case strings.TrimSpace(input.Name) == "":
		return CreatedCase{}, errors.New("name must not be blank")
	case (input.Scenario == nil) == (input.Steps == nil):
		return CreatedCase{}, errors.New("provide exactly one of scenario or steps")
	case input.Scenario != nil && strings.TrimSpace(*input.Scenario) == "":
		return CreatedCase{}, errors.New("scenario must not be blank")
	case input.Steps != nil && len(input.Steps) == 0:
		return CreatedCase{}, errors.New("steps must contain at least one step")
	}
	var steps []createStepRequest
	for i, step := range input.Steps {
		switch {
		case strings.TrimSpace(step.Name) == "":
			return CreatedCase{}, fmt.Errorf("steps[%d].name must not be blank", i)
		case strings.TrimSpace(step.Scenario) == "":
			return CreatedCase{}, fmt.Errorf("steps[%d].scenario must not be blank", i)
		}
		steps = append(steps, createStepRequest{CreateStepInput: step, SortOrder: i + 1})
	}

	var suite struct {
		ID      int `json:"id"`
		Project int `json:"project"`
	}
	if err := c.request(ctx, http.MethodGet, "suites/"+strconv.Itoa(input.SuiteID)+"/", nil, nil, &suite); err != nil {
		return CreatedCase{}, err
	}
	if suite.ID != input.SuiteID || suite.Project <= 0 {
		return CreatedCase{}, errors.New("TestY returned an invalid suite or project ID")
	}

	payload := createCaseRequest{
		Project: suite.Project, Suite: suite.ID, Name: input.Name, Scenario: input.Scenario,
		IsSteps: input.Steps != nil, Steps: steps,
		Expected: input.Expected, Setup: input.Setup, Teardown: input.Teardown, Attributes: input.Attributes,
	}
	var result struct {
		ID      int              `json:"id"`
		Name    string           `json:"name"`
		Project int              `json:"project"`
		Suite   struct{ ID int } `json:"suite"`
		IsSteps *bool            `json:"is_steps"`
	}
	if err := c.request(ctx, http.MethodPost, "cases/", nil, payload, &result); err != nil {
		return CreatedCase{}, err
	}
	if result.ID <= 0 || result.Project != suite.Project || result.Suite.ID != suite.ID ||
		result.Name != strings.TrimSpace(input.Name) || result.IsSteps == nil || *result.IsSteps != payload.IsSteps {
		return CreatedCase{}, errors.New("TestY returned an unexpected case after creation; check the suite before retrying")
	}
	return CreatedCase{ID: result.ID, Name: result.Name, ProjectID: result.Project, SuiteID: result.Suite.ID, IsSteps: *result.IsSteps}, nil
}
