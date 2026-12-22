package compactions

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/term-llm/term-llm/internal/llm/core"
	"github.com/term-llm/term-llm/internal/llm/engine"
	"github.com/term-llm/term-llm/internal/session"
)

type transcript struct{ rows []session.Message }

func (t *transcript) add(message core.Message, tail bool) {
	row := *session.NewMessage("s1", message, len(t.rows))
	row.ID, row.CompactionTail = int64(100+len(t.rows)), tail
	t.rows = append(t.rows, row)
}

func (t *transcript) step(tail bool, id, output string) {
	t.add(core.Message{Role: core.RoleAssistant, Parts: []core.Part{{Type: core.PartToolCall, ToolCall: &core.ToolCall{ID: id, Name: "shell"}}}}, tail)
	t.add(core.Message{Role: core.RoleTool, Parts: []core.Part{{Type: core.PartToolResult, ToolResult: &core.ToolResult{ID: id, Content: output}}}}, tail)
}

func (t *transcript) summary(body string, info *core.CompactionInfo) {
	message := core.UserText(engine.SummaryPrefix + "<SUMMARY_AND_NEXT_ACTIONS>\n" + body + "\n</SUMMARY_AND_NEXT_ACTIONS>")
	message.Parts[0].Compaction = info
	t.add(message, false)
}

const condensedNote = engine.CondensedHistoryPrefix + " because it was too large to send in full."

func TestDescribeCondensedCountsToolOutputPerTurn(t *testing.T) {
	var log transcript
	log.add(core.UserText("first"), false) // 100
	log.step(false, "a", "aaaa")
	log.step(false, "b", "bbbb")
	log.add(core.UserText("second"), false) // 105
	log.step(false, "c", "cccccccc")
	log.step(false, "a", "again") // The provider reused an ID from the first turn.
	log.add(core.UserText("third"), false)
	log.add(core.UserText("Conversation started"), false)
	log.rows[len(log.rows)-1].Role = core.RoleDeveloper
	boundary := len(log.rows) - 1
	log.summary(condensedNote, nil)
	log.step(true, "c", "ccXcc")
	log.step(true, "a", "again")

	got, ok := Describe(log.rows, boundary)
	if !ok || got.Kept != nil || !strings.Contains(got.Raw, condensedNote) {
		t.Fatalf("Describe = %+v, %v", got, ok)
	}
	want := []Turn{
		{MessageID: 100, Text: "first", Bytes: 8, LeftOut: 2},
		{MessageID: 105, Text: "second", Bytes: 13, KeptBytes: 10, Whole: 1, Shortened: 1},
	}
	if !reflect.DeepEqual(got.Turns, want) {
		t.Fatalf("turns = %+v\nwant    %+v", got.Turns, want)
	}
}

// A second compaction can only have removed what the first one left behind,
// and must link carried-over output to the visible message, not its copy.
func TestDescribeCondensedAfterEarlierCompaction(t *testing.T) {
	var log transcript
	log.add(core.UserText("first"), false) // 100
	log.step(false, "a", "aaaa")
	log.add(core.UserText("second"), false) // 103
	log.step(false, "b", "bbbb")
	log.summary("## Objective\n- Ship it", nil)
	log.add(core.UserText("second"), true)
	log.step(true, "b", "bbbb")
	log.add(core.UserText("third"), false) // 110
	log.step(false, "c", "cc")
	log.summary(condensedNote, nil)
	log.step(true, "c", "cc")

	got, ok := Describe(log.rows, 7)
	if !ok {
		t.Fatal("second compaction not found")
	}
	want := []Turn{
		{MessageID: 103, Text: "second", Bytes: 4, LeftOut: 1},
		{MessageID: 110, Text: "third", Bytes: 2, KeptBytes: 2, Whole: 1},
	}
	if !reflect.DeepEqual(got.Turns, want) {
		t.Fatalf("turns = %+v\nwant    %+v", got.Turns, want)
	}
}

