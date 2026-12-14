package boe

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestNewRefusesAMissingAPIKey(t *testing.T) {
	t.Setenv("BOE_API_KEY", "")
	_, err := New()
	if err == nil || !strings.Contains(err.Error(), "BOE_API_KEY") {
		t.Fatalf("New() error = %v, want one naming BOE_API_KEY", err)
	}
}

func TestNewReadsTheEnvironment(t *testing.T) {
	t.Setenv("BOE_API_KEY", testAPIKey)
	t.Setenv("BOE_BASE_URL", "https://staging.example.test/v1/")
	client, err := New()
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if client.apiKey != testAPIKey {
		t.Errorf("apiKey = %q, want the BOE_API_KEY value", client.apiKey)
	}
	if client.BaseURL() != "https://staging.example.test/v1" {
		t.Errorf("BaseURL = %q, want the trailing slash removed", client.BaseURL())
	}
	if client.ExecuteBaseURL() != client.BaseURL() {
		t.Errorf("ExecuteBaseURL = %q, want the control plane base URL", client.ExecuteBaseURL())
	}
}

func TestNewDefaults(t *testing.T) {
	t.Setenv("BOE_BASE_URL", "")
	client, err := New(WithAPIKey(testAPIKey))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if client.BaseURL() != "https://api.boerules.com/v1" {
		t.Errorf("BaseURL = %q", client.BaseURL())
	}
	if client.ExecuteBaseURL() != "https://execute.boerules.com/v1" {
		t.Errorf("ExecuteBaseURL = %q", client.ExecuteBaseURL())
	}
	if client.maxRetries != 3 {
		t.Errorf("maxRetries = %d, want 3", client.maxRetries)
	}
	if client.httpClient.Timeout != 30*time.Second {
		t.Errorf("http timeout = %s, want 30s", client.httpClient.Timeout)
	}
}

func TestOptionsOverrideTheDefaults(t *testing.T) {
	httpClient := &http.Client{}
	client, err := New(WithAPIKey(testAPIKey),
		WithBaseURL("https://cp.example.test/v1/"),
		WithExecuteBaseURL("https://execute.example.test/v1/"),
		WithHTTPClient(httpClient),
		WithMaxRetries(0),
	)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if client.BaseURL() != "https://cp.example.test/v1" || client.ExecuteBaseURL() != "https://execute.example.test/v1" {
		t.Errorf("base URLs = %q and %q", client.BaseURL(), client.ExecuteBaseURL())
	}
	if client.httpClient != httpClient || client.maxRetries != 0 {
		t.Errorf("http client or retries not applied")
	}
}

func TestRetriesA500ThenAnswersTheLastError(t *testing.T) {
	fake := newFakeBOE(t, cannedAnswer{500, `{"error":"Internal error.","requestId":"req-1"}`})
	client := newTestClient(t, fake)
	_, err := client.Register(context.Background(), map[string]any{"id": "credit-score", "mode": "scoring"})
	var apiErr *Error
	if !errors.As(err, &apiErr) {
		t.Fatalf("err = %v, want *Error", err)
	}
	if apiErr.StatusCode != 500 || apiErr.RequestID != "req-1" || apiErr.Message != "Internal error." {
		t.Errorf("apiErr = %+v", apiErr)
	}
	if got := fake.requestCount(); got != 4 {
		t.Errorf("requests = %d, want 4 (one plus three retries)", got)
	}
}

func TestRetriesAGatewayFaultThenSucceeds(t *testing.T) {
	fake := newFakeBOE(t,
		cannedAnswer{503, `{"message":"Service Unavailable"}`},
		cannedAnswer{502, `{"message":"Internal Server Error"}`},
		cannedAnswer{200, `{"rulesetId":"r","shortCode":"k7x2m9","engineMode":"scoring","version":"1.0.1","created":false,"executeUrl":"https://api.boerules.com/v1/execute/k7x2m9"}`},
	)
	client := newTestClient(t, fake)
	result, err := client.Register(context.Background(), map[string]any{"id": "credit-score", "mode": "scoring"})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	if result.Version != "1.0.1" || fake.requestCount() != 3 {
		t.Errorf("version %q after %d requests", result.Version, fake.requestCount())
	}
}

