import { useEffect, useLayoutEffect, useMemo, useRef, useState } from 'preact/hooks';
import type { ScriptCell } from '../api/endpoints';
import { useStore } from '../app/context';
import { scriptCellRecord, scriptElapsed } from '../domain/code-mode';
import { displayLabel } from '../domain/display-label';
import type { Message } from '../domain/types';
import type { AppStore } from '../stores/app-store';
import { listFrom } from '../stores/store-utils';
import { CodeModeScript } from './CodeModeScript';
import { Icon } from './Icon';
import { scriptCellState } from './ScriptCells';
import { OrderedToolOutput } from './Transcript';

const pageTurns = 9;
const pageLimit = 8;

interface CellRef {
  cellId: string;
  spawnCallId: string;
  startedAt: number;
}

/**
 * Read earlier turns without installing them in the transcript. The page whose
 * first turn began before the cell started is the last that can hold its spawn.
 */
async function earlierMessages(
  store: AppStore,
  sessionId: string,
  anchors: number[],
  { cellId, spawnCallId, startedAt }: CellRef,
  signal: AbortSignal,
): Promise<Message[]> {
  let messages: Message[] = [];
  for (let end = anchors.length, page = 0; end > 0 && page < pageLimit; page++) {
    const start = Math.max(0, end - pageTurns);
    const bodies = await store.endpoints.transcriptBodies(
      sessionId,
      anchors.slice(start, end),
      signal,
    );
    const rows = listFrom(bodies, 'messages', 'items');
    const prefix = store.sessionStore.sessionFrom({ id: sessionId, messages: rows }).messages;
    messages = [...prefix, ...messages];
    if (scriptCellRecord(messages, cellId, spawnCallId).spawn) break;
    if ((prefix[0]?.created ?? Infinity) <= startedAt) break;
    end = start;
  }
  return messages;
}

/** Shows what the transcript recorded for one cell; it never waits on or drains the cell. */
export function ActivityScriptDetailView({
  scope,
  cell,
  onBack,
}: {
  scope: string;
  cell: ScriptCell;
  onBack: () => void;
}) {
  const store = useStore();
  const back = useRef<HTMLButtonElement>(null);
  useLayoutEffect(() => back.current?.focus(), []);
  const { cell_id: cellId, spawn_tool_call_id: spawnCallId = '', started_at: startedAt } = cell;
  const session = store.activeSession.value;
  const owned = session?.id === scope;
  const visible = store.visibleMessages.value;
  const loaded = useMemo(
    () => scriptCellRecord(owned ? visible : [], cellId, spawnCallId),
    [owned, visible, cellId, spawnCallId],
  );
  const anchors = owned && !loaded.spawn ? session.olderTranscriptAnchors : undefined;
  const [earlier, setEarlier] = useState<Message[] | 'failed' | null>(null);
  useEffect(() => {
    if (!anchors?.length) return;
    const request = new AbortController();
    setEarlier(null);
    void earlierMessages(store, scope, anchors, { cellId, spawnCallId, startedAt }, request.signal)
      .then((messages) => {
        if (!request.signal.aborted) setEarlier(messages);
      })
      .catch(() => {
        if (!request.signal.aborted) setEarlier('failed');
      });
    return () => request.abort(new DOMException('Script detail closed or replaced', 'AbortError'));
  }, [store, scope, anchors, cellId, spawnCallId, startedAt]);
  const record = useMemo(() => {
    if (!anchors?.length || !Array.isArray(earlier)) return loaded;
    // The transcript may have installed some of the same turns meanwhile.
    const installed = new Set(visible.map((message) => message.durableRowId));
    const older = earlier.filter(
      (message) => message.durableRowId === undefined || !installed.has(message.durableRowId),
    );
    return scriptCellRecord([...older, ...visible], cellId, spawnCallId);
  }, [anchors, earlier, loaded, visible, cellId, spawnCallId]);
  const label = displayLabel(cell.label);
  const elapsed = scriptElapsed(cell.elapsed_ms);
  const outputNotes = record.output.length
    ? [cell.has_more_output && 'More output pending.', record.truncated && 'Output truncated.']
    : [
        record.spawn &&
          (cell.has_more_output ? 'Output pending.' : cell.live ? 'No output yet.' : 'No output.'),
      ];
  const notes = outputNotes.filter(Boolean).join(' ');
  return (
    <div class="activity-detail script-detail">
      <button ref={back} type="button" class="activity-back" onClick={onBack}>
        <Icon name="chevron-left" />
        Back to activity
      </button>
      <h3>
        <bdi>{label || cellId}</bdi>
      </h3>
      <p class="activity-detail-meta">
        {[scriptCellState(cell).label, label && cellId, elapsed].filter(Boolean).join(' · ')}
      </p>
      {anchors?.length && !earlier ? (
        <p class="activity-notice" role="status">
          Loading script…
        </p>
      ) : (
        <>
          {record.source ? (
            <section class="script-source" aria-label="Source">
              <CodeModeScript raw={record.spawn?.arguments || ''} />
            </section>
          ) : (
            <p class="activity-notice" role="status">
              {earlier === 'failed' ? 'Couldn’t load the source.' : 'Source unavailable.'}
            </p>
          )}
          {(record.output.length > 0 || notes) && (
            <section aria-label="Output">
              <h4>Output</h4>
              {record.output.length > 0 && (
                <OrderedToolOutput
                  tool={{
                    id: `${cellId}:output`,
                    name: 'spawn_script',
                    status: 'done',
                    contentParts: record.output,
                  }}
                />
              )}
              {notes && <p class="activity-notice">{notes}</p>}
            </section>
          )}
          {record.error && (
            <section aria-label="Error">
              <h4>Error</h4>
              <pre class="activity-output">{record.error}</pre>
            </section>
          )}
        </>
      )}
    </div>
  );
}
