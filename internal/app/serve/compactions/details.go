package compactions

import (
	"reflect"
	"slices"

	"github.com/term-llm/term-llm/internal/llm/core"
	"github.com/term-llm/term-llm/internal/session"
	"github.com/term-llm/term-llm/internal/session/promptnav"
)

// Details is what one compaction gave the model.
type Details struct {
	Raw   string `json:"raw"`             // The summary message exactly as sent.
	Turns []Turn `json:"turns,omitempty"` // Condensed histories only.
	Kept  *Kept  `json:"kept,omitempty"`  // Model-written summaries only.
}

// Turn is a user message and how much of its tool output survived.
type Turn struct {
	MessageID int64  `json:"message_id"`
	Text      string `json:"text"`
	Bytes     int    `json:"bytes"`
	KeptBytes int    `json:"kept_bytes"`
	Whole     int    `json:"whole"`
	Shortened int    `json:"shortened"`
	LeftOut   int    `json:"left_out"`
}

// Kept is the recent history that followed the summary unchanged.
type Kept struct {
	Steps    int `json:"steps"` // Assistant messages that called tools.
	Messages int `json:"messages"`
	// MessageID is the first kept message where the transcript shows it, and
	// PromptID the user message before it. Either is zero when unknown.
	MessageID int64 `json:"message_id,omitempty"`
	PromptID  int64 `json:"prompt_id,omitempty"`
}

// Describe reports the compaction whose summary is the first at or after
// sequence. ok is false when there is none.
func Describe(rows []session.Message, sequence int) (details Details, ok bool) {
	rows = session.MarkCompactionDisplayTails(rows) // Older rows may be unmarked.
	summary := slices.IndexFunc(rows, func(row session.Message) bool {
		return row.Sequence >= sequence && session.IsInternalCompactionSummaryMessage(row)
	})
	if summary < 0 {
		return Details{}, false
	}
	previous := summary - 1
	for previous >= 0 && !session.IsInternalCompactionSummaryMessage(rows[previous]) {
		previous--
	}
	kept := tail(rows, summary)
	details.Raw = core.MessageText(rows[summary].ToLLMMessage())
	if info := messageInfo(rows[summary]); info != nil && info.Kind == core.CompactionCondensed {
		details.Turns = turns(rows, previous, summary, kept)
	} else {
		details.Kept = describeKept(rows[:summary], kept)
	}
	return details, true
}

// tail returns the rows after a summary that repeat earlier messages.
func tail(rows []session.Message, summary int) []session.Message {
	end := summary + 1
	for end < len(rows) && rows[end].CompactionTail {
		end++
	}
	return rows[summary+1 : end]
}

func toolResults(rows []session.Message) map[string][]*core.ToolResult {
	byID := map[string][]*core.ToolResult{}
	for i := range rows {
		for _, part := range rows[i].Parts {
			if part.ToolResult != nil {
				byID[part.ToolResult.ID] = append(byID[part.ToolResult.ID], part.ToolResult)
			}
		}
	}
	return byID
}

// takeLast pops the newest result, because call IDs can repeat across turns.
func takeLast(byID map[string][]*core.ToolResult, id string) *core.ToolResult {
	results := byID[id]
	if len(results) == 0 {
		return nil
	}
	byID[id] = results[:len(results)-1]
	return results[len(results)-1]
}