func TestGatewayMessageBecomesTheErrorMessage(t *testing.T) {
	fake := newFakeBOE(t, cannedAnswer{504, `{"message":"Endpoint request timed out"}`})
	client := newTestClient(t, fake, WithMaxRetries(0))
	_, err := client.GetBatchStatus(context.Background(), "b1")
	var apiErr *Error
	if !errors.As(err, &apiErr) || apiErr.Message != "Endpoint request timed out" || apiErr.StatusCode != 504 {
		t.Fatalf("err = %v", err)
	}
	if fake.requestCount() != 1 {
		t.Errorf("requests = %d with retries off", fake.requestCount())
	}
}

func TestFinalStatusesAreNotRetried(t *testing.T) {
	for _, status := range []int{400, 401, 403, 404, 409, 410, 422, 429} {
		fake := newFakeBOE(t, cannedAnswer{status, `{"error":"refused"}`})
		client := newTestClient(t, fake)
		_, err := client.GetExecution(context.Background(), "e1")
		var apiErr *Error
		if !errors.As(err, &apiErr) || apiErr.StatusCode != status {
			t.Errorf("status %d: err = %v", status, err)
		}
		if fake.requestCount() != 1 {
			t.Errorf("status %d: requests = %d, want 1", status, fake.requestCount())
		}
	}
}

func TestInvalidSuccessBodyIsFinal(t *testing.T) {
	for _, body := range []string{"", "not json", "{\"shortCode\":"} {
		fake := newFakeBOE(t, cannedAnswer{200, body})
		client := newTestClient(t, fake)
		_, err := client.Execute(context.Background(), "k7x2m9", map[string]any{}, nil)
		if !errors.Is(err, ErrInvalidResponse) {
			t.Errorf("body %q: err = %v, want ErrInvalidResponse", body, err)
			continue
		}
		var apiErr *Error
		errors.As(err, &apiErr)
		if apiErr.StatusCode != 200 || apiErr.Endpoint != fake.server.URL+"/v1/execute/k7x2m9" || apiErr.Code != "" {
			t.Errorf("body %q: apiErr = %+v", body, apiErr)
		}
		if fake.requestCount() != 1 {
			t.Errorf("body %q: requests = %d, want 1", body, fake.requestCount())
		}
	}
}

// failingTransport fails the first failures round trips, then delegates.
type failingTransport struct {
	failures int
	calls    int
	next     http.RoundTripper
}

func (transport *failingTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	transport.calls++
	if transport.calls <= transport.failures {
		return nil, errors.New("connection reset by peer")
	}
	return transport.next.RoundTrip(request)
}

func TestRetriesANetworkFailure(t *testing.T) {
	fake := newFakeBOE(t, cannedAnswer{200, `{"batchCode":"b1","status":"pending"}`})
	transport := &failingTransport{failures: 2, next: http.DefaultTransport}
	client := newTestClient(t, fake, WithHTTPClient(&http.Client{Transport: transport}))
	status, err := client.GetBatchStatus(context.Background(), "b1")
	if err != nil {
		t.Fatalf("GetBatchStatus: %v", err)
	}
	if status.BatchCode != "b1" || transport.calls != 3 {
		t.Errorf("batchCode %q after %d calls", status.BatchCode, transport.calls)
	}
}

func TestNetworkFailureAfterRetriesIsNotAnAPIError(t *testing.T) {
	fake := newFakeBOE(t, cannedAnswer{200, `{}`})
	transport := &failingTransport{failures: 10, next: http.DefaultTransport}
	client := newTestClient(t, fake, WithHTTPClient(&http.Client{Transport: transport}))
	_, err := client.GetBatchStatus(context.Background(), "b1")
	var apiErr *Error
	if err == nil || errors.As(err, &apiErr) || !strings.Contains(err.Error(), "connection reset") {
		t.Fatalf("err = %v, want a wrapped transport error", err)
	}
	if transport.calls != 4 {
		t.Errorf("calls = %d, want 4", transport.calls)
	}
}

