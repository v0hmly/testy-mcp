package testy

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Each key identifies one CI event for one test and authenticated user.
type BulkResultItem struct {
	IdempotencyKey string `json:"idempotency_key" jsonschema:"Stable CI event ID. Reuse this key and payload for retries of this test."`
	SubmitResultInput
}

type BulkResultsInput struct {
	Items []BulkResultItem `json:"items" jsonschema:"1 to 100 result submissions, processed independently in order"`
}

type BulkItemOutcome struct {
	Key      string `json:"idempotency_key"`
	TestID   int    `json:"test_id"`
	State    string `json:"state"`
	ResultID int    `json:"result_id,omitempty"`
	Message  string `json:"message,omitempty"`
}

type BulkResults struct {
	Complete bool              `json:"complete"`
	Items    []BulkItemOutcome `json:"items"`
}

func (c *Client) SubmitTestResultsBulk(ctx context.Context, dir string, in BulkResultsInput) (BulkResults, error) {
	if len(in.Items) == 0 || len(in.Items) > 100 {
		return BulkResults{}, errors.New("items must contain between 1 and 100 submissions")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return BulkResults{}, fmt.Errorf("cannot open CI receipt directory: %w", err)
	}
	var me struct{ ID int }
	if err := c.request(ctx, http.MethodGet, "users/me/", nil, nil, &me); err != nil {
		return BulkResults{}, err
	}
	if me.ID <= 0 {
		return BulkResults{}, errors.New("invalid TestY current user")
	}
	report := BulkResults{Complete: true, Items: make([]BulkItemOutcome, 0, len(in.Items))}
	for _, item := range in.Items {
		out := BulkItemOutcome{Key: item.IdempotencyKey, TestID: item.TestID}
		state, id, err := c.submitBulkItem(ctx, dir, me.ID, item)
		out.State, out.ResultID = state, id
		if err != nil {
			out.Message = err.Error()
			report.Complete = false
		}
		report.Items = append(report.Items, out)
	}
	return report, nil
}

func (c *Client) submitBulkItem(ctx context.Context, dir string, userID int, item BulkResultItem) (string, int, error) {
	if strings.TrimSpace(item.IdempotencyKey) == "" || len(item.IdempotencyKey) > 256 {
		return "failed", 0, errors.New("idempotency_key must contain 1 to 256 bytes and must not be blank")
	}
	test, err := c.execution(ctx, item.TestID)
	if err != nil {
		return "failed", 0, err
	}
	payload, err := resultFingerprint(item.SubmitResultInput)
	if err != nil {
		return "failed", 0, err
	}
	key := fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%d/%d/%s", userID, test.ID, item.IdempotencyKey))))
	prefix := "[testy-mcp:" + key + ":"
	marker := prefix + payload + "]"
	saved, err := c.findBulkResult(ctx, test, userID, prefix, marker)
	if err != nil {
		return "failed", 0, err
	}
	if saved != 0 {
		return "already_submitted", saved, nil
	}

	// TestY has no atomic idempotency key. Persist the claim before sending
	// the POST so another process cannot repeat an unresolved write.
	filename := filepath.Join(dir, fmt.Sprintf("%x", sha256.Sum256([]byte(c.baseURL+"\n"+key))))
	err = reserveResult(filename, payload)
	if errors.Is(err, os.ErrExist) {
		previous, readErr := os.ReadFile(filename)
		if readErr == nil && len(previous) != 0 && string(previous) != payload {
			return "failed", 0, errors.New("idempotency_key already reserved for a different payload")
		}
		return "unconfirmed", 0, errors.New("a submission with this key is pending; inspect the timeline or retry the same key to reconcile")
	}
	if err != nil {
		return "failed", 0, fmt.Errorf("cannot reserve CI result: %w", err)
	}
	input := item.SubmitResultInput
	if input.Comment != "" {
		input.Comment += "\n\n"
	}
	input.Comment += marker
	result, err := c.SubmitTestResult(ctx, input)
	if err == nil {
		return "submitted", result.ID, nil
	}
	if errors.Is(err, errWriteUnconfirmed) {
		return "unconfirmed", 0, err
	}
	// A definitive rejection is safe to retry, including with corrected data.
	if removeErr := os.Remove(filename); removeErr != nil {
		return "failed", 0, fmt.Errorf("%w; could not release CI receipt: %v", err, removeErr)
	}
	return "failed", 0, err
}

// Canonicalize object keys in arbitrary custom attributes without converting
// integers through float64 when comparing repeated CI payloads.
func resultFingerprint(in SubmitResultInput) (string, error) {
	data, err := json.Marshal(in)
	if err != nil {
		return "", err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var value any
	if err := dec.Decode(&value); err != nil {
		return "", err
	}
	canonical, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", sha256.Sum256(canonical)), nil
}

func reserveResult(filename, payload string) (err error) {
	f, err := os.OpenFile(filename, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	// No request is sent if we cannot persist this claim.
	defer func() {
		if err != nil {
			_ = os.Remove(filename)
		}
	}()
	defer f.Close()
	if _, err := f.WriteString(payload); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	dir, err := os.Open(filepath.Dir(filename))
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}

func (c *Client) findBulkResult(ctx context.Context, test PlanTest, userID int, prefix, marker string) (int, error) {
	params := url.Values{"type": {"result"}, "page_size": {"100"}, "ordering": {"created_at"}}
	path := "tests/" + strconv.Itoa(test.ID) + "/results-union/"
	for page := 1; ; page++ {
		params.Set("page", strconv.Itoa(page))
		var results upstreamPage[struct {
			ID, Test, Project, User int
			Comment                 string
		}]
		if err := c.request(ctx, http.MethodGet, path, params, nil, &results); err != nil {
			return 0, err
		}
		if results.Results == nil {
			return 0, errors.New("invalid TestY result list")
		}
		for _, r := range results.Results {
			if r.ID <= 0 || r.Test != test.ID || r.Project != test.Project {
				return 0, errors.New("unexpected test or project in TestY result list")
			}
			last := r.Comment[strings.LastIndex(r.Comment, "\n")+1:]
			if r.User != userID || !strings.HasPrefix(last, prefix) {
				continue
			}
			if last != marker {
				return 0, errors.New("idempotency_key already used for a different result payload")
			}
			return r.ID, nil
		}
		if results.Pages.Next == nil {
			return 0, nil
		}
		if *results.Pages.Next != page+1 {
			return 0, errors.New("invalid TestY result pagination")
		}
	}
}
