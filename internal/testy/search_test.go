package testy

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestSearchCasesReadsTestYList(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v2/cases/" || r.Header.Get("Authorization") != "Token sample" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		want := map[string][]string{"project": {"7"}, "name": {"ReCoVer & copy"}, "ordering": {"id"}, "page": {"2"}, "page_size": {"9"}}
		if got := map[string][]string(r.URL.Query()); !reflect.DeepEqual(got, want) {
			t.Errorf("query parameters = %v, want %v", got, want)
		}
		_, _ = fmt.Fprint(w, `{"links":{"next":"https://example.invalid/next?cursor=internal"},"pages":{"next":3},"results":[{"id":42,"name":"Recover copy","suite":{"id":5,"name":"Recovery"}},{"id":43,"name":"Recover copy 2","suite":{"id":6,"name":"Backup"}}]}`)
	}))
	defer api.Close()

	page, size := 2, 9
	got, err := New(api.URL, "sample").SearchCases(context.Background(), 7, " ReCoVer & copy ", &page, &size)
	if err != nil {
		t.Fatal(err)
	}
	want := []CaseSummary{{ID: 42, Name: "Recover copy", SuiteID: 5}, {ID: 43, Name: "Recover copy 2", SuiteID: 6}}
	if got.NextPage == nil || *got.NextPage != 3 || !reflect.DeepEqual(got.Results, want) {
		t.Fatalf("unexpected result: %+v", got)
	}
}

func TestSearchCasesValidatesArguments(t *testing.T) {
	zero, negative, oversized := 0, -1, 101
	for _, tc := range []struct {
		name           string
		project        int
		query          string
		page, pageSize *int
		message        string
	}{
		{name: "project", query: "backup", message: "project_id must be positive"},
		{name: "query", project: 7, query: " \t ", message: "query must not be empty"},
		{name: "page zero", project: 7, query: "backup", page: &zero, message: "page must be positive"},
		{name: "page negative", project: 7, query: "backup", page: &negative, message: "page must be positive"},
		{name: "page size zero", project: 7, query: "backup", pageSize: &zero, message: "page_size must be between 1 and 100"},
		{name: "page size oversized", project: 7, query: "backup", pageSize: &oversized, message: "page_size must be between 1 and 100"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := New("", "sample").SearchCases(context.Background(), tc.project, tc.query, tc.page, tc.pageSize)
			if err == nil || err.Error() != tc.message {
				t.Fatalf("SearchCases error = %v, want %q", err, tc.message)
			}
		})
	}
}

func TestSearchCasesDefaultsAndReturnsEmptyList(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page") != "1" || r.URL.Query().Get("page_size") != "25" {
			t.Errorf("unexpected defaults: %s", r.URL.RawQuery)
		}
		_, _ = fmt.Fprint(w, `{"pages":{"next":null},"results":[]}`)
	}))
	defer api.Close()

	result, err := New(api.URL, "sample").SearchCases(context.Background(), 7, "unknown", nil, nil)
	if err != nil || result.Results == nil || len(result.Results) != 0 || result.NextPage != nil {
		t.Fatalf("result = %+v, error = %v", result, err)
	}
}

func TestSearchExclusionsRepaginateWithoutChangingAnyLabelSemantics(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("labels") != "7,8" || q.Has("not_labels") || q.Get("project") != "3" {
			t.Errorf("unexpected filter composition: %v", q)
		}
		switch q.Get("page") {
		case "1":
			fmt.Fprint(w, `{"pages":{"next":2},"results":[{"id":1,"suite":{"id":9},"labels":[{"id":10}]},{"id":2,"suite":{"id":9},"labels":[{"id":7}]},{"id":3,"suite":{"id":9},"labels":[{"id":11}]}]}`)
		case "2":
			fmt.Fprint(w, `{"pages":{"next":null},"results":[{"id":4,"suite":{"id":9},"labels":[{"id":8}]}]}`)
		default:
			t.Errorf("unexpected page %s", q.Get("page"))
		}
	}))
	defer api.Close()
	size, page := 1, 1
	client := New(api.URL, "sample")
	filters := CaseFilters{LabelIDs: []int{7, 8}, ExcludeLabelIDs: []int{10, 11}}
	first, err := client.SearchCasesFiltered(context.Background(), 3, "", &page, &size, nil, filters)
	if err != nil || len(first.Results) != 1 || first.Results[0].ID != 2 || first.NextPage == nil || *first.NextPage != 2 {
		t.Fatalf("first=%+v err=%v", first, err)
	}
	page = 2
	second, err := client.SearchCasesFiltered(context.Background(), 3, "", &page, &size, nil, filters)
	if err != nil || len(second.Results) != 1 || second.Results[0].ID != 4 || second.NextPage != nil {
		t.Fatalf("second=%+v err=%v", second, err)
	}
}
