package boe

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

const completedAnswer = `{"actionId":"order-1042","actionStatus":"completed","finalAmount":20.5,"isAboveCheckedAmount":true,"actionFinishedAt":"2026-12-23T14:06:00.000Z"}`

func TestCompleteAgentAction(t *testing.T) {
	fake := newFakeBOE(t, cannedAnswer{200, completedAnswer})
	finalAmount := 20.5
	result, err := newTestClient(t, fake).CompleteAgentAction(context.Background(), "k7x2m9", "order-1042",
		&CompleteAgentActionOptions{FinalAmount: &finalAmount})
	if err != nil {
		t.Fatalf("CompleteAgentAction: %v", err)
	}
	request := fake.onlyRequest(t)
	assertWireHeaders(t, request)
	if request.Method != "POST" || request.Path != "/v1/agent-actions/k7x2m9/complete" || request.RawQuery != "" {
		t.Errorf("request = %s %s?%s", request.Method, request.Path, request.RawQuery)
	}
	assertJSONEqual(t, request.Body, `{"actionId":"order-1042","finalAmount":20.5}`)
	if result.ActionID != "order-1042" || result.ActionStatus != ActionStatusCompleted || result.FinalAmount == nil ||
		*result.FinalAmount != 20.5 || !result.IsAboveCheckedAmount || result.ActionFinishedAt != "2026-12-23T14:06:00.000Z" {
		t.Errorf("result = %+v", result)
	}
}

func TestCompleteAgentActionTellsZeroFromAbsent(t *testing.T) {
	zero := 0.0
	for _, testCase := range []struct {
		options *CompleteAgentActionOptions
		body    string
	}{
		{nil, `{"actionId":"a"}`},
		{&CompleteAgentActionOptions{}, `{"actionId":"a"}`},
		{&CompleteAgentActionOptions{FinalAmount: &zero}, `{"actionId":"a","finalAmount":0}`},
	} {
		fake := newFakeBOE(t, cannedAnswer{200, `{"actionId":"a","actionStatus":"completed"}`})
		result, err := newTestClient(t, fake).CompleteAgentAction(context.Background(), "k7x2m9", "a", testCase.options)
		if err != nil {
			t.Fatalf("CompleteAgentAction: %v", err)
		}
		if body := string(fake.onlyRequest(t).Body); body != testCase.body {
			t.Errorf("body = %s, want %s", body, testCase.body)
		}
		if result.FinalAmount != nil {
			t.Errorf("FinalAmount = %v, want nil when BOE sends none", *result.FinalAmount)
		}
	}
}

func TestCancelAgentAction(t *testing.T) {
	fake := newFakeBOE(t, cannedAnswer{200, `{"actionId":" Order<1> ","actionStatus":"cancelled","actionFinishedAt":"2026-12-23T14:06:00.000Z"}`})
	result, err := newTestClient(t, fake).CancelAgentAction(context.Background(), "k7/x2", " Order<1> ")
	if err != nil {
		t.Fatalf("CancelAgentAction: %v", err)
	}
	request := fake.onlyRequest(t)
	if request.Method != "POST" || request.Path != "/v1/agent-actions/k7%2Fx2/cancel" {
		t.Errorf("request = %s %s", request.Method, request.Path)
	}
	if body := string(request.Body); body != `{"actionId":" Order<1> "}` {
		t.Errorf("body = %s, want the action id as typed", body)
	}
	if result.ActionStatus != ActionStatusCancelled || result.ActionID != " Order<1> " || result.ActionFinishedAt == "" {
		t.Errorf("result = %+v", result)
	}
}

func TestAgentActionReportsRefuseBadArgumentsLocally(t *testing.T) {
	fake := newFakeBOE(t, cannedAnswer{200, `{}`})
	client := newTestClient(t, fake)
	for _, arguments := range [][2]string{{"", "a"}, {"k7x2m9", ""}, {"k7x2m9", "a\xff"}} {
		if _, err := client.CompleteAgentAction(context.Background(), arguments[0], arguments[1], nil); err == nil {
			t.Errorf("complete %q: no error", arguments)
		}
		if _, err := client.CancelAgentAction(context.Background(), arguments[0], arguments[1]); err == nil {
			t.Errorf("cancel %q: no error", arguments)
		}
	}
	if fake.requestCount() != 0 {
		t.Errorf("requests = %d, want 0", fake.requestCount())
	}
}

