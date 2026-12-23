package boe

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Error is a BOE answer the client cannot return as a result: a non 2xx
// status, or a 2xx whose body is empty or invalid JSON. Read it with
// errors.As. Match a known refusal with errors.Is and one of the Err values.
//
// A call that got no answer at all, such as a refused connection or a
// canceled context, returns the transport error wrapped with the method and
// URL. errors.Is matches it against context.Canceled and
// context.DeadlineExceeded.
type Error struct {
	// StatusCode is the HTTP status BOE answered.
	StatusCode int
	// Code is the machine readable refusal code: the body's code, then an
	// error value that is itself a code, then executionRefusalReason. It is
	// empty when the body carries none.
	Code string
	// Message is the sentence BOE answered in error, or in message for an API
	// Gateway fault.
	Message string
	// RequestID is the id a register 500 carries. Hand it to support.
	RequestID string
	// ValidationErrors lists the validation failures of an execute or agent
	// action report 400.
	ValidationErrors []FactValidationIssue
	// SchemaError is the compiler message of an execute 400 whose stored
	// input schema does not compile.
	SchemaError string
	// Endpoint is the URL the call went to.
	Endpoint string
	// Body is the response body exactly as BOE sent it.
	Body []byte

	invalidResponse bool
}

// FactValidationIssue is one input schema failure on execute.
type FactValidationIssue struct {
	InstancePath string `json:"instancePath"`
	SchemaPath   string `json:"schemaPath"`
	Keyword      string `json:"keyword"`
	Message      string `json:"message"`
}

// Error formats the status, the code when present, and BOE's sentence.
func (apiErr *Error) Error() string {
	var text strings.Builder
	fmt.Fprintf(&text, "boe: %d", apiErr.StatusCode)
	if apiErr.Code != "" {
		fmt.Fprintf(&text, " %s", apiErr.Code)
	}
	if apiErr.Message != "" {
		fmt.Fprintf(&text, ": %s", apiErr.Message)
	}
	return text.String()
}

// Is matches the Err value for this refusal, so errors.Is(err,
// boe.ErrRulesetNotLiveInEnvironment) reads the code.
func (apiErr *Error) Is(target error) bool {
	switch target {
	case ErrInvalidResponse:
		return apiErr.invalidResponse
	case ErrFactValidation:
		return len(apiErr.ValidationErrors) > 0
	}
	if apiErr.Code == "" {
		return false
	}
	return errorByCode[apiErr.Code] == target
}

// The refusals BOE names with a code, plus two the client classifies itself.
var (
	// ErrProductionKeyCannotRegister is register 403
	// production_environment_key_cannot_register. A key bound to a Production
	// environment executes and cannot register.
	ErrProductionKeyCannotRegister = errors.New("boe: production_environment_key_cannot_register")
	// ErrRulesetNotLiveInEnvironment is execute 404
	// ruleset_not_live_in_environment. No version is live in the key's
	// environment.
	ErrRulesetNotLiveInEnvironment = errors.New("boe: ruleset_not_live_in_environment")
	// ErrRulesetEngineModeMismatch is register 409 RULESET_ENGINE_MODE_MISMATCH.
	// The ruleset already holds another engine mode.
	ErrRulesetEngineModeMismatch = errors.New("boe: RULESET_ENGINE_MODE_MISMATCH")
	// ErrRulesetArchived is register 409 and execute 410 ruleset_archived.
	ErrRulesetArchived = errors.New("boe: ruleset_archived")
	// ErrSubscriptionLapsed is execute and batch submit 429 subscription_lapsed.
	ErrSubscriptionLapsed = errors.New("boe: subscription_lapsed")
	// ErrSubscriptionMissing is execute and batch submit 429 subscription_missing.
	ErrSubscriptionMissing = errors.New("boe: subscription_missing")
	// ErrFactValidation is an execute 400 whose facts fail the input schema.
	// The *Error carries ValidationErrors.
	ErrFactValidation = errors.New("boe: facts fail the ruleset input schema")
	// ErrInvalidResponse is a 2xx whose body is empty or not valid JSON. The
	// call may have taken effect, so the client does not retry it.
	ErrInvalidResponse = errors.New("boe: invalid response body")
	// ErrRulesetRecordsNoAgentActions is report 400 ruleset_records_no_agent_actions.
	// The ruleset runs another engine mode.
	ErrRulesetRecordsNoAgentActions = errors.New("boe: ruleset_records_no_agent_actions")
	// ErrHistoryKeptByCaller is report 400 history_kept_by_caller.
	// The ruleset leaves the history with the caller.
	ErrHistoryKeptByCaller = errors.New("boe: history_kept_by_caller")
	// ErrHostedHistoryDoesNotFitRuleset is execute 400 hosted_history_does_not_fit_ruleset.
	// The history holds a tool or a currency this version cannot count.
	ErrHostedHistoryDoesNotFitRuleset = errors.New("boe: hosted_history_does_not_fit_ruleset")
	// ErrActionNotFound is report 404 action_not_found.
	// BOE holds no record of the actionId.
	ErrActionNotFound = errors.New("boe: action_not_found")
	// ErrActionAlreadyCompleted is execute and report 409 action_already_completed.
	// The action was already completed.
	ErrActionAlreadyCompleted = errors.New("boe: action_already_completed")
	// ErrActionAlreadyCancelled is execute 409 action_already_cancelled.
	// The action was already cancelled.
	ErrActionAlreadyCancelled = errors.New("boe: action_already_cancelled")
	// ErrActionIDReused is execute 409 action_id_reused.
	// The actionId names a different action.
	ErrActionIDReused = errors.New("boe: action_id_reused")
	// ErrActionIDExpired is execute 409 action_id_expired.
	// The record of the actionId has expired.
	ErrActionIDExpired = errors.New("boe: action_id_expired")
	// ErrHostedHistoryAboveActionCap is execute 422 hosted_history_above_action_cap.
	// The agent has too many counted actions.
	ErrHostedHistoryAboveActionCap = errors.New("boe: hosted_history_above_action_cap")
	// ErrHostedHistoryBusy is execute and report 503 hosted_history_busy.
	// Other actions of the agent kept changing its history.
	ErrHostedHistoryBusy = errors.New("boe: hosted_history_busy")
	// ErrHostedHistoryUnavailable is execute and report 503 hosted_history_unavailable.
	// The history could not be read or written.
	ErrHostedHistoryUnavailable = errors.New("boe: hosted_history_unavailable")
	// ErrAgentActionReportOutcomeUnknown is report 503 agent_action_report_outcome_unknown.
	// The report may have landed.
	ErrAgentActionReportOutcomeUnknown = errors.New("boe: agent_action_report_outcome_unknown")
)

