package boe

import (
	"context"
	"errors"
	"net/http"
)

// SuggestChangeableFactsOptions are the optional settings of one
// SuggestChangeableFacts call. A nil pointer sends none of them.
type SuggestChangeableFactsOptions struct {
	// TargetOutcome is the outcome to reach. It is a tier id for a scoring
	// ruleset, where BOE requires it. Empty means "eligible" for eligibility
	// and "permit" for policy.
	TargetOutcome string
}

// ChangeableFactSuggestions is the answer to SuggestChangeableFacts.
type ChangeableFactSuggestions struct {
	SuggestedChangeableFacts []SuggestedChangeableFact `json:"suggestedChangeableFacts"`
	// ConditionsNotRead lists the conditions BOE made no suggestion from.
	ConditionsNotRead []ConditionNotRead `json:"conditionsNotRead"`
}

// SuggestedChangeableFact is one fact a person may be able to change. Kind
// says which of the other fields BOE filled.
type SuggestedChangeableFact struct {
	// Type is the fact type.
	Type string `json:"type"`
	// Field is the path of the fact, dotted for a nested one.
	Field string `json:"field"`
	// Kind is "number", "namedChoice" or "yesOrNo".
	Kind string `json:"kind"`
	// HelpfulDirection is set for a number. It is "increase", "decrease", or
	// "unclear" when the rules disagree.
	HelpfulDirection string `json:"helpfulDirection,omitempty"`
	// ThresholdsInRules is set for a number.
	ThresholdsInRules []float64 `json:"thresholdsInRules,omitempty"`
	// ChoicesInRules is set for a named choice. Each is a string or a float64.
	ChoicesInRules []any `json:"choicesInRules,omitempty"`
	// HelpfulChoices is set for a named choice. Each is a string or a float64.
	HelpfulChoices []any `json:"helpfulChoices,omitempty"`
	// ChangeTo is set for a yes or no fact. It is nil when the rules disagree.
	ChangeTo *bool `json:"changeTo,omitempty"`
	// ReadByRuleIDs are the rules, criteria or policies that read the fact.
	ReadByRuleIDs []string `json:"readByRuleIds"`
	// AuthorMustAdd names the changeableFacts members you write yourself.
	AuthorMustAdd []string `json:"authorMustAdd"`
}

// ConditionNotRead is one condition BOE made no suggestion from.
type ConditionNotRead struct {
	// RuleID is the id of the rule, criterion, policy or override that holds
	// the condition.
	RuleID string `json:"ruleId"`
	// Cause says why, such as "usesAFormula" or "comparesTwoFacts".
	Cause string `json:"cause"`
}

type changeableFactSuggestionsRequestBody struct {
	InnerRuleset  any    `json:"innerRuleset"`
	TargetOutcome string `json:"targetOutcome,omitempty"`
}

// SuggestChangeableFacts reads the conditions of innerRuleset and suggests a
// starting changeableFacts list for a path-to-yes ruleset. BOE runs no engine,
// stores nothing and counts no test run.
//
// innerRuleset is the authored source of a scoring, eligibility or policy
// ruleset: any value that encodes to a JSON object. opts may be nil.
func (client *Client) SuggestChangeableFacts(ctx context.Context, innerRuleset any, opts *SuggestChangeableFactsOptions) (*ChangeableFactSuggestions, error) {
	if innerRuleset == nil {
		return nil, errors.New("boe: SuggestChangeableFacts needs an inner ruleset")
	}
	body := changeableFactSuggestionsRequestBody{InnerRuleset: innerRuleset}
	if opts != nil {
		body.TargetOutcome = opts.TargetOutcome
	}
	var suggestions ChangeableFactSuggestions
	if err := client.send(ctx, http.MethodPost, client.baseURL+"/changeable-fact-suggestions", body, &suggestions); err != nil {
		return nil, err
	}
	return &suggestions, nil
}