func TestAgentActionCodes(t *testing.T) {
	for _, testCase := range []struct {
		status   int
		code     string
		want     error
		attempts int
	}{
		{400, "ruleset_records_no_agent_actions", ErrRulesetRecordsNoAgentActions, 1},
		{400, "history_kept_by_caller", ErrHistoryKeptByCaller, 1},
		{400, "hosted_history_does_not_fit_ruleset", ErrHostedHistoryDoesNotFitRuleset, 1},
		{404, "action_not_found", ErrActionNotFound, 1},
		{409, "action_already_completed", ErrActionAlreadyCompleted, 1},
		{409, "action_already_cancelled", ErrActionAlreadyCancelled, 1},
		{409, "action_id_reused", ErrActionIDReused, 1},
		{409, "action_id_expired", ErrActionIDExpired, 1},
		{422, "hosted_history_above_action_cap", ErrHostedHistoryAboveActionCap, 1},
		{503, "hosted_history_busy", ErrHostedHistoryBusy, 4},
		{503, "hosted_history_unavailable", ErrHostedHistoryUnavailable, 4},
		{503, "agent_action_report_outcome_unknown", ErrAgentActionReportOutcomeUnknown, 4},
	} {
		answer := cannedAnswer{testCase.status, `{"error":"Refused.","code":"` + testCase.code + `"}`}
		for name, call := range map[string]func(*Client) error{
			"complete": func(client *Client) error {
				_, err := client.CompleteAgentAction(context.Background(), "k7x2m9", "a", nil)
				return err
			},
			"cancel": func(client *Client) error {
				_, err := client.CancelAgentAction(context.Background(), "k7x2m9", "a")
				return err
			},
			"execute": func(client *Client) error {
				_, err := client.Execute(context.Background(), "k7x2m9", map[string]any{}, nil)
				return err
			},
		} {
			fake := newFakeBOE(t, answer)
			err := call(newTestClient(t, fake))
			var apiErr *Error
			if !errors.Is(err, testCase.want) || !errors.As(err, &apiErr) || apiErr.Code != testCase.code || apiErr.StatusCode != testCase.status {
				t.Errorf("%s %s: err = %v", name, testCase.code, err)
			}
			if got := fake.requestCount(); got != testCase.attempts {
				t.Errorf("%s %s: requests = %d, want %d", name, testCase.code, got, testCase.attempts)
			}
		}
	}
}

func TestAnUnknownCodeReachesTheCaller(t *testing.T) {
	for _, status := range []int{409, 500, 501, 503} {
		fake := newFakeBOE(t, cannedAnswer{status, `{"error":"New refusal.","code":"a_code_from_later"}`})
		_, err := newTestClient(t, fake).CancelAgentAction(context.Background(), "k7x2m9", "a")
		var apiErr *Error
		if !errors.As(err, &apiErr) || apiErr.Code != "a_code_from_later" || apiErr.StatusCode != status || apiErr.Message != "New refusal." {
			t.Errorf("status %d: err = %v", status, err)
		}
	}
}

func TestAgentActionReportValidationErrors(t *testing.T) {
	fake := newFakeBOE(t, cannedAnswer{400, `{"error":"Action report validation failed.","validationErrors":[{"instancePath":"/finalAmount","message":"must be 0 or more"}]}`})
	negative := -1.0
	_, err := newTestClient(t, fake).CompleteAgentAction(context.Background(), "k7x2m9", "a", &CompleteAgentActionOptions{FinalAmount: &negative})
	var apiErr *Error
	if !errors.Is(err, ErrFactValidation) || !errors.As(err, &apiErr) || apiErr.ValidationErrors[0].InstancePath != "/finalAmount" {
		t.Fatalf("err = %v", err)
	}
}

