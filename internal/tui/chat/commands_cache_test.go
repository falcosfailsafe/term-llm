package chat

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/term-llm/term-llm/internal/llm/core"
	"github.com/term-llm/term-llm/internal/llm/engine"
	"github.com/term-llm/term-llm/internal/llm/mockprovider"
	"github.com/term-llm/term-llm/internal/session"
)

type cacheLifetimeProvider struct {
	*mockprovider.MockProvider
	extended chan bool
}

func (p *cacheLifetimeProvider) Stream(ctx context.Context, req core.Request) (core.Stream, error) {
	p.extended <- core.UseExtendedPromptCache(ctx, req)
	return p.MockProvider.Stream(ctx, req)
}

func TestCacheCommandAppliesToTheNextTurn(t *testing.T) {
	store, err := session.NewStore(session.Config{Enabled: true, Path: filepath.Join(t.TempDir(), "sessions.db")})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	m := newTestChatModel(false)
	m.store = store
	m.sess = &session.Session{ID: "chat", Provider: "mock", Model: "mock-model", Mode: session.ModeChat}
	if err := store.Create(t.Context(), m.sess); err != nil {
		t.Fatal(err)
	}

	run := func(input, want string) {
		t.Helper()
		if !isStreamingLocalSlashCommand(input) {
			t.Fatalf("%q isn't available during a turn", input)
		}
		_, _ = m.ExecuteCommand(input)
		if !strings.Contains(m.footerMessage, want) {
			t.Fatalf("%s footer = %q, want %q", input, m.footerMessage, want)
		}
	}
	run("/cache 1h", "only applies to Claude")

	mock := mockprovider.NewMockProvider("mock").WithCapabilities(core.Capabilities{ToolCalls: true, ExtendedPromptCache: true})
	provider := &cacheLifetimeProvider{MockProvider: mock.AddTextResponse("answer"), extended: make(chan bool, 4)}
	m.provider = provider
	m.engine = engine.NewEngine(provider, nil)
	run("/cache", "auto (now 5 minutes")
	run("/cache 2h", "Usage: /cache")
	run("/cache 1h", "set to 1 hour")

	go m.startStream("hello")()
	select {
	case extended := <-provider.extended:
		if !extended {
			t.Fatal("turn ignored /cache 1h")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no provider request")
	}
}
