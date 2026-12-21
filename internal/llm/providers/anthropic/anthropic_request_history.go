package anthropic

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"

	"github.com/term-llm/term-llm/internal/llm/core"
)

// The tools array precedes the whole conversation, so editing it restarts the
// prompt cache and invalidates every earlier thinking block on models with
// preserved thinking. The first array sent is therefore kept for the rest of
// the conversation, and later differences are appended as tool_addition and
// tool_removal blocks in a role "system" message.
//
// Top-level effort is rendered into the prompt too, so changing it restarts the
// message cache. It is kept in the same way, and later levels are appended as a
// system message's output_config.
//
// All of it must be replayed verbatim on later requests, including after a resume,
// so the response that followed them carries them in its replay envelope.

// anthropicInlineToolsBeta enables tool_addition (by value or reference) and
// tool_removal blocks. Bedrock doesn't accept it.
const anthropicInlineToolsBeta = "inline-tools-2026-09-15"

// anthropicMessageEffortBeta enables output_config on system messages.
const anthropicMessageEffortBeta = "mid-conversation-output-config-2026-07-01"

const (
	anthropicToolAddition   = "tool_addition"
	anthropicToolRemoval    = "tool_removal"
	anthropicToolDefinition = "tool_definition"
	anthropicToolReference  = "tool_reference"
)

// anthropicToolChange is a tool_addition or tool_removal content block.
type anthropicToolChange struct {
	Type string                 `json:"type"`
	Tool anthropicToolChangeRef `json:"tool"`
}

type anthropicToolChangeRef struct {
	Type       string         `json:"type"`
	Name       string         `json:"name,omitempty"`
	Definition *anthropicTool `json:"definition,omitempty"`
}

func (b *anthropicToolChange) setCacheControl(*anthropicCacheControl) bool { return false }

// anthropicRequestRecord is the state a request introduced: a new frozen tools
// array and top-level effort, or changes relative to those already recorded.
type anthropicRequestRecord struct {
	// Base is non-nil (possibly empty) when the request set the array.
	Base    *[]anthropicTool       `json:"base,omitempty"`
	Changes []*anthropicToolChange `json:"changes,omitempty"`
	// Effort is the top-level level (empty for the model's default) with Base,
	// otherwise the new level, if it changed.
	Effort string `json:"effort,omitempty"`
}

func (r *anthropicRequestRecord) message() anthropicMessage {
	message := anthropicMessage{Role: "system", Content: make([]anthropicBlock, len(r.Changes))}
	for i, change := range r.Changes {
		message.Content[i] = change
	}
	if r.Effort != "" {
		message.OutputConfig = &anthropicOutputConfig{Effort: r.Effort}
	}
	return message
}

// anthropicRequestHistory rebuilds the recorded state while messages are
// converted. The zero value has no recorded state.
type anthropicRequestHistory struct {
	base        *[]anthropicTool
	definitions map[string]anthropicTool // latest definition by name, kept after removal
	offered     []string                 // tools currently offered, in order
	baseEffort  string                   // recorded top-level effort
	effort      string                   // level in force; empty for the model's default
	broken      bool                     // recorded changes no longer fit the messages
}

func (h *anthropicRequestHistory) rebase(base []anthropicTool, effort string) {
	*h = anthropicRequestHistory{base: &base, definitions: make(map[string]anthropicTool, len(base)), baseEffort: effort, effort: effort}
	for _, tool := range base {
		h.offer(tool)
	}
}

func (h *anthropicRequestHistory) offer(tool anthropicTool) {
	h.definitions[tool.Name] = tool
	if !slices.Contains(h.offered, tool.Name) {
		h.offered = append(h.offered, tool.Name)
	}
}

func (h *anthropicRequestHistory) apply(change *anthropicToolChange) {
	name := change.Tool.Name
	switch {
	case change.Type == anthropicToolRemoval:
		h.offered = slices.DeleteFunc(h.offered, func(offered string) bool { return offered == name })
	case change.Tool.Definition != nil:
		h.offer(*change.Tool.Definition)
	default:
		if tool, ok := h.definitions[name]; ok {
			h.offer(tool)
		} else {
			h.broken = true
		}
	}
}

