import { useLayoutEffect, useRef, useState } from 'preact/hooks';
import { useStore } from '../app/context';
import type { ScriptCell, ScriptCellsResponse } from '../api/endpoints';
import { scriptElapsed } from '../domain/code-mode';
import { displayLabel } from '../domain/display-label';
import { statePresentation } from '../domain/session-activity';
import { activityCount, ActivitySectionTitle, ActivityStateIcon } from './ActivityRowParts';
import { Icon } from './Icon';

const scriptLimit = 8;

/** A quarantined cell has stopped, although an external call may still be settling. */
export function scriptCellState(cell: ScriptCell) {
  return statePresentation(cell.status === 'quarantined' ? 'stopped' : cell.status, cell.live);
}

/** Session-scoped controls stay usable after the response ends or on reconnect. */
export function ScriptCells({
  sessionId,
  roster,
  onOpen,
  openerRef,
}: {
  sessionId: string;
  roster?: ScriptCell[];
  /** Opens the cell's source and output; Cancel and approvals stay separate controls. */
  onOpen: (cell: ScriptCell) => void;
  openerRef?: (cellId: string, element: HTMLButtonElement | null) => void;
}) {
  const store = useStore();
  const [snapshot, setSnapshot] = useState<ScriptCellsResponse | null>(null);
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const scope = useRef<{ action: number; busy: boolean } | null>(null);
  useLayoutEffect(() => {
    const current = { action: 0, busy: false };
    scope.current = current;
    let pending = false;
    setSnapshot(null);
    setError('');
    setBusy(false);
    const refresh = async () => {
      if (pending || current.busy || document.visibilityState === 'hidden') return;
      const action = current.action;
      const applies = () => scope.current === current && current.action === action;
      pending = true;
      try {
        const result = await store.endpoints.scriptCells(sessionId);
        if (applies()) {
          setSnapshot(result);
          setError('');
        }
      } catch {
        if (applies()) setError('Could not refresh scripts. Status may be out of date.');
      } finally {
        pending = false;
      }
    };
    void refresh();
    const timer = window.setInterval(() => void refresh(), 1500);
    return () => {
      scope.current = null;
      window.clearInterval(timer);
    };
  }, [store, sessionId]);
  const act = async (action: () => Promise<unknown>) => {
    const current = scope.current;
    if (!current || current.busy) return;
    current.action++;
    current.busy = true;
    setBusy(true);
    try {
      await action();
      if (scope.current !== current) return;
      const updated = await store.endpoints.scriptCells(sessionId);
      if (scope.current !== current) return;
      setSnapshot(updated);
      if (store.childSessionStore.activitySessionId.peek() === sessionId)
        await store.childSessionStore.refreshActivity(true);
      if (scope.current === current) setError('');
    } catch {
      if (scope.current === current)
        setError('The request could not be confirmed. Refresh before retrying.');
    } finally {
      if (scope.current === current) {
        current.busy = false;
        setBusy(false);
      }
    }
  };
  const cells = snapshot ? snapshot.cells || [] : roster || [];
  const live = cells.filter((cell) => cell.live).length;
  if (!cells.length && !error) return null;
  const count = activityCount(live, cells.length - live);
  return (
    <section class="script-cells" aria-label="Scripts">
      <div class="script-cells-heading">
        <ActivitySectionTitle
          title="Scripts"
          count={live >= scriptLimit ? `${count} · limit reached` : count}
          countHint={`Up to ${scriptLimit} live scripts per session, including scripts with external calls still settling.`}
        />
        {live > 0 && (
          <button
            type="button"
            class="script-action"
            aria-label="Stop all scripts"
            disabled={busy}
            onClick={() => void act(() => store.endpoints.cancelScripts(sessionId))}
          >
            Stop all
          </button>
        )}
      </div>
      {error && (
        <p class="activity-notice" role="alert">
          {error}
        </p>
      )}
      {cells.map((cell) => {
        const label = displayLabel(cell.label);
        const name = label ? `${label} (${cell.cell_id})` : cell.cell_id;
        const elapsed = scriptElapsed(cell.elapsed_ms);
        const quarantined = cell.status === 'quarantined';
        const state = scriptCellState(cell);
        const notes = [
          quarantined && 'External call still running (outcome unknown)',
          cell.error_code === 'cancelled' && state.label === 'Stopped' ? '' : cell.error_code,
          cell.has_more_output && 'Output available to wait_script',
          cell.unsettled_calls > 0 &&
            `${cell.unsettled_calls} unsettled ${cell.unsettled_calls === 1 ? 'call' : 'calls'}`,
        ]
          .filter(Boolean)
          .join(' · ');
        return (
          <div class="script-cell" key={cell.cell_id}>
            <div class="activity-row script-cell-row">
              <ActivityStateIcon state={state} decorative />
              <div class="activity-copy">
                <h4 class="activity-label">
                  <bdi>{label || cell.cell_id}</bdi>
                </h4>
                <span class="activity-meta script-cell-meta" role="status">
                  {state.label}
                  {label && (
                    <>
                      {' '}
                      <span class="script-cell-id">
                        · <code title={cell.cell_id}>{cell.cell_id}</code>
                      </span>
                    </>
                  )}
                </span>
              </div>
              {/* The opener spans the row beneath its sibling Cancel, so buttons never nest. */}
              <button
                type="button"
                class="script-cell-open"
                aria-label={`Open script ${name}`}
                ref={(element) => openerRef?.(cell.cell_id, element)}
                onClick={() => onOpen(cell)}
              />
              {cell.live && (
                <button
                  type="button"
                  class="script-action"
                  disabled={busy}
                  aria-label={`Cancel script ${name}`}
                  onClick={() =>
                    void act(() => store.endpoints.cancelScripts(sessionId, cell.cell_id))
                  }
                >
                  Cancel
                </button>
              )}
              {(elapsed || cell.live) && (
                <span class="activity-time">
                  {elapsed && (
                    <>
                      <span class="visually-hidden">Elapsed: </span>
                      <span class="activity-duration">{elapsed}</span>
                    </>
                  )}
                </span>
              )}
              <span class="activity-chevron" aria-hidden="true">
                <Icon name="chevron-right" />
              </span>
            </div>
            {notes && (
              <p class="script-cell-notes" role="status">
                {notes}
              </p>
            )}
            {snapshot?.pending_approvals
              ?.filter((prompt) => prompt.cell_id === cell.cell_id)
              .map((prompt) => (
                <div class="script-approval" key={prompt.approval_id}>
                  <strong>{prompt.title}</strong>
                  <pre>{prompt.path}</pre>
                  <div class="script-approval-actions">
                    {prompt.options.map((option) => (
                      <button
                        type="button"
                        class="btn"
                        disabled={busy}
                        key={option.index}
                        title={option.description}
                        onClick={() =>
                          void act(() =>
                            store.endpoints.approval(
                              sessionId,
                              { approval_id: prompt.approval_id, choice: option.index },
                              `${prompt.approval_id}_${option.index}`,
                            ),
                          )
                        }
                      >
                        {option.label}
                      </button>
                    ))}
                  </div>
                </div>
              ))}
          </div>
        );
      })}
    </section>
  );
}
