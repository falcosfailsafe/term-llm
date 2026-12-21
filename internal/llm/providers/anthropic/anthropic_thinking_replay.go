package anthropic

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"

	"github.com/term-llm/term-llm/internal/llm/core"
	"github.com/term-llm/term-llm/internal/runtimeoutput"
)

// Models with preserved thinking fingerprint each thinking block's prefix
// (system, tools, every earlier message, and the earlier blocks of its own
// message) in its signature. A replayed assistant turn must therefore match
// the response block for block: every thinking block, in its original
// position, with the text between blocks unchanged.
//
// The engine keeps one reasoning payload per assistant turn (the last
// ReasoningEncryptedContent it saw) and concatenates text, so the provider
// records the response's block layout itself and emits it as a final
// encrypted reasoning delta. Replay rebuilds the exact block order from that
// layout and the message's own text and tool calls.

// anthropicReplayPrefix marks ReasoningEncryptedContent holding a block
// layout rather than a bare thinking signature.
const anthropicReplayPrefix = "term-llm.anthropic.blocks.v1:"

// anthropicThinkingBindingBeta enables thinking.block_binding.
const anthropicThinkingBindingBeta = "thinking-binding-controls-2026-08-01"

const (
	anthropicBlockThinking         = "thinking"
	anthropicBlockRedactedThinking = "redacted_thinking"
	anthropicBlockText             = "text"
	anthropicBlockToolUse          = "tool_use"
)

// anthropicReplayBlock is one response content block. Text and tool_use
// content stays in the message parts; the layout records only text length
// and tool_use ID so stored history isn't duplicated.
type anthropicReplayBlock struct {
	Type      string `json:"type"`
	Thinking  string `json:"thinking,omitempty"`
	Signature string `json:"signature,omitempty"`
	Data      string `json:"data,omitempty"`
	TextBytes int    `json:"text_bytes,omitempty"`
	ID        string `json:"id,omitempty"`
}

type anthropicReplayEnvelope struct {
	Blocks []anthropicReplayBlock  `json:"blocks"`
	Tools  *anthropicRequestRecord `json:"tools,omitempty"`
}

// anthropicReplayRecorder accumulates the block layout of one streamed
// response, keyed by content block index.
type anthropicReplayRecorder struct {
	blocks      []anthropicReplayBlock
	thinking    []*strings.Builder
	byIndex     map[int64]int
	hasThinking bool
	tools       *anthropicRequestRecord // state introduced by the request
}

func (r *anthropicReplayRecorder) start(index int64, block anthropicResponseBlock) {
	if r.byIndex == nil {
		r.byIndex = make(map[int64]int)
	}
	entry := anthropicReplayBlock{Type: block.Type}
	switch block.Type {
	case anthropicBlockThinking:
		entry.Signature = block.Signature
		r.hasThinking = true
	case anthropicBlockRedactedThinking:
		entry.Data = block.Data
		r.hasThinking = true
	case anthropicBlockText:
		entry.TextBytes = len(block.Text)
	case anthropicBlockToolUse:
		entry.ID = block.ID
	}
	r.byIndex[index] = len(r.blocks)
	r.blocks = append(r.blocks, entry)
	thinking := &strings.Builder{}
	thinking.WriteString(block.Thinking)
	r.thinking = append(r.thinking, thinking)
}

func (r *anthropicReplayRecorder) delta(index int64, delta anthropicDelta) {
	i, ok := r.byIndex[index]
	if !ok {
		return
	}
	switch delta.Type {
	case "thinking_delta":
		r.thinking[i].WriteString(delta.Thinking)
	case "signature_delta":
		r.blocks[i].Signature += delta.Signature
	case "text_delta":
		r.blocks[i].TextBytes += len(delta.Text)
	}
}

