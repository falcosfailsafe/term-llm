package engine

import (
	"errors"
	"strings"

	"github.com/term-llm/term-llm/internal/llm/core"
	"github.com/term-llm/term-llm/internal/llm/excerpt"
	"github.com/term-llm/term-llm/internal/runtimeoutput"
)

const (
	// maxCondenseAttempts bounds retries; each one halves the budget.
	maxCondenseAttempts = 3
	minExtractBytes     = 4_000
	maxExtractBytes     = 120_000

	// CondensedHistoryPrefix starts every condensed history's note.
	CondensedHistoryPrefix = "term-llm shortened this conversation"
	condensedHistoryNote   = CondensedHistoryPrefix + ` because it was too large to send in full. No model wrote this summary: older messages are excerpted in <PREVIOUS_TURNS>, and recent messages follow it.
Older tool output was shortened or left out. Re-read files when you need exact details, and do not repeat work the messages show as finished.
Continue with the latest user message.`
	condensedHistoryWarning = core.WarningPhasePrefix + "This conversation is too large to resend in full; continuing from a condensed transcript."
	freshSessionWarning     = core.WarningPhasePrefix + "The provider's session is full; continuing in a new one from the saved conversation."
)

func (c *runCompactionController) canCondense() bool {
	return c.condenseAttempts < maxCondenseAttempts
}

// recoverOverflow shortens the conversation after a stream failed on its size.
// It never retries an attempt that already produced output or ran a tool.
func (c *runCompactionController) recoverOverflow(f *engineStreamFailureContext, cause error) (retry bool, err error) {
	if f.textBuilder.Len() > 0 || f.reasoningBuilder.Len() > 0 || len(*f.toolCalls) > 0 || len(*f.syncToolCalls) > 0 {
		return false, nil
	}
	if c.config != nil && IsContextOverflowError(cause) && !c.reactiveDone {
		return c.compactReactiveOverflow(f.originalTools, f.originalToolChoice)
	}
	var tooLarge *core.HistoryTooLargeError
	if *f.syncToolsExecuted || !c.canCondense() || !errors.As(cause, &tooLarge) {
		return false, nil
	}
	return c.condense(tooLarge)
}

// condense applies an extractive compaction. It goes through the ordinary
// compaction boundary, so the archive stays searchable with the session recall
// tools and later replays start from the shortened history.
func (c *runCompactionController) condense(tooLarge *core.HistoryTooLargeError) (bool, error) {
	budget := tooLarge.Budget >> c.condenseAttempts
	c.condenseAttempts++
	if core.EstimateReplayTokens(c.req.Messages) <= budget {
		// Only the provider's own session was full; the saved history fits.
		return true, c.send.Send(core.Event{Type: core.EventPhase, Text: freshSessionWarning})
	}
	if result := env.CondenseHistory(c.req.Messages, budget); result != nil {
		// No model runs, so there is no work worth reporting as in progress.
		if err := c.send.Send(core.Event{Type: core.EventPhase, Text: condensedHistoryWarning}); err != nil {
			return false, err
		}
		if c.apply(result) {
			return true, nil
		}
	}
	if tooLarge.Cause != nil {
		return false, nil
	}
	// The provider held this request back and it can't be shortened. Send it
	// as it is: it may still fit.
	runtimeoutput.Debug("history could not be condensed; sending it in full")
	c.condenseAttempts = maxCondenseAttempts
	return true, nil
}

// CondenseHistory shortens messages to about budget replay tokens without a
// model call. The latest user message always survives. Recent messages stay as they
// are, tool results before them are shortened, and older messages are excerpted.
// It returns nil when nothing meaningful can be removed.
func (e CompactionEnv) CondenseHistory(messages []core.Message, budget int) *CompactionResult {
	history := core.SanitizeToolHistory(messages)
	source := filterCompactionControlMessages(history, "")
	older, recent := excerpt.Split(source, budget, compactionSummaryBody)
	if len(recent) == 0 {
		return nil
	}
	var prepared PreparedCompactionContext
	prepared.RecentMessages = sanitizeRecentRawSuffix(recent)
	if message, ok := e.conversationStartFrom(history); ok {
		prepared.ConversationStart = []core.Message{message}
	}
	if message, ok := e.platformContextFrom(history); ok {
		prepared.PlatformContext = []core.Message{message}
	}
	systemPrompt := ""
	for _, message := range history {
		if message.Role == core.RoleSystem {
			systemPrompt = core.CollectTextParts(message.Parts)
			break
		}
	}
	extract := excerpt.Conversation(older, min(max(core.ReplayBytes(budget/5), minExtractBytes), maxExtractBytes), condensedTagEscaper, compactionSummaryBody)
	summary := summaryOpen + condensedHistoryNote + summaryClose
	if extract != "" {
		summary = previousTurnsOpen + extract + previousTurnsClose + "\n\n" + summary
	}
	summary = strings.TrimRight(summary, "\n")
	condensed := reconstructHistory(systemPrompt, summary, prepared.RecentMessages)
	condensed = e.insertPlatformContext(condensed, prepared.PlatformContext)
	condensed = e.insertConversationStart(condensed, prepared.ConversationStart)
	if core.EstimateReplayTokens(condensed) >= core.EstimateReplayTokens(messages) {
		return nil
	}
	result := &CompactionResult{
		Summary:        summary,
		CacheRoutingID: newCacheRoutingID(),
		NewMessages:    condensed,
		OriginalCount:  len(messages),
		CompactedCount: len(condensed),
	}
	result.describe(core.CompactionCondensed, messages, core.EstimateReplayTokens)
	return result
}

func compactionSummaryBody(text string) (string, bool) {
	if !isInternalCompactionSummaryText(text) {
		return "", false
	}
	return stripCompactionSummaryPrefix(text), true
}

// The excerpts are wrapped in these tags; quoted copies must not end them early.
var condensedTagEscaper = strings.NewReplacer(
	strings.TrimSpace(previousTurnsOpen), "[PREVIOUS_TURNS]", strings.TrimSpace(previousTurnsClose), "[/PREVIOUS_TURNS]",
	strings.TrimSpace(summaryOpen), "[SUMMARY]", strings.TrimSpace(summaryClose), "[/SUMMARY]",
)