// turns compares the tool output that was in context before the compaction
// with what remained. An earlier compaction at index previous limits the
// context to its own tail and everything after it.
func turns(rows []session.Message, previous, summary int, keptRows []session.Message) []Turn {
	kept := toolResults(keptRows)
	var carried map[string][]*core.ToolResult
	var carriedRows map[int]bool
	if previous >= 0 {
		carried = toolResults(tail(rows, previous))
		carriedRows = originals(rows[:previous], tail(rows, previous))
	}
	out := []Turn{}
	var current Turn
	inContext, newest := false, true
	// Walk backwards so that repeated call IDs pair with their newest result.
	for i := summary - 1; i >= 0; i-- {
		row := &rows[i]
		if row.CompactionTail || i == previous {
			continue
		}
		inContext = inContext || i > previous || carriedRows[i]
		for j := len(row.Parts) - 1; j >= 0; j-- {
			result := row.Parts[j].ToolResult
			if result == nil {
				continue
			}
			id := result.ID
			if i < previous {
				// The earlier compaction may have shortened it already.
				if result = takeLast(carried, id); result == nil {
					continue
				}
			}
			inContext = true
			current.add(core.ToolResultTextContent(result), takeLast(kept, id))
		}
		if row.Role != core.RoleUser {
			continue
		}
		text, visible := promptnav.PromptSnippet(row.Parts, row.TextContent, row.ClientMessageID)
		if !visible {
			continue
		}
		// The newest message always survives; it is only a turn once it used tools.
		if inContext && (!newest || current.Whole+current.Shortened+current.LeftOut > 0) {
			current.MessageID, current.Text = row.ID, text
			out = append(out, current)
		}
		current, inContext, newest = Turn{}, false, false
	}
	slices.Reverse(out)
	return out
}

func (t *Turn) add(original string, kept *core.ToolResult) {
	t.Bytes += len(original)
	if kept == nil {
		t.LeftOut++
		return
	}
	text := core.ToolResultTextContent(kept)
	t.KeptBytes += min(len(text), len(original))
	if text == original {
		t.Whole++
	} else {
		t.Shortened++
	}
}

func describeKept(before, rows []session.Message) *Kept {
	var kept Kept
	for _, row := range rows {
		if !shown(row) || session.IsSyntheticCompactionAckMessage(row) {
			continue
		}
		kept.Messages++
		if firstCallID(row) != "" {
			kept.Steps++
		}
	}
	if kept.Messages == 0 {
		return nil
	}
	first := len(before)
	for i := range originals(before, rows) {
		first = min(first, i)
	}
	if first == len(before) {
		return &kept
	}
	kept.MessageID = before[first].ID
	for i := first; i >= 0; i-- {
		if before[i].Role == core.RoleUser && !before[i].CompactionTail && shown(before[i]) {
			kept.PromptID = before[i].ID
			break
		}
	}
	return &kept
}

// originals returns the indexes in before of the messages that rows repeat. It
// matches backwards, each row before the last match, because call IDs and short
// messages can repeat within rows.
func originals(before, rows []session.Message) map[int]bool {
	found := map[int]bool{}
	for i := len(rows) - 1; i >= 0; i-- {
		if !shown(rows[i]) || session.IsSyntheticCompactionAckMessage(rows[i]) {
			continue
		}
		if j := findOriginal(before, rows[i]); j >= 0 {
			found[j], before = true, before[:j]
		}
	}
	return found
}

// shown reports whether row is a user or assistant message in the transcript.
func shown(row session.Message) bool {
	if row.Role != core.RoleUser {
		return row.Role == core.RoleAssistant
	}
	_, visible := promptnav.PromptSnippet(row.Parts, row.TextContent, row.ClientMessageID)
	return visible
}

// findOriginal returns the newest visible row that row repeats, or -1.
func findOriginal(before []session.Message, row session.Message) int {
	id := firstCallID(row)
	for i := len(before) - 1; i >= 0; i-- {
		candidate := &before[i]
		if candidate.CompactionTail || candidate.Role != row.Role || !shown(*candidate) {
			continue
		}
		if id != "" {
			if hasCall(*candidate, id) {
				return i
			}
		} else if candidate.TextContent == row.TextContent && (row.TextContent != "" || reflect.DeepEqual(candidate.Parts, row.Parts)) {
			return i
		}
	}
	return -1
}

func firstCallID(row session.Message) string {
	for _, part := range row.Parts {
		if part.ToolCall != nil {
			return part.ToolCall.ID
		}
	}
	return ""
}

func hasCall(row session.Message, id string) bool {
	return slices.ContainsFunc(row.Parts, func(part core.Part) bool {
		return part.ToolCall != nil && part.ToolCall.ID == id
	})
}
