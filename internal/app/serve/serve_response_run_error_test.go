package serve

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/term-llm/term-llm/internal/llm/core"
	"github.com/term-llm/term-llm/internal/llm/engine"
	"github.com/term-llm/term-llm/internal/llm/mockprovider"
)

// Every response-run surface, including a failed model swap, reports a storage
// failure as the server's fault rather than the client's.
func TestResponseRunErrorType(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{
		{fmt.Errorf("run: %w", context.DeadlineExceeded), "timeout_error"},
		{errServeSessionBusy, "conflict_error"},
		{fmt.Errorf("%w: disk full", errServeSessionPersistence), "server_error"},
		{fmt.Errorf("run: %w", &core.HistoryTooLargeError{Cause: errors.New("prompt is too long")}), "history_too_large"},
		{errors.New("bad input"), "invalid_request_error"},
	} {
		if got := responseRunErrorType(tc.err); got != tc.want {
			t.Errorf("responseRunErrorType(%v) = %q, want %q", tc.err, got, tc.want)
		}
	}
}

func TestRecoveredFailureKeepsItsErrorType(t *testing.T) {
	failure := map[string]any{"type": "history_too_large", "message": "prompt is too long"}
	for name, payload := range map[string]map[string]any{
		"error":    {"error": failure},
		"response": {"response": map[string]any{"error": failure}},
	} {
		run := &responseRun{}
		run.applyRecoveryResponseFailed("response.failed", payload)
		messages, _ := run.recoveryPayloadLocked()["messages"].([]map[string]any)
		if len(messages) != 1 || messages[0]["error_type"] != "history_too_large" {
			t.Errorf("%s: recovered messages = %v", name, messages)
		}
	}
}

func TestRunDismissesFailedCompaction(t *testing.T) {
	published := 0
	provider := mockprovider.NewMockProvider("mock").AddError(errors.New("offline"))
	rt := &serveRuntime{provider: provider, engine: engine.NewEngine(provider, nil)}
	rt.activity.publish = func() { published++ }
	rt.beginCompactionActivity()
	rt.dismissFailedCompaction()
	if got := rt.activitySnapshot(); got == nil || got.Status != "running" {
		t.Fatalf("running attempt = %+v", got)
	}
	rt.finishCompactionActivity(errors.New("rate limited"))
	published = 0
	// Even a run that fails moves the conversation on.
	if _, err := rt.Run(context.Background(), false, false, []core.Message{core.UserText("hi")}, core.Request{}); err == nil {
		t.Fatal("run succeeded")
	}
	if got := rt.activitySnapshot(); got.Status != "cancelled" || got.Error != "" || got.Revision != 3 || published != 1 {
		t.Fatalf("after a run: activity = %+v, published %d times", got, published)
	}
}
