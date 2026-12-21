package wire

import (
	"time"

	"github.com/term-llm/term-llm/internal/llm/core"
)

// ToolStartTimes tracks the live execution starts of one response, in Unix ms.
// The underlying map is part of the web stream's reload snapshot.
type ToolStartTimes map[string]int64

// StartPayload keeps the original clock when an execution start is repeated.
func (starts *ToolStartTimes) StartPayload(ev core.Event) map[string]any {
	if *starts == nil {
		*starts = make(ToolStartTimes)
	}
	startedAt := (*starts)[ev.ToolCallID]
	if startedAt <= 0 {
		startedAt = time.Now().UnixMilli()
		(*starts)[ev.ToolCallID] = startedAt
	}
	payload := map[string]any{
		"call_id":        ev.ToolCallID,
		"tool_name":      ev.ToolName,
		"tool_info":      ev.ToolInfo,
		"tool_arguments": string(ev.ToolArgs),
		"started_at":     startedAt,
	}
	if ev.ParentToolCallID != "" {
		payload["parent_tool_call_id"] = ev.ParentToolCallID
	}
	return payload
}

// EndPayload prefers the engine's invocation clock to the interval between
// events: sibling tools may have been announced together but run sequentially.
func (starts ToolStartTimes) EndPayload(ev core.Event, suppressed bool) map[string]any {
	payload := map[string]any{
		"call_id":   ev.ToolCallID,
		"tool_name": ev.ToolName,
		"success":   ev.ToolSuccess,
	}
	startedAt := starts[ev.ToolCallID]
	delete(starts, ev.ToolCallID)
	if ev.ParentToolCallID != "" {
		payload["parent_tool_call_id"] = ev.ParentToolCallID
	}
	if suppressed {
		return payload
	}
	if startedAt > 0 {
		endedAt := time.Now().UnixMilli()
		payload["started_at"] = startedAt
		payload["ended_at"] = endedAt
		payload["duration_ms"] = max(int64(0), endedAt-startedAt)
	}
	if ev.ToolDuration > 0 {
		payload["duration_ms"] = ev.ToolDuration.Milliseconds()
	}
	if ev.ToolInfo != "" {
		payload["tool_info"] = ev.ToolInfo
	}
	if len(ev.ToolArgs) > 0 {
		payload["tool_arguments"] = string(ev.ToolArgs)
	}
	return payload
}
