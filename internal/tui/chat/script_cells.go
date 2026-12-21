package chat

import (
	"context"

	"github.com/term-llm/term-llm/internal/llm/core"
	"github.com/term-llm/term-llm/internal/ui"
)

func (m *Model) resetTracker() {
	m.tracker = ui.NewToolTracker()
	m.tracker.TextMode = m.textMode
	m.tracker.SetExpanded(m.toolsExpanded)
	m.tracker.SetExpandHintShown(m.toolExpandHintShown)
	m.seedScriptLabels()
	m.streamView.InvalidateCompleted()
	m.viewCache.lastTrackerVersion, m.viewCache.lastWavePos = 0, 0
}

func (m *Model) seedScriptLabels() {
	if m.tracker == nil {
		return
	}
	m.messagesMu.Lock()
	index := m.chatRenderer.ScriptLabels(reasoningDisplayMessages(m.messages))
	m.messagesMu.Unlock()
	sessionID := m.SessionID()
	m.tracker.SetScriptLabels(index, func() []core.CodeModeCellSummary { return m.codeModeCells(sessionID) })
}

func (m *Model) codeModeCells(id string) []core.CodeModeCellSummary {
	cells := m.engine.CodeModeCells(id)
	if manager := m.mainRunManager; manager != nil {
		manager.mu.RLock()
		run := manager.runs[id]
		manager.mu.RUnlock()
		if run != nil && run.engine != m.engine { // Reattachment keeps the run's original engine.
			cells = append(cells, run.engine.CodeModeCells(id)...)
		}
	}
	return cells
}

func (m *Model) loadAttachedScrollback(seedLabels bool) {
	if m.store != nil && m.sess != nil {
		if loaded, compactionIdx, err := loadSessionMessagesForScrollback(context.Background(), m.store, m.sess); err == nil {
			m.applyLoadedScrollback(loaded, compactionIdx)
		}
	}
	// A retained tracker already has the history prefix preceding its rows.
	if seedLabels {
		m.seedScriptLabels()
	}
}
