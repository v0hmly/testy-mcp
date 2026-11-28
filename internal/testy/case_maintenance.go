package testy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

type CaseLabel struct {
	ID    int     `json:"id"`
	Name  string  `json:"name"`
	Color *string `json:"color"`
}
type CaseHistoryEntry struct {
	Version     int          `json:"version"`
	Action      string       `json:"action"`
	HistoryDate string       `json:"history_date"`
	User        *HistoryUser `json:"user"`
}
type HistoryUser struct {
	ID       int    `json:"id"`
	Username string `json:"username"`
}
type CaseHistory struct {
	Results  []CaseHistoryEntry `json:"results"`
	NextPage *int               `json:"next_page"`
}

func (c *Client) GetCaseHistory(ctx context.Context, id int, page, pageSize *int) (CaseHistory, error) {
	if id <= 0 {
		return CaseHistory{}, errors.New("case_id must be positive")
	}
	params, err := paginationParams(page, pageSize)
	if err != nil {
		return CaseHistory{}, err
	}
	var r struct {
		Results []CaseHistoryEntry `json:"results"`
		Pages   struct {
			Next *int `json:"next"`
		} `json:"pages"`
	}
	err = c.request(ctx, http.MethodGet, fmt.Sprintf("cases/%d/history/", id), params, nil, &r)
	if err != nil {
		return CaseHistory{}, err
	}
	if r.Results == nil {
		return CaseHistory{}, errors.New("invalid TestY case history")
	}
	return CaseHistory{r.Results, r.Pages.Next}, nil
}

type UpdateCaseInput struct {
	CaseID          int                        `json:"case_id"`
	ExpectedVersion *int                       `json:"expected_version,omitempty" jsonschema:"Optional positive current version precheck; TestY has no atomic compare-and-swap"`
	Name            *string                    `json:"name,omitempty"`
	Scenario        *string                    `json:"scenario,omitempty" jsonschema:"Switch to text procedure; cannot combine with steps"`
	Steps           []UpdateStepInput          `json:"steps,omitempty" jsonschema:"Complete ordered replacement; retain existing step IDs when editing"`
	StepEdits       []UpdateStepInput          `json:"step_edits,omitempty" jsonschema:"Edit only listed existing step IDs; preserve all other steps and ordering; exclusive with steps and scenario"`
	Expected        *string                    `json:"expected,omitempty"`
	Setup           *string                    `json:"setup,omitempty"`
	Teardown        *string                    `json:"teardown,omitempty"`
	Description     *string                    `json:"description,omitempty"`
	Attributes      map[string]json.RawMessage `json:"attributes,omitempty" jsonschema:"Merge custom attributes by name; omitted names are preserved"`
}
type UpdateStepInput struct {
	ID       *int    `json:"id,omitempty"`
	Name     *string `json:"name,omitempty"`
	Scenario *string `json:"scenario,omitempty"`
	Expected *string `json:"expected,omitempty"`
}

