package compactions

import (
	"strings"
	"sync"

	"github.com/term-llm/term-llm/internal/llm/core"
	"github.com/term-llm/term-llm/internal/llm/engine"
	"github.com/term-llm/term-llm/internal/session"
)

// Boundary is where one saved compaction starts its new context.
type Boundary struct {
	Sequence int
	Count    int
	Info     *core.CompactionInfo
}

// Queue holds saved boundaries until the stream events that announce them.
// Both arrive in the same order.
type Queue struct {
	mu      sync.Mutex
	pending []Boundary
}

func (q *Queue) Reset() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.pending = nil
}

func (q *Queue) Add(boundary Boundary) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.pending = append(q.pending, boundary)
}

// Take removes and returns the oldest boundary.
func (q *Queue) Take() (Boundary, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.pending) == 0 {
		return Boundary{}, false
	}
	boundary := q.pending[0]
	q.pending = q.pending[1:]
	return boundary, true
}

// TakePayload describes the oldest boundary for a response.compaction event.
// The durable sequence identifies the saved summary, so the web transcript can
// adopt that row at the event's position. It is absent for an unsaved boundary.
func (q *Queue) TakePayload() map[string]any {
	payload := map[string]any{}
	if boundary, ok := q.Take(); ok {
		payload["compaction_seq"] = boundary.Sequence
		payload["compaction_count"] = boundary.Count
		if boundary.Info != nil {
			payload["compaction"] = boundary.Info
		}
	}
	return payload
}

func messageInfo(row session.Message) *core.CompactionInfo {
	for _, part := range row.Parts {
		if info := Info(part); info != nil {
			return info
		}
	}
	return nil
}

// Info returns the facts saved with a compaction summary. Summaries saved
// before those existed report only their kind; other parts return nil.
func Info(part core.Part) *core.CompactionInfo {
	if part.Compaction != nil {
		return part.Compaction
	}
	if part.Type != core.PartText || !engine.IsInternalCompactionSummaryText(part.Text) {
		return nil
	}
	summary := engine.CompactionSummaryDisplayText(part.Text)
	switch {
	case strings.HasPrefix(summary, engine.CondensedHistoryPrefix):
		return &core.CompactionInfo{Kind: core.CompactionCondensed}
	case strings.Contains(summary, "## "):
		return &core.CompactionInfo{Kind: core.CompactionSummary}
	}
	return nil
}
