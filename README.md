# BOE Go SDK

The Go client for the BOE business rule engine. It registers rulesets, executes them against facts, runs batches and reads the decision log. Every call goes over the network to the BOE API.

## Install

```sh
go get boerules.com/go/sdk
```

The module needs Go 1.22 or later. It depends on the standard library only. The import path is `boerules.com/go/sdk` and the package name is `boe`.

## Register and execute a ruleset

```go
package main

import (
	"context"
	"fmt"
	"log"

	boe "boerules.com/go/sdk"
)

func main() {
	ctx := context.Background()
	client, err := boe.New() // reads BOE_API_KEY
	if err != nil {
		log.Fatal(err)
	}

	registered, err := client.Register(ctx, map[string]any{
		"id":   "credit-score",
		"mode": "scoring",
		"rules": []any{map[string]any{
			"id":     "income-score",
			"inputs": []any{map[string]any{"name": "a", "type": "Applicant"}},
			"then":   map[string]any{"score": []any{"multiply", 0.001, "$a.income"}},
		}},
	})
	if err != nil {
		log.Fatal(err)
	}

	facts := map[string]any{"Applicant": []any{map[string]any{"income": 72000}}}
	execution, err := client.Execute(ctx, registered.ShortCode, facts, &boe.ExecuteOptions{Version: registered.Version})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(string(execution.Result))
}
```

`Register` takes any value that encodes to a JSON object with `id` and `mode`: a map, a struct or a `json.RawMessage`. BOE computes the version. A register that repeats the latest content publishes nothing and answers that version.

`Execute` takes the short code, the facts and an optional `*boe.ExecuteOptions`. Pass `nil` to run the version live in the key's environment. `Result` holds the engine result as raw JSON. Decode it into your own type with `execution.DecodeResult(&target)`.

## Configure the client

`boe.New(opts...)` builds a client. `boe.New()` reads `BOE_API_KEY`. `boe.New(boe.WithAPIKey(key))` uses the key you pass. An empty `WithAPIKey` reads `BOE_API_KEY` too. `New` returns an error when both are empty.

| Option | Default |
|---|---|
| `boe.WithAPIKey(key)` | `BOE_API_KEY` |
| `boe.WithBaseURL(url)` | `BOE_BASE_URL`, then `https://api.boerules.com/v1`. Every call uses it, execute and batch included. |
| `boe.WithHTTPClient(httpClient)` | an `*http.Client` with a 30 second `Timeout` |
| `boe.WithMaxRetries(n)` | `3` |

Every method takes a `context.Context` first. Cancel the context or give it a deadline to bound a call across its retries. A `Client` is safe for concurrent use.

Every attempt has a time limit that covers the response body. The HTTP client's `Timeout` bounds each attempt. A client you pass with no `Timeout` relies on the context deadline, which bounds the whole call. With neither one, the SDK bounds each attempt at 30 seconds.

## Methods

| Method | Route |
|---|---|
| `Register` | `POST /register` |
| `Execute` | `POST /execute/{shortCode}` |
| `SubmitBatch` | `POST /execute-batch/{shortCode}` |
| `GetBatchStatus` | `GET /execute-batch/{batchCode}` |
| `GetBatchItems` | `GET /execute-batch/{batchCode}/items` |
| `PollBatch` | reads `GetBatchStatus` until the batch is `completed`, `partial` or `failed` |
| `ListExecutions` | `GET /executions` |
| `GetExecution` | `GET /executions/{executionId}` |
| `ReadRulesetVersion` | `GET /rulesets/{rulesetId}/versions/{version}` |
| `CompleteAgentAction` | `POST /agent-actions/{shortCode}/complete` |
| `CancelAgentAction` | `POST /agent-actions/{shortCode}/cancel` |
| `SuggestChangeableFacts` | `POST /changeable-fact-suggestions` |

`ListExecutions` answers one page. Pass its `NextPageCursor` as `PageCursor` to read the next one. An empty `NextPageCursor` marks the last page.

`ReadRulesetVersion` takes an exact version such as `1.4.0`, or `live`. The key must belong to the ruleset's project.

```go
read, err := client.ReadRulesetVersion(ctx, "9b0c6f7e-3d1a-4c55-8a51-2f0e6d4b7a10", "live")
if err != nil {
	return err
}
fmt.Println(read.Version, read.CompiledDefinitionSha256Hex)
```

## Report agent actions

These calls are not yet released. They serve an `agent-permissions` ruleset that sets `historyKeptBy` to `boe`.

Make one `actionId` per action and send it in `facts.action.actionId`. After an `allow`, run the action and report how it ended. The execute result carries `HostedHistory`. A nil `RecordedAction` means there is nothing to report.

```go
finalAmount := 20.5
completed, err := client.CompleteAgentAction(ctx, shortCode, "order-1042",
	&boe.CompleteAgentActionOptions{FinalAmount: &finalAmount})
```

Leave `FinalAmount` nil to count the checked amount. A pointer to `0` sends `0`. If the action never ran, call `client.CancelAgentAction(ctx, shortCode, "order-1042")`. The SDK sends your `actionId` as you wrote it, and a retry sends the same bytes.

## Set up path to yes

This call reads a `scoring`, `eligibility` or `policy` ruleset that you wrote and suggests a starting `changeableFacts` list for a `path-to-yes` ruleset.

