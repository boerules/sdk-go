package boe

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"
)

const registerAnswerBody = `{
  "rulesetId": "6f1c2a4e-9b7d-4f0a-8e21-3c5d7a9b1e04",
  "shortCode": "k7x2m9",
  "engineMode": "scoring",
  "version": "1.0.0",
  "created": true,
  "executeUrl": "https://api.boerules.com/v1/execute/k7x2m9"
}`

var creditScoreRuleset = map[string]any{
	"id":   "credit-score",
	"mode": "scoring",
	"rules": []any{map[string]any{
		"id":     "income-score",
		"inputs": []any{map[string]any{"name": "a", "type": "Applicant"}},
		"then":   map[string]any{"score": []any{"multiply", 0.001, "$a.income"}},
	}},
}

func TestRegisterSendsTheRulesetAsTheBody(t *testing.T) {
	fake := newFakeBOE(t, cannedAnswer{201, registerAnswerBody})
	client := newTestClient(t, fake)
	result, err := client.Register(context.Background(), creditScoreRuleset)
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	request := fake.onlyRequest(t)
	if request.Method != "POST" || request.Path != "/v1/register" || request.RawQuery != "" {
		t.Errorf("request = %s %s?%s", request.Method, request.Path, request.RawQuery)
	}
	assertWireHeaders(t, request)
	assertJSONEqual(t, request.Body, `{"id":"credit-score","mode":"scoring","rules":[{"id":"income-score","inputs":[{"name":"a","type":"Applicant"}],"then":{"score":["multiply",0.001,"$a.income"]}}]}`)
	want := RegisterResult{
		RulesetID:  "6f1c2a4e-9b7d-4f0a-8e21-3c5d7a9b1e04",
		ShortCode:  "k7x2m9",
		EngineMode: "scoring",
		Version:    "1.0.0",
		Created:    true,
		ExecuteURL: "https://api.boerules.com/v1/execute/k7x2m9",
	}
	if *result != want {
		t.Errorf("result = %+v, want %+v", *result, want)
	}
}

func TestRegisterDecodesRegisterWarnings(t *testing.T) {
	fake := newFakeBOE(t, cannedAnswer{201, `{"shortCode":"k7x2m9","registerWarnings":["One fact is not listed."]}`})
	client := newTestClient(t, fake)
	result, err := client.Register(context.Background(), creditScoreRuleset)
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	if result.RegisterWarnings == nil || !reflect.DeepEqual(*result.RegisterWarnings, []string{"One fact is not listed."}) {
		t.Errorf("RegisterWarnings = %v", result.RegisterWarnings)
	}
}

func TestRegisterAcceptsRawJSON(t *testing.T) {
	fake := newFakeBOE(t, cannedAnswer{200, registerAnswerBody})
	client := newTestClient(t, fake)
	if _, err := client.Register(context.Background(), json.RawMessage(`{"id":"x","mode":"scoring","source":{"rules":[]}}`)); err != nil {
		t.Fatalf("Register: %v", err)
	}
	assertJSONEqual(t, fake.onlyRequest(t).Body, `{"id":"x","mode":"scoring","source":{"rules":[]}}`)
}

func TestRegisterBuildsExecuteURLWhenTheServerOmitsIt(t *testing.T) {
	fake := newFakeBOE(t, cannedAnswer{200, `{"rulesetId":"r","shortCode":"k7x2m9","engineMode":"scoring","version":"1.0.1","created":false,"endpoint":"/scoring/k7x2m9"}`})
	client := newTestClient(t, fake)
	result, err := client.Register(context.Background(), creditScoreRuleset)
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	if result.ExecuteURL != fake.server.URL+"/v1/execute/k7x2m9" {
		t.Errorf("ExecuteURL = %q", result.ExecuteURL)
	}
	if result.Created {
		t.Errorf("Created = true on a 200")
	}
}