func TestCanceledContextStopsAtOnce(t *testing.T) {
	fake := newFakeBOE(t, cannedAnswer{200, `{}`})
	client := newTestClient(t, fake)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := client.Execute(ctx, "k7x2m9", map[string]any{}, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if fake.requestCount() != 0 {
		t.Errorf("requests = %d, want 0", fake.requestCount())
	}
}

func TestRequestBodyKeepsHTMLCharacters(t *testing.T) {
	fake := newFakeBOE(t, cannedAnswer{200, `{}`})
	client := newTestClient(t, fake)
	_, _ = client.Execute(context.Background(), "k7x2m9", map[string]any{"Note": []any{map[string]any{"text": "a<b&c>d"}}}, nil)
	if body := string(fake.onlyRequest(t).Body); !strings.Contains(body, "a<b&c>d") {
		t.Errorf("body = %s, want the characters unescaped", body)
	}
}

func TestErrorStringNamesStatusCodeAndSentence(t *testing.T) {
	apiErr := &Error{StatusCode: 404, Code: "ruleset_not_live_in_environment", Message: "Nothing is live in Production."}
	if got := apiErr.Error(); got != "boe: 404 ruleset_not_live_in_environment: Nothing is live in Production." {
		t.Errorf("Error() = %q", got)
	}
	if got := (&Error{StatusCode: 400, Message: "Bad."}).Error(); got != "boe: 400: Bad." {
		t.Errorf("Error() = %q", got)
	}
}

func TestBackoffStartsAt100msAndDoubles(t *testing.T) {
	fake := newFakeBOE(t, cannedAnswer{500, `{"error":"Internal error."}`})
	client := newTestClient(t, fake)
	var waits []time.Duration
	client.waitFor = func(ctx context.Context, wait time.Duration) error {
		waits = append(waits, wait)
		return nil
	}
	_, _ = client.GetExecution(context.Background(), "e1")
	want := []time.Duration{100 * time.Millisecond, 200 * time.Millisecond, 400 * time.Millisecond}
	if len(waits) != len(want) {
		t.Fatalf("waits = %v, want %v", waits, want)
	}
	for i := range want {
		if waits[i] != want[i] {
			t.Errorf("waits = %v, want %v", waits, want)
		}
	}
}

func TestNewUsesTheOptionKey(t *testing.T) {
	t.Setenv("BOE_API_KEY", "")
	client, err := New(WithAPIKey("option-key"))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if client.apiKey != "option-key" {
		t.Errorf("apiKey = %q, want the option key", client.apiKey)
	}
}

func TestNewOptionKeyWinsOverTheEnvironment(t *testing.T) {
	t.Setenv("BOE_API_KEY", "env-key")
	client, err := New(WithAPIKey("option-key"))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if client.apiKey != "option-key" {
		t.Errorf("apiKey = %q, want the option key over the environment", client.apiKey)
	}
}

func TestNewEmptyOptionKeyReadsTheEnvironment(t *testing.T) {
	t.Setenv("BOE_API_KEY", "env-key")
	client, err := New(WithAPIKey(""))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if client.apiKey != "env-key" {
		t.Errorf("apiKey = %q, want the environment key", client.apiKey)
	}
}

func TestNewEmptyOptionKeyAndEmptyEnvironmentFails(t *testing.T) {
	t.Setenv("BOE_API_KEY", "")
	if _, err := New(WithAPIKey("")); err == nil || !strings.Contains(err.Error(), "BOE_API_KEY") {
		t.Fatalf("New(WithAPIKey(\"\")) error = %v, want one naming BOE_API_KEY", err)
	}
}