// envelope returns the encoded layout, or false when the response had no
// thinking or tool state to replay.
func (r *anthropicReplayRecorder) envelope() (string, bool) {
	if !r.hasThinking && (r.tools == nil || len(r.blocks) == 0) {
		return "", false
	}
	blocks := make([]anthropicReplayBlock, len(r.blocks))
	for i, block := range r.blocks {
		if block.Type == anthropicBlockThinking {
			block.Thinking = r.thinking[i].String()
		}
		blocks[i] = block
	}
	data, err := json.Marshal(anthropicReplayEnvelope{Blocks: blocks, Tools: r.tools})
	if err != nil {
		return "", false
	}
	return anthropicReplayPrefix + string(data), true
}

func isAnthropicReplayEnvelope(encrypted string) bool {
	return strings.HasPrefix(encrypted, anthropicReplayPrefix)
}

// anthropicReplayFromParts returns the first recorded envelope in parts. found
// reports an envelope even when it cannot be decoded.
func anthropicReplayFromParts(parts []core.Part) (env anthropicReplayEnvelope, found bool) {
	for _, part := range parts {
		if part.Type != core.PartText || !isAnthropicReplayEnvelope(part.ReasoningEncryptedContent) {
			continue
		}
		if decodeAnthropicJSON([]byte(strings.TrimPrefix(part.ReasoningEncryptedContent, anthropicReplayPrefix)), &env) != nil {
			return anthropicReplayEnvelope{}, true
		}
		return env, true
	}
	return anthropicReplayEnvelope{}, false
}

// buildAnthropicAssistantBlocks converts an assistant message. A recorded
// layout that still matches the message's text and tool calls is replayed
// exactly; otherwise its thinking blocks lead the message in their original
// order, as a single-block response would have been laid out.
func buildAnthropicAssistantBlocks(parts []core.Part, layout []anthropicReplayBlock, found bool) []anthropicBlock {
	if !found {
		return buildAnthropicBlocks(parts, true)
	}
	if blocks, ok := replayAnthropicLayout(layout, parts); ok {
		return blocks
	}
	blocks := anthropicReplayThinkingBlocks(layout)
	return append(blocks, buildAnthropicBlocks(parts, true)...)
}

func anthropicReplayThinkingBlocks(layout []anthropicReplayBlock) []anthropicBlock {
	var blocks []anthropicBlock
	for _, block := range layout {
		if b := anthropicReplayThinkingBlock(block); b != nil {
			blocks = append(blocks, b)
		}
	}
	return blocks
}

func anthropicReplayThinkingBlock(block anthropicReplayBlock) anthropicBlock {
	switch block.Type {
	case anthropicBlockThinking:
		return &anthropicThinkingBlock{Type: anthropicBlockThinking, Signature: block.Signature, Thinking: block.Thinking}
	case anthropicBlockRedactedThinking:
		return &anthropicRedactedThinkingBlock{Type: anthropicBlockRedactedThinking, Data: block.Data}
	}
	return nil
}

// replayAnthropicLayout rebuilds the original block order. It fails when the
// message no longer holds exactly the recorded text and tool calls, or the
// layout has blocks term-llm doesn't keep (such as server tool results).
func replayAnthropicLayout(layout []anthropicReplayBlock, parts []core.Part) ([]anthropicBlock, bool) {
	var text strings.Builder
	calls := make(map[string]*core.ToolCall)
	toolParts := 0
	for _, part := range parts {
		switch part.Type {
		case core.PartText:
			text.WriteString(part.Text)
		case core.PartToolCall:
			if part.ToolCall != nil {
				calls[part.ToolCall.ID] = part.ToolCall
				toolParts++
			}
		case core.PartFile, core.PartImage, core.PartToolResult:
			return nil, false
		}
	}
	full := text.String()
	offset, matchedCalls := 0, 0
	blocks := make([]anthropicBlock, 0, len(layout))
	for _, block := range layout {
		switch block.Type {
		case anthropicBlockThinking, anthropicBlockRedactedThinking:
			blocks = append(blocks, anthropicReplayThinkingBlock(block))
		case anthropicBlockText:
			end := offset + block.TextBytes
			if block.TextBytes < 0 || end > len(full) {
				return nil, false
			}
			if segment := full[offset:end]; segment != "" {
				blocks = append(blocks, newAnthropicTextBlock(segment))
			}
			offset = end
		case anthropicBlockToolUse:
			call, ok := calls[block.ID]
			if !ok {
				return nil, false
			}
			delete(calls, block.ID)
			matchedCalls++
			blocks = append(blocks, anthropicToolUseFromCall(call))
		default:
			return nil, false
		}
	}
	if offset != len(full) || matchedCalls != toolParts {
		return nil, false
	}
	return blocks, true
}

