import { useStore } from '../app/context';
import type { Message } from '../domain/types';
import { Icon } from './Icon';

function Failure({
  title,
  detail,
  action,
  onAction,
}: {
  title: string;
  detail?: string;
  action: string;
  onAction: () => void;
}) {
  return (
    <>
      <div class="compaction-line compaction-failed" role="alert">
        <span class="compaction-status" title={detail}>
          <Icon name="compact" class="compaction-icon" />
          {title}
        </span>
      </div>
      <button type="button" class="compaction-action" onClick={onAction}>
        {action}
      </button>
    </>
  );
}

/** A response that ended because its conversation no longer fits the model. */
export function HistoryTooLarge({ message }: { message: Message }) {
  const store = useStore();
  return (
    <article
      class="message compaction-boundary"
      data-message-id={message.id}
      data-durable-id={message.durableRowId}
    >
      <Failure
        title="Still too large to send"
        detail={message.content}
        action="New chat"
        onAction={() => store.newChat()}
      />
    </article>
  );
}

/** The active session's compaction while it runs, or after /compact failed. */
export function CompactionStatus() {
  const store = useStore();
  if (store.runEngine.compacting.value)
    return (
      <div class="message compaction-boundary compaction-running" role="status" aria-live="polite">
        <div class="compaction-line">
          <span class="compaction-status">
            <Icon name="compact" class="compaction-icon" />
            <b>Summarizing conversation…</b>
          </span>
        </div>
      </div>
    );
  const session = store.activeSession.value;
  if (!session) return null;
  const activity = store.sessionStore.activity.snapshots.value[session.id];
  // A run carries on after its own compaction fails, and the next one dismisses this.
  if (activity?.status !== 'failed' || activity.automatic || store.runEngine.runActive.value)
    return null;
  return (
    <div class="message compaction-boundary">
      <Failure
        title="Summary failed"
        detail={activity.error}
        action="Try again"
        onAction={() => void store.selectionStore.compactSession()}
      />
    </div>
  );
}
