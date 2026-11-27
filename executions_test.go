package boe

import (
	"context"
	"errors"
	"net/url"
	"testing"
	"time"
)

const executionEntryBody = `{"executionId":"3b2f9c1e-7d4a-4e8b-9a6c-0f1e2d3c4b5a","createdAt":"2026-11-25T10:00:00.123Z","rulesetId":"r-uuid","rulesetShortCode":"k7x2m9","rulesetName":"credit-score","rulesetDisplayName":"Credit score","rulesetVersionId":"v-uuid","rulesetVersion":"1.0.0","engineMode":"scoring","apiKeyId":null,"totalDispatchDurationMs":18.62,"executionSucceeded":true,"executionFailureReason":null,"executionResultFragment":{"totalScore":72},"scoringOutputBounds":{"min":0,"max":100},"lineageRequested":true,"lineageAvailable":true,"executionResultRequested":false,"executionResultAvailable":false}`

func TestListExecutionsSendsEveryFilter(t *testing.T) {
	fake := newFakeBOE(t, cannedAnswer{200, `{"executions":[` + executionEntryBody + `],"nextPageCursor":"cursor-2"}`})
	client := newTestClient(t, fake)
	newYork := time.FixedZone("EST", -5*3600)
	page, err := client.ListExecutions(context.Background(), &ListExecutionsOptions{
		RulesetID:    "r-uuid",
		EngineModes:  []string{"scoring", "pricing"},
		CreatedFrom:  time.Date(2026, 11, 25, 5, 0, 0, 0, newYork),
		CreatedUntil: time.Date(2026, 11, 26, 0, 0, 0, 500_000_000, time.UTC),
		SearchText:   "credit",
		Limit:        25,
		PageCursor:   "cursor-1",
	})
	if err != nil {
		t.Fatalf("ListExecutions: %v", err)
	}
	request := fake.onlyRequest(t)
	if request.Method != "GET" || request.Path != "/v1/executions" || len(request.Body) != 0 {
		t.Errorf("request = %s %s", request.Method, request.Path)
	}
	assertWireHeaders(t, request)
	query, _ := url.ParseQuery(request.RawQuery)
	want := url.Values{
		"rulesetId":    {"r-uuid"},
		"engineMode":   {"scoring", "pricing"},
		"createdFrom":  {"2026-11-25T10:00:00.000Z"},
		"createdUntil": {"2026-11-26T00:00:00.500Z"},
		"searchText":   {"credit"},
		"limit":        {"25"},
		"pageCursor":   {"cursor-1"},
	}
	if query.Encode() != want.Encode() {
		t.Errorf("query = %s, want %s", query.Encode(), want.Encode())
	}
	if page.NextPageCursor != "cursor-2" || len(page.Executions) != 1 || page.Executions[0].RulesetName != "credit-score" {
		t.Errorf("page = %+v", page)
	}
}

func TestListExecutionsWithoutOptionsSendsNoQuery(t *testing.T) {
	fake := newFakeBOE(t, cannedAnswer{200, `{"executions":[],"nextPageCursor":null}`})
	client := newTestClient(t, fake)
	page, err := client.ListExecutions(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if q := fake.onlyRequest(t).RawQuery; q != "" {
		t.Errorf("query = %q", q)
	}
	if page.NextPageCursor != "" || len(page.Executions) != 0 {
		t.Errorf("page = %+v, want an empty last page", page)
	}
}

func TestGetExecution(t *testing.T) {
	fake := newFakeBOE(t, cannedAnswer{200, executionEntryBody})
	client := newTestClient(t, fake)
	entry, err := client.GetExecution(context.Background(), "3b2f9c1e-7d4a-4e8b-9a6c-0f1e2d3c4b5a")
	if err != nil {
		t.Fatalf("GetExecution: %v", err)
	}
	request := fake.onlyRequest(t)
	if request.Method != "GET" || request.Path != "/v1/executions/3b2f9c1e-7d4a-4e8b-9a6c-0f1e2d3c4b5a" {
		t.Errorf("request = %s %s", request.Method, request.Path)
	}
	assertWireHeaders(t, request)
	if entry.ExecutionID != "3b2f9c1e-7d4a-4e8b-9a6c-0f1e2d3c4b5a" || entry.RulesetDisplayName != "Credit score" ||
		entry.RulesetVersion != "1.0.0" || entry.APIKeyID != "" || entry.ExecutionFailureReason != "" ||
		entry.TotalDispatchDurationMs != 18.62 || !entry.ExecutionSucceeded || !entry.LineageAvailable ||
		entry.ExecutionResultAvailable || string(entry.ExecutionResultFragment) != `{"totalScore":72}` {
		t.Errorf("entry = %+v", entry)
	}
	if entry.ScoringOutputBounds == nil || *entry.ScoringOutputBounds != (ScoringOutputBounds{Min: 0, Max: 100}) {
		t.Errorf("ScoringOutputBounds = %+v", entry.ScoringOutputBounds)
	}
}

func TestGetExecutionNotFound(t *testing.T) {
	fake := newFakeBOE(t, cannedAnswer{404, `{"error":"Execution not found."}`})
	client := newTestClient(t, fake)
	_, err := client.GetExecution(context.Background(), "missing")
	var apiErr *Error
	if !errors.As(err, &apiErr) || apiErr.StatusCode != 404 || apiErr.Message != "Execution not found." || apiErr.Code != "" {
		t.Fatalf("err = %#v", err)
	}
}
