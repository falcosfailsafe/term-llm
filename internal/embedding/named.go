package embedding

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/term-llm/term-llm/internal/config"
)

const namedEmbedTimeout = 2 * time.Minute

// NamedProvider calls an OpenAI-compatible embeddings server configured under
// embed.providers or approved through the credential proxy.
type NamedProvider struct {
	name   string
	conn   config.EmbedConnection
	client *http.Client
}

func newNamedProvider(cfg *config.Config, name, model string) (*NamedProvider, error) {
	conn, err := cfg.Embed.ResolveProvider(name)
	if err != nil {
		return nil, err
	}
	if model != "" {
		conn.Model = model
	}
	if conn.Model == "" {
		return nil, fmt.Errorf("embedding provider %q has no model: set embed.providers.%s.model or select %s:<model>", name, name, name)
	}
	return &NamedProvider{name: name, conn: conn, client: &http.Client{Timeout: namedEmbedTimeout}}, nil
}

func (p *NamedProvider) Name() string { return p.name }

func (p *NamedProvider) DefaultModel() string { return p.conn.Model }

func (p *NamedProvider) Embed(ctx context.Context, req EmbedRequest) (*EmbeddingResult, error) {
	model := p.conn.Model
	if req.Model != "" {
		model = req.Model
	}
	return embedOpenAICompatible(ctx, openAICompatibleEmbedCall{
		label:   p.name,
		client:  p.client,
		baseURL: p.conn.Endpoint.BaseURL,
		apiKey:  p.conn.APIKey,
		headers: p.conn.Endpoint.Headers,
		texts:   req.Texts,
		payload: openAICompatibleEmbedRequest{
			Model:          model,
			Input:          prepareQwen3EmbeddingTexts(model, req.TaskType, req.Texts),
			EncodingFormat: "float",
			Dimensions:     req.Dimensions,
		},
	})
}
