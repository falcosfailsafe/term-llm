package llm

import (
	"context"
	"sync"
	"time"

	"github.com/term-llm/term-llm/internal/config"
	"github.com/term-llm/term-llm/internal/llm/providers/anthropic"
)

// refreshAnthropicModels is replaced in tests.
var refreshAnthropicModels = anthropic.RefreshAnthropicModelsIfStale

// AnthropicCatalogRefreshTarget returns provider's resolved config when it uses
// Anthropic's public catalog and the cached copy is missing or stale. Gateways
// and explicit model lists keep their own models. It never runs credential
// commands or unlocks vaults.
func AnthropicCatalogRefreshTarget(cfg *config.Config, provider string) (config.ProviderConfig, bool) {
	var pc config.ProviderConfig
	if cfg != nil {
		pc = cfg.Providers[provider]
	}
	if config.InferProviderType(provider, pc.Type) != config.ProviderTypeAnthropic || anthropic.AnthropicModelCacheFresh() {
		return pc, false
	}
	if len(pc.Models) > 0 || UsesScopedEndpointCatalog(provider, pc) {
		return pc, false
	}
	resolved, err := ResolveModelDiscoveryConfig(provider, pc)
	return resolved, err == nil
}

// ModelPickerRefresh snapshots the configured routes whose live catalogs the
// picker should refresh in the background. A nil result means there is nothing
// to refresh.
func ModelPickerRefresh(cfg *config.Config) func(context.Context) {
	var refreshes []func(context.Context)
	for _, pc := range geminiPickerTargets(cfg) {
		refreshes = append(refreshes, func(ctx context.Context) { _ = RefreshGeminiModelsIfStale(ctx, pc) })
	}
	// Only the built-in provider lists models from the public catalog cache.
	const name = "anthropic"
	if ProviderSelectable(cfg, name) && cfg.ProviderConfiguredVia(name, nil) != "" {
		if pc, ok := AnthropicCatalogRefreshTarget(cfg, name); ok && anthropic.ClaimAnthropicCatalogRefresh() {
			refreshes = append(refreshes, func(ctx context.Context) { _ = refreshAnthropicModels(ctx, pc) })
		}
	}
	if len(refreshes) == 0 {
		return nil
	}
	return func(parent context.Context) {
		ctx, cancel := context.WithTimeout(parent, 3*time.Second)
		defer cancel()
		var wg sync.WaitGroup
		for _, refresh := range refreshes {
			wg.Go(func() { refresh(ctx) })
		}
		wg.Wait()
	}
}