// What an earlier compaction shortened counts at the size it left.
func TestDescribeCondensedTwiceComparesWithWhatWasInContext(t *testing.T) {
	var log transcript
	log.add(core.UserText("first"), false) // 100
	log.step(false, "a", "aaaaaaaa")
	log.step(false, "b", "bbbbbbbb")
	log.summary(condensedNote, nil)
	log.step(true, "a", "aaaa")
	log.step(true, "b", "bbbb")
	log.add(core.UserText("second"), false)
	boundary := len(log.rows)
	log.summary(condensedNote, nil)
	log.step(true, "a", "aaaa")
	log.step(true, "b", "bb")

	got, _ := Describe(log.rows, boundary)
	want := []Turn{{MessageID: 100, Text: "first", Bytes: 8, KeptBytes: 6, Whole: 1, Shortened: 1}}
	if !reflect.DeepEqual(got.Turns, want) {
		t.Fatalf("turns = %+v\nwant    %+v", got.Turns, want)
	}
}

func TestDescribeCondensedListsTurnsWithoutTools(t *testing.T) {
	var log transcript
	log.add(core.UserText("first"), false) // 100
	log.add(core.AssistantText("one"), false)
	log.add(core.UserText("second"), false) // 102
	log.add(core.AssistantText("two"), false)
	log.add(core.UserText("third"), false)
	log.summary(condensedNote, nil)

	got, _ := Describe(log.rows, 0)
	want := []Turn{{MessageID: 100, Text: "first"}, {MessageID: 102, Text: "second"}}
	if !reflect.DeepEqual(got.Turns, want) {
		t.Fatalf("turns = %+v\nwant    %+v", got.Turns, want)
	}
}

// An earlier compaction's tail carries turns without tools too.
func TestDescribeCondensedTwiceListsCarriedTurnsWithoutTools(t *testing.T) {
	var log transcript
	log.add(core.UserText("dropped"), false)
	log.add(core.AssistantText("zero"), false)
	log.add(core.UserText("first"), false) // 102
	log.add(core.AssistantText("one"), false)
	log.summary("## Objective\n- Ship it", nil)
	log.add(core.UserText("first"), true)
	log.add(core.AssistantText("one"), true)
	log.add(core.UserText("second"), false)
	boundary := len(log.rows)
	log.summary(condensedNote, nil)

	got, _ := Describe(log.rows, boundary)
	if want := []Turn{{MessageID: 102, Text: "first"}}; !reflect.DeepEqual(got.Turns, want) {
		t.Fatalf("turns = %+v\nwant    %+v", got.Turns, want)
	}
}

func TestDescribeKeptFindsTheFirstOfRepeatedMessages(t *testing.T) {
	image := core.Message{Role: core.RoleUser, Parts: []core.Part{{Type: core.PartImage, ImagePath: "a.png"}}}
	hidden := core.Message{Role: core.RoleUser, Parts: []core.Part{{Type: core.PartStallGuardNudge}, {Type: core.PartText, Text: "continue"}}}
	var log transcript
	log.add(core.UserText("start"), false) // 100
	log.step(false, "1", "r1")             // 101
	log.add(hidden, false)
	log.add(core.UserText("continue"), false) // 104
	log.add(hidden, false)                    // Repeats the prompt but is not in the transcript.
	log.step(false, "1", "r2")
	log.add(image, false) // 108
	log.add(core.UserText("continue"), false)
	log.step(false, "1", "r3")
	for name, tc := range map[string]struct {
		from int
		want Kept
	}{
		"call ID":     {1, Kept{Steps: 3, Messages: 6, MessageID: 101, PromptID: 100}},
		"hidden":      {3, Kept{Steps: 2, Messages: 5, MessageID: 104, PromptID: 104}},
		"prompt text": {4, Kept{Steps: 2, Messages: 5, MessageID: 104, PromptID: 104}},
		"image only":  {8, Kept{Steps: 1, Messages: 3, MessageID: 108, PromptID: 108}},
	} {
		compacted := transcript{rows: append([]session.Message(nil), log.rows...)}
		compacted.summary("## Objective\n- Ship it", nil)
		for _, row := range log.rows[tc.from:] {
			compacted.add(row.ToLLMMessage(), true)
		}
		if got, _ := Describe(compacted.rows, 0); !reflect.DeepEqual(got.Kept, &tc.want) {
			t.Errorf("%s: kept = %+v, want %+v", name, got.Kept, tc.want)
		}
	}
}

