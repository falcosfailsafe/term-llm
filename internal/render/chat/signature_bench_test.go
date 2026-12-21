package chat

import (
	"strings"
	"testing"

	"github.com/term-llm/term-llm/internal/llm/core"
	"github.com/term-llm/term-llm/internal/session"
)

func benchmarkHistoryMessages(n int) []session.Message {
	body := strings.Repeat("The quick brown fox jumps over the lazy dog. ", 90) // ~4KB
	msgs := make([]session.Message, 0, n)
	for i := 0; i < n; i++ {
		role := core.RoleUser
		if i%2 == 1 {
			role = core.RoleAssistant
		}
		msgs = append(msgs, session.Message{
			ID:          int64(i + 1),
			Sequence:    i,
			Role:        role,
			TextContent: body,
			Parts:       []core.Part{{Type: core.PartText, Text: body}},
		})
	}
	return msgs
}

func BenchmarkMessageHistorySignature200x4KB(b *testing.B) {
	msgs := benchmarkHistoryMessages(200)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		MessageHistorySignature(msgs)
	}
}

func BenchmarkCachedHistorySignature200x4KB(b *testing.B) {
	msgs := benchmarkHistoryMessages(200)
	r := NewRenderer(100, 40)
	r.CachedHistorySignature(msgs) // warm the per-message cache
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		r.CachedHistorySignature(msgs)
	}
}

func BenchmarkCachedHistorySignature100ScriptTurns(b *testing.B) {
	const turns = 100
	output := strings.Repeat("large script output ", 4096)
	messages := make([]session.Message, 0, 2*turns)
	for i := range turns {
		call := historyScriptCall("spawn", "spawn_script", `{"code":"text('out')","label":"Benchmark script"}`)
		result := historyScriptResult("spawn", "", `{"cell_id":"s3k9x","status":"completed","elapsed_ms":1000}`)
		result.ToolResult.ContentParts = []core.ToolContentPart{{Type: core.ToolContentPartText, Text: output}}
		messages = append(messages,
			session.Message{ID: int64(2*i + 1), Role: core.RoleAssistant, Parts: []core.Part{call}},
			session.Message{ID: int64(2*i + 2), Role: core.RoleTool, Parts: []core.Part{result}},
		)
	}
	r := NewRenderer(100, 40)
	r.CachedHistorySignature(messages)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		r.CachedHistorySignature(messages)
	}
}
