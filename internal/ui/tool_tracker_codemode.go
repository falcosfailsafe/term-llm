package ui

import (
	"github.com/term-llm/term-llm/internal/llm/core"
	"github.com/term-llm/term-llm/internal/tools"
)

// HandleToolEndWithInfo completes a tool and backfills provider details that
// were unavailable at tool start (for example a native search query).
func (t *ToolTracker) HandleToolEndWithInfo(callID string, success bool, info string) {
	t.finishTool(callID, success, info, "", nil, false)
}

// HandleToolEndWithResult attaches display metadata from matched receipts.
// A yielded observation still completes this tool call. Receipts target the
// newest matching pending invocation, never a terminal row on a duplicate
// or orphaned completion. Distinct invocations require distinct call IDs.
func (t *ToolTracker) HandleToolEndWithResult(callID string, success bool, info, output string, parts []core.ToolContentPart) {
	t.finishTool(callID, success, info, output, parts, true)
}

func (t *ToolTracker) finishTool(callID string, success bool, info, output string, parts []core.ToolContentPart, hasResult bool) {
	pending := -1
	for i := len(t.Segments) - 1; i >= 0; i-- {
		seg := &t.Segments[i]
		if seg.Type == SegmentTool && seg.ToolCallID == callID && seg.ToolStatus == ToolPending {
			pending = i
			break
		}
	}
	t.handleToolEndStatus(callID, success, info)
	if pending < 0 {
		return
	}
	seg := &t.Segments[pending]
	if isCodeModeTool(seg.ToolName) {
		if hasResult {
			seg.CodeMode = codeModeResultReceipt(seg.ToolName, output, parts)
		}
		t.refreshScriptTarget(pending)
	} else if hasResult {
		t.applyAgentToolResult(seg, output)
	}
}

func (t *ToolTracker) refreshScriptTarget(i int) {
	seg := &t.Segments[i]
	if seg.ToolName == tools.CodeWaitToolName || seg.ToolName == tools.CodeCancelToolName {
		seg.LifecycleTargetInfo = t.scriptTargetLabel(seg.codeModeArguments(), seg.CodeMode, i, false)
	}
}

func (t *ToolTracker) setLifecycleTargetInfo(seg *Segment) {
	if !isCodeModeTool(seg.ToolName) {
		seg.LifecycleTargetInfo = t.agentTargetInfo(seg.ToolName, seg.ToolArgs)
		return
	}
	args := parseCodeModeArgs(seg.ToolName, seg.ToolArgs)
	seg.scriptArgs = &args
	if seg.ToolName != tools.CodeExecToolName {
		seg.LifecycleTargetInfo = t.scriptTargetLabel(args, nil, len(t.Segments), true)
	}
}
