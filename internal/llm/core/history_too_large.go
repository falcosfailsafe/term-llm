package core

// replayBytesPerToken is deliberately low. Replayed tool output (code, JSON,
// diffs) measured about 2.3 bytes per token on Claude, well under the usual 4.
const replayBytesPerToken = 2

// HistoryTooLargeError reports that a provider cannot replay the conversation in
// full. Providers return it only when ProviderConversation.CanCondense is set;
// the engine then condenses the history to about Budget tokens and retries, as
// long as the failed attempt produced no output and ran no tools.
type HistoryTooLargeError struct {
	Budget int   // Target size, measured by EstimateReplayTokens
	Cause  error // Provider rejection; nil when the provider declined to send it
}

func (e *HistoryTooLargeError) Error() string {
	if e.Cause != nil {
		return e.Cause.Error()
	}
	return "conversation history is too large to replay"
}

func (e *HistoryTooLargeError) Unwrap() error { return e.Cause }

// EstimateReplayTokens estimates the size of messages replayed as a text
// transcript. Reasoning, tool arguments and earlier images are not replayed.
func EstimateReplayTokens(messages []Message) int {
	bytes := 0
	for _, message := range messages {
		if message.Role == RoleEvent {
			continue
		}
		bytes += len(CollectTextParts(message.Parts)) + len(CollectToolResultText(message.Parts))
	}
	return bytes / replayBytesPerToken
}

// ReplayBytes converts a replay token budget to bytes of text.
func ReplayBytes(tokens int) int { return tokens * replayBytesPerToken }
