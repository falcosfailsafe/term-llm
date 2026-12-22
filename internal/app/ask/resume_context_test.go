package ask

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	appserve "github.com/term-llm/term-llm/internal/app/serve"
	"github.com/term-llm/term-llm/internal/config"
	"github.com/term-llm/term-llm/internal/llm/core"
	"github.com/term-llm/term-llm/internal/llm/mockprovider"
	"github.com/term-llm/term-llm/internal/session"
	"github.com/term-llm/term-llm/internal/testutil"
)

// Every `ask --resume` is a new process. It must repeat what the last one sent,
// including what the transcript doesn't store, or the provider's cache is lost.
func TestAskResumeRepeatsSentMessages(t *testing.T) {
	t.Cleanup(appserve.SwapProcessSessionInputs(appserve.NewSessionInputCoordinator()))
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("CODEX_HOME", filepath.Join(home, "codex"))
	t.Chdir(t.TempDir())
	path := seedAskSessionDB(t, filepath.Join(home, "sessions.db"))
	skill := filepath.Join(home, "term-llm", "skills", "house-style")
	if err := os.MkdirAll(skill, 0o700); err != nil {
		t.Fatal(err)
	}
	for file, body := range map[string]string{
		filepath.Join(home, "term-llm", "config.yaml"): fmt.Sprintf("default_provider: mock\nproviders: {mock: {model: mock-model}}\nsessions: {enabled: true, path: %q}\n", path),
		filepath.Join(skill, "SKILL.md"):               "---\nname: house-style\ndescription: How we write.\n---\nSign every message.\n",
	} {
		if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	store := testutil.NewSessionInputStore(t, path)
	sess := &session.Session{ID: session.NewID(), CWD: t.TempDir(), Provider: "mock", ProviderKey: "mock", Model: "mock-model", Mode: session.ModeAsk}
	if err := store.Create(t.Context(), sess); err != nil {
		t.Fatal(err)
	}

	var sent []core.Message
	for _, prompt := range []string{"Write a note as /house-style asks.", "And another.", "One more."} {
		provider := mockprovider.NewMockProvider("mock").WithCapabilities(core.Capabilities{ToolCalls: true}).AddTextResponse("Done.")
		var output bytes.Buffer
		deps := testDependencies(&output, &output)
		deps.SessionStore.DBPath = path
		deps.NewProvider = func(*config.Config, bool) (core.Provider, error) { return provider, nil }
		opts := Options{Resume: sess.ID, Skills: "all", Text: true, Porcelain: true, MaxTurns: 5, Changed: FlagState{Resume: true}}
		if err := Run(t.Context(), []string{prompt}, opts, deps); err != nil {
			t.Fatalf("%s: %v\n%s", prompt, err, output.String())
		}
		requests := provider.RecordedRequests()
		if len(requests) != 1 {
			t.Fatalf("%s: %d requests, want 1", prompt, len(requests))
		}
		got := requests[0].Messages
		if n := len(sent); n > len(got) || !reflect.DeepEqual(texts(got[:n]), texts(sent)) {
			t.Fatalf("%s: changed messages already sent:\n before %q\n after  %q", prompt, texts(sent), texts(got))
		}
		if all := strings.Join(texts(got), "\n"); strings.Count(all, "Sign every message.") != 1 {
			t.Fatalf("%s: want the skill's instructions once: %q", prompt, all)
		}
		sent = got
	}
}

func texts(messages []core.Message) []string {
	out := make([]string, len(messages))
	for i, message := range messages {
		out[i] = string(message.Role) + ": " + core.MessageText(message)
	}
	return out
}
