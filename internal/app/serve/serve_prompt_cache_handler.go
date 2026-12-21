package serve

import (
	"net/http"

	"github.com/term-llm/term-llm/internal/app/serve/wire"
	"github.com/term-llm/term-llm/internal/promptcache"
)

func (s *serveServer) handleSessionPromptCache(w http.ResponseWriter, r *http.Request, sessionID string) {
	wire.PromptCache(w, r, s.store, sessionID, func(value string, contextTokens int) (promptcache.Status, error) {
		rt, err := s.approvalRuntime(r.Context(), sessionID)
		if err != nil {
			return promptcache.Status{}, err
		}
		supported := rt.provider != nil && rt.provider.Capabilities().ExtendedPromptCache
		return promptcache.Command(r.Context(), s.store, sessionID, rt.modelPolicyConfig.PromptCacheMode(), supported, value, contextTokens)
	})
}
