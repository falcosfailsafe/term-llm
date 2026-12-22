import '../styles/features/compaction-card.css';
import { useEffect, useMemo, useState } from 'preact/hooks';
import { extensionTranscript } from '../api/extension-transcript';
import type {
  CompactionsDetails,
  CompactionsKept,
  CompactionsTurn,
  CoreCompactionInfo,
} from '../api/generated/types';
import { useStore } from '../app/context';
import { compactionTokens } from '../domain/compaction';
import { parseCompactionSummary } from '../domain/compaction-summary';
import { compactionSummaryDisplayText } from '../domain/transcript';
import type { Message } from '../domain/types';
import { Icon } from './Icon';
import { Markdown } from './Markdown';

const OLDER_SHOWN = 3;

/** Goes to the first of these messages that can be shown. */
type Jump = (...ids: (number | undefined)[]) => void;

function turnCounts(turn: CompactionsTurn): string {
  return (
    [
      turn.whole && `${turn.whole} whole`,
      turn.shortened && `${turn.shortened} shortened`,
      turn.left_out && `${turn.left_out} left out`,
    ]
      .filter(Boolean)
      .join(', ') || 'no tool results'
  );
}

function CondensedTurns({ turns, jump }: { turns: CompactionsTurn[]; jump: Jump }) {
  const [all, setAll] = useState(false);
  const [lit, setLit] = useState<CompactionsTurn | null>(null);
  // Recent starts at the oldest turn whose tool output is still there.
  const oldestKept = turns.findIndex((turn) => turn.whole + turn.shortened > 0);
  const split = oldestKept < 0 ? turns.length : oldestKept;
  const recent = turns.slice(split).reverse();
  const older = turns.slice(0, split).reverse();
  const mapped = turns.filter((turn) => turn.bytes > 0);
  const total = turns.reduce((sum, turn) => sum + turn.bytes, 0);
  const link = (turn: CompactionsTurn) => ({
    onMouseEnter: () => setLit(turn),
    onMouseLeave: () => setLit(null),
    onFocus: () => setLit(turn),
    onBlur: () => setLit(null),
    onClick: () => jump(turn.message_id),
  });
  const rows = (group: CompactionsTurn[]) =>
    group.map((turn) => (
      <button
        type="button"
        key={turn.message_id}
        class={`compaction-row ${lit === turn ? 'lit' : ''}`}
        title="Show in chat"
        {...link(turn)}
      >
        <span class="compaction-row-text">{turn.text}</span>
        <span class="compaction-row-note">{turnCounts(turn)}</span>
      </button>
    ));
  return (
    <>
      {total > 0 && (
        <div class="compaction-overview">
          <div class={`compaction-map ${mapped.length > 50 ? 'dense' : ''}`}>
            {mapped.map((turn) => (
              <button
                type="button"
                tabIndex={-1} // The rows below do the same.
                key={turn.message_id}
                class={lit === turn ? 'lit' : ''}
                style={{ flexGrow: turn.bytes / total }}
                title={turn.text}
                aria-label={`${turn.text}: ${turnCounts(turn)}`}
                {...link(turn)}
              >
                {turn.kept_bytes > 0 && (
                  <i style={{ height: `${Math.max(8, (100 * turn.kept_bytes) / turn.bytes)}%` }} />
                )}
              </button>
            ))}
          </div>
          <div class="compaction-key">
            <span class="kept">Tool output Claude has</span>
            <span>Left out or shortened</span>
            <span class="order">Oldest to newest</span>
          </div>
        </div>
      )}
      {recent.length > 0 && (
        <div class="compaction-group">
          <h3>Recent turns</h3>
          {rows(recent)}
        </div>
      )}
      {older.length > 0 && (
        <div class="compaction-group">
          <h3>Older turns</h3>
          {rows(all ? older : older.slice(0, OLDER_SHOWN))}
          {!all && older.length > OLDER_SHOWN && (
            <button type="button" class="compaction-more" onClick={() => setAll(true)}>
              Show {older.length - OLDER_SHOWN} more
            </button>
          )}
        </div>
      )}
    </>
  );
}

function SummarySection({ title, body }: { title: string; body: string }) {
  const [open, setOpen] = useState(false);
  return (
    <>
      <button
        type="button"
        class="compaction-section"
        aria-expanded={open}
        onClick={() => setOpen(!open)}
      >
        <Icon name="chevron-right" class="compaction-chevron" />
        {title}
      </button>
      {open && <Markdown value={body} className="markdown-body compaction-section-body" />}
    </>
  );
}

