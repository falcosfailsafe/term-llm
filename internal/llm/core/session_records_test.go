package core_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/term-llm/term-llm/internal/llm/core"
	"github.com/term-llm/term-llm/internal/testutil"
)

// recordedChat is one session whose engine can be replaced, as by a restart.
type recordedChat struct {
	t       *testing.T
	records *testutil.SessionRecords
	sent    *core.SentTurnContext
	history []core.Message
}

func newRecordedChat(t *testing.T) *recordedChat {
	c := &recordedChat{t: t, records: &testutil.SessionRecords{}, history: []core.Message{core.SystemText("system")}}
	c.restart()
	return c
}

func (c *recordedChat) restart() {
	c.sent = &core.SentTurnContext{Records: core.SessionRecords{Store: c.records}}
}

func (c *recordedChat) request(current core.TurnContext, added ...core.Message) []string {
	c.history = append(c.history, added...)
	return requestTexts(c.sent.Insert("session", c.history, current, false))
}

func requestTexts(messages []core.Message) []string {
	var texts []string
	for _, message := range messages {
		texts = append(texts, core.MessageText(message)+core.CollectToolResultText(message.Parts))
	}
	return texts
}

func (c *recordedChat) want(step string, got []string, want ...string) {
	c.t.Helper()
	if !slices.Equal(got, want) {
		c.t.Fatalf("%s:\n got  %q\n want %q", step, got, want)
	}
}

func toolResult(id string) core.Message { return core.ToolResultMessage(id, "tool", id, nil) }

func TestTurnContextSurvivesRestart(t *testing.T) {
	c := newRecordedChat(t)
	running := core.CodeModeRoster([]core.CodeModeCellSummary{{CellID: "cell", Status: "running", Live: true}})
	c.request(core.TurnContext{Discovery: "jira"}, core.UserText("first"))
	c.request(core.TurnContext{Discovery: "jira, browser", Recall: "recall"}, core.AssistantText("one"), toolResult("connected"))
	saves := c.records.Saves()
	c.request(core.TurnContext{Discovery: "jira, browser", Recall: "recall"}, core.AssistantText("two"), toolResult("used"))
	if got := c.records.Saves(); got != saves {
		t.Fatalf("saved %d times for a step without news", got-saves)
	}
	before := c.request(core.TurnContext{Discovery: "jira, browser", Scripts: running, Recall: "recall"}, core.AssistantText("done"), core.UserText("second"))
	c.want("before the restart", before,
		"system", "jira", "first", "one", "connected", "jira, browser", "recall", "two", "used", "done", running, "second")

	// Scripts end with the process.
	c.restart()
	after := c.request(core.TurnContext{Discovery: "jira, browser", Recall: "recall"}, core.AssistantText("ok"), core.UserText("third"))
	if n := len(before); len(after) != n+3 || !slices.Equal(after[:n], before) || !strings.Contains(after[n+1], "none") || after[n+2] != "third" {
		t.Fatalf("after the restart:\n got  %q\n want %q, the reply, that there are no scripts, and the message", after, before)
	}
	c.restart()
	c.want("same request after another restart", c.request(core.TurnContext{Discovery: "jira, browser", Recall: "recall"}), after...)
}

func TestTurnContextRecordMustMatchTranscript(t *testing.T) {
	c := newRecordedChat(t)
	c.request(core.TurnContext{Discovery: "jira"}, core.UserText("first"))
	c.request(core.TurnContext{Discovery: "jira, browser"}, core.AssistantText("ok"), core.UserText("second"))

	c.restart()
	undone := slices.Clone(c.history[:3])
	c.history = append(slices.Clone(undone), core.UserText("other"))
	c.want("another message after an undo", c.request(core.TurnContext{Discovery: "jira, browser"}),
		"system", "jira", "first", "ok", "jira, browser", "other")

	c.restart()
	c.history = []core.Message{core.SystemText("system"), core.UserText("summary"), core.AssistantText("ok"), core.UserText("next")}
	c.want("after compaction", c.request(core.TurnContext{Discovery: "jira, browser"}),
		"system", "summary", "ok", "jira, browser", "next")
}

func TestTurnContextFollowsOtherEngine(t *testing.T) {
	c := newRecordedChat(t)
	jira := core.TurnContext{Discovery: "jira"}
	c.request(jira, core.UserText("first"))
	first := c.sent
	c.restart()
	c.request(core.TurnContext{Discovery: "jira, browser"}, core.AssistantText("ok"), core.UserText("second"))
	c.sent = first
	c.want("back on the first engine", c.request(core.TurnContext{Discovery: "jira, browser"}, core.AssistantText("ok"), core.UserText("third")),
		"system", "jira", "first", "ok", "jira, browser", "second", "ok", "third")
}

func TestTurnContextPreviewIsNotRecorded(t *testing.T) {
	c := newRecordedChat(t)
	history := []core.Message{core.UserText("first")}
	got := requestTexts(c.sent.Insert("session", history, core.TurnContext{Discovery: "jira"}, true))
	c.want("preview", got, "jira", "first")
	if c.records.Saves() != 0 {
		t.Fatal("a preview was recorded as sent")
	}
}

func TestTurnContextWithoutWorkingRecords(t *testing.T) {
	c := newRecordedChat(t)
	c.records.Err = errors.New("disk full")
	c.request(core.TurnContext{Discovery: "jira"}, core.UserText("first"))
	c.want("same engine", c.request(core.TurnContext{Discovery: "jira"}, core.AssistantText("ok"), core.UserText("second")),
		"system", "jira", "first", "ok", "second")
	c.restart()
	// Whatever was sent earlier is unknown, so only the end may change.
	c.want("after a restart", c.request(core.TurnContext{Discovery: "jira"}, core.AssistantText("ok"), core.UserText("third")),
		"system", "first", "ok", "second", "ok", "jira", "third")
}
