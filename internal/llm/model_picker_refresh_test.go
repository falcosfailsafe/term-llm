package llm

import (
	"context"
	"testing"

	"github.com/term-llm/term-llm/internal/config"
	"github.com/term-llm/term-llm/internal/llm/core"
)

func TestModelPickerRefreshesStaleAnthropicCatalog(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "")
	t.Setenv("ANTHROPIC_BASE_URL", "")
	original := refreshAnthropicModels
	t.Cleanup(func() { refreshAnthropicModels = original })

	disabled := false
	configured := config.ProviderConfig{APIKey: "sk-test"}
	for _, tt := range []struct {
		name   string
		pc     config.ProviderConfig
		cached []core.ModelInfo
		want   bool
	}{
		{name: "missing cache", pc: configured, want: true},
		{name: "fresh cache", pc: configured, cached: []core.ModelInfo{{ID: "claude-live"}}},
		{name: "gateway", pc: config.ProviderConfig{APIKey: "sk-test", BaseURL: "https://gateway.example.com"}},
		{name: "pinned models", pc: config.ProviderConfig{APIKey: "sk-test", Models: []string{"fixed"}}},
		{name: "vault key", pc: config.ProviderConfig{APIKey: "op://vault/item/key"}},
		{name: "disabled", pc: config.ProviderConfig{APIKey: "sk-test", Enabled: &disabled}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			withAnthropicCache(t, tt.cached)
			var keys []string
			refreshAnthropicModels = func(ctx context.Context, pc config.ProviderConfig) error {
				if _, ok := ctx.Deadline(); !ok {
					t.Error("picker refresh has no deadline")
				}
				keys = append(keys, pc.ResolvedAPIKey)
				return nil
			}
			cfg := &config.Config{ProviderDiscovery: "config", Providers: map[string]config.ProviderConfig{"anthropic": tt.pc}}
			refresh := ModelPickerRefresh(cfg)
			if (refresh != nil) != tt.want {
				t.Fatalf("refresh scheduled = %v, want %v", refresh != nil, tt.want)
			}
			if refresh == nil {
				return
			}
			refresh(context.Background())
			if len(keys) != 1 || keys[0] != "sk-test" {
				t.Fatalf("refresh keys = %v", keys)
			}
			// Reopening the picker does not hammer a failing endpoint.
			if ModelPickerRefresh(cfg) != nil {
				t.Fatal("refresh retried within the retry interval")
			}
		})
	}
}
