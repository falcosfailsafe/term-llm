package core

import "context"

type promptCacheLifetimeKey struct{}

type promptCacheLifetime struct {
	sessionID string
	extended  func(context.Context) bool
}

// WithPromptCacheLifetime lets a host choose how long a provider keeps the
// prompt cache of sessionID's own requests. Helper requests and sub-agents that
// inherit ctx keep the provider's short default.
func WithPromptCacheLifetime(ctx context.Context, sessionID string, extended func(context.Context) bool) context.Context {
	return context.WithValue(ctx, promptCacheLifetimeKey{}, promptCacheLifetime{sessionID, extended})
}

// UseExtendedPromptCache reports whether req should be cached for an hour.
// Providers with the ExtendedPromptCache capability call it once for each
// request they send: the host also uses the call to time pauses.
func UseExtendedPromptCache(ctx context.Context, req Request) bool {
	lifetime, ok := ctx.Value(promptCacheLifetimeKey{}).(promptCacheLifetime)
	return ok && !req.Ephemeral && req.SessionID != "" && req.SessionID == lifetime.sessionID && lifetime.extended(ctx)
}
