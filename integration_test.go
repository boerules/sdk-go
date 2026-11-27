//go:build integration

package boe

import (
	"context"
	"os"
	"testing"
	"time"
)

// TestIntegrationRegisterAndExecute registers a scoring ruleset and executes
// it against the real BOE API. It reads BOE_API_KEY and BOE_BASE_URL, and
// skips when BOE_API_KEY is unset. The key must be a project key bound to Dev.
//
//	BOE_API_KEY=boe_... go test -tags integration -run Integration ./...
func TestIntegrationRegisterAndExecute(t *testing.T) {
	if os.Getenv("BOE_API_KEY") == "" {
		t.Skip("BOE_API_KEY is unset")
	}
	client, err := New("")
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()

	registered, err := client.Register(ctx, map[string]any{
		"id":   "sdk-go-integration-credit-score",
		"mode": "scoring",
		"rules": []any{map[string]any{
			"id":     "income-score",
			"inputs": []any{map[string]any{"name": "a", "type": "Applicant"}},
			"then":   map[string]any{"score": []any{"multiply", 0.001, "$a.income"}},
		}},
	})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	if registered.ShortCode == "" || registered.Version == "" || registered.ExecuteURL == "" {
		t.Fatalf("Register answered %+v", registered)
	}

	execution, err := client.Execute(ctx, registered.ShortCode,
		map[string]any{"Applicant": []any{map[string]any{"income": 72000}}},
		&ExecuteOptions{Version: registered.Version})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if execution.ExecutionID == "" || execution.Version != registered.Version || execution.EngineMode != "scoring" || len(execution.Result) == 0 {
		t.Fatalf("Execute answered %+v", execution)
	}
}