var errorByCode = map[string]error{
	"production_environment_key_cannot_register": ErrProductionKeyCannotRegister,
	"ruleset_not_live_in_environment":            ErrRulesetNotLiveInEnvironment,
	"RULESET_ENGINE_MODE_MISMATCH":               ErrRulesetEngineModeMismatch,
	"ruleset_archived":                           ErrRulesetArchived,
	"subscription_lapsed":                        ErrSubscriptionLapsed,
	"subscription_missing":                       ErrSubscriptionMissing,
	"ruleset_records_no_agent_actions":           ErrRulesetRecordsNoAgentActions,
	"history_kept_by_caller":                     ErrHistoryKeptByCaller,
	"hosted_history_does_not_fit_ruleset":        ErrHostedHistoryDoesNotFitRuleset,
	"action_not_found":                           ErrActionNotFound,
	"action_already_completed":                   ErrActionAlreadyCompleted,
	"action_already_cancelled":                   ErrActionAlreadyCancelled,
	"action_id_reused":                           ErrActionIDReused,
	"action_id_expired":                          ErrActionIDExpired,
	"hosted_history_above_action_cap":            ErrHostedHistoryAboveActionCap,
	"hosted_history_busy":                        ErrHostedHistoryBusy,
	"hosted_history_unavailable":                 ErrHostedHistoryUnavailable,
	"agent_action_report_outcome_unknown":        ErrAgentActionReportOutcomeUnknown,
}

// errorValuesThatAreCodes are error values BOE sends as the code itself.
var errorValuesThatAreCodes = map[string]bool{"ruleset_archived": true}

// refusalBody is every member a BOE refusal body may carry.
type refusalBody struct {
	Error                  json.RawMessage       `json:"error"`
	Message                string                `json:"message"`
	Code                   string                `json:"code"`
	ExecutionRefusalReason string                `json:"executionRefusalReason"`
	RequestID              string                `json:"requestId"`
	ValidationErrors       []FactValidationIssue `json:"validationErrors"`
	SchemaError            string                `json:"schemaError"`
}

// errorFromResponse builds the *Error for a non 2xx answer. The code is read
// in the wire protocol's order: code, then an error value that is a known
// code, then executionRefusalReason.
func errorFromResponse(statusCode int, endpointURL string, responseBody []byte, duringExecute bool) *Error {
	apiErr := &Error{
		StatusCode: statusCode,
		Endpoint:   endpointURL,
		Body:       responseBody,
	}
	var body refusalBody
	if json.Unmarshal(responseBody, &body) != nil {
		apiErr.Message = fmt.Sprintf("BOE answered HTTP %d with a body that is not JSON", statusCode)
		return apiErr
	}
	var errorSentence string
	_ = json.Unmarshal(body.Error, &errorSentence)
	switch {
	case errorSentence != "":
		apiErr.Message = errorSentence
	case body.Message != "":
		apiErr.Message = body.Message
	default:
		apiErr.Message = fmt.Sprintf("BOE answered HTTP %d", statusCode)
	}
	switch {
	case body.Code != "":
		apiErr.Code = body.Code
	case errorValuesThatAreCodes[errorSentence]:
		apiErr.Code = errorSentence
	case body.ExecutionRefusalReason != "":
		apiErr.Code = body.ExecutionRefusalReason
	}
	apiErr.RequestID = body.RequestID
	if duringExecute && statusCode == 400 {
		apiErr.ValidationErrors = body.ValidationErrors
		apiErr.SchemaError = body.SchemaError
	}
	return apiErr
}
