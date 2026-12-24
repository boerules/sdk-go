// Package boe is the Go client for the BOE business rule engine. It registers
// rulesets, executes them against facts, runs batches and reads the decision
// log over the BOE HTTP API.
//
// Every call goes over the network to BOE. The wire contract is the BOE SDK
// wire protocol, shared by the TypeScript, Python and Java clients.
//
//	client, err := boe.New()
//	if err != nil {
//		log.Fatal(err)
//	}
//	registered, err := client.Register(ctx, ruleset)
//	execution, err := client.Execute(ctx, registered.ShortCode, facts, nil)
package boe

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

// SDKVersion is this module's release version. It travels in the
// X-BOE-SDK-Version request header.
const SDKVersion = "0.6.0"

// DefaultBaseURL is the one base URL every call uses: control plane, execute
// and batch.
const DefaultBaseURL = "https://api.boerules.com/v1"

// DefaultMaxRetries is the number of retries after the first attempt.
const DefaultMaxRetries = 3

// DefaultHTTPTimeout bounds one attempt on the default HTTP client, and one
// attempt on a client with no Timeout when the context has no deadline.
const DefaultHTTPTimeout = 30 * time.Second

// sdkLanguageHeaderValue is the X-BOE-SDK value this client sends.
const sdkLanguageHeaderValue = "go"

// firstRetryBackoff is the wait before the first retry. It doubles per retry.
const firstRetryBackoff = 100 * time.Millisecond

// Client calls the BOE HTTP API with one API key. A Client is safe for
// concurrent use by several goroutines.
type Client struct {
	apiKey     string
	baseURL    string
	httpClient *http.Client
	maxRetries int
	waitFor    func(ctx context.Context, wait time.Duration) error
	// unboundedAttemptTimeout bounds an attempt that neither the HTTP client
	// nor the context bounds.
	unboundedAttemptTimeout time.Duration
}

// Option configures a Client in New.
type Option func(*Client)

// WithBaseURL sets the base URL for every call, execute and batch included. One trailing slash is removed.
// It defaults to BOE_BASE_URL, then DefaultBaseURL.
func WithBaseURL(baseURL string) Option {
	return func(client *Client) { client.baseURL = baseURL }
}

// WithHTTPClient sets the HTTP client every request goes through. Its Timeout
// bounds each attempt. The default client has a 30 second timeout.
//
// With a Timeout of zero, a context deadline bounds the whole call. With
// neither, each attempt is bounded by DefaultHTTPTimeout.
func WithHTTPClient(httpClient *http.Client) Option {
	return func(client *Client) { client.httpClient = httpClient }
}

// WithMaxRetries sets how many times a retryable failure is retried after the
// first attempt. Zero disables retries. The default is 3.
func WithMaxRetries(maxRetries int) Option {
	return func(client *Client) { client.maxRetries = maxRetries }
}

// WithAPIKey sets the API key. An empty key reads the BOE_API_KEY
// environment variable, the same as passing no option.
func WithAPIKey(apiKey string) Option {
	return func(client *Client) { client.apiKey = apiKey }
}

// New builds a Client. Without WithAPIKey, New reads the BOE_API_KEY
// environment variable. New returns an error when neither holds a key.
func New(opts ...Option) (*Client, error) {
	client := &Client{
		maxRetries: DefaultMaxRetries,
		waitFor:    sleepUnlessCanceled,

		unboundedAttemptTimeout: DefaultHTTPTimeout,
	}
	for _, opt := range opts {
		opt(client)
	}
	if client.apiKey == "" {
		client.apiKey = os.Getenv("BOE_API_KEY")
	}
	if client.apiKey == "" {
		return nil, errors.New("boe: no API key. Pass one with boe.WithAPIKey or set the BOE_API_KEY environment variable")
	}
	if client.baseURL == "" {
		client.baseURL = os.Getenv("BOE_BASE_URL")
	}
	if client.baseURL == "" {
		client.baseURL = DefaultBaseURL
	}
	client.baseURL = strings.TrimRight(client.baseURL, "/")
	if client.httpClient == nil {
		client.httpClient = &http.Client{Timeout: DefaultHTTPTimeout}
	}
	if client.maxRetries < 0 {
		client.maxRetries = 0
	}
	return client, nil
}

// BaseURL returns the base URL the client calls.
func (client *Client) BaseURL() string { return client.baseURL }

