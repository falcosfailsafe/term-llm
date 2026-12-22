package sessionactivity

import (
	"context"
	"log"

	"github.com/term-llm/term-llm/internal/llm/core"
	"github.com/term-llm/term-llm/internal/session"
)

// ChildUsage returns a lookup for the billable usage of parentID's children. It
// reports false when their web searches couldn't be read, which leaves a cost
// based on it too low.
func ChildUsage(ctx context.Context, store session.Store, parentID string) (func(session.SessionSummary) core.Usage, bool) {
	searches, err := session.ChildWebSearches(ctx, store, parentID)
	if err != nil {
		log.Printf("[serve] child web searches unavailable for %s: %v", parentID, err)
	}
	return func(child session.SessionSummary) core.Usage {
		return core.Usage{
			InputTokens: child.InputTokens, OutputTokens: child.OutputTokens,
			CachedInputTokens: child.CachedInputTokens, CacheWriteTokens: child.CacheWriteTokens,
			WebSearchRequests: searches[child.ID],
		}
	}, err == nil
}