function SummaryText({ text }: { text: string }) {
  const summary = useMemo(() => parseCompactionSummary(text), [text]);
  if (!summary)
    return (
      <div class="compaction-lead">
        <Markdown value={text} className="markdown-body" />
      </div>
    );
  return (
    <>
      <div class="compaction-lead">
        {summary.goal && (
          <div>
            <h3>Goal</h3>
            <Markdown value={summary.goal} className="markdown-body" />
          </div>
        )}
        {summary.next && (
          <div>
            <h3>Next</h3>
            <Markdown value={summary.next} className="markdown-body" />
          </div>
        )}
      </div>
      {summary.sections.length > 0 && (
        <div class="compaction-group">
          {summary.sections.map((section) => (
            <SummarySection key={section.title} {...section} />
          ))}
        </div>
      )}
    </>
  );
}

function KeptSteps({ kept, jump }: { kept: CompactionsKept; jump: Jump }) {
  const count = kept.steps || kept.messages;
  const unit = kept.steps ? 'step' : 'message';
  return (
    <div class="compaction-group">
      <button
        type="button"
        class="compaction-row"
        title={kept.message_id ? 'Show in chat' : undefined}
        disabled={!kept.message_id}
        onClick={() => jump(kept.message_id, kept.prompt_id)}
      >
        <span class="compaction-row-text">
          {count === 1 ? `Last ${unit}` : `Last ${count} ${unit}s`}
        </span>
        <span class="compaction-row-note">kept word for word</span>
      </button>
    </div>
  );
}

function usageText(info?: CoreCompactionInfo): string {
  return [
    info?.model,
    info?.input_tokens && `${compactionTokens(info.input_tokens)} tokens in`,
    info?.output_tokens && `${compactionTokens(info.output_tokens)} out`,
  ]
    .filter(Boolean)
    .join(', ');
}

/** What the model received in place of the messages above a compaction. */
export function CompactionCard({ message }: { message: Message }) {
  const store = useStore();
  const [details, setDetails] = useState<CompactionsDetails | null>(null);
  const [failed, setFailed] = useState(false);
  const [attempt, setAttempt] = useState(0);
  const [showRaw, setShowRaw] = useState(false);
  const sessionId = store.activeSession.peek()?.id || '';
  const sequence = Number(message.compactionSeq ?? message.serverSeq ?? -1);
  useEffect(() => {
    if (!sessionId || !(sequence >= 0)) {
      setFailed(true);
      return;
    }
    const controller = new AbortController();
    setFailed(false);
    store.endpoints
      .sessionCompaction(sessionId, sequence, controller.signal)
      .then(setDetails)
      .catch(() => {
        if (!controller.signal.aborted) setFailed(true);
      });
    return () => controller.abort();
  }, [store, sessionId, sequence, attempt]);

  const jump: Jump = (...ids) => {
    void (async () => {
      const transcript = extensionTranscript(store);
      for (const id of ids) {
        if (!id) continue;
        const { ok, mode } = await transcript.jumpTo(id, { sessionId });
        if (ok || mode === 'aborted' || mode === 'stale') return;
      }
      store.toast('That message is no longer available.', 'error');
    })().catch((error: unknown) => store.toast(error, 'error'));
  };

  const info = message.compaction;
  const condensed = info?.kind === 'condensed';
  const raw = details?.raw || message.rawContent || '';
  const usage = condensed ? '' : usageText(info);
  return (
    <section class="compaction-card" aria-label={condensed ? 'What was condensed' : 'Summary'}>
      {condensed
        ? details?.turns && <CondensedTurns turns={details.turns} jump={jump} />
        : raw && <SummaryText text={compactionSummaryDisplayText(raw)} />}
      {details?.kept && <KeptSteps kept={details.kept} jump={jump} />}
      {!details && (condensed || !raw || failed) && (
        <div class="compaction-load" role="status">
          {failed ? 'Couldn’t load the details' : 'Loading…'}
          {failed && sequence >= 0 && (
            <button type="button" class="compaction-more" onClick={() => setAttempt(attempt + 1)}>
              Retry
            </button>
          )}
        </div>
      )}
      {raw && (
        <div class="compaction-foot">
          <button type="button" aria-expanded={showRaw} onClick={() => setShowRaw(!showRaw)}>
            <Icon name="text-search" class="compaction-icon" />
            {showRaw ? 'Hide' : 'See'} what {condensed ? 'Claude' : 'the model'} received
          </button>
          {usage && <span class="compaction-usage">{usage}</span>}
        </div>
      )}
      {raw && showRaw && (
        <pre class="compaction-received" tabIndex={0}>
          {raw}
        </pre>
      )}
    </section>
  );
}
