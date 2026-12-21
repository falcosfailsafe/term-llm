package excerpt

import (
	"slices"
	"strings"

	"github.com/term-llm/term-llm/internal/llm/core"
)

const (
	// olderToolResultChars caps the tool results kept past half the budget.
	olderToolResultChars = 2_000
	// maxMessageChars keeps one pasted log from crowding out other messages.
	maxMessageChars = 8_000
)

// SummaryBody returns the body of an earlier compaction summary, or false when
// text is ordinary conversation.
type SummaryBody func(text string) (string, bool)

func (s SummaryBody) matches(message core.Message) bool {
	_, ok := s(core.MessageText(message))
	return ok
}

// Split divides source into older messages to excerpt and recent ones to
// keep. Recent messages stay whole up to half the budget; before that, tool
// results are shortened, up to 70%, leaving room for the excerpts and plan. The
// latest user message is always kept, even when a long turn pushes it out of the
// recent range. Without one there is nothing to continue, so both are nil.
//
// A provider that runs its own tool loop saves a whole turn as one assistant
// message followed by every result. When the recent range starts inside such a
// batch, that message is kept too, and its dropped calls are excerpted.
func Split(source []core.Message, budget int, summary SummaryBody) (older, recent []core.Message) {
	latestUser := len(source) - 1
	for latestUser >= 0 && (source[latestUser].Role != core.RoleUser || summary.matches(source[latestUser])) {
		latestUser--
	}
	if latestUser < 0 {
		return nil, nil
	}
	kept := slices.Clone(source)
	used := core.EstimateReplayTokens(source[latestUser : latestUser+1])
	start, shorten := len(source), false
	for i := len(source) - 1; i >= 0; i-- {
		if summary.matches(source[i]) {
			break // Excerpted instead, so summaries never nest as conversation.
		}
		size := 0
		if i != latestUser {
			size = core.EstimateReplayTokens(source[i : i+1])
		}
		if shorten = shorten || used+size > budget/2; shorten && i != latestUser {
			kept[i] = shortenToolResults(source[i], olderToolResultChars)
			size = core.EstimateReplayTokens(kept[i : i+1])
		}
		if used+size > budget*7/10 && i != latestUser {
			break
		}
		used += size
		start = i
	}
	owner := start
	for owner >= 0 && owner < len(source) && source[owner].Role == core.RoleTool {
		owner--
	}
	for i, message := range kept {
		switch {
		case i == owner && owner < start:
			answered, dropped := splitToolCalls(message, kept[start:])
			recent = append(recent, answered)
			older = append(older, dropped)
		case i >= start || i == latestUser:
			recent = append(recent, message)
		default:
			older = append(older, message)
		}
	}
	return older, recent
}

// splitToolCalls separates the calls in message that results answer from the
// rest. The answered half keeps everything that is not a tool call.
func splitToolCalls(message core.Message, results []core.Message) (answered, dropped core.Message) {
	ids := map[string]bool{}
	for _, result := range results {
		for _, part := range result.Parts {
			if part.ToolResult != nil {
				ids[part.ToolResult.ID] = true
			}
		}
	}
	answered, dropped = message, core.Message{Role: message.Role}
	answered.Parts = nil
	for _, part := range message.Parts {
		if part.ToolCall != nil && !ids[part.ToolCall.ID] {
			dropped.Parts = append(dropped.Parts, part)
		} else {
			answered.Parts = append(answered.Parts, part)
		}
	}
	return answered, dropped
}

func shortenToolResults(message core.Message, maxChars int) core.Message {
	var parts []core.Part
	for i, part := range message.Parts {
		if part.ToolResult == nil {
			continue
		}
		text := core.ToolResultTextContent(part.ToolResult)
		if len(text) <= maxChars {
			continue
		}
		if parts == nil {
			parts = slices.Clone(message.Parts)
		}
		result := *part.ToolResult
		result.Content, result.ContentParts = core.TruncateToolResultText(text, maxChars), nil
		parts[i].ToolResult = &result
	}
	if parts != nil {
		message.Parts = parts
	}
	return message
}

// Conversation renders messages in order within budget bytes. User
// messages and earlier summaries are kept first, then assistant text, then one
// line per tool call. Within each group, newer messages win. escape neutralizes
// the markup the caller wraps the result in.
func Conversation(messages []core.Message, budget int, escape *strings.Replacer, summary SummaryBody) string {
	texts, tools := make([]string, len(messages)), make([]string, len(messages))
	keep := func(slot []string, i int, text string) {
		text = strings.TrimSpace(text)
		if text == "" || len(text)+2 > budget {
			return
		}
		budget -= len(text) + 2
		slot[i] = text
	}
	clip := func(text string) string {
		return core.TruncateToolResultText(escape.Replace(strings.TrimSpace(text)), min(maxMessageChars, max(budget/4, 200)))
	}
	for _, role := range []core.Role{core.RoleUser, core.RoleAssistant} {
		for i, message := range slices.Backward(messages) {
			if message.Role != role {
				continue
			}
			text := core.MessageText(message)
			if earlier, ok := summary(text); ok {
				keep(texts, i, "earlier summary:\n"+core.TruncateToolResultText(escape.Replace(earlier), budget/2))
			} else if text = clip(text); text != "" {
				keep(texts, i, string(role)+": "+text)
			}
		}
	}
	for i, message := range slices.Backward(messages) {
		for _, part := range slices.Backward(message.Parts) {
			if part.ToolCall == nil {
				continue
			}
			line := escape.Replace("tool call: " + SingleLine(ToolCallSummary(part.ToolCall)))
			if len(line)+2 > budget {
				break
			}
			budget -= len(line) + 2
			tools[i] = strings.TrimSuffix(line+"\n"+tools[i], "\n")
		}
	}
	var out []string
	for i := range messages {
		for _, text := range []string{texts[i], tools[i]} {
			if text != "" {
				out = append(out, text)
			}
		}
	}
	return strings.Join(out, "\n\n")
}
