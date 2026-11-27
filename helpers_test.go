package boe

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync"
	"testing"
	"time"
)

const testAPIKey = "boe_0123456789abcdef0123456789abcdef0123456789abcdef"

// recordedRequest is one request the fake BOE received.
type recordedRequest struct {
	Method   string
	Path     string
	RawQuery string
	Header   http.Header
	Body     []byte
}

// cannedAnswer is one response the fake BOE sends, in order.
type cannedAnswer struct {
	Status int
	Body   string
}

// fakeBOE is an httptest server that records every request and answers from
// a script. The last answer repeats once the script runs out.
type fakeBOE struct {
	server   *httptest.Server
	mu       sync.Mutex
	answers  []cannedAnswer
	requests []recordedRequest
}

func newFakeBOE(t *testing.T, answers ...cannedAnswer) *fakeBOE {
	t.Helper()
	fake := &fakeBOE{answers: answers}
	fake.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		fake.mu.Lock()
		fake.requests = append(fake.requests, recordedRequest{
			Method:   r.Method,
			Path:     r.URL.EscapedPath(),
			RawQuery: r.URL.RawQuery,
			Header:   r.Header.Clone(),
			Body:     body,
		})
		answer := fake.answers[len(fake.answers)-1]
		if len(fake.requests) <= len(fake.answers) {
			answer = fake.answers[len(fake.requests)-1]
		}
		fake.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(answer.Status)
		_, _ = io.WriteString(w, answer.Body)
	}))
	t.Cleanup(fake.server.Close)
	return fake
}

func (fake *fakeBOE) requestCount() int {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	return len(fake.requests)
}

func (fake *fakeBOE) onlyRequest(t *testing.T) recordedRequest {
	t.Helper()
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if len(fake.requests) != 1 {
		t.Fatalf("fake BOE received %d requests, want 1", len(fake.requests))
	}
	return fake.requests[0]
}

// newTestClient builds a client against the fake with a no wait backoff.
func newTestClient(t *testing.T, fake *fakeBOE, opts ...Option) *Client {
	t.Helper()
	client, err := New(append([]Option{WithAPIKey(testAPIKey), WithBaseURL(fake.server.URL + "/v1")}, opts...)...)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	client.waitFor = func(ctx context.Context, wait time.Duration) error { return ctx.Err() }
	return client
}

// assertWireHeaders checks the four headers implementation.md requires.
func assertWireHeaders(t *testing.T, request recordedRequest) {
	t.Helper()
	wantHeaders := map[string]string{
		"Authorization":     "Bearer " + testAPIKey,
		"Content-Type":      "application/json",
		"X-Boe-Sdk":         "go",
		"X-Boe-Sdk-Version": SDKVersion,
	}
	for name, want := range wantHeaders {
		if got := request.Header.Get(name); got != want {
			t.Errorf("header %s = %q, want %q", name, got, want)
		}
	}
}

// assertJSONEqual compares two JSON documents ignoring key order and spacing.
func assertJSONEqual(t *testing.T, got []byte, want string) {
	t.Helper()
	var gotValue, wantValue any
	if err := json.Unmarshal(got, &gotValue); err != nil {
		t.Fatalf("request body is not JSON: %v: %s", err, got)
	}
	if err := json.Unmarshal([]byte(want), &wantValue); err != nil {
		t.Fatalf("want is not JSON: %v", err)
	}
	if !reflect.DeepEqual(gotValue, wantValue) {
		t.Errorf("body = %s, want %s", got, want)
	}
}
