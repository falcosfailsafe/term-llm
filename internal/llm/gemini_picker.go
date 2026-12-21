package llm

import "github.com/term-llm/term-llm/internal/config"

// GeminiDiscoveryTarget returns the selected native provider's config unchanged.
// Explicit model lists are authoritative and never need a live catalog.
func GeminiDiscoveryTarget(cfg *config.Config, name string) (config.ProviderConfig, bool) {
	var pc config.ProviderConfig
	if cfg != nil {
		pc = cfg.Providers[name]
	}
	return pc, config.InferProviderType(name, pc.Type) == config.ProviderTypeGemini && len(pc.Models) == 0 && ProviderSelectable(cfg, name)
}

// geminiPickerTargets returns the configured routes with a live Gemini catalog.
func geminiPickerTargets(cfg *config.Config) []config.ProviderConfig {
	// A cold route can be configured without having any visible model rows.
	var targets []config.ProviderConfig
	for _, name := range GetProviderNames(cfg) {
		if pc, ok := GeminiDiscoveryTarget(cfg, name); ok && cfg.ProviderConfiguredVia(name, nil) != "" {
			targets = append(targets, pc)
		}
	}
	return targets
}