// send makes one BOE call with retries and decodes a 2xx body into
// decodedResponse. requestBody is nil for a GET.
func (client *Client) send(
	ctx context.Context,
	httpMethod string,
	endpointURL string,
	requestBody any,
	decodedResponse any,
) error {
	var requestBodyJSON []byte
	if requestBody != nil {
		encoded, err := encodeJSON(requestBody)
		if err != nil {
			return fmt.Errorf("boe: encoding the %s %s body: %w", httpMethod, endpointURL, err)
		}
		requestBodyJSON = encoded
	}

	var lastRetryableErr error
	for attempt := 0; attempt <= client.maxRetries; attempt++ {
		if attempt > 0 {
			wait := firstRetryBackoff << (attempt - 1)
			if err := client.waitFor(ctx, wait); err != nil {
				return fmt.Errorf("boe: %s %s: %w (last failure: %v)", httpMethod, endpointURL, err, lastRetryableErr)
			}
		}

		statusCode, responseBody, err := client.sendOnce(ctx, httpMethod, endpointURL, requestBodyJSON)
		if err != nil {
			if ctx.Err() != nil {
				return fmt.Errorf("boe: %s %s: %w", httpMethod, endpointURL, err)
			}
			lastRetryableErr = fmt.Errorf("boe: %s %s: %w", httpMethod, endpointURL, err)
			continue
		}

		if statusCode >= 200 && statusCode < 300 {
			return decodeSuccessBody(statusCode, endpointURL, responseBody, decodedResponse)
		}

		apiErr := errorFromResponse(statusCode, endpointURL, responseBody, answers400WithValidationDetail(client, endpointURL))
		if isRetryableStatus(statusCode) {
			lastRetryableErr = apiErr
			continue
		}
		return apiErr
	}
	return lastRetryableErr
}

// sendOnce makes one HTTP attempt and reads the whole response body.
func (client *Client) sendOnce(
	ctx context.Context,
	httpMethod string,
	endpointURL string,
	requestBodyJSON []byte,
) (int, []byte, error) {
	var bodyReader io.Reader
	if requestBodyJSON != nil {
		bodyReader = bytes.NewReader(requestBodyJSON)
	}
	// Without a bound, a body that stalls would hold the call for ever.
	if _, hasDeadline := ctx.Deadline(); !hasDeadline && client.httpClient.Timeout <= 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, client.unboundedAttemptTimeout)
		defer cancel()
	}
	request, err := http.NewRequestWithContext(ctx, httpMethod, endpointURL, bodyReader)
	if err != nil {
		return 0, nil, err
	}
	request.Header.Set("Authorization", "Bearer "+client.apiKey)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json")
	request.Header.Set("X-BOE-SDK", sdkLanguageHeaderValue)
	request.Header.Set("X-BOE-SDK-Version", SDKVersion)

	response, err := client.httpClient.Do(request)
	if err != nil {
		return 0, nil, err
	}
	defer response.Body.Close()
	responseBody, err := io.ReadAll(response.Body)
	if err != nil {
		return 0, nil, fmt.Errorf("reading the response body: %w", err)
	}
	return response.StatusCode, responseBody, nil
}

// decodeSuccessBody decodes a 2xx body. An empty or invalid JSON body is an
// ErrInvalidResponse, raised at once: the call may have taken effect, so a
// retry would repeat it.
func decodeSuccessBody(statusCode int, endpointURL string, responseBody []byte, decodedResponse any) error {
	trimmed := bytes.TrimSpace(responseBody)
	if len(trimmed) == 0 || !json.Valid(trimmed) {
		return &Error{
			StatusCode:      statusCode,
			Message:         fmt.Sprintf("BOE answered %d with a body that is not valid JSON", statusCode),
			Body:            responseBody,
			Endpoint:        endpointURL,
			invalidResponse: true,
		}
	}
	if err := json.Unmarshal(trimmed, decodedResponse); err != nil {
		return &Error{
			StatusCode:      statusCode,
			Message:         fmt.Sprintf("BOE answered %d with a body this client cannot decode: %v", statusCode, err),
			Body:            responseBody,
			Endpoint:        endpointURL,
			invalidResponse: true,
		}
	}
	return nil
}

// isRetryableStatus reports the statuses the wire protocol retries: 500 from
// a Lambda, and 502, 503 and 504 from API Gateway. 429 is final.
func isRetryableStatus(statusCode int) bool {
	switch statusCode {
	case http.StatusInternalServerError, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	}
	return false
}

// answers400WithValidationDetail reports an execute, batch submit or agent
// action report call, whose 400 answers may list validation failures.
func answers400WithValidationDetail(client *Client, endpointURL string) bool {
	return strings.HasPrefix(endpointURL, client.baseURL+"/execute/") ||
		strings.HasPrefix(endpointURL, client.baseURL+"/execute-batch/") ||
		strings.HasPrefix(endpointURL, client.baseURL+"/agent-actions/")
}

// encodeJSON encodes without HTML escaping, so <, > and & reach BOE as typed.
func encodeJSON(value any) ([]byte, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buffer.Bytes(), "\n"), nil
}

func sleepUnlessCanceled(ctx context.Context, wait time.Duration) error {
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
