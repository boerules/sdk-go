package boe

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestSubmitBatch(t *testing.T) {
	fake := newFakeBOE(t, cannedAnswer{202, `{"batchCode":"bq4r7t","batchId":"b-uuid","rulesetShortCode":"k7x2m9","engineMode":"scoring","version":"1.0.0","totalItems":2,"status":"pending"}`})
	client := newTestClient(t, fake)
	result, err := client.SubmitBatch(context.Background(), "k7x2m9", []BatchSubmitItem{
		{Facts: map[string]any{"Applicant": []any{map[string]any{"income": 1}}}},
		{Facts: map[string]any{"Applicant": []any{map[string]any{"income": 2}}}},
	}, map[string]any{"lineage": true})
	if err != nil {
		t.Fatalf("SubmitBatch: %v", err)
	}
	request := fake.onlyRequest(t)
	if request.Method != "POST" || request.Path != "/v1/execute-batch/k7x2m9" {
		t.Errorf("request = %s %s", request.Method, request.Path)
	}
	assertWireHeaders(t, request)
	assertJSONEqual(t, request.Body, `{"items":[{"facts":{"Applicant":[{"income":1}]}},{"facts":{"Applicant":[{"income":2}]}}],"options":{"lineage":true}}`)
	want := BatchSubmitResult{BatchCode: "bq4r7t", BatchID: "b-uuid", RulesetShortCode: "k7x2m9", EngineMode: "scoring", Version: "1.0.0", TotalItems: 2, Status: "pending"}
	if *result != want {
		t.Errorf("result = %+v", *result)
	}
}

func TestSubmitBatchOmitsNilOptions(t *testing.T) {
	fake := newFakeBOE(t, cannedAnswer{202, `{"batchCode":"b"}`})
	client := newTestClient(t, fake)
	if _, err := client.SubmitBatch(context.Background(), "k7x2m9", []BatchSubmitItem{{Facts: map[string]any{}}}, nil); err != nil {
		t.Fatalf("SubmitBatch: %v", err)
	}
	assertJSONEqual(t, fake.onlyRequest(t).Body, `{"items":[{"facts":{}}]}`)
}

func TestSubmitBatchRefusesNoItems(t *testing.T) {
	fake := newFakeBOE(t, cannedAnswer{202, `{}`})
	client := newTestClient(t, fake)
	if _, err := client.SubmitBatch(context.Background(), "k7x2m9", nil, nil); err == nil {
		t.Fatal("SubmitBatch with no items succeeded")
	}
	if fake.requestCount() != 0 {
		t.Errorf("requests = %d", fake.requestCount())
	}
}

func TestSubmitBatchSubscriptionRefusal(t *testing.T) {
	fake := newFakeBOE(t, cannedAnswer{429, `{"error":"No subscription.","executionRefusalReason":"subscription_missing"}`})
	client := newTestClient(t, fake)
	_, err := client.SubmitBatch(context.Background(), "k7x2m9", []BatchSubmitItem{{Facts: map[string]any{}}}, nil)
	if !errors.Is(err, ErrSubscriptionMissing) || fake.requestCount() != 1 {
		t.Fatalf("err = %v after %d requests", err, fake.requestCount())
	}
}

const batchStatusBody = `{"batchCode":"bq4r7t","status":"processing","totalItems":10,"completedCount":4,"errorCount":1,"progress":0.5,"engineMode":"scoring","version":"1.0.0","rulesetShortCode":"k7x2m9","createdAt":"2026-11-25T10:00:00.000Z","startedAt":"2026-11-25T10:00:01.000Z","completedAt":null}`

func TestGetBatchStatus(t *testing.T) {
	fake := newFakeBOE(t, cannedAnswer{200, batchStatusBody})
	client := newTestClient(t, fake)
	status, err := client.GetBatchStatus(context.Background(), "bq4r7t")
	if err != nil {
		t.Fatalf("GetBatchStatus: %v", err)
	}
	request := fake.onlyRequest(t)
	if request.Method != "GET" || request.Path != "/v1/execute-batch/bq4r7t" || len(request.Body) != 0 {
		t.Errorf("request = %s %s body %q", request.Method, request.Path, request.Body)
	}
	assertWireHeaders(t, request)
	want := BatchStatus{BatchCode: "bq4r7t", Status: "processing", TotalItems: 10, CompletedCount: 4, ErrorCount: 1, Progress: 0.5,
		EngineMode: "scoring", Version: "1.0.0", RulesetShortCode: "k7x2m9", CreatedAt: "2026-11-25T10:00:00.000Z", StartedAt: "2026-11-25T10:00:01.000Z"}
	if *status != want {
		t.Errorf("status = %+v", *status)
	}
	if status.Finished() {
		t.Errorf("processing reads as finished")
	}
}

