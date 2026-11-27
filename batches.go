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

// DefaultBatchPollInterval is the wait between status reads in PollBatch.
const DefaultBatchPollInterval = 2 * time.Second

// BatchSubmitItem is one item of a batch: the facts one execution runs on.
type BatchSubmitItem struct {
	Facts any `json:"facts"`
}

type batchSubmitRequestBody struct {
	Items   []BatchSubmitItem `json:"items"`
	Options map[string]any    `json:"options,omitempty"`
}

// BatchSubmitResult is the answer to SubmitBatch. The items run later.
type BatchSubmitResult struct {
	BatchCode        string `json:"batchCode"`
	BatchID          string `json:"batchId"`
	RulesetShortCode string `json:"rulesetShortCode"`
	EngineMode       string `json:"engineMode"`
	Version          string `json:"version"`
	TotalItems       int    `json:"totalItems"`
	// Status is "pending" on submit.
	Status string `json:"status"`
}

// The batch statuses. A batch is finished once its status is
// BatchStatusCompleted, BatchStatusPartial or BatchStatusFailed.
const (
	BatchStatusPending    = "pending"
	BatchStatusProcessing = "processing"
	BatchStatusCompleted  = "completed"
	BatchStatusPartial    = "partial"
	BatchStatusFailed     = "failed"
)

// BatchStatus is a batch's progress.
type BatchStatus struct {
	BatchCode string `json:"batchCode"`
	// Status is one of the BatchStatus constants.
	Status           string  `json:"status"`
	TotalItems       int     `json:"totalItems"`
	CompletedCount   int     `json:"completedCount"`
	ErrorCount       int     `json:"errorCount"`
	Progress         float64 `json:"progress"`
	EngineMode       string  `json:"engineMode"`
	Version          string  `json:"version"`
	RulesetShortCode string  `json:"rulesetShortCode"`
	// CreatedAt, StartedAt and CompletedAt are ISO 8601 instants. StartedAt
	// and CompletedAt are empty until the batch reaches that step.
	CreatedAt   string `json:"createdAt"`
	StartedAt   string `json:"startedAt"`
	CompletedAt string `json:"completedAt"`
}

// Finished reports a batch whose status is completed, partial or failed.
func (status *BatchStatus) Finished() bool {
	switch status.Status {
	case BatchStatusCompleted, BatchStatusPartial, BatchStatusFailed:
		return true
	}
	return false
}

// The batch item statuses.
const (
	BatchItemStatusQueued     = "queued"
	BatchItemStatusProcessing = "processing"
	BatchItemStatusCompleted  = "completed"
	BatchItemStatusError      = "error"
)

// BatchItem is one item's outcome.
type BatchItem struct {
	Position int `json:"position"`
	// Status is one of the BatchItemStatus constants.
	Status string `json:"status"`
	// Result is the engine result as BOE sent it, or null until the item
	// completes.
	Result       json.RawMessage `json:"result"`
	ErrorMessage string          `json:"errorMessage"`
	// ExecutionMs is nil until the item runs.
	ExecutionMs *float64 `json:"executionMs"`
	ExecutionID string   `json:"executionId"`
	CompletedAt string   `json:"completedAt"`
}

// BatchItemsPagination is the page a BatchItems answer covers.
type BatchItemsPagination struct {
	Offset int `json:"offset"`
	Limit  int `json:"limit"`
	Total  int `json:"total"`
}

// BatchItems is one page of a batch's items.
type BatchItems struct {
	BatchCode  string               `json:"batchCode"`
	Items      []BatchItem          `json:"items"`
	Pagination BatchItemsPagination `json:"pagination"`
}

// BatchItemsOptions filters GetBatchItems. Zero fields are not sent, so BOE
// applies its defaults. A nil *BatchItemsOptions sends none.
type BatchItemsOptions struct {
	Offset int
	Limit  int
	// Status is one of the BatchItemStatus constants.
	Status string
}

// SubmitBatch queues one execution per item against the ruleset with this
// short code, and answers once the batch is stored. options is the batch's
// options object, sent as given. It may be nil.
func (client *Client) SubmitBatch(ctx context.Context, shortCode string, items []BatchSubmitItem, options map[string]any) (*BatchSubmitResult, error) {
	if shortCode == "" {
		return nil, errors.New("boe: SubmitBatch needs a short code")
	}
	if len(items) == 0 {
		return nil, errors.New("boe: SubmitBatch needs at least one item")
	}
	endpointURL := client.executeBaseURL + "/execute-batch/" + url.PathEscape(shortCode)
	var result BatchSubmitResult
	if err := client.send(ctx, http.MethodPost, endpointURL, batchSubmitRequestBody{Items: items, Options: options}, &result); err != nil {
		return nil, err
	}
	return &result, nil
}

// GetBatchStatus reads a batch's progress.
func (client *Client) GetBatchStatus(ctx context.Context, batchCode string) (*BatchStatus, error) {
	if batchCode == "" {
		return nil, errors.New("boe: GetBatchStatus needs a batch code")
	}
	endpointURL := client.executeBaseURL + "/execute-batch/" + url.PathEscape(batchCode)
	var status BatchStatus
	if err := client.send(ctx, http.MethodGet, endpointURL, nil, &status); err != nil {
		return nil, err
	}
	return &status, nil
}

// GetBatchItems reads one page of a batch's items. opts may be nil.
func (client *Client) GetBatchItems(ctx context.Context, batchCode string, opts *BatchItemsOptions) (*BatchItems, error) {
	if batchCode == "" {
		return nil, errors.New("boe: GetBatchItems needs a batch code")
	}
	endpointURL := client.executeBaseURL + "/execute-batch/" + url.PathEscape(batchCode) + "/items"
	if opts != nil {
		query := url.Values{}
		if opts.Offset != 0 {
			query.Set("offset", strconv.Itoa(opts.Offset))
		}
		if opts.Limit != 0 {
			query.Set("limit", strconv.Itoa(opts.Limit))
		}
		if opts.Status != "" {
			query.Set("status", opts.Status)
		}
		if encoded := query.Encode(); encoded != "" {
			endpointURL += "?" + encoded
		}
	}
	var items BatchItems
	if err := client.send(ctx, http.MethodGet, endpointURL, nil, &items); err != nil {
		return nil, err
	}
	return &items, nil
}

// PollBatch reads the batch status every interval until the batch is
// finished, and answers the finished status. An interval of zero or less
// waits DefaultBatchPollInterval. Cancel ctx to stop polling.
func (client *Client) PollBatch(ctx context.Context, batchCode string, interval time.Duration) (*BatchStatus, error) {
	if interval <= 0 {
		interval = DefaultBatchPollInterval
	}
	for {
		status, err := client.GetBatchStatus(ctx, batchCode)
		if err != nil {
			return nil, err
		}
		if status.Finished() {
			return status, nil
		}
		if err := client.waitFor(ctx, interval); err != nil {
			return nil, err
		}
	}
}
