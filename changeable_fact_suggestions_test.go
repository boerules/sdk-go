package boe

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

const suggestionsAnswerBody = `{
  "suggestedChangeableFacts": [
    {"type": "hiveEntry", "field": "honeyWaterPercent", "kind": "number", "helpfulDirection": "decrease",
     "thresholdsInRules": [18], "readByRuleIds": ["dry-honey"], "authorMustAdd": ["stepSize", "lowestAllowed"]},
    {"type": "hiveEntry", "field": "jar.shape", "kind": "namedChoice", "choicesInRules": ["round", 6],
     "helpfulChoices": ["round"], "readByRuleIds": ["jar"], "authorMustAdd": []},
    {"type": "hiveEntry", "field": "isLabelled", "kind": "yesOrNo", "changeTo": false,
     "readByRuleIds": ["label"], "authorMustAdd": []},
    {"type": "hiveEntry", "field": "isSealed", "kind": "yesOrNo",
     "readByRuleIds": ["seal"], "authorMustAdd": ["changeTo"]}
  ],
  "conditionsNotRead": [{"ruleId": "weight", "cause": "usesAFormula"}]
}`

var honeyRuleset = map[string]any{"id": "honey-show-grade", "mode": "scoring"}

func TestSuggestChangeableFactsSendsAndDecodes(t *testing.T) {
	fake := newFakeBOE(t, cannedAnswer{200, suggestionsAnswerBody})
	client := newTestClient(t, fake)
	got, err := client.SuggestChangeableFacts(context.Background(), honeyRuleset, &SuggestChangeableFactsOptions{TargetOutcome: "rosette"})
	if err != nil {
		t.Fatalf("SuggestChangeableFacts: %v", err)
	}
	request := fake.onlyRequest(t)
	if request.Method != "POST" || request.Path != "/v1/changeable-fact-suggestions" || request.RawQuery != "" {
		t.Errorf("request = %s %s?%s", request.Method, request.Path, request.RawQuery)
	}
	assertWireHeaders(t, request)
	assertJSONEqual(t, request.Body, `{"innerRuleset":{"id":"honey-show-grade","mode":"scoring"},"targetOutcome":"rosette"}`)
	changeToFalse := false
	want := &ChangeableFactSuggestions{
		SuggestedChangeableFacts: []SuggestedChangeableFact{
			{Type: "hiveEntry", Field: "honeyWaterPercent", Kind: "number", HelpfulDirection: "decrease",
				ThresholdsInRules: []float64{18}, ReadByRuleIDs: []string{"dry-honey"}, AuthorMustAdd: []string{"stepSize", "lowestAllowed"}},
			{Type: "hiveEntry", Field: "jar.shape", Kind: "namedChoice", ChoicesInRules: []any{"round", float64(6)},
				HelpfulChoices: []any{"round"}, ReadByRuleIDs: []string{"jar"}, AuthorMustAdd: []string{}},
			{Type: "hiveEntry", Field: "isLabelled", Kind: "yesOrNo", ChangeTo: &changeToFalse,
				ReadByRuleIDs: []string{"label"}, AuthorMustAdd: []string{}},
			{Type: "hiveEntry", Field: "isSealed", Kind: "yesOrNo",
				ReadByRuleIDs: []string{"seal"}, AuthorMustAdd: []string{"changeTo"}},
		},
		ConditionsNotRead: []ConditionNotRead{{RuleID: "weight", Cause: "usesAFormula"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("result = %+v, want %+v", got, want)
	}
}

func TestSuggestChangeableFactsOmitsAnEmptyTargetOutcome(t *testing.T) {
	for name, options := range map[string]*SuggestChangeableFactsOptions{"nil": nil, "empty": {}} {
		t.Run(name, func(t *testing.T) {
			fake := newFakeBOE(t, cannedAnswer{200, `{"suggestedChangeableFacts":[],"conditionsNotRead":[]}`})
			client := newTestClient(t, fake)
			if _, err := client.SuggestChangeableFacts(context.Background(), honeyRuleset, options); err != nil {
				t.Fatalf("SuggestChangeableFacts: %v", err)
			}
			assertJSONEqual(t, fake.onlyRequest(t).Body, `{"innerRuleset":{"id":"honey-show-grade","mode":"scoring"}}`)
		})
	}
}

func TestSuggestChangeableFactsRefusesANilRuleset(t *testing.T) {
	fake := newFakeBOE(t, cannedAnswer{200, suggestionsAnswerBody})
	client := newTestClient(t, fake)
	if _, err := client.SuggestChangeableFacts(context.Background(), nil, nil); err == nil {
		t.Fatal("SuggestChangeableFacts(nil) succeeded")
	}
	if fake.requestCount() != 0 {
		t.Errorf("requests = %d, want 0", fake.requestCount())
	}
}

func TestSuggestChangeableFactsRefusal(t *testing.T) {
	fake := newFakeBOE(t, cannedAnswer{400, `{"error":"targetOutcome is required"}`})
	client := newTestClient(t, fake)
	_, err := client.SuggestChangeableFacts(context.Background(), honeyRuleset, nil)
	var apiErr *Error
	if !errors.As(err, &apiErr) || apiErr.StatusCode != 400 || apiErr.Message != "targetOutcome is required" {
		t.Fatalf("err = %v", err)
	}
}
