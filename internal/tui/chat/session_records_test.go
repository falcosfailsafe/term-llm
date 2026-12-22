package chat

import (
	"path/filepath"
	"testing"

	"github.com/term-llm/term-llm/internal/llm/core"
	"github.com/term-llm/term-llm/internal/llm/engine"
	"github.com/term-llm/term-llm/internal/llm/mockprovider"
	"github.com/term-llm/term-llm/internal/session"
	"github.com/term-llm/term-llm/internal/testutil"
)

// Switching models replaces the engine. A later restart must still know what
// the new one sent.
func TestReplaceEngineKeepsSessionRecords(t *testing.T) {
	store := testutil.NewSessionInputStore(t, filepath.Join(t.TempDir(), "sessions.db"))
	sess := &session.Session{ID: session.NewID(), Provider: "mock", Model: "mock-model"}
	if err := store.Create(t.Context(), sess); err != nil {
		t.Fatal(err)
	}
	m := &Model{store: store, engine: engine.NewEngine(mockprovider.NewMockProvider("old"), nil)}
	m.replaceEngine(engine.NewEngine(mockprovider.NewMockProvider("new"), nil))
	m.engine.SessionRecords().Save(sess.ID, "probe", "kept")
	var got string
	if !(core.SessionRecords{Store: session.EngineRecords(store)}).Load(sess.ID, "probe", &got) || got != "kept" {
		t.Fatalf("session storage has %q, want what the replacement engine saved", got)
	}
}
