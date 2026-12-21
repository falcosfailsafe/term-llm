package ui

import (
	"fmt"

	"charm.land/lipgloss/v2"
	"github.com/term-llm/term-llm/internal/llm/core"
)

// ScriptCellsStatus caches the live-script indicator and owns its polling guard.
// Mutate it on the Update loop; rendering only reads the cached text.
type ScriptCellsStatus struct {
	full, compact string
	generation    uint64
	pending       bool
}

// ScriptCellsTick identifies one scheduled poll, scoped to the snapshot that
// issued it and its current session/engine generation.
type ScriptCellsTick struct {
	status     *ScriptCellsStatus
	generation uint64
}

// Reset drops the previous scope and invalidates its outstanding poll.
func (s *ScriptCellsStatus) Reset() {
	*s = ScriptCellsStatus{generation: s.generation + 1}
}

// AcceptTick releases the guard only for a pending poll in the current scope.
func (s *ScriptCellsStatus) AcceptTick(tick ScriptCellsTick) bool {
	if tick.status != s || tick.generation != s.generation || !s.pending {
		return false
	}
	s.pending = false
	return true
}

// Refresh replaces the snapshot and reserves a poll if one is needed. A
// refresh does not invalidate an already scheduled poll, even on empty input.
func (s *ScriptCellsStatus) Refresh(cells []core.CodeModeCellSummary) (ScriptCellsTick, bool) {
	s.full, s.compact = scriptStatusText(cells)
	if s.full == "" || s.pending {
		return ScriptCellsTick{}, false
	}
	s.pending = true
	return ScriptCellsTick{s, s.generation}, true
}

// Text returns the full and compact variants. The compact string is empty if
// the full variant should be dropped outright when it does not fit.
func (s ScriptCellsStatus) Text(muted lipgloss.Style) (full, compact string) {
	if s.full != "" {
		full = muted.Render(s.full)
	}
	if s.compact != "" {
		compact = muted.Render(s.compact)
	}
	return full, compact
}

func scriptStatusText(cells []core.CodeModeCellSummary) (full, compact string) {
	var count int
	var label string
	for _, cell := range cells {
		if scriptCellRunning(cell) {
			count++
			label = cell.Label
		}
	}
	switch count {
	case 0:
		return "", ""
	case 1:
		if label = codeModeLabel(label); label != "" {
			return "1 script · " + label, "1 script"
		}
		return "1 script", ""
	default:
		return fmt.Sprintf("%d scripts", count), ""
	}
}

func scriptCellRunning(cell core.CodeModeCellSummary) bool {
	if !cell.Live || cell.RecallExpired {
		return false
	}
	switch cell.Status {
	case "running", "yielded", "cancelling", "waiting_calls", "awaiting_approval":
		return true
	default:
		return false
	}
}