func TestRegisterRefusesANilRuleset(t *testing.T) {
	fake := newFakeBOE(t, cannedAnswer{200, registerAnswerBody})
	client := newTestClient(t, fake)
	if _, err := client.Register(context.Background(), nil); err == nil {
		t.Fatal("Register(nil) succeeded")
	}
	if fake.requestCount() != 0 {
		t.Errorf("requests = %d, want 0", fake.requestCount())
	}
}

func TestRegisterRefusals(t *testing.T) {
	cases := []struct {
		name       string
		status     int
		body       string
		wantErr    error
		wantCode   string
		wantStatus int
	}{
		{"production key", 403, `{"error":"This key is bound to Production. Register with a Dev key.","code":"production_environment_key_cannot_register"}`, ErrProductionKeyCannotRegister, "production_environment_key_cannot_register", 403},
		{"engine mode mismatch", 409, `{"error":"Ruleset holds scoring.","code":"RULESET_ENGINE_MODE_MISMATCH","rulesetId":"r","engineMode":"scoring"}`, ErrRulesetEngineModeMismatch, "RULESET_ENGINE_MODE_MISMATCH", 409},
		{"archived", 409, `{"error":"ruleset_archived"}`, ErrRulesetArchived, "ruleset_archived", 409},
		{"compile refusal", 400, `{"error":"Rule income-score names an unknown operator."}`, nil, "", 400},
		{"organization key", 403, `{"error":"An organization key cannot register."}`, nil, "", 403},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake := newFakeBOE(t, cannedAnswer{tc.status, tc.body})
			client := newTestClient(t, fake)
			_, err := client.Register(context.Background(), creditScoreRuleset)
			var apiErr *Error
			if !errors.As(err, &apiErr) {
				t.Fatalf("err = %v, want *Error", err)
			}
			if apiErr.StatusCode != tc.wantStatus || apiErr.Code != tc.wantCode {
				t.Errorf("status %d code %q, want %d %q", apiErr.StatusCode, apiErr.Code, tc.wantStatus, tc.wantCode)
			}
			if tc.wantErr != nil && !errors.Is(err, tc.wantErr) {
				t.Errorf("errors.Is(%v) = false", tc.wantErr)
			}
			if string(apiErr.Body) != tc.body {
				t.Errorf("Body = %s", apiErr.Body)
			}
			if apiErr.Message == "" {
				t.Errorf("Message is empty")
			}
			for _, other := range []error{ErrRulesetNotLiveInEnvironment, ErrSubscriptionLapsed, ErrFactValidation, ErrInvalidResponse} {
				if errors.Is(err, other) {
					t.Errorf("errors.Is(%v) = true", other)
				}
			}
		})
	}
}

const executeAnswerBody = `{
  "executionId": "3b2f9c1e-7d4a-4e8b-9a6c-0f1e2d3c4b5a",
  "ruleset": "credit-score",
  "engineMode": "scoring",
  "shortCode": "k7x2m9",
  "version": "1.0.0",
  "result": {"totalScore": 72},
  "executionTimeMs": 0.41,
  "totalTimeMs": 18.62,
  "outputSchema": {"type": "object"}
}`

var applicantFacts = map[string]any{"Applicant": []any{map[string]any{"income": 72000}}}