func TestGetBatchItems(t *testing.T) {
	fake := newFakeBOE(t, cannedAnswer{200, `{"batchCode":"bq4r7t","items":[{"position":0,"status":"completed","result":{"totalScore":7},"errorMessage":null,"executionMs":1.5,"executionId":"e1","completedAt":"2026-11-25T10:00:02.000Z"},{"position":1,"status":"queued","result":null,"errorMessage":null,"executionMs":null,"executionId":null,"completedAt":null}],"pagination":{"offset":20,"limit":10,"total":42}}`})
	client := newTestClient(t, fake)
	page, err := client.GetBatchItems(context.Background(), "bq4r7t", &BatchItemsOptions{Offset: 20, Limit: 10, Status: BatchItemStatusCompleted})
	if err != nil {
		t.Fatalf("GetBatchItems: %v", err)
	}
	request := fake.onlyRequest(t)
	if request.Method != "GET" || request.Path != "/v1/execute-batch/bq4r7t/items" || request.RawQuery != "limit=10&offset=20&status=completed" {
		t.Errorf("request = %s %s?%s", request.Method, request.Path, request.RawQuery)
	}
	if len(page.Items) != 2 || page.Pagination != (BatchItemsPagination{Offset: 20, Limit: 10, Total: 42}) {
		t.Fatalf("page = %+v", page)
	}
	first, second := page.Items[0], page.Items[1]
	if first.ExecutionMs == nil || *first.ExecutionMs != 1.5 || string(first.Result) != `{"totalScore":7}` || first.ExecutionID != "e1" {
		t.Errorf("first = %+v", first)
	}
	if second.ExecutionMs != nil || string(second.Result) != "null" || second.ExecutionID != "" || second.Status != BatchItemStatusQueued {
		t.Errorf("second = %+v", second)
	}
}

func TestGetBatchItemsWithoutOptionsSendsNoQuery(t *testing.T) {
	fake := newFakeBOE(t, cannedAnswer{200, `{"batchCode":"b","items":[],"pagination":{"offset":0,"limit":100,"total":0}}`})
	client := newTestClient(t, fake)
	if _, err := client.GetBatchItems(context.Background(), "b", nil); err != nil {
		t.Fatal(err)
	}
	if q := fake.onlyRequest(t).RawQuery; q != "" {
		t.Errorf("query = %q", q)
	}
}

func TestPollBatchReadsUntilFinished(t *testing.T) {
	fake := newFakeBOE(t,
		cannedAnswer{200, `{"batchCode":"b","status":"pending"}`},
		cannedAnswer{200, `{"batchCode":"b","status":"processing"}`},
		cannedAnswer{200, `{"batchCode":"b","status":"partial","errorCount":1}`},
	)
	client := newTestClient(t, fake)
	status, err := client.PollBatch(context.Background(), "b", 0)
	if err != nil {
		t.Fatalf("PollBatch: %v", err)
	}
	if status.Status != BatchStatusPartial || status.ErrorCount != 1 || fake.requestCount() != 3 {
		t.Errorf("status %+v after %d reads", status, fake.requestCount())
	}
}

func TestPollBatchStopsOnCancel(t *testing.T) {
	fake := newFakeBOE(t, cannedAnswer{200, `{"batchCode":"b","status":"pending"}`})
	client := newTestClient(t, fake)
	ctx, cancel := context.WithCancel(context.Background())
	waits := 0
	client.waitFor = func(ctx context.Context, wait time.Duration) error {
		waits++
		if wait != DefaultBatchPollInterval {
			t.Errorf("wait = %s, want the default interval", wait)
		}
		if waits == 2 {
			cancel()
		}
		return ctx.Err()
	}
	_, err := client.PollBatch(ctx, "b", -1)
	if !errors.Is(err, context.Canceled) || fake.requestCount() != 2 {
		t.Fatalf("err = %v after %d reads, want context.Canceled after 2", err, fake.requestCount())
	}
}
