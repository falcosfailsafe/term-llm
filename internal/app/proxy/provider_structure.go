package proxy

import "github.com/term-llm/term-llm/internal/app/proxy/providerplan"

func providerRoutes(c Config) map[string][]Route { return providerplan.Group(c.Routes) }

var primaryProfile = providerplan.PrimaryProfile
var providerFamily = providerplan.Family

func validateConfigStructure(c Config) error {
	return (providerplan.Plan{Routes: c.Routes, Providers: c.Providers}).Validate(c.Defaults, len(c.Secrets))
}

// Only prune references to routes that actually disappeared. New dangling
// entries remain validation errors rather than being silently discarded.
func pruneDeletedRoutes(c *Config, previous []Route) {
	providerplan.Plan{Routes: c.Routes, Providers: c.Providers}.Prune(c.Defaults, previous)
}
