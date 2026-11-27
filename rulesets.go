package boe

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
)

// RegisterResult is the answer to Register.
type RegisterResult struct {
	// RulesetID is the ruleset's UUID.
	RulesetID string `json:"rulesetId"`
	// ShortCode is the code Execute takes. It stays the same across versions.
	ShortCode string `json:"shortCode"`
	// EngineMode is the mode the ruleset runs on.
	EngineMode string `json:"engineMode"`
	// Version is the version now published, or the version that already held
	// this exact content.
	Version string `json:"version"`
	// Created is true only when this call created the ruleset.
	Created bool `json:"created"`
	// ExecuteURL is the absolute URL that executes this ruleset.
	ExecuteURL string `json:"executeUrl"`
}

// Register registers a ruleset, or publishes a new version of one already
// registered. ruleset is the request body: any value that encodes to a JSON
// object with id and mode, such as a map, a struct or a json.RawMessage. BOE
// computes the version.
//
// A register that repeats the latest content publishes nothing and answers
// that version, so Register is safe to retry.
func (client *Client) Register(ctx context.Context, ruleset any) (*RegisterResult, error) {
	if ruleset == nil {
		return nil, errors.New("boe: Register needs a ruleset with id and mode")
	}
	var result RegisterResult
	if err := client.send(ctx, http.MethodPost, client.baseURL+"/register", ruleset, &result); err != nil {
		return nil, err
	}
	// A register Lambda deployed before #1114 answers no executeUrl.
	if result.ExecuteURL == "" && result.ShortCode != "" {
		result.ExecuteURL = client.executeBaseURL + "/execute/" + url.PathEscape(result.ShortCode)
	}
	return &result, nil
}

// ExecuteOptions are the optional settings of one Execute call. A nil
// *ExecuteOptions sends none of them.
type ExecuteOptions struct {
	// Version pins a published version. Empty runs the version live in the
	// API key's environment.
	Version string
	// Lineage adds the lineage envelope to the result.
	Lineage bool
	// ArchiveExecutionResult stores the full result with the decision log row.
	ArchiveExecutionResult bool
	// Runtime selects the engine lane for this call.
	Runtime string
	// CorrelationID is a caller id carried into lineage.
	CorrelationID string
	// ParentExecutionID links this run to an earlier ExecutionID in lineage.
	ParentExecutionID string
	// RuleID makes a pricing ruleset calculate one rule.
	RuleID string
	// Scenario makes a pricing ruleset calculate under one named scenario.
	Scenario string
}

// executeRequestOptions is the execute body's options object in wire names.
// Unset fields are omitted, so no options sends {}.
type executeRequestOptions struct {
	Lineage                bool   `json:"lineage,omitempty"`
	ArchiveExecutionResult bool   `json:"archiveExecutionResult,omitempty"`
	Runtime                string `json:"runtime,omitempty"`
	CorrelationID          string `json:"correlationId,omitempty"`
	ParentExecutionID      string `json:"parentExecutionId,omitempty"`
	RuleID                 string `json:"ruleId,omitempty"`
	Scenario               string `json:"scenario,omitempty"`
}

type executeRequestBody struct {
	Facts   any                   `json:"facts"`
	Options executeRequestOptions `json:"options"`
}

// ExecuteResult is the answer to Execute.
type ExecuteResult struct {
	// ExecutionID is the dispatcher's id for this run. The decision log and
	// lineage carry it.
	ExecutionID string `json:"executionId"`
	// Ruleset is the ruleset name.
	Ruleset string `json:"ruleset"`
	// EngineMode is the mode that ran.
	EngineMode string `json:"engineMode"`
	// ShortCode is the short code that ran.
	ShortCode string `json:"shortCode"`
	// Version is the version that ran.
	Version string `json:"version"`
	// Result is the engine result as BOE sent it. Its shape is per mode.
	// Decode it with DecodeResult.
	Result json.RawMessage `json:"result"`
	// ExecutionTimeMs is the engine's own run time in milliseconds.
	ExecutionTimeMs float64 `json:"executionTimeMs"`
	// TotalTimeMs is the dispatcher's whole run time in milliseconds.
	TotalTimeMs float64 `json:"totalTimeMs"`
	// Lineage is the lineage envelope. It is present when
	// ExecuteOptions.Lineage is true.
	Lineage json.RawMessage `json:"lineage,omitempty"`
}

// DecodeResult decodes Result into target, a pointer to a struct or map that
// matches the engine mode's result.
func (result *ExecuteResult) DecodeResult(target any) error {
	return json.Unmarshal(result.Result, target)
}

// Execute runs the ruleset with this short code against facts. facts is any
// value that encodes to a JSON object keyed by fact type, such as
// map[string]any{"Applicant": []any{map[string]any{"income": 72000}}}. opts
// may be nil.
//
// A 5xx or network failure is retried. A retry after a lost response runs the
// ruleset again, and the decision log records both runs.
func (client *Client) Execute(ctx context.Context, shortCode string, facts any, opts *ExecuteOptions) (*ExecuteResult, error) {
	if shortCode == "" {
		return nil, errors.New("boe: Execute needs a short code")
	}
	if opts == nil {
		opts = &ExecuteOptions{}
	}
	endpointURL := client.executeBaseURL + "/execute/" + url.PathEscape(shortCode)
	if opts.Version != "" {
		endpointURL += "?" + url.Values{"version": {opts.Version}}.Encode()
	}
	body := executeRequestBody{
		Facts: facts,
		Options: executeRequestOptions{
			Lineage:                opts.Lineage,
			ArchiveExecutionResult: opts.ArchiveExecutionResult,
			Runtime:                opts.Runtime,
			CorrelationID:          opts.CorrelationID,
			ParentExecutionID:      opts.ParentExecutionID,
			RuleID:                 opts.RuleID,
			Scenario:               opts.Scenario,
		},
	}
	var result ExecuteResult
	if err := client.send(ctx, http.MethodPost, endpointURL, body, &result); err != nil {
		return nil, err
	}
	return &result, nil
}
