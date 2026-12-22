import { useId, useState } from 'preact/hooks';
import { compactionTitle, compactionTokens } from '../domain/compaction';
import type { Message } from '../domain/types';
import { Icon } from './Icon';
import { lazyComponent } from './lazyComponent';

// One chunk, so the startup script carries a single loader for all of it.
const panels = () => import('./CompactionPanels');
const Unavailable = () => <div role="alert">Couldn’t load this. Reload the page to retry.</div>;

export const LazyCompactionCard = lazyComponent(() =>
  panels().then(
    (module) => module.CompactionCard,
    () => Unavailable,
  ),
);
export const LazyCompactionStatus = lazyComponent(() =>
  panels().then(
    (module) => module.CompactionStatus,
    () => Unavailable,
  ),
);
export const LazyHistoryTooLarge = lazyComponent(() =>
  panels().then(
    (module) => module.HistoryTooLarge,
    () => Unavailable,
  ),
);

/** Where older messages were replaced for the model. Opens to show with what. */
export function CompactionDivider({ message }: { message: Message }) {
  const [open, setOpen] = useState(false);
  const [opened, setOpened] = useState(false);
  const id = useId();
  const info = message.compaction;
  return (
    <article
      class="message compaction-boundary"
      data-message-id={message.id}
      data-durable-id={message.durableRowId}
    >
      <div class="compaction-line">
        <button
          type="button"
          class="compaction-toggle"
          aria-expanded={open}
          aria-controls={opened ? id : undefined}
          onClick={() => {
            setOpened(true);
            setOpen(!open);
          }}
        >
          <Icon name="compact" class="compaction-icon" />
          <span>
            <b>{compactionTitle(info)}</b>
            {info?.before_tokens && info.after_tokens ? (
              <>
                {' '}
                <span class="compaction-size">
                  <span class="compaction-before">{compactionTokens(info.before_tokens)} to </span>
                  {compactionTokens(info.after_tokens)} tokens
                </span>
              </>
            ) : null}
          </span>
          <Icon name="chevron-down" class="compaction-chevron" />
        </button>
      </div>
      {opened && (
        <div id={id} hidden={!open}>
          <LazyCompactionCard message={message} />
        </div>
      )}
    </article>
  );
}
