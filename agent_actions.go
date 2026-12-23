package boe

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"unicode/utf8"
)

// The values of ActionStatus in an agent action report answer.
const (
	ActionStatusCompleted = "completed"
	ActionStatusCancelled = "cancelled"
)

// CompleteAgentActionOptions is what a completion report may add. A nil
// *CompleteAgentActionOptions adds nothing.
type CompleteAgentActionOptions struct {
	// FinalAmount is what the action cost, 0 or more. Nil leaves finalAmount
	// out of the body, and BOE counts the checked amount. A pointer to 0 sends
	// 0.
	FinalAmount *float64
}

// CompleteAgentActionResult is the answer to CompleteAgentAction.
type CompleteAgentActionResult struct {
	ActionID     string `json:"actionId"`
	ActionStatus string `json:"actionStatus"`
	// FinalAmount is what the action now counts. It is nil for a tool with no
	// amount.
	FinalAmount *float64 `json:"finalAmount"`
	// IsAboveCheckedAmount reports a final amount above the checked one.
	IsAboveCheckedAmount bool `json:"isAboveCheckedAmount"`
	// ActionFinishedAt is BOE's time of the first such report, RFC 3339 in UTC.
	ActionFinishedAt string `json:"actionFinishedAt"`
}

// CancelAgentActionResult is the answer to CancelAgentAction.
type CancelAgentActionResult struct {
	ActionID     string `json:"actionId"`
	ActionStatus string `json:"actionStatus"`
	// ActionFinishedAt is BOE's time of the first such report, RFC 3339 in UTC.
	ActionFinishedAt string `json:"actionFinishedAt"`
}

// HostedHistory is what an execute answer adds for a ruleset that sets
// historyKeptBy to "boe".
type HostedHistory struct {
	// CheckedAt is BOE's time of the check, RFC 3339 in UTC.
	CheckedAt          string `json:"checkedAt"`
	CountedActionCount int    `json:"countedActionCount"`
	// RecordedAction is nil when BOE holds no record of the action, so there is
	// nothing to complete or cancel.
	RecordedAction *RecordedAgentAction `json:"recordedAction"`
}

// RecordedAgentAction is the record BOE holds of the checked action.
type RecordedAgentAction struct {
	// IsRepeat reports that an earlier check had recorded the same actionId.
	IsRepeat bool `json:"isRepeat"`
}

type agentActionReportRequestBody struct {
	ActionID    string   `json:"actionId"`
	FinalAmount *float64 `json:"finalAmount,omitempty"`
}

// CompleteAgentAction reports that an action BOE allowed has run. actionID is
// the id the check sent in facts.action.actionId, and it is sent as typed.
// options may be nil. It is for a ruleset that sets historyKeptBy to "boe".
//
// A 500, 502, 503, 504 or network failure is retried with the same body. BOE
// answers a repeat from its record.
func (client *Client) CompleteAgentAction(ctx context.Context, shortCode, actionID string, options *CompleteAgentActionOptions) (*CompleteAgentActionResult, error) {
	body := agentActionReportRequestBody{ActionID: actionID}
	if options != nil {
		body.FinalAmount = options.FinalAmount
	}
	var result CompleteAgentActionResult
	if err := client.reportAgentAction(ctx, "CompleteAgentAction", shortCode, "complete", body, &result); err != nil {
		return nil, err
	}
	return &result, nil
}

// CancelAgentAction reports that an action BOE allowed never ran, so it stops
// counting. An action nobody reports keeps counting until it leaves the window.
// Retries work as they do for CompleteAgentAction.
func (client *Client) CancelAgentAction(ctx context.Context, shortCode, actionID string) (*CancelAgentActionResult, error) {
	var result CancelAgentActionResult
	body := agentActionReportRequestBody{ActionID: actionID}
	if err := client.reportAgentAction(ctx, "CancelAgentAction", shortCode, "cancel", body, &result); err != nil {
		return nil, err
	}
	return &result, nil
}

func (client *Client) reportAgentAction(
	ctx context.Context,
	methodName string,
	shortCode string,
	reportRoute string,
	body agentActionReportRequestBody,
	decodedResponse any,
) error {
	if shortCode == "" || body.ActionID == "" {
		return errors.New("boe: " + methodName + " needs a short code and an action id")
	}
	// The JSON encoder replaces invalid UTF-8, which would change the id.
	if !utf8.ValidString(body.ActionID) {
		return errors.New("boe: " + methodName + " needs an action id that is valid UTF-8")
	}
	endpointURL := client.baseURL + "/agent-actions/" + url.PathEscape(shortCode) + "/" + reportRoute
	return client.send(ctx, http.MethodPost, endpointURL, body, decodedResponse)
}