func TestExecuteWithoutOptions(t *testing.T) {
	fake := newFakeBOE(t, cannedAnswer{200, executeAnswerBody})
	client := newTestClient(t, fake)
	result, err := client.Execute(context.Background(), "k7x2m9", applicantFacts, nil)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	request := fake.onlyRequest(t)
	if request.Method != "POST" || request.Path != "/v1/execute/k7x2m9" || request.RawQuery != "" {
		t.Errorf("request = %s %s?%s, want no version parameter", request.Method, request.Path, request.RawQuery)
	}
	assertWireHeaders(t, request)
	assertJSONEqual(t, request.Body, `{"facts":{"Applicant":[{"income":72000}]},"options":{}}`)
	if result.ExecutionID != "3b2f9c1e-7d4a-4e8b-9a6c-0f1e2d3c4b5a" || result.Ruleset != "credit-score" ||
		result.EngineMode != "scoring" || result.ShortCode != "k7x2m9" || result.Version != "1.0.0" ||
		result.ExecutionTimeMs != 0.41 || result.TotalTimeMs != 18.62 || result.Lineage != nil {
		t.Errorf("result = %+v", result)
	}
	var scoring struct {
		TotalScore float64 `json:"totalScore"`
	}
	if err := result.DecodeResult(&scoring); err != nil || scoring.TotalScore != 72 {
		t.Errorf("DecodeResult = %v, %+v", err, scoring)
	}
}