// UpdateCase resends fields whose omission has destructive server-side defaults.
// TestY 2.2.1 has no conditional write API; expected_version is only a precheck.
func (c *Client) UpdateCase(ctx context.Context, in UpdateCaseInput) (Case, error) {
	if in.CaseID <= 0 {
		return Case{}, errors.New("case_id must be positive")
	}
	if in.ExpectedVersion != nil && *in.ExpectedVersion <= 0 {
		return Case{}, errors.New("expected_version must be positive")
	}
	if in.Name == nil && in.Scenario == nil && in.Steps == nil && in.StepEdits == nil && in.Expected == nil && in.Setup == nil && in.Teardown == nil && in.Description == nil && in.Attributes == nil {
		return Case{}, errors.New("provide at least one field to update")
	}
	if in.Name != nil && strings.TrimSpace(*in.Name) == "" {
		return Case{}, errors.New("name must not be blank")
	}
	if in.Scenario != nil && (strings.TrimSpace(*in.Scenario) == "" || in.Steps != nil) {
		return Case{}, errors.New("provide a nonblank scenario or steps, not both")
	}
	if in.Steps != nil && len(in.Steps) == 0 {
		return Case{}, errors.New("steps must not be empty")
	}
	if in.StepEdits != nil {
		if len(in.StepEdits) == 0 || in.Steps != nil || in.Scenario != nil {
			return Case{}, errors.New("step_edits must be nonempty and cannot combine with steps or scenario")
		}
		for _, edit := range in.StepEdits {
			if edit.ID == nil || *edit.ID <= 0 {
				return Case{}, errors.New("step_edits require positive existing IDs")
			}
			if edit.Name == nil && edit.Scenario == nil && edit.Expected == nil {
				return Case{}, errors.New("step_edits require at least one field to edit")
			}
		}
	}
	allChanges := append(append([]UpdateStepInput{}, in.Steps...), in.StepEdits...)
	for _, step := range allChanges {
		if (step.ID != nil && *step.ID <= 0) || (step.Name != nil && strings.TrimSpace(*step.Name) == "") || (step.Scenario != nil && strings.TrimSpace(*step.Scenario) == "") {
			return Case{}, errors.New("step IDs must be positive; supplied name and scenario must not be blank")
		}
		if step.ID == nil && (step.Name == nil || step.Scenario == nil) {
			return Case{}, errors.New("new steps require name and scenario")
		}
	}
	// TestY requires a read followed by a full PUT. Serialize those pairs
	// within this stdio server so parallel tool calls preserve each other's edits.
	select {
	case c.caseWrite <- struct{}{}:
		defer func() { <-c.caseWrite }()
	case <-ctx.Done():
		return Case{}, ctx.Err()
	}
	path := fmt.Sprintf("cases/%d/", in.CaseID)
	var original caseUpdateSnapshot
	if err := c.request(ctx, http.MethodGet, path, nil, nil, &original); err != nil {
		return Case{}, err
	}
	if original.ID != in.CaseID || original.Project <= 0 || original.Suite.ID <= 0 || original.Version <= 0 {
		return Case{}, errors.New("invalid TestY case identity or version; update cancelled")
	}
	if in.ExpectedVersion != nil && original.Version != *in.ExpectedVersion {
		return Case{}, errors.New("case version changed; read the latest case before updating")
	}
	attachmentIDs, err := caseAttachmentIDs(original.Attachments)
	if err != nil {
		return Case{}, err
	}
	payload := caseUpdateRequest{caseUpdateFields: original.caseUpdateFields, Suite: original.Suite.ID, Attachments: attachmentIDs, Labels: original.Labels}
	if payload.Labels == nil {
		payload.Labels = []CaseLabel{}
	}
	existing := map[int]caseUpdateStep{}
	for _, step := range original.Steps {
		if step.ID <= 0 {
			return Case{}, errors.New("invalid existing step ID")
		}
		ids, err := caseAttachmentIDs(step.Attachments)
		if err != nil {
			return Case{}, err
		}
		converted := caseUpdateStep{Step: step.Step, ID: step.ID, Attachments: ids}
		existing[step.ID] = converted
		payload.Steps = append(payload.Steps, converted)
	}
	if in.StepEdits != nil {
		if !payload.IsSteps {
			return Case{}, errors.New("step_edits require an existing step procedure")
		}
		edits := map[int]UpdateStepInput{}
		for _, edit := range in.StepEdits {
			if _, ok := existing[*edit.ID]; !ok {
				return Case{}, errors.New("step ID must belong to this case")
			}
			if _, duplicate := edits[*edit.ID]; duplicate {
				return Case{}, errors.New("step ID must appear once")
			}
			edits[*edit.ID] = edit
		}
		for i := range payload.Steps {
			if edit, ok := edits[payload.Steps[i].ID]; ok {
				applyStepEdit(&payload.Steps[i], edit)
			}
		}
	}
	if in.Steps != nil {
		payload.Steps = nil
		seen := map[int]bool{}
		for i, change := range in.Steps {
			step := caseUpdateStep{Attachments: []int{}}
			if change.ID != nil {
				old, ok := existing[*change.ID]
				if !ok || seen[*change.ID] {
					return Case{}, errors.New("step ID must belong to this case and appear once")
				}
				seen[*change.ID] = true
				step = old
			}
			applyStepEdit(&step, change)
			step.SortOrder = i + 1
			payload.Steps = append(payload.Steps, step)
		}
		payload.IsSteps = true
		payload.Scenario = ""
	}
	if in.Scenario != nil {
		payload.IsSteps = false
		payload.Steps = nil
	}
	assignCaseText(&payload.Name, in.Name)
	assignCaseText(&payload.Scenario, in.Scenario)
	assignCaseText(&payload.Expected, in.Expected)
	assignCaseText(&payload.Setup, in.Setup)
	assignCaseText(&payload.Teardown, in.Teardown)
	assignCaseText(&payload.Description, in.Description)
	if in.Attributes != nil {
		if payload.Attributes == nil {
			payload.Attributes = map[string]json.RawMessage{}
		}
		for k, v := range in.Attributes {
			payload.Attributes[k] = v
		}
	}
	var response caseDetail
	if err := c.request(ctx, http.MethodPut, path, nil, payload, &response); err != nil {
		return Case{}, err
	}
	result, err := response.checked(in.CaseID)
	if err != nil {
		return Case{}, fmt.Errorf("TestY accepted the update but returned an invalid case; read the case and its history before retrying: %w", err)
	}
	return result, nil
}