// replay restores the state recorded with an assistant message, which is
// about to be appended to out.
func (h *anthropicRequestHistory) replay(out []anthropicMessage, record *anthropicRequestRecord) []anthropicMessage {
	if h == nil || record == nil {
		return out
	}
	if record.Base != nil {
		// This request started over with a new array and sent no earlier changes.
		h.rebase(slices.Clone(*record.Base), record.Effort)
		return withoutAnthropicSystemMessages(out)
	}
	if h.base == nil || (len(record.Changes) == 0 && record.Effort == "") {
		return out // the array these changed is gone, for example after compaction
	}
	if len(out) == 0 || out[len(out)-1].Role != "user" {
		h.broken = true // a system message must follow a user message
		return out
	}
	for _, change := range record.Changes {
		h.apply(change)
	}
	if record.Effort != "" {
		h.effort = record.Effort
	}
	return append(out, record.message())
}

func withoutAnthropicSystemMessages(messages []anthropicMessage) []anthropicMessage {
	return slices.DeleteFunc(messages, func(m anthropicMessage) bool { return m.Role == "system" })
}

// reconcile offers exactly the tools in current at the given effort without
// editing the recorded array or top-level effort. It sets the messages, tools
// and top-level effort to send, and returns the state to record with the
// response (nil when nothing changed).
func (h *anthropicRequestHistory) reconcile(params *anthropicMessagesRequest, current []anthropicTool, effort string) *anthropicRequestRecord {
	current = canonicalAnthropicTools(current)
	record := &anthropicRequestRecord{}
	var ok bool
	record.Changes, ok = h.changesTo(current)
	// An omitted level means the model's default, which can only be restored by
	// naming it.
	if level := effectiveAnthropicEffort(params.Model, effort); level != effectiveAnthropicEffort(params.Model, h.effort) {
		record.Effort = level
	}
	changed := len(record.Changes) > 0 || record.Effort != ""
	if !ok || (changed && (len(params.Messages) == 0 || params.Messages[len(params.Messages)-1].Role != "user")) {
		params.Messages = withoutAnthropicSystemMessages(params.Messages)
		params.Tools = slices.Clone(current)
		applyAnthropicEffort(params, effort)
		return &anthropicRequestRecord{Base: &current, Effort: effort}
	}
	params.Tools = slices.Clone(*h.base)
	applyAnthropicEffort(params, h.baseEffort)
	if !changed {
		return nil
	}
	params.Messages = append(params.Messages, record.message())
	return record
}

// effectiveAnthropicEffort names the level a request without one runs at.
// It only covers models that keep request history.
func effectiveAnthropicEffort(model, effort string) string {
	if effort != "" {
		return effort
	}
	m := anthropicVersionedModel.FindStringSubmatch(anthropicModelAlias(model))
	if m == nil || m[1] == "fable" || m[1] == "mythos" || (m[1] == "sonnet" && m[2] == "5" && m[3] == "5") {
		return "high"
	}
	return "medium" // Opus and Haiku from 5.5, Sonnet from 5.6
}

