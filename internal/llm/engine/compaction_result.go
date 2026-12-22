package engine

import (
	"crypto/rand"
	"encoding/hex"
	"time"

	"github.com/term-llm/term-llm/internal/llm/core"
)

// CompactionResult describes what happened during compaction.
type CompactionResult struct {
	Summary           string
	CacheRoutingID    string // Cache routing ID for the new active context (see core.Request).
	NewMessages       []core.Message
	EphemeralMessages []core.Message
	OriginalCount     int
	CompactedCount    int
	Model             string     // Model used by the helper LLM call.
	Usage             core.Usage // Token usage/cost of the helper LLM call that produced the summary.
	Info              *core.CompactionInfo
	size              func([]core.Message) int // Estimator behind Info's sizes.
}

// describe records what the compaction did on its summary message, once.
func (r *CompactionResult) describe(kind string, before []core.Message, size func([]core.Message) int) {
	if r == nil || r.Info != nil {
		return
	}
	r.size = size
	r.Info = core.AttachCompactionInfo(r.NewMessages, isInternalCompactionSummaryText, core.CompactionInfo{
		Kind: kind, BeforeTokens: size(before), AfterTokens: size(r.NewMessages), Model: r.Model,
		InputTokens: r.Usage.InputTokens + r.Usage.CachedInputTokens + r.Usage.CacheWriteTokens, OutputTokens: r.Usage.OutputTokens,
	})
}

// measure updates the recorded size after context was restored to the result.
func (r *CompactionResult) measure() {
	if r != nil && r.Info != nil && r.size != nil {
		r.Info.AfterTokens = r.size(r.ActiveMessages())
	}
}

// EnsureCacheRoutingID returns the result's cache routing ID, generating one for callers
// that construct a result without using CompactionResultFromBriefPrepared.
func (r *CompactionResult) EnsureCacheRoutingID() string {
	if r.CacheRoutingID == "" {
		r.CacheRoutingID = newCacheRoutingID()
	}
	return r.CacheRoutingID
}

func newCacheRoutingID() string {
	// Match the timestamp and random suffix of session IDs without importing session.
	var suffix [8]byte
	rand.Read(suffix[:])
	return time.Now().Format("20060102-150405") + "-" + hex.EncodeToString(suffix[:])
}

// ActiveMessages returns the durable replacement history plus request-only
// restoration context. Developer context is placed before the latest user turn
// so providers without a native developer role can fold it into that turn. The
// ordinary no-ephemeral path returns NewMessages directly, preserving allocation
// and identity behavior for existing agents.
func (r *CompactionResult) ActiveMessages() []core.Message {
	if r == nil {
		return nil
	}
	if len(r.EphemeralMessages) == 0 {
		return r.NewMessages
	}
	active := append([]core.Message(nil), r.NewMessages...)
	for _, ephemeral := range r.EphemeralMessages {
		if ephemeral.Role != core.RoleDeveloper {
			active = append(active, ephemeral)
			continue
		}
		insertAt := len(active)
		for i := len(active) - 1; i >= 0; i-- {
			if active[i].Role == core.RoleUser {
				insertAt = i
				break
			}
		}
		active = append(active, core.Message{})
		copy(active[insertAt+1:], active[insertAt:])
		active[insertAt] = ephemeral
	}
	return active
}
