package core

// Kinds of compaction shown in the transcript.
const (
	CompactionCondensed = "condensed" // Shortened without a model.
	CompactionSummary   = "summary"   // Summarized by a model.
)

// CompactionInfo describes a compaction on the summary message it produced.
// It is display metadata: persisted with the message, never sent to providers.
type CompactionInfo struct {
	Kind         string `json:"kind"`
	BeforeTokens int    `json:"before_tokens,omitempty"` // Estimated size of the replaced history.
	AfterTokens  int    `json:"after_tokens,omitempty"`  // Estimated size of what replaced it.
	Model        string `json:"model,omitempty"`
	InputTokens  int    `json:"input_tokens,omitempty"` // All input the summary call read, cached or not.
	OutputTokens int    `json:"output_tokens,omitempty"`
}

// AttachCompactionInfo records info on the first message whose text isSummary
// accepts and returns it, or nil when there is none. The changed message gets
// its own parts, so callers sharing them are unaffected.
func AttachCompactionInfo(messages []Message, isSummary func(text string) bool, info CompactionInfo) *CompactionInfo {
	for i := range messages {
		for j, part := range messages[i].Parts {
			if part.Type != PartText || !isSummary(part.Text) {
				continue
			}
			parts := append([]Part(nil), messages[i].Parts...)
			parts[j].Compaction = &info
			messages[i].Parts = parts
			return &info
		}
	}
	return nil
}
