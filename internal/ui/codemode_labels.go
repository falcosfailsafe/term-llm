package ui

import (
	"encoding/json"

	"github.com/term-llm/term-llm/internal/formatutil"
	"github.com/term-llm/term-llm/internal/llm/core"
	"github.com/term-llm/term-llm/internal/session"
	"github.com/term-llm/term-llm/internal/tools"
)

// ScriptLabels maps issued cell IDs to their most recent spawn label. An
// empty entry is evidence of an unlabelled spawn, not a roster fallback.
type ScriptLabels map[string]string

// ResolveScriptLabels visits each invocation in transcript order, then returns
// the final labels to seed a live tracker. A result belongs to the assistant
// call preceding its tool-output batch, even when later turns reuse its call ID.
func ResolveScriptLabels(messages []session.Message, visit func(message, part int, call *core.ToolCall, result *core.ToolResult, opts CodeModeRenderOptions)) ScriptLabels {
	labels := make(ScriptLabels)
	for i, msg := range messages {
		if msg.Role != core.RoleAssistant {
			continue
		}
		var results map[string]*core.ToolResult
		for j, part := range msg.Parts {
			call := part.ToolCall
			if part.Type != core.PartToolCall || call == nil || !isCodeModeTool(call.Name) {
				continue
			}
			if results == nil {
				results = scriptBatchResults(messages[i+1:])
			}
			result := results[call.ID]
			var receipt *CodeModeReceipt
			if result != nil {
				receipt = parseCodeModeReceipt(call.Name, result.Content)
			}
			args := parseCodeModeArgs(call.Name, call.Arguments)
			label := resolveScriptLabel(call.Name, args, receipt, labels)
			if visit != nil {
				visit(i, j, call, result, CodeModeRenderOptions{Label: label, args: &args, receipt: receipt})
			}
		}
	}
	return labels
}

func resolveScriptLabel(name string, args codeModeArguments, receipt *CodeModeReceipt, labels ScriptLabels) string {
	label := args.label
	if receipt != nil && receipt.Label != "" {
		label = receipt.Label
	}
	if name == tools.CodeExecToolName {
		if receipt != nil && receipt.CellID != "" {
			labels[receipt.CellID] = label
		}
		return label
	}
	if label != "" {
		return label
	}
	return labels[args.target(receipt)]
}

func scriptBatchResults(messages []session.Message) map[string]*core.ToolResult {
	results := make(map[string]*core.ToolResult)
	for _, msg := range messages {
		if msg.Role == core.RoleAssistant {
			break
		}
		hasResult := false
		for _, part := range msg.Parts {
			if part.Type == core.PartToolResult {
				hasResult = true
				if r := part.ToolResult; r != nil && r.ID != "" && results[r.ID] == nil {
					results[r.ID] = r
				}
			}
		}
		if msg.Role == core.RoleUser && len(msg.Parts) > 0 && !hasResult {
			break
		}
	}
	return results
}

func codeModeLabel(label string) string {
	return codeModePlain(formatutil.NormalizeDisplayLabel(label))
}

type codeModeArguments struct {
	source, cellID, label string
	omitted               bool
}

func parseCodeModeArgs(name string, raw json.RawMessage) codeModeArguments {
	var args struct {
		Code   string          `json:"code"`
		CellID string          `json:"cell_id"`
		Label  json.RawMessage `json:"label"` // A malformed label must not hide valid source.
	}
	if len(raw) > codeModeEnvelopeBytes || json.Unmarshal(raw, &args) != nil {
		return codeModeArguments{omitted: len(raw) > 0}
	}
	if name == tools.CodeExecToolName {
		var label string
		_ = json.Unmarshal(args.Label, &label)
		source, omitted := codeModeBound(args.Code, codeModeInlineBytes)
		return codeModeArguments{source: source, label: codeModePlain(formatutil.SingleLineDisplayLabel(label)), omitted: omitted}
	}
	return codeModeArguments{cellID: args.CellID}
}

func (a codeModeArguments) target(receipt *CodeModeReceipt) string {
	if receipt != nil && receipt.CellID != "" {
		return receipt.CellID
	}
	return a.cellID
}

type trackerScriptLabels struct {
	history ScriptLabels
	roster  func() []core.CodeModeCellSummary
}

// SetScriptLabels seeds the tracker with earlier history only. Pending waits
// may consult the roster lazily at tool start, never on the render path.
func (t *ToolTracker) SetScriptLabels(history ScriptLabels, roster func() []core.CodeModeCellSummary) {
	t.scriptLabels = trackerScriptLabels{history, roster}
}

func (t *ToolTracker) scriptTargetLabel(args codeModeArguments, receipt *CodeModeReceipt, before int, pending bool) string {
	if receipt != nil && receipt.Label != "" {
		return receipt.Label
	}
	id := args.target(receipt)
	if id == "" {
		return ""
	}
	for i := before - 1; i >= 0; i-- {
		seg := &t.Segments[i]
		if seg.ToolName == tools.CodeExecToolName && seg.CodeMode != nil && seg.CodeMode.CellID == id {
			return seg.scriptLabel(seg.codeModeArguments())
		}
	}
	if label, ok := t.scriptLabels.history[id]; ok {
		return label
	}
	if pending && t.scriptLabels.roster != nil {
		for _, cell := range t.scriptLabels.roster() {
			if cell.CellID == id {
				return codeModeLabel(cell.Label)
			}
		}
	}
	return ""
}