// Sessions saved before tails were marked still show what was kept.
func TestDescribeFindsUnmarkedTail(t *testing.T) {
	var log transcript
	log.add(core.UserText("go"), false) // 100
	log.step(false, "a", "aaaa")
	log.summary("## Objective\n- Ship it", nil)
	log.add(core.AssistantText(engine.CompactionAckText), false)
	log.step(false, "a", "aaaa")
	log.step(false, "b", "new work")

	got, _ := Describe(log.rows, 0)
	if want := (&Kept{Steps: 1, Messages: 1, MessageID: 101, PromptID: 100}); !reflect.DeepEqual(got.Kept, want) {
		t.Fatalf("kept = %+v, want %+v", got.Kept, want)
	}
}

func TestDescribeSummaryLinksKeptStepsToTheTranscript(t *testing.T) {
	var log transcript
	log.add(core.UserText("go"), false) // 100
	log.step(false, "a", "aaaa")
	log.step(false, "b", "bbbb") // 103
	log.step(false, "c", "cccc")
	log.summary("## Objective\n- Ship it", &core.CompactionInfo{Kind: core.CompactionSummary})
	log.step(true, "b", "bbbb")
	log.step(true, "c", "cccc")
	log.step(false, "d", "new work")

	got, ok := Describe(log.rows, 0)
	if !ok || got.Turns != nil {
		t.Fatalf("Describe = %+v, %v", got, ok)
	}
	if want := (&Kept{Steps: 2, Messages: 2, MessageID: 103, PromptID: 100}); !reflect.DeepEqual(got.Kept, want) {
		t.Fatalf("kept = %+v, want %+v", got.Kept, want)
	}
}

func TestInfoRecognizesOlderSummaries(t *testing.T) {
	wrap := func(body string) core.Part {
		return core.Part{Type: core.PartText, Text: engine.SummaryPrefix + "<SUMMARY_AND_NEXT_ACTIONS>\n" + body + "\n</SUMMARY_AND_NEXT_ACTIONS>"}
	}
	for body, want := range map[string]string{condensedNote: core.CompactionCondensed, "## Objective\n- x": core.CompactionSummary} {
		if got := Info(wrap(body)); got == nil || got.Kind != want {
			t.Errorf("Info(%q) = %+v, want kind %q", body, got, want)
		}
	}
	for _, part := range []core.Part{wrap("Trimmed after inactivity."), {Type: core.PartText, Text: condensedNote}} {
		if got := Info(part); got != nil {
			t.Errorf("Info(%q) = %+v, want nil", part.Text, got)
		}
	}
}

func TestHandleDetailsRejectsBadRequests(t *testing.T) {
	for _, tc := range []struct {
		method, sequence string
		want             int
	}{
		{http.MethodPost, "1", http.StatusMethodNotAllowed},
		{http.MethodGet, "x", http.StatusBadRequest},
		{http.MethodGet, "-1", http.StatusBadRequest},
		{http.MethodGet, "1", http.StatusNotFound},
	} {
		response := httptest.NewRecorder()
		HandleDetails(response, httptest.NewRequest(tc.method, "/", nil), nil, "s1", tc.sequence)
		if response.Code != tc.want {
			t.Errorf("%s %q = %d, want %d", tc.method, tc.sequence, response.Code, tc.want)
		}
	}
}