func TestExecuteWithEveryOption(t *testing.T) {
	fake := newFakeBOE(t, cannedAnswer{200, `{"executionId":"e","result":{},"lineage":{"executionId":"e"}}`})
	client := newTestClient(t, fake)
	result, err := client.Execute(context.Background(), "k7x2m9", applicantFacts, &ExecuteOptions{
		Version:                "1.0.0+build/1",
		Lineage:                true,
		ArchiveExecutionResult: true,
		TargetOutcome:          "rosette",
		Runtime:                "go",
		CorrelationID:          "order-42",
		ParentExecutionID:      "e0",
		RuleID:                 "base-price",
		Scenario:               "holiday",
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	request := fake.onlyRequest(t)
	if request.RawQuery != "version=1.0.0%2Bbuild%2F1" {
		t.Errorf("query = %q", request.RawQuery)
	}
	assertJSONEqual(t, request.Body, `{"facts":{"Applicant":[{"income":72000}]},"options":{"lineage":true,"archiveExecutionResult":true,"targetOutcome":"rosette","runtime":"go","correlationId":"order-42","parentExecutionId":"e0","ruleId":"base-price","scenario":"holiday"}}`)
	if string(result.Lineage) != `{"executionId":"e"}` {
		t.Errorf("Lineage = %s", result.Lineage)
	}
}

func TestExecuteGoesToTheBaseURL(t *testing.T) {
	fake := newFakeBOE(t, cannedAnswer{200, executeAnswerBody})
	client := newTestClient(t, fake)
	if _, err := client.Execute(context.Background(), "a/b", applicantFacts, nil); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if path := fake.onlyRequest(t).Path; path != "/v1/execute/a%2Fb" {
		t.Errorf("path = %q, want the short code escaped", path)
	}
}

func TestExecuteRefusesAnEmptyShortCode(t *testing.T) {
	fake := newFakeBOE(t, cannedAnswer{200, executeAnswerBody})
	client := newTestClient(t, fake)
	if _, err := client.Execute(context.Background(), "", applicantFacts, nil); err == nil {
		t.Fatal("Execute(\"\") succeeded")
	}
}

func TestExecuteRefusals(t *testing.T) {
	cases := []struct {
		name     string
		status   int
		body     string
		wantErr  error
		wantCode string
	}{
		{"not live in environment", 404, `{"error":"Nothing is live in Production. Promote a version.","code":"ruleset_not_live_in_environment"}`, ErrRulesetNotLiveInEnvironment, "ruleset_not_live_in_environment"},
		{"archived", 410, `{"error":"ruleset_archived"}`, ErrRulesetArchived, "ruleset_archived"},
		{"subscription lapsed", 429, `{"error":"The subscription lapsed.","executionRefusalReason":"subscription_lapsed"}`, ErrSubscriptionLapsed, "subscription_lapsed"},
		{"subscription missing", 429, `{"error":"No subscription.","executionRefusalReason":"subscription_missing"}`, ErrSubscriptionMissing, "subscription_missing"},
		{"pinned version missing", 404, `{"error":"Version 1.9.9 not found or not published"}`, nil, ""},
		{"engine failure", 422, `{"error":"Engine failed."}`, nil, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake := newFakeBOE(t, cannedAnswer{tc.status, tc.body})
			client := newTestClient(t, fake)
			_, err := client.Execute(context.Background(), "k7x2m9", applicantFacts, nil)
			var apiErr *Error
			if !errors.As(err, &apiErr) || apiErr.StatusCode != tc.status || apiErr.Code != tc.wantCode {
				t.Fatalf("err = %#v", err)
			}
			if tc.wantErr != nil && !errors.Is(err, tc.wantErr) {
				t.Errorf("errors.Is(%v) = false", tc.wantErr)
			}
			if fake.requestCount() != 1 {
				t.Errorf("requests = %d, want 1", fake.requestCount())
			}
		})
	}
}

func TestExecuteFactValidationRefusal(t *testing.T) {
	fake := newFakeBOE(t, cannedAnswer{400, `{"error":"Fact validation failed","validationErrors":[{"instancePath":"/Applicant/0/income","schemaPath":"#/properties/income/type","keyword":"type","message":"must be number"}]}`})
	client := newTestClient(t, fake)
	_, err := client.Execute(context.Background(), "k7x2m9", applicantFacts, nil)
	if !errors.Is(err, ErrFactValidation) {
		t.Fatalf("err = %v, want ErrFactValidation", err)
	}
	var apiErr *Error
	errors.As(err, &apiErr)
	want := FactValidationIssue{InstancePath: "/Applicant/0/income", SchemaPath: "#/properties/income/type", Keyword: "type", Message: "must be number"}
	if len(apiErr.ValidationErrors) != 1 || apiErr.ValidationErrors[0] != want {
		t.Errorf("ValidationErrors = %+v", apiErr.ValidationErrors)
	}
}

func TestExecuteSchemaErrorRefusal(t *testing.T) {
	fake := newFakeBOE(t, cannedAnswer{400, `{"error":"Ruleset credit-score has an input schema that does not compile","schemaError":"bad $ref"}`})
	client := newTestClient(t, fake)
	_, err := client.Execute(context.Background(), "k7x2m9", applicantFacts, nil)
	var apiErr *Error
	if !errors.As(err, &apiErr) || apiErr.SchemaError != "bad $ref" || errors.Is(err, ErrFactValidation) {
		t.Fatalf("err = %#v", err)
	}
}

const rulesetVersionReadBody = `{"rulesetId":"9b0c6f7e-3d1a-4c55-8a51-2f0e6d4b7a10","engineMode":"scoring","version":"1.4.0","publishedAt":"2026-12-17T14:02:11.482Z","compiledDefinitionSha256Hex":"5f1ce9","authoredSource":{"id":"credit-score"},"compiledDefinition":{"rules":[]},"inputSchema":{"type":"object"},"outputSchema":null}`

func TestReadRulesetVersionSendsBothEscapedSegments(t *testing.T) {
	fake := newFakeBOE(t, cannedAnswer{200, rulesetVersionReadBody})
	client := newTestClient(t, fake)
	if _, err := client.ReadRulesetVersion(context.Background(), "id/with space", "1.4.0+b/1"); err != nil {
		t.Fatal(err)
	}
	request := fake.onlyRequest(t)
	if request.Method != "GET" || request.Path != "/v1/rulesets/id%2Fwith%20space/versions/1.4.0+b%2F1" || request.RawQuery != "" || len(request.Body) != 0 {
		t.Errorf("request = %s %s ?%s body=%d", request.Method, request.Path, request.RawQuery, len(request.Body))
	}
	assertWireHeaders(t, request)
}

func TestReadRulesetVersionSendsLiveUnchanged(t *testing.T) {
	fake := newFakeBOE(t, cannedAnswer{200, rulesetVersionReadBody})
	client := newTestClient(t, fake)
	if _, err := client.ReadRulesetVersion(context.Background(), "r-uuid", "live"); err != nil {
		t.Fatal(err)
	}
	if got := fake.onlyRequest(t).Path; got != "/v1/rulesets/r-uuid/versions/live" {
		t.Errorf("path = %s", got)
	}
}

func TestReadRulesetVersionDecodesEveryField(t *testing.T) {
	fake := newFakeBOE(t, cannedAnswer{200, rulesetVersionReadBody})
	client := newTestClient(t, fake)
	read, err := client.ReadRulesetVersion(context.Background(), "r-uuid", "live")
	if err != nil {
		t.Fatal(err)
	}
	if read.RulesetID != "9b0c6f7e-3d1a-4c55-8a51-2f0e6d4b7a10" || read.EngineMode != "scoring" || read.Version != "1.4.0" || read.CompiledDefinitionSha256Hex != "5f1ce9" {
		t.Errorf("read = %+v", read)
	}
	if !read.PublishedAt.Equal(time.Date(2026, 12, 17, 14, 2, 11, 482_000_000, time.UTC)) {
		t.Errorf("PublishedAt = %v", read.PublishedAt)
	}
	assertJSONEqual(t, read.AuthoredSource, `{"id":"credit-score"}`)
	assertJSONEqual(t, read.CompiledDefinition, `{"rules":[]}`)
	assertJSONEqual(t, read.InputSchema, `{"type":"object"}`)
	if string(read.OutputSchema) != "null" {
		t.Errorf("OutputSchema = %s", read.OutputSchema)
	}
}

func TestReadRulesetVersionKeepsNullEngineModeAndDigestEmpty(t *testing.T) {
	fake := newFakeBOE(t, cannedAnswer{200, `{"rulesetId":"r","engineMode":null,"version":"1.0.0","publishedAt":"2026-12-17T14:02:11.482Z","compiledDefinitionSha256Hex":null,"authoredSource":{},"compiledDefinition":{},"inputSchema":null,"outputSchema":null}`})
	client := newTestClient(t, fake)
	read, err := client.ReadRulesetVersion(context.Background(), "r", "1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	if read.EngineMode != "" || read.CompiledDefinitionSha256Hex != "" || string(read.InputSchema) != "null" {
		t.Errorf("read = %+v", read)
	}
}

func TestReadRulesetVersionRefusesAnEmptyRulesetIDOrVersion(t *testing.T) {
	fake := newFakeBOE(t, cannedAnswer{200, rulesetVersionReadBody})
	client := newTestClient(t, fake)
	for _, args := range [][2]string{{"", "live"}, {"r-uuid", ""}} {
		if _, err := client.ReadRulesetVersion(context.Background(), args[0], args[1]); err == nil {
			t.Errorf("args %q: want an error", args)
		}
	}
	if fake.requestCount() != 0 {
		t.Errorf("requests = %d, want 0", fake.requestCount())
	}
}

func TestReadRulesetVersionForbidden(t *testing.T) {
	fake := newFakeBOE(t, cannedAnswer{403, `{"error":"This key belongs to another project."}`})
	client := newTestClient(t, fake)
	_, err := client.ReadRulesetVersion(context.Background(), "r-uuid", "live")
	var apiErr *Error
	if !errors.As(err, &apiErr) || apiErr.StatusCode != 403 || apiErr.Message != "This key belongs to another project." || apiErr.Code != "" {
		t.Fatalf("err = %#v", err)
	}
}

func TestReadRulesetVersionNotFound(t *testing.T) {
	fake := newFakeBOE(t, cannedAnswer{404, `{"error":"Nothing is live for this ruleset."}`})
	client := newTestClient(t, fake)
	_, err := client.ReadRulesetVersion(context.Background(), "r-uuid", "live")
	var apiErr *Error
	if !errors.As(err, &apiErr) || apiErr.StatusCode != 404 || apiErr.Message != "Nothing is live for this ruleset." || apiErr.Code != "" {
		t.Fatalf("err = %#v", err)
	}
}
