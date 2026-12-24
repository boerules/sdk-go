package boe

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"time"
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
	// RegisterWarnings are plain sentences about a ruleset that registered and
	// that its author should look at. It is nil when there are none. It is a
	// pointer so that two RegisterResult values still compare with ==.
	RegisterWarnings *[]string `json:"registerWarnings,omitempty"`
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
		result.ExecuteURL = client.baseURL + "/execute/" + url.PathEscape(result.ShortCode)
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
	// TargetOutcome is the outcome a path-to-yes ruleset must reach in this
	// call. It replaces the ruleset's targetOutcome.
	TargetOutcome string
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
	TargetOutcome          string `json:"targetOutcome,omitempty"`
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
	// HostedHistory is present for a ruleset that sets historyKeptBy to "boe".
	HostedHistory *HostedHistory `json:"hostedHistory,omitempty"`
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
// A 500, 502, 503, 504 or network failure is retried with the same body. A
// retry after a lost response runs the ruleset again, and the decision log
// records both runs. For a ruleset that sets historyKeptBy to "boe", BOE
// answers the repeated actionId from its record.
func (client *Client) Execute(ctx context.Context, shortCode string, facts any, opts *ExecuteOptions) (*ExecuteResult, error) {
	if shortCode == "" {
		return nil, errors.New("boe: Execute needs a short code")
	}
	if opts == nil {
		opts = &ExecuteOptions{}
	}
	endpointURL := client.baseURL + "/execute/" + url.PathEscape(shortCode)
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
			TargetOutcome:          opts.TargetOutcome,
		},
	}
	var result ExecuteResult
	if err := client.send(ctx, http.MethodPost, endpointURL, body, &result); err != nil {
		return nil, err
	}
	return &result, nil
}

// RulesetVersionRead is the answer to ReadRulesetVersion: one published
// version's authored source, compiled definition and digest.
type RulesetVersionRead struct {
	// RulesetID is the ruleset's UUID.
	RulesetID string `json:"rulesetId"`
	// EngineMode is the mode the ruleset runs on. Empty when BOE holds none.
	EngineMode string `json:"engineMode"`
	// Version is the resolved version text. A read of "live" reports the
	// version that was live.
	Version string `json:"version"`
	// PublishedAt is when this version was published.
	PublishedAt time.Time `json:"publishedAt"`
	// CompiledDefinitionSha256Hex is the digest of the compiled definition.
	// Empty when BOE holds none.
	CompiledDefinitionSha256Hex string `json:"compiledDefinitionSha256Hex"`
	// AuthoredSource is the source as authored, a JSON object.
	AuthoredSource json.RawMessage `json:"authoredSource"`
	// CompiledDefinition is the compiled definition, a JSON object.
	CompiledDefinition json.RawMessage `json:"compiledDefinition"`
	// InputSchema is the input schema, or the JSON text null when absent.
	InputSchema json.RawMessage `json:"inputSchema"`
	// OutputSchema is the output schema, or the JSON text null when absent.
	OutputSchema json.RawMessage `json:"outputSchema"`
}

// ReadRulesetVersion reads the authored source and compiled definition of one
// published version of a ruleset. version is an exact version such as "1.4.0",
// or "live". It is sent as typed; BOE resolves it.
//
// The key must be scoped to the ruleset's project. A 403 and a 404 come back
// as *Error with StatusCode set and an empty Code.
func (client *Client) ReadRulesetVersion(ctx context.Context, rulesetID, version string) (*RulesetVersionRead, error) {
	if rulesetID == "" || version == "" {
		return nil, errors.New("boe: ReadRulesetVersion needs a ruleset id and a version")
	}
	var read RulesetVersionRead
	endpointURL := client.baseURL + "/rulesets/" + url.PathEscape(rulesetID) + "/versions/" + url.PathEscape(version)
	if err := client.send(ctx, http.MethodGet, endpointURL, nil, &read); err != nil {
		return nil, err
	}
	return &read, nil
}