func TestAgentActionReportRetrySendsTheSameBytes(t *testing.T) {
	fake := newFakeBOE(t,
		cannedAnswer{503, `{"error":"Unknown.","code":"agent_action_report_outcome_unknown"}`},
		cannedAnswer{502, `{"message":"Internal Server Error"}`},
		cannedAnswer{200, completedAnswer},
	)
	finalAmount := 20.5
	_, err := newTestClient(t, fake).CompleteAgentAction(context.Background(), "k7x2m9", "order-1042",
		&CompleteAgentActionOptions{FinalAmount: &finalAmount})
	if err != nil {
		t.Fatalf("CompleteAgentAction: %v", err)
	}
	if fake.requestCount() != 3 {
		t.Fatalf("requests = %d, want 3", fake.requestCount())
	}
	for _, request := range fake.requests[1:] {
		if !bytes.Equal(request.Body, fake.requests[0].Body) {
			t.Errorf("body = %s, want %s", request.Body, fake.requests[0].Body)
		}
	}
}

func TestExecuteReadsHostedHistory(t *testing.T) {
	fake := newFakeBOE(t,
		cannedAnswer{200, `{"hostedHistory":{"checkedAt":"2026-12-23T14:05:00.000Z","countedActionCount":12,"recordedAction":{"isRepeat":true}}}`},
		cannedAnswer{200, `{"hostedHistory":{"checkedAt":"2026-12-23T14:05:00.000Z","countedActionCount":0,"recordedAction":null}}`},
		cannedAnswer{200, `{}`},
	)
	client := newTestClient(t, fake)
	execute := func() *HostedHistory {
		result, err := client.Execute(context.Background(), "k7x2m9", map[string]any{}, nil)
		if err != nil {
			t.Fatalf("Execute: %v", err)
		}
		return result.HostedHistory
	}
	if history := execute(); history == nil || history.CountedActionCount != 12 || history.CheckedAt == "" ||
		history.RecordedAction == nil || !history.RecordedAction.IsRepeat {
		t.Errorf("history = %+v", history)
	}
	if history := execute(); history == nil || history.RecordedAction != nil {
		t.Errorf("history = %+v, want no recorded action", history)
	}
	if history := execute(); history != nil {
		t.Errorf("history = %+v, want nil", history)
	}
}

// newStalledBOE answers headers and part of a body, then sends nothing more.
func newStalledBOE(t *testing.T) (serverURL string, requestBodies func() []string) {
	t.Helper()
	var mu sync.Mutex
	var bodies []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		bodies = append(bodies, string(body))
		mu.Unlock()
		_, _ = io.WriteString(w, `{"actionId":`)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	t.Cleanup(server.Close)
	return server.URL, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), bodies...)
	}
}

func TestAStalledBodyCannotHang(t *testing.T) {
	for _, testCase := range []struct {
		name            string
		httpClient      *http.Client
		contextDeadline time.Duration
		fallback        time.Duration
		attempts        int
	}{
		{"client timeout", &http.Client{Timeout: 50 * time.Millisecond}, 0, time.Hour, 2},
		{"no client timeout, no deadline", &http.Client{}, 0, 50 * time.Millisecond, 2},
		{"context deadline", &http.Client{}, 100 * time.Millisecond, time.Hour, 1},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			serverURL, requestBodies := newStalledBOE(t)
			client, err := New(WithAPIKey(testAPIKey), WithBaseURL(serverURL), WithHTTPClient(testCase.httpClient), WithMaxRetries(1))
			if err != nil {
				t.Fatalf("New: %v", err)
			}
			client.unboundedAttemptTimeout = testCase.fallback
			client.waitFor = func(ctx context.Context, wait time.Duration) error { return ctx.Err() }
			ctx := context.Background()
			if testCase.contextDeadline > 0 {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, testCase.contextDeadline)
				defer cancel()
			}
			finished := make(chan error, 1)
			go func() {
				_, err := client.CancelAgentAction(ctx, "k7x2m9", "a")
				finished <- err
			}()
			select {
			case err := <-finished:
				if !errors.Is(err, context.DeadlineExceeded) {
					t.Errorf("err = %v, want a deadline", err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("the call hung on a stalled body")
			}
			bodies := requestBodies()
			if len(bodies) != testCase.attempts {
				t.Fatalf("requests = %d, want %d", len(bodies), testCase.attempts)
			}
			for _, body := range bodies {
				if body != `{"actionId":"a"}` {
					t.Errorf("body = %s", body)
				}
			}
		})
	}
}
