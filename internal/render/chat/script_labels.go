package chat

import (
	"slices"

	"github.com/term-llm/term-llm/internal/llm/core"
	"github.com/term-llm/term-llm/internal/session"
	"github.com/term-llm/term-llm/internal/ui"
)

type historyScriptLabels struct {
	signature uint64
	labels    ui.ScriptLabels
	blocks    map[int]scriptBlockLabels
}

type scriptBlockLabels struct {
	byPart      map[int]ui.CodeModeRenderOptions
	fingerprint uint64 // resolved titles and observations used by this block
}

// ScriptLabels shares the final labels in the loaded history with a new live tracker.
func (r *Renderer) ScriptLabels(messages []session.Message) ui.ScriptLabels {
	if r == nil {
		return ui.ResolveScriptLabels(messages, nil)
	}
	r.prepareScriptLabels(messages, r.CachedHistorySignature(messages))
	return r.scripts.labels
}

func (r *Renderer) prepareScriptLabels(messages []session.Message, sig uint64) {
	if sig != r.scripts.signature {
		r.scripts = buildHistoryScriptLabels(messages, sig)
	}
}

func buildHistoryScriptLabels(messages []session.Message, signature uint64) historyScriptLabels {
	history := historyScriptLabels{signature: signature}
	history.labels = ui.ResolveScriptLabels(messages, func(message, part int, call *core.ToolCall, result *core.ToolResult, opts ui.CodeModeRenderOptions) {
		if history.blocks == nil {
			history.blocks = make(map[int]scriptBlockLabels)
		}
		block, ok := history.blocks[message]
		if !ok {
			block = scriptBlockLabels{byPart: make(map[int]ui.CodeModeRenderOptions), fingerprint: fnv64Offset}
		}
		block.byPart[part] = opts
		h := writeIntHash(block.fingerprint, part)
		h = writeBytesHash(writeStringHash(writeStringHash(h, call.ID), call.Name), call.Arguments)
		h = writeStringHash(h, opts.Label)
		if result != nil {
			h = writeUint64Hash(h, scriptResultSignature(result))
		}
		block.fingerprint = h
		history.blocks[message] = block
	})
	return history
}

func (r *MessageBlockRenderer) scriptRenderOptions(part int) ui.CodeModeRenderOptions {
	if r.scripts == nil {
		// Standalone block users do not have the full Renderer cache.
		history := buildHistoryScriptLabels(r.messages, 0)
		r.scripts = &history
	}
	return r.scripts.blocks[r.currentIndex].byPart[part]
}

// Script args and matched receipts can change without changing TextContent or
// part count, the cheap validators of the general message signature cache.
// Track only script IDs in the current assistant/tool-output batch. Receipt
// hashes are memoized; unchanged string contents are compared by identity by Go.
type scriptSignatureBatch map[string]struct{}

func (b scriptSignatureBatch) signature(r *Renderer, h uint64, msg *session.Message) uint64 {
	if msg.Role == core.RoleAssistant {
		clear(b)
		for i, part := range msg.Parts {
			if c := part.ToolCall; part.Type == core.PartToolCall && c != nil && ui.IsScriptTool(c.Name) {
				if c.ID != "" {
					b[c.ID] = struct{}{}
				}
				h = writeStringHash(writeStringHash(h, c.ID), c.Name)
				h = writeUint64Hash(h, r.cachedScriptArgsSignature(msg.ID, i, c.Arguments))
			}
		}
	} else if len(b) > 0 {
		h = b.resultSignature(r, h, msg)
	}
	return h
}

func (b scriptSignatureBatch) resultSignature(r *Renderer, h uint64, msg *session.Message) uint64 {
	hasResult := false
	for i, part := range msg.Parts {
		if part.Type != core.PartToolResult {
			continue
		}
		hasResult = true
		if result := part.ToolResult; result != nil {
			if _, ok := b[result.ID]; ok {
				h = writeUint64Hash(writeStringHash(h, result.ID), r.cachedScriptResultSignature(msg.ID, i, result))
				delete(b, result.ID)
			}
		}
	}
	if !hasResult && msg.Role == core.RoleUser && len(msg.Parts) > 0 {
		clear(b)
	}
	return h
}

type scriptArgsSignatureEntry struct {
	first       *byte
	sample, sig uint64
}

func (r *Renderer) cachedScriptArgsSignature(messageID int64, part int, args []byte) uint64 {
	if len(args) == 0 {
		return 0
	}
	msg := r.sigCache[messageID]
	sample := quickTextHash(args)
	// History replaces argument slices when editing. A bounded sample also
	// detects small in-place edits, like the general TextContent validator.
	if entry, ok := msg.scriptArgs[part]; ok && entry.first == &args[0] && entry.sample == sample {
		return entry.sig
	}
	sig := writeBytesHash(fnv64Offset, args)
	if msg.scriptArgs == nil {
		msg.scriptArgs = make(map[int]scriptArgsSignatureEntry)
		r.sigCache[messageID] = msg
	}
	msg.scriptArgs[part] = scriptArgsSignatureEntry{&args[0], sample, sig}
	return sig
}

type scriptResultSignatureEntry struct {
	content string
	isError bool
	parts   []scriptOutputPart
	sig     uint64
}

// Keep only what script rows render, not image/audio payloads.
type scriptOutputPart struct {
	kind core.ToolContentPartType
	text string
}

func (r *Renderer) cachedScriptResultSignature(messageID int64, part int, result *core.ToolResult) uint64 {
	msg := r.sigCache[messageID]
	entry, ok := msg.scriptResults[part]
	if ok && entry.content == result.Content && entry.isError == result.IsError && slices.EqualFunc(entry.parts, result.ContentParts, sameScriptOutputPart) {
		return entry.sig
	}
	sig := scriptResultSignature(result)
	if msg.scriptResults == nil {
		msg.scriptResults = make(map[int]scriptResultSignatureEntry)
		r.sigCache[messageID] = msg
	}
	msg.scriptResults[part] = scriptResultSignatureEntry{result.Content, result.IsError, snapshotScriptOutput(result.ContentParts), sig}
	return sig
}

func sameScriptOutputPart(a scriptOutputPart, b core.ToolContentPart) bool {
	return a.kind == b.Type && a.text == b.Text
}

func snapshotScriptOutput(parts []core.ToolContentPart) []scriptOutputPart {
	out := make([]scriptOutputPart, len(parts))
	for i, part := range parts {
		out[i] = scriptOutputPart{part.Type, part.Text}
	}
	return out
}

func scriptResultSignature(result *core.ToolResult) uint64 {
	h := writeBoolHash(writeStringHash(fnv64Offset, result.Content), result.IsError)
	for _, part := range result.ContentParts {
		h = writeStringHash(writeStringHash(h, string(part.Type)), part.Text)
	}
	return h
}