// Only fields accepted by TestY's case serializer are round-tripped. Relation
// objects returned by GET are converted to the IDs accepted by PUT.
type caseUpdateFields struct {
	Name        string                     `json:"name"`
	Project     int                        `json:"project"`
	Setup       string                     `json:"setup"`
	Scenario    string                     `json:"scenario"`
	Expected    string                     `json:"expected"`
	Teardown    string                     `json:"teardown"`
	Estimate    *string                    `json:"estimate"`
	Description string                     `json:"description"`
	IsSteps     bool                       `json:"is_steps"`
	Attributes  map[string]json.RawMessage `json:"attributes"`
}
type caseAttachment struct {
	ID int `json:"id"`
}
type caseUpdateSnapshot struct {
	caseUpdateFields
	ID      int `json:"id"`
	Version int `json:"current_version"`
	Suite   struct {
		ID int `json:"id"`
	} `json:"suite"`
	Attachments []caseAttachment `json:"attachments"`
	Labels      []CaseLabel      `json:"labels"`
	Steps       []struct {
		Step
		Attachments []caseAttachment `json:"attachments"`
	} `json:"steps"`
}
type caseUpdateStep struct {
	Step
	// Override Step.ID so a new step omits the ID instead of sending zero.
	ID          int   `json:"id,omitempty"`
	Attachments []int `json:"attachments"`
}
type caseUpdateRequest struct {
	caseUpdateFields
	Suite       int              `json:"suite"`
	Attachments []int            `json:"attachments"`
	Labels      []CaseLabel      `json:"labels"`
	Steps       []caseUpdateStep `json:"steps,omitempty"`
	SkipHistory bool             `json:"skip_history"`
}

func assignCaseText(dst *string, src *string) {
	if src != nil {
		*dst = *src
	}
}
func caseAttachmentIDs(attachments []caseAttachment) ([]int, error) {
	ids := make([]int, 0, len(attachments))
	for _, a := range attachments {
		if a.ID <= 0 {
			return nil, errors.New("invalid attachment ID")
		}
		ids = append(ids, a.ID)
	}
	return ids, nil
}

func applyStepEdit(step *caseUpdateStep, change UpdateStepInput) {
	assignCaseText(&step.Name, change.Name)
	assignCaseText(&step.Scenario, change.Scenario)
	assignCaseText(&step.Expected, change.Expected)
}
