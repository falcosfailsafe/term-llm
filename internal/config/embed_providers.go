package config

import (
	"fmt"
	"slices"
	"strings"

	"github.com/term-llm/term-llm/internal/providerhttp"
	"github.com/term-llm/term-llm/internal/proxyclient"
	"github.com/term-llm/term-llm/internal/proxyprofile"
)

// EmbedProviderOpenAICompat is the type of a named embeddings server that
// implements POST /embeddings in the OpenAI format (TEI, vLLM, LiteLLM, ...).
const EmbedProviderOpenAICompat = string(ProviderTypeOpenAICompat)

// EmbedProviderConfig configures one embed.providers.<name> entry.
type EmbedProviderConfig struct {
	Type    string            `mapstructure:"type" yaml:"type,omitempty"`
	BaseURL string            `mapstructure:"base_url" yaml:"base_url,omitempty"`
	APIKey  string            `mapstructure:"api_key" yaml:"api_key,omitempty"`
	Model   string            `mapstructure:"model" yaml:"model,omitempty"`
	Headers map[string]string `mapstructure:"headers" yaml:"headers,omitempty"`
}

// embedProxyBinding lives alongside source configuration, so resolving a
// managed provider never overwrites or serializes a local credential.
type embedProxyBinding struct {
	endpoint string // Empty when the provider was selected but is not granted.
	token    string
	model    string
}

// EmbedConnection is a named embedding provider that is ready to call.
type EmbedConnection struct {
	Endpoint providerhttp.Endpoint
	APIKey   string
	Model    string
}

// Built-in providers are configured under embed.<name>, not embed.providers.
var builtinEmbedProviders = []string{"gemini", "openai", "chatgpt", "venice", "jina", "voyage", "ollama"}

// ProviderNames returns the built-in providers, then local and proxy-managed
// named providers in sorted order.
func (c EmbedConfig) ProviderNames() []string {
	return append(slices.Clone(builtinEmbedProviders), c.namedProviders()...)
}

func (c EmbedConfig) namedProviders() []string {
	var names []string
	for name := range c.Providers {
		names = append(names, name)
	}
	for name := range c.proxyBindings {
		names = append(names, name)
	}
	slices.Sort(names)
	return slices.Compact(names)
}

// ModelFor returns the configured model for a built-in or named provider. It
// is empty when the provider has no model setting or none is configured.
func (c EmbedConfig) ModelFor(name string) string {
	var model string
	switch name {
	case "gemini":
		model = c.Gemini.Model
	case "openai":
		model = c.OpenAI.Model
	case "jina":
		model = c.Jina.Model
	case "voyage":
		model = c.Voyage.Model
	case "ollama":
		model = c.Ollama.Model
	default:
		model = c.Providers[name].Model
		if strings.TrimSpace(model) == "" {
			model = c.proxyBindings[name].model
		}
	}
	return strings.TrimSpace(model)
}

// ValidateProviders rejects names that could never be selected and unsupported types.
func (c EmbedConfig) ValidateProviders() error {
	for name, p := range c.Providers {
		if slices.Contains(builtinEmbedProviders, name) {
			return fmt.Errorf("embed.providers.%s uses a built-in name; configure embed.%s or choose another name", name, name)
		}
		if strings.TrimSpace(name) == "" || strings.Contains(name, ":") {
			return fmt.Errorf("embed.providers name %q must be nonempty and must not contain a colon", name)
		}
		if t := strings.TrimSpace(p.Type); t != "" && t != EmbedProviderOpenAICompat {
			return fmt.Errorf("embed.providers.%s.type must be %q, got %q", name, EmbedProviderOpenAICompat, t)
		}
	}
	return nil
}

// ResolveProvider resolves a named provider's endpoint and credential. A
// proxy-managed provider never evaluates its local endpoint, key or headers.
func (c EmbedConfig) ResolveProvider(name string) (EmbedConnection, error) {
	p, local := c.Providers[name]
	binding, managed := c.proxyBindings[name]
	if !local && !managed {
		return EmbedConnection{}, fmt.Errorf("unknown embedding provider: %s (valid: %s)", name, strings.Join(c.ProviderNames(), ", "))
	}
	conn := EmbedConnection{Model: c.ModelFor(name)}
	if managed {
		if binding.endpoint == "" {
			return conn, fmt.Errorf("proxy embedding provider %q is not enabled and granted to this client", name)
		}
		conn.Endpoint.BaseURL, conn.APIKey = binding.endpoint, binding.token
		return conn, nil
	}
	path := "embed.providers." + name
	base, err := ResolveBaseURL(path+".base_url", p.BaseURL, "")
	if err != nil {
		return conn, err
	}
	if base == "" {
		return conn, fmt.Errorf("%s.base_url is required", path)
	}
	conn.Endpoint.BaseURL = base
	if _, delegated := proxyclient.Lookup(base); delegated {
		return conn, nil // The request uses the bound client token.
	}
	if conn.APIKey, err = Cred(p.APIKey).Resolve(); err != nil {
		return conn, fmt.Errorf("%s.api_key: %w", path, err)
	}
	if conn.Endpoint.Headers, err = ResolveHeaderValues(p.Headers); err != nil {
		return conn, fmt.Errorf("%s: %w", path, err)
	}
	return conn, nil
}

