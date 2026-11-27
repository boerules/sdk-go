package boe

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// javascriptISOInstantLayout is the instant form BOE parses for createdFrom
// and createdUntil: UTC with milliseconds, as JavaScript toISOString writes.
const javascriptISOInstantLayout = "2006-01-02T15:04:05.000Z"

// ScoringOutputBounds is the inclusive range a scoring ruleset clamps
// totalScore to.
type ScoringOutputBounds struct {
	Min float64 `json:"min"`
	Max float64 `json:"max"`
}

// ExecutionLogEntry is one row of the decision log. String fields BOE answers
// as null read as empty.
type ExecutionLogEntry struct {
	ExecutionID      string `json:"executionId"`
	CreatedAt        string `json:"createdAt"`
	RulesetID        string `json:"rulesetId"`
	RulesetShortCode string `json:"rulesetShortCode"`
	RulesetName      string `json:"rulesetName"`
	// RulesetDisplayName is the name the console shows for the ruleset.
	RulesetDisplayName string `json:"rulesetDisplayName"`
	RulesetVersionID   string `json:"rulesetVersionId"`
	// RulesetVersion is the version that ran, such as "1.0.0".
	RulesetVersion          string  `json:"rulesetVersion"`
	EngineMode              string  `json:"engineMode"`
	APIKeyID                string  `json:"apiKeyId"`
	TotalDispatchDurationMs float64 `json:"totalDispatchDurationMs"`
	ExecutionSucceeded      bool    `json:"executionSucceeded"`
	ExecutionFailureReason  string  `json:"executionFailureReason"`
	// ExecutionResultFragment is the stored summary of the result, or null.
	ExecutionResultFragment json.RawMessage `json:"executionResultFragment"`
	// ScoringOutputBounds is nil for modes other than scoring and for
	// rulesets that declare no bounds.
	ScoringOutputBounds      *ScoringOutputBounds `json:"scoringOutputBounds"`
	LineageRequested         bool                 `json:"lineageRequested"`
	LineageAvailable         bool                 `json:"lineageAvailable"`
	ExecutionResultRequested bool                 `json:"executionResultRequested"`
	ExecutionResultAvailable bool                 `json:"executionResultAvailable"`
}

// ListExecutionsOptions filters ListExecutions. Zero fields are not sent. A
// nil *ListExecutionsOptions sends none.
type ListExecutionsOptions struct {
	RulesetID string
	// EngineModes matches any of the modes listed.
	EngineModes []string
	// CreatedFrom is inclusive.
	CreatedFrom time.Time
	// CreatedUntil is exclusive.
	CreatedUntil time.Time
	// SearchText matches an execution id or a prefix of 8 or more hex digits,
	// a ruleset id, a short code, or text inside the ruleset name.
	SearchText string
	Limit      int
	// PageCursor is the NextPageCursor of the page before.
	PageCursor string
}

// ExecutionsPage is one page of the decision log, newest first.
type ExecutionsPage struct {
	Executions []ExecutionLogEntry `json:"executions"`
	// NextPageCursor is empty on the last page.
	NextPageCursor string `json:"nextPageCursor"`
}

// ListExecutions reads one page of the decision log. Pass NextPageCursor as
// PageCursor to read the next page. opts may be nil.
func (client *Client) ListExecutions(ctx context.Context, opts *ListExecutionsOptions) (*ExecutionsPage, error) {
	endpointURL := client.baseURL + "/executions"
	if opts != nil {
		query := url.Values{}
		if opts.RulesetID != "" {
			query.Set("rulesetId", opts.RulesetID)
		}
		for _, engineMode := range opts.EngineModes {
			query.Add("engineMode", engineMode)
		}
		if !opts.CreatedFrom.IsZero() {
			query.Set("createdFrom", opts.CreatedFrom.UTC().Format(javascriptISOInstantLayout))
		}
		if !opts.CreatedUntil.IsZero() {
			query.Set("createdUntil", opts.CreatedUntil.UTC().Format(javascriptISOInstantLayout))
		}
		if opts.SearchText != "" {
			query.Set("searchText", opts.SearchText)
		}
		if opts.Limit != 0 {
			query.Set("limit", strconv.Itoa(opts.Limit))
		}
		if opts.PageCursor != "" {
			query.Set("pageCursor", opts.PageCursor)
		}
		if encoded := query.Encode(); encoded != "" {
			endpointURL += "?" + encoded
		}
	}
	var page ExecutionsPage
	if err := client.send(ctx, http.MethodGet, endpointURL, nil, &page); err != nil {
		return nil, err
	}
	return &page, nil
}

// GetExecution reads one decision log row by its execution id.
func (client *Client) GetExecution(ctx context.Context, executionID string) (*ExecutionLogEntry, error) {
	if executionID == "" {
		return nil, errors.New("boe: GetExecution needs an execution id")
	}
	var entry ExecutionLogEntry
	if err := client.send(ctx, http.MethodGet, client.baseURL+"/executions/"+url.PathEscape(executionID), nil, &entry); err != nil {
		return nil, err
	}
	return &entry, nil
}
