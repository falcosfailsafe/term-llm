import { useLayoutEffect, useRef, useState } from 'preact/hooks';
import { useStore } from '../app/context';
import type { ScriptCell, ScriptCellsResponse } from '../api/endpoints';
import { scriptElapsed } from '../domain/code-mode';
import { displayLabel } from '../domain/display-label';
import { statePresentation } from '../domain/session-activity';

/** Session-scoped controls stay usable after the response ends or on reconnect. */
export function ScriptCells({ sessionId, roster }: { sessionId: string; roster?: ScriptCell[] }) {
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
  return (
    <section class="script-cells" aria-label="Scripts">
      <header class="script-cells-heading">
        <h3>Scripts ({live}/8)</h3>
        {live > 0 && (
          <button
            type="button"
            class="btn"
            disabled={busy}
            onClick={() => void act(() => store.endpoints.cancelScripts(sessionId))}
          >
            Stop all scripts
          </button>
        )}
      </header>
      {error && <p role="alert">{error}</p>}
      {cells.map((cell) => {
        const label = displayLabel(cell.label);
        const elapsed = scriptElapsed(cell.elapsed_ms);
        return (
          <div class="script-cell" key={cell.cell_id}>
            <div class="script-cell-heading">
              <div class="script-cell-identity">
                <h4>{label ? <bdi>{label}</bdi> : cell.cell_id}</h4>
                {label && <code>{cell.cell_id}</code>}
              </div>
              {cell.live && (
                <button
                  type="button"
                  class="btn"
                  disabled={busy}
                  aria-label={`Cancel script ${label ? `${label} (${cell.cell_id})` : cell.cell_id}`}
                  onClick={() =>
                    void act(() => store.endpoints.cancelScripts(sessionId, cell.cell_id))
                  }
                >
                  Cancel
                </button>
              )}
            </div>
            <p role="status">
              {cell.status === 'quarantined'
                ? 'Stopped — external call still running (outcome unknown)'
                : statePresentation(cell.status, cell.live).label}
              {elapsed && ` · ${elapsed}`}
              {cell.has_more_output ? ' · Output available to wait_script' : ''}
              {cell.unsettled_calls > 0 ? ` · ${cell.unsettled_calls} unsettled calls` : ''}
              {cell.error_code ? ` · ${cell.error_code}` : ''}
            </p>
            {(snapshot?.pending_approvals || [])
              .filter((prompt) => prompt.cell_id === cell.cell_id)
              .map((prompt) => (
                <div class="script-approval" key={prompt.approval_id}>
                  <strong>{prompt.title}</strong>
                  <pre>{prompt.path}</pre>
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
              ))}
          </div>
        );
      })}
    </section>
  );
}