func anthropicToolUseFromCall(call *core.ToolCall) *anthropicToolUseBlock {
	return &anthropicToolUseBlock{Type: anthropicBlockToolUse, ID: call.ID, Name: call.Name, Input: anthropicToolInput(call.Arguments)}
}

// anthropicVersionedModel splits a Claude model alias into family and version.
var anthropicVersionedModel = regexp.MustCompile(`^claude-(opus|sonnet|haiku|fable|mythos)-(\d+)(?:-(\d+))?$`)

// anthropicThinkingTraits describes how a model treats the thinking field.
type anthropicThinkingTraits struct {
	alwaysAdaptive bool // thinks adaptively when the field is omitted (5+)
	omitsText      bool // returns empty thinking text unless display is set (4.7+)
	preserved      bool // signatures carry a prefix fingerprint (5.5+, Fable/Mythos 5.1+)
}

func anthropicThinkingTraitsFor(model string) anthropicThinkingTraits {
	m := anthropicVersionedModel.FindStringSubmatch(anthropicModelAlias(model))
	if m == nil || !anthropicSupportsAdaptiveThinking(model) {
		return anthropicThinkingTraits{}
	}
	major, _ := strconv.Atoi(m[2])
	minor, _ := strconv.Atoi(m[3])
	atLeast := func(wantMajor, wantMinor int) bool {
		return major > wantMajor || (major == wantMajor && minor >= wantMinor)
	}
	preservedMinor := 5
	if m[1] == "fable" || m[1] == "mythos" {
		preservedMinor = 1
	}
	return anthropicThinkingTraits{alwaysAdaptive: atLeast(5, 0), omitsText: atLeast(4, 7), preserved: atLeast(5, preservedMinor)}
}

// applyAnthropicThinkingDefaults fills in the adaptive thinking options that
// depend on the model. Models that always think accept an explicit adaptive
// type as the equivalent of omitting the field.
//
// Newer models return empty thinking text by default, so readable summaries
// are requested explicitly.
//
// Models with preserved thinking are asked to drop replayed thinking blocks
// that fail the prefix check instead of rejecting the request. History can
// legitimately change under a block (compaction, edited tools or instructions,
// sessions saved before exact replay), and a 400 there would wedge the
// conversation.
func applyAnthropicThinkingDefaults(params *anthropicMessagesRequest, call *anthropicCall) {
	traits := anthropicThinkingTraitsFor(params.Model)
	if params.Thinking == nil && traits.alwaysAdaptive {
		params.Thinking = &anthropicThinking{Type: "adaptive"}
	}
	if params.Thinking == nil || params.Thinking.Type != "adaptive" {
		return
	}
	if traits.omitsText {
		params.Thinking.Display = "summarized"
	}
	if traits.preserved {
		params.Thinking.BlockBinding = &anthropicThinkingBlockBinding{PrefixMismatchBehavior: "drop_block"}
		call.betas = append(call.betas, anthropicThinkingBindingBeta)
	}
}

// logAnthropicDroppedThinking records replayed thinking the model couldn't use
// because something before it changed. Blocks another model or account produced
// are expected to be dropped and aren't logged.
func logAnthropicDroppedThinking(transformations []anthropicInputTransformation) {
	var paths []string
	for _, t := range transformations {
		if t.Type == "thinking_dropped" && t.Reason == "prefix_binding_mismatch" {
			paths = append(paths, t.Path)
		}
	}
	if len(paths) > 0 {
		runtimeoutput.Debug("Anthropic dropped earlier thinking because the conversation before it changed", "blocks", len(paths), "first", paths[0])
	}
}
