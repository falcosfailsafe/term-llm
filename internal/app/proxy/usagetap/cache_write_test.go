package usagetap

import "testing"

func TestMessagesOneHourCacheWrites(t *testing.T) {
	const start = `{"type":"message_start","message":{"model":"claude","usage":{"input_tokens":1,"cache_creation_input_tokens":10,"cache_creation":{"ephemeral_5m_input_tokens":6,"ephemeral_1h_input_tokens":4},"output_tokens":1}}}`
	delta := func(usage string) string { return `{"type":"message_delta","usage":{"output_tokens":5` + usage + `}}` }
	const unknown = -1
	tests := []struct {
		name   string
		events []string
		want   int64
	}{
		{"start only", []string{start}, 4},
		{"delta omits it", []string{start, delta("")}, 4},
		{"delta repeats the total", []string{start, delta(`,"cache_creation_input_tokens":10,"cache_creation":null`)}, 4},
		{"delta updates both", []string{start, delta(`,"cache_creation_input_tokens":12,"cache_creation":{"ephemeral_5m_input_tokens":0,"ephemeral_1h_input_tokens":12}`)}, 12},
		{"delta changes only the total", []string{start, delta(`,"cache_creation_input_tokens":12`)}, unknown},
		{"parts do not add up", []string{start, delta(`,"cache_creation":{"ephemeral_5m_input_tokens":6,"ephemeral_1h_input_tokens":5}`)}, unknown},
		{"one part missing", []string{start, delta(`,"cache_creation":{"ephemeral_1h_input_tokens":4}`)}, unknown},
		{"malformed part", []string{start, delta(`,"cache_creation":{"ephemeral_5m_input_tokens":"6","ephemeral_1h_input_tokens":4}`)}, unknown},
		{"malformed object", []string{start, delta(`,"cache_creation":[4]`)}, unknown},
		{"overflow", []string{start, delta(`,"cache_creation":{"ephemeral_5m_input_tokens":9223372036854775807,"ephemeral_1h_input_tokens":9223372036854775807}`)}, unknown},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			parser := New(Messages, SSE)
			for _, event := range tt.events {
				parser.Feed([]byte("data: " + event + "\n\n"))
			}
			got := parser.Finish(true)
			if got.Source != Reported {
				t.Fatalf("an optional breakdown changed usage quality: %+v", got)
			}
			if tt.want == unknown && got.CacheWrite1h != nil || tt.want != unknown && (got.CacheWrite1h == nil || *got.CacheWrite1h != tt.want) {
				t.Fatalf("one-hour writes = %v, want %d", got.CacheWrite1h, tt.want)
			}
		})
	}
}
