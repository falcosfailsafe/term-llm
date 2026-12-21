package ui

import (
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/term-llm/term-llm/internal/llm/core"
)

func TestScriptCellsStatusFiltersRoster(t *testing.T) {
	for _, tc := range []struct {
		status      string
		live        bool
		expired     bool
		wantRunning bool
	}{
		{status: "running", live: true, wantRunning: true},
		{status: "yielded", live: true, wantRunning: true},
		{status: "cancelling", live: true, wantRunning: true},
		{status: "waiting_calls", live: true, wantRunning: true},
		{status: "awaiting_approval", live: true, wantRunning: true},
		{status: "running"},
		{status: "quarantined", live: true},
		{status: "cancelling", live: true, expired: true},
		{status: "completed", live: true},
		{status: "failed", live: true},
		{status: "cancelled", live: true},
		{status: "unknown", live: true},
	} {
		var s ScriptCellsStatus
		_, scheduled := s.Refresh([]core.CodeModeCellSummary{{Status: tc.status, Live: tc.live, RecallExpired: tc.expired}})
		if full, compact := s.Text(lipgloss.NewStyle()); scheduled != tc.wantRunning || (full == "1 script") != tc.wantRunning || compact != "" {
			t.Errorf("%+v: text=(%q, %q), scheduled=%t", tc, full, compact, scheduled)
		}
	}
}

func TestScriptCellsStatusGuardsPendingPoll(t *testing.T) {
	var s, other ScriptCellsStatus
	cells := []core.CodeModeCellSummary{{Live: true, Status: "running"}}
	first, ok := s.Refresh(cells)
	if !ok {
		t.Fatal("first live snapshot did not schedule a tick")
	}
	s.Refresh(nil)
	if _, ok := s.Refresh(cells); ok {
		t.Fatal("refreshing across an empty snapshot scheduled a second tick")
	}
	s.Reset()
	second, ok := s.Refresh(cells)
	if !ok {
		t.Fatal("pending tick from a previous generation blocked the new scope")
	}
	foreign, _ := other.Refresh(cells)
	if s.AcceptTick(first) || s.AcceptTick(foreign) {
		t.Fatal("accepted a stale or foreign tick")
	}
	if _, ok := s.Refresh(cells); ok {
		t.Fatal("rejecting an old tick must leave the current guard intact")
	}
	if !s.AcceptTick(second) {
		t.Fatal("did not accept the current tick")
	}
	if _, ok := s.Refresh(nil); ok {
		t.Fatal("polling continued after the last cell stopped")
	}
}
