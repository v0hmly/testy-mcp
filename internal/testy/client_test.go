package testy

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCaseReadsStepsFromTestY(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/api/v2/cases/42/" || r.Header.Get("Authorization") != "Token sample" {
			t.Errorf("unexpected request to %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":42,"name":"Restore","suite":{"id":5,"name":"Root"},"project":7,"is_steps":true,"steps":[{"id":9,"name":"Verify","scenario":"Open record","expected":"Restored","sort_order":2},{"id":8,"name":"Start","scenario":"Restore","expected":"Finished","sort_order":1}]}`))
	}))
	defer api.Close()
	c := New(api.URL, "sample")
	got, err := c.GetCase(context.Background(), 42)
	if err != nil || got.ID != 42 || got.ProjectID != 7 || got.SuiteID != 5 || len(got.Steps) != 2 || got.Steps[0].Name != "Start" {
		t.Fatalf("get case: %+v, %v", got, err)
	}
}

func TestCaseRejectsEmptyUpstreamDetail(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("null"))
	}))
	defer api.Close()
	if _, err := New(api.URL, "sample").GetCase(t.Context(), 42); err == nil {
		t.Fatal("empty upstream data was reported as a case")
	}
}

func TestRedirectAfterWriteIsUnconfirmed(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Error("automatically followed write redirect")
		}
		w.Header().Set("Location", "/written")
		w.WriteHeader(http.StatusSeeOther)
	}))
	defer api.Close()
	err := New(api.URL, "sample").request(t.Context(), http.MethodPost, "results/", nil, struct{}{}, nil)
	if !errors.Is(err, errWriteUnconfirmed) {
		t.Fatalf("expected uncertain write on redirect: %v", err)
	}
}