// changesTo lists the blocks that turn the recorded state into current. ok is
// false when a new array is needed instead.
func (h *anthropicRequestHistory) changesTo(current []anthropicTool) (changes []*anthropicToolChange, ok bool) {
	if h.base == nil || h.broken {
		return nil, false
	}
	wanted := make(map[string]bool, len(current))
	for _, tool := range current {
		wanted[tool.Name] = true
	}
	for _, name := range h.offered {
		if !wanted[name] {
			changes = append(changes, &anthropicToolChange{Type: anthropicToolRemoval, Tool: anthropicToolChangeRef{Type: anthropicToolReference, Name: name}})
		}
	}
	for _, tool := range current {
		known, defined := h.definitions[tool.Name]
		same := defined && sameAnthropicTool(known, tool)
		switch {
		case defined && (known.Type == "") != (tool.Type == ""):
			return nil, false // a name can't move between client and server tools
		case same && slices.Contains(h.offered, tool.Name):
		case same:
			changes = append(changes, &anthropicToolChange{Type: anthropicToolAddition, Tool: anthropicToolChangeRef{Type: anthropicToolReference, Name: tool.Name}})
		default:
			changes = append(changes, &anthropicToolChange{Type: anthropicToolAddition, Tool: anthropicToolChangeRef{Type: anthropicToolDefinition, Definition: &tool}})
		}
	}
	return changes, true
}

// canonicalAnthropicTools drops cache markers and normalizes schemas to the
// form they have after a round trip through a replay envelope, so the first
// request and later replays send identical definitions.
func canonicalAnthropicTools(tools []anthropicTool) []anthropicTool {
	out := make([]anthropicTool, len(tools))
	for i, tool := range tools {
		tool.CacheControl = nil
		out[i] = tool
		var decoded anthropicTool
		if data, err := json.Marshal(tool); err == nil && decodeAnthropicJSON(data, &decoded) == nil {
			out[i] = decoded
		}
	}
	return out
}

// sameAnthropicTool compares canonical tools. The search endpoint sends empty
// descriptions the standard one omits; that isn't a change.
func sameAnthropicTool(a, b anthropicTool) bool {
	encode := func(tool anthropicTool) []byte {
		if tool.Description != nil && *tool.Description == "" {
			tool.Description = nil
		}
		data, _ := json.Marshal(tool)
		return data
	}
	return bytes.Equal(encode(a), encode(b))
}

// decodeAnthropicJSON keeps schema numbers exact.
func decodeAnthropicJSON(data []byte, v any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	return decoder.Decode(v)
}

// keepsRequestHistory reports whether requests for model freeze the tools array
// and top-level effort. Only Anthropic's own API (directly or through a
// delegated proxy route) is known to accept both betas.
func (p *AnthropicProvider) keepsRequestHistory(model string) bool {
	return anthropicThinkingTraitsFor(model).preserved && p.usesAnthropicAPI()
}

// usesAnthropicAPI reports whether requests reach Anthropic's own API, directly
// or through a delegated proxy route, rather than Bedrock or a custom gateway.
func (p *AnthropicProvider) usesAnthropicAPI() bool {
	return p.client.usesPublicAPI() || p.client.catalogCacheKey() != ""
}

// applyConversation fills in messages, system, tools and effort.
func (p *AnthropicProvider) applyConversation(params *anthropicMessagesRequest, call *anthropicCall, messages []core.Message, tools []anthropicTool, effort string) {
	var history *anthropicRequestHistory
	if p.keepsRequestHistory(params.Model) {
		history = &anthropicRequestHistory{}
	}
	system, wire := buildAnthropicMessagesWithTools(messages, history)
	params.System = anthropicSystemBlocks(system)
	params.Messages, params.Tools = wire, tools
	// A change follows the breakpoint, so it isn't part of the cached prefix.
	applyLastMessageCacheControl(wire)
	if history == nil {
		applyAnthropicEffort(params, effort)
		return
	}
	call.record = history.reconcile(params, tools, strings.ToLower(strings.TrimSpace(effort)))
	if slices.ContainsFunc(params.Messages, func(m anthropicMessage) bool { return m.Role == "system" && len(m.Content) > 0 }) {
		call.betas = append(call.betas, anthropicInlineToolsBeta)
	}
	if slices.ContainsFunc(params.Messages, func(m anthropicMessage) bool { return m.OutputConfig != nil }) {
		call.betas = append(call.betas, anthropicMessageEffortBeta)
	}
	if len(params.Tools) > 0 {
		params.Tools[len(params.Tools)-1].CacheControl = newAnthropicEphemeralCache()
	}
}