```go
suggestions, err := client.SuggestChangeableFacts(ctx, innerRuleset,
	&boe.SuggestChangeableFactsOptions{TargetOutcome: "rosette"})
if err != nil {
	return err
}
for _, fact := range suggestions.SuggestedChangeableFacts {
	fmt.Println(fact.Field, fact.Kind, fact.AuthorMustAdd)
}
```

A `scoring` ruleset needs a `TargetOutcome`. Pass `nil` for `eligibility` or `policy` to use the default. `Kind` says which other fields are set. `ConditionsNotRead` lists the conditions BOE made no suggestion from.

To reach a different outcome in one run, set `TargetOutcome` on `boe.ExecuteOptions`.

A register answer may carry `RegisterWarnings`. It is nil when there are none.

## Handle errors

Every BOE refusal comes back as a `*boe.Error`. Read it with `errors.As`.

```go
_, err := client.Execute(ctx, shortCode, facts, nil)
var apiErr *boe.Error
switch {
case err == nil:
case errors.Is(err, boe.ErrRulesetNotLiveInEnvironment):
	log.Print("Promote a version into this key's environment.")
case errors.As(err, &apiErr) && errors.Is(err, boe.ErrFactValidation):
	for _, issue := range apiErr.ValidationErrors {
		log.Printf("%s: %s", issue.InstancePath, issue.Message)
	}
case errors.As(err, &apiErr):
	log.Printf("BOE answered %d %s: %s", apiErr.StatusCode, apiErr.Code, apiErr.Message)
default:
	log.Printf("BOE could not be reached: %v", err)
}
```

A `*boe.Error` carries these fields.

| Field | Holds |
|---|---|
| `StatusCode` | the HTTP status |
| `Code` | the refusal code, such as `ruleset_archived`, or empty |
| `Message` | the sentence BOE answered |
| `RequestID` | the id a register `500` carries, for support |
| `ValidationErrors` | the validation failures of an execute or report `400` |
| `SchemaError` | the compiler message for a stored input schema that does not compile |
| `Endpoint` | the URL the call went to |
| `Body` | the response body as BOE sent it |

`errors.Is` matches these values.

| Value | Status and code |
|---|---|
| `boe.ErrProductionKeyCannotRegister` | register `403` `production_environment_key_cannot_register` |
| `boe.ErrRulesetEngineModeMismatch` | register `409` `RULESET_ENGINE_MODE_MISMATCH` |
| `boe.ErrRulesetArchived` | register `409` and execute `410` `ruleset_archived` |
| `boe.ErrRulesetNotLiveInEnvironment` | execute `404` `ruleset_not_live_in_environment` |
| `boe.ErrSubscriptionLapsed` | execute and batch submit `429` `subscription_lapsed` |
| `boe.ErrSubscriptionMissing` | execute and batch submit `429` `subscription_missing` |
| `boe.ErrFactValidation` | execute or report `400` with `ValidationErrors` |
| `boe.ErrInvalidResponse` | a `2xx` whose body is empty or not valid JSON |
| `boe.ErrRulesetRecordsNoAgentActions` | report `400` `ruleset_records_no_agent_actions` |
| `boe.ErrHistoryKeptByCaller` | report `400` `history_kept_by_caller` |
| `boe.ErrHostedHistoryDoesNotFitRuleset` | execute `400` `hosted_history_does_not_fit_ruleset` |
| `boe.ErrActionNotFound` | report `404` `action_not_found` |
| `boe.ErrActionAlreadyCompleted` | execute and report `409` `action_already_completed` |
| `boe.ErrActionAlreadyCancelled` | execute `409` `action_already_cancelled` |
| `boe.ErrActionIDReused` | execute `409` `action_id_reused` |
| `boe.ErrActionIDExpired` | execute `409` `action_id_expired` |
| `boe.ErrHostedHistoryAboveActionCap` | execute `422` `hosted_history_above_action_cap` |
| `boe.ErrHostedHistoryBusy` | execute and report `503` `hosted_history_busy` |
| `boe.ErrHostedHistoryUnavailable` | execute and report `503` `hosted_history_unavailable` |
| `boe.ErrAgentActionReportOutcomeUnknown` | report `503` `agent_action_report_outcome_unknown` |

A code with no value here still arrives in `Code`.

A call that gets no answer returns the transport error, wrapped with the method and URL. `errors.Is(err, context.DeadlineExceeded)` and `errors.Is(err, context.Canceled)` read it.

## Retries

The client retries a network failure, a client timeout, and the statuses `500`, `502`, `503` and `504`. It waits 100 ms before the first retry and doubles the wait each time. It stops after `3` retries and answers the last error.

Every other status returns at once. `429` is final. A `2xx` with a bad body is final, because the call may have taken effect.

Register and the agent action reports are safe to retry. An execute retried after a lost response runs the ruleset again, and the decision log records both runs.

## Request headers

Every request sends `Authorization: Bearer <api key>`, `Content-Type: application/json`, `X-BOE-SDK: go` and `X-BOE-SDK-Version` set to `boe.SDKVersion`.

## Versioning

The module is at `v0`. Minor releases may change the API until `v1`.

## License

MIT. See [LICENSE](LICENSE).
