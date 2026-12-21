package clibin

import (
	"regexp"
	"strconv"

	"github.com/term-llm/term-llm/internal/llm/core"
	"github.com/term-llm/term-llm/internal/runtimeoutput"
)

const (
	// claudeLargestWindow stands in for a window Claude Code has not reported,
	// so an unknown model is never condensed sooner than it has to be.
	claudeLargestWindow = 1_000_000
	// claudeRejectedWindow is assumed when a rejection does not name its limit.
	claudeRejectedWindow = 200_000
	// claudeStandaloneToolResultChars caps tool results when a standalone
	// request, which has no history to condense, is retried after a rejection.
	claudeStandaloneToolResultChars = 5_000
)

// claudeKnownWindow remembers the last window seen for one --model selector. It
// outlives contextReport, which is cleared whenever the native session is.
type claudeKnownWindow struct {
	selector string
	window   int
}

func (p *ClaudeBinProvider) rememberWindow() {
	if p.contextReport.selector != "" && p.contextReport.window > 0 {
		p.knownWindow = claudeKnownWindow{p.contextReport.selector, p.contextReport.window}
	}
}

func canCondenseHistory(req core.Request) bool {
	return !req.Ephemeral && req.ProviderConversation != nil && req.ProviderConversation.CanCondense
}

// checkReplaySize declines a fresh session that would start with more than half
// the context window already used, leaving room for the turn itself.
func (p *ClaudeBinProvider) checkReplaySize(req core.Request) error {
	if p.sessionID != "" || !canCondenseHistory(req) {
		return nil
	}
	window := claudeLargestWindow
	if selector, _ := p.requestModelSelector(req.Model); selector != "" && selector == p.knownWindow.selector {
		window = p.knownWindow.window
	}
	size := core.EstimateReplayTokens(claudeStableMessages(req))
	if size <= window/2 {
		return nil
	}
	runtimeoutput.Info("claude-bin replay is too large; asking for a condensed history",
		"estimated_tokens", size, "window", window)
	return &core.HistoryTooLargeError{Budget: window / 2}
}

var claudeTooLongLimit = regexp.MustCompile(`limit (\d+)`)

// condensableError marks a "prompt is too long" rejection so the engine can
// condense the history and retry. Other errors are returned unchanged.
func (p *ClaudeBinProvider) condensableError(req core.Request, err error) error {
	if err == nil || !isPromptTooLong(err) || !canCondenseHistory(req) {
		return err
	}
	window := claudeRejectedWindow
	if match := claudeTooLongLimit.FindStringSubmatch(err.Error()); match != nil {
		if limit, parseErr := strconv.Atoi(match[1]); parseErr == nil && limit > 0 {
			window = limit
			if selector, _ := p.requestModelSelector(req.Model); selector != "" {
				p.knownWindow = claudeKnownWindow{selector, limit}
			}
		}
	}
	return &core.HistoryTooLargeError{Budget: window / 2, Cause: err}
}

// standaloneRetryPrompt returns a shorter prompt for a rejected request that
// nobody can condense, or "" when a retry cannot help or might repeat tool work.
func standaloneRetryPrompt(req core.Request, err error, prompt string, messages []core.Message, build func([]core.Message) string) string {
	if err == nil || !isPromptTooLong(err) || canCondenseHistory(req) || len(req.Tools) > 0 {
		return ""
	}
	shorter := build(truncateToolResultsAt(messages, claudeStandaloneToolResultChars))
	if len(shorter) >= len(prompt) {
		return ""
	}
	runtimeoutput.Info("prompt too long, retrying with truncated tool results",
		"original_len", len(prompt), "truncated_len", len(shorter))
	return shorter
}
