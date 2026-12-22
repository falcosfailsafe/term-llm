package engine

import (
	"context"
	"errors"
	"maps"
	"time"

	"github.com/term-llm/term-llm/internal/codemode"
	"github.com/term-llm/term-llm/internal/llm/core"
)

type nestedToolOverrideKey struct{}

// SetCodeModeAuthorityCapture installs the trusted local-tool snapshot adapter.
func (e *Engine) SetCodeModeAuthorityCapture(capture core.CodeModeAuthorityCapture) {
	e.codeModeMu.Lock()
	defer e.codeModeMu.Unlock()
	e.codeModeCapture = capture
}

// SetCodeModeCellIDReserver installs the host's durable reservation hook.
func (e *Engine) SetCodeModeCellIDReserver(reserve core.CodeModeCellIDReserver) {
	e.codeModeMu.Lock()
	defer e.codeModeMu.Unlock()
	e.codeModeSessions.idReserver = reserve
}

// SetSessionRecords installs the host's storage for what a later engine must know.
func (e *Engine) SetSessionRecords(store core.SessionRecordStore) {
	e.sentTurnContext.Records.Store = store
}

// SessionRecords returns that storage for others that keep state per session.
func (e *Engine) SessionRecords() core.SessionRecords { return e.sentTurnContext.Records }

func (s *codeModeSessions) mintCellID(ctx context.Context, sessionID string) (string, error) {
	s.engine.codeModeMu.Lock()
	reserve := s.idReserver
	s.engine.codeModeMu.Unlock()
	return s.mintID(func(id string) (bool, error) {
		// Remember durable IDs too, so losing access to storage cannot reuse
		// a candidate this engine has already encountered for the session.
		if _, seen := s.issuedIDs.LoadOrStore([2]string{sessionID, id}, struct{}{}); seen {
			return false, nil
		}
		if reserve != nil && sessionID != "" {
			ok, err := reserve(context.WithoutCancel(ctx), sessionID, id)
			if err == nil {
				return ok, nil
			}
			if logger, ok := s.engine.debugLogger.(interface{ LogDiagnostic(string, map[string]any) }); ok && !errors.Is(err, core.ErrCodeModeCellSessionMissing) {
				logger.LogDiagnostic("code_mode_cell_id_reservation_failed", map[string]any{"session_id": sessionID, "error": err.Error()})
			}
		}
		return true, nil
	})
}

func (e *Engine) captureCodeModeAuthority(ctx context.Context, ref core.CodeModeCellRef, c *nestedCell) error {
	e.codeModeMu.Lock()
	capture := e.codeModeCapture
	e.codeModeMu.Unlock()
	if capture == nil {
		return nil
	}
	ref.Tools = maps.Clone(c.serverTools)
	authority, err := capture(ctx, ref, c.Names())
	if err != nil {
		return err
	}
	c.authority = authority
	// A host may bind a denial for an unavailable configured service. Narrow
	// the catalogue before the VM starts instead of exposing callable stubs or
	// falling back to an unrelated mutable live instance.
	if authority != nil {
		for name := range c.ceiling {
			if tool, ok := authority.Tool(name); ok {
				if policy, declared := tool.(core.CodeModeExposureProvider); declared && !policy.CodeModeExposure().Allowed {
					delete(c.ceiling, name)
					delete(c.serverTools, name)
				}
			}
		}
	}
	return nil
}

// CodeModeCells returns bounded live and recent terminal receipts for one session.
func (e *Engine) CodeModeCells(sessionID string) []core.CodeModeCellSummary {
	if e == nil || e.codeModeSessions == nil {
		return nil
	}
	s := e.codeModeSessions
	s.mu.Lock()
	var cells []*codeModeAsyncCell
	live := map[string]bool{}
	if o := s.sessions[sessionID]; o != nil {
		for _, a := range o.live {
			cells = append(cells, a)
			live[a.id] = true
		}
		cells = append(cells, o.terminal...)
	}
	s.mu.Unlock()
	result := make([]core.CodeModeCellSummary, 0, len(cells))
	for _, a := range cells {
		a.mu.Lock()
		if a.recallExpired() {
			if live[a.id] {
				result = append(result, a.expiredRecallSummary())
			}
			a.mu.Unlock()
			continue
		}
		status := terminalStatus(a)
		a.capability.mu.Lock()
		waiting := a.capability.waiting
		executing := a.capability.live
		awaiting := a.capability.awaiting
		a.capability.mu.Unlock()
		if !a.done && waiting > 0 && executing == 0 {
			status = "waiting_calls"
		}
		if !a.done && awaiting > 0 {
			status = "awaiting_approval"
		}
		if a.done && live[a.id] {
			status = "quarantined"
		}
		unsettled := 0
		for _, call := range a.capability.Outcomes() {
			if unresolvedAudit(call) {
				unsettled++
			}
		}
		elapsed := time.Since(a.started)
		if a.done {
			elapsed = a.ended.Sub(a.started)
		}
		result = append(result, core.CodeModeCellSummary{CellID: a.id, Label: a.label, Status: status, WaitingCalls: waiting, Live: live[a.id], StartedAt: a.started.UnixMilli(), ElapsedMS: elapsed.Milliseconds(), HasMoreOutput: len(a.parts) > 0, UnsettledCalls: unsettled, ErrorCode: a.errCode, SpawnToolCallID: a.capability.parent})
		a.mu.Unlock()
	}
	core.SortCodeModeCells(result)
	return result
}

// HasLiveCodeModeCells includes quarantined actual effects, not just running VMs.
func (e *Engine) HasLiveCodeModeCells(sessionID string) bool {
	if e == nil || e.codeModeSessions == nil {
		return false
	}
	s := e.codeModeSessions
	s.mu.Lock()
	defer s.mu.Unlock()
	o := s.sessions[sessionID]
	return o != nil && len(o.live) > 0
}

// HasAnyCodeModeCells protects a runtime that lends its engine to more than one session.
func (e *Engine) HasAnyCodeModeCells() bool {
	if e == nil || e.codeModeSessions == nil {
		return false
	}
	s := e.codeModeSessions
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, o := range s.sessions {
		if len(o.live) > 0 {
			return true
		}
	}
	return false
}

func (a *codeModeAsyncCell) reserveImages(bytes int) bool {
	if a.owner == nil {
		return true
	}
	o := a.owner
	o.imageMu.Lock()
	defer o.imageMu.Unlock()
	if o.imageBytes+bytes > codemode.SessionImageBytes {
		return false
	}
	o.imageBytes += bytes
	return true
}
func (a *codeModeAsyncCell) releaseImages(part core.ToolContentPart) {
	if a.owner != nil && part.ImageData != nil {
		o := a.owner
		o.imageMu.Lock()
		o.imageBytes -= len(part.ImageData.Base64) * 3 / 4
		o.imageMu.Unlock()
	}
}
func (a *codeModeAsyncCell) dropRetained() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.dropRetainedLocked()
}

func (a *codeModeAsyncCell) dropRetainedLocked() {
	for _, p := range a.parts {
		a.releaseImages(p.ToolContentPart)
	}
	a.parts = nil
	a.pendingBytes = 0
}