// keySpecs returns the editable keys for configured named providers.
func (c EmbedConfig) keySpecs() []KeySpec {
	var specs []KeySpec
	for _, name := range c.namedProviders() {
		root := "embed.providers." + name
		specs = append(specs,
			optional(root+".type"),
			optional(root+".base_url"),
			optional(root+".api_key", sensitive()),
			optional(root+".model"),
			optional(root+".headers", sensitive(), withPlaceholder(map[string]any{})))
	}
	return specs
}

// NamedProviderKeySpecs expands the keys of classification and embedding
// providers, whose names come from configuration. A nil config yields the
// built-in classifiers only.
func NamedProviderKeySpecs(c *Config) []KeySpec {
	if c == nil {
		c = &Config{}
	}
	return append(ClassifyKeySpecs(c.Classify.ProviderNames()), c.Embed.keySpecs()...)
}

// isNamedProviderKey validates keys below classify.providers and
// embed.providers, whose provider names are dynamic.
func isNamedProviderKey(keyPath string) (known, matched bool) {
	if keyPath == "embed.providers" {
		return true, true
	}
	section := ""
	for _, prefix := range []string{"classify", "embed"} {
		if strings.HasPrefix(keyPath, prefix+".providers.") {
			section = prefix
		}
	}
	if section == "" {
		return false, false
	}
	parts := strings.SplitN(keyPath, ".", 4)
	switch {
	case parts[2] == "":
		return false, true
	case len(parts) == 3 || strings.HasPrefix(parts[3], "headers."):
		return true, true // Header names are arbitrary.
	case section == "embed":
		return slices.Contains([]string{"type", "base_url", "api_key", "model", "headers"}, parts[3]), true
	}
	return KnownKeys["classify.providers.typesafe."+parts[3]], true
}

// bindProxy binds granted embedding providers by name. Requested is nil in
// proxy-all mode. Naming the profile itself without a grant fails closed.
func (c *EmbedConfig) bindProxy(root, token string, requested []string, catalog *proxyDiscoveryCatalog, direct map[string]bool, served map[proxyDiscoveredDefault]proxyprofile.Profile) []proxyclient.Binding {
	if requested == nil {
		for id := range catalog.Providers {
			if !direct[id] {
				requested = append(requested, id)
			}
		}
	}
	c.proxyBindings = nil
	bind := func(name string, b embedProxyBinding) {
		if c.proxyBindings == nil {
			c.proxyBindings = make(map[string]embedProxyBinding)
		}
		c.proxyBindings[name] = b
	}
	var bindings []proxyclient.Binding
	for _, id := range requested {
		provider, granted := catalog.Providers[id]
		if !granted {
			if p, _ := proxyprofile.ByID(id); p.EmbedProvider != "" {
				bind(id, embedProxyBinding{})
			}
			continue
		}
		if !provider.namedEmbedding() {
			continue
		}
		r := discoveredProxyRoute{provider: provider, route: provider.Routes[0]}
		served[r.identity()], _ = proxyprofile.ByID(r.route.Profile)
		b := embedProxyBinding{endpoint: r.endpoint(root), token: token}
		if provider.Config != nil {
			b.model = provider.Config.Model
		}
		bind(id, b)
		bindings = append(bindings, proxyclient.Binding{Root: b.endpoint, Token: token, Kind: "embedding:" + id})
	}
	return bindings
}

// namedEmbedding reports whether the provider is selected by its own name
// rather than through a fixed embed.<provider> setting.
func (p proxyDiscoveredProvider) namedEmbedding() bool {
	if p.Family != "embeddings" || len(p.Routes) != 1 {
		return false
	}
	profile, _ := proxyprofile.ByID(p.Routes[0].Profile)
	return profile.EmbedProvider != ""
}
