import { act, fireEvent, render, screen, waitFor } from '@testing-library/preact';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { StoreContext } from '../app/context';
import type { AppConfig } from '../app/config';
import type { CompactionsDetails, ServeSessionActivity } from '../api/generated/types';
import { HISTORY_TOO_LARGE } from '../domain/compaction';
import type { Message, Session } from '../domain/types';
import { AppStore } from '../stores/app-store';
import { projectSnapshot } from '../stores/response-recovery';
import { CompactionDivider, LazyCompactionCard } from './CompactionDivider';
import { CompactionStatus, HistoryTooLarge } from './CompactionStatus';

const jumpTo = vi.hoisted(() => vi.fn());
vi.mock('../api/extension-transcript', () => ({ extensionTranscript: () => ({ jumpTo }) }));

const config: AppConfig = {
  prefix: '/ui',
  version: 'v1',
  sidebarCategories: ['all'],
  agentName: '',
  agentNames: [],
  title: '',
  locationSharing: true,
  worktrees: true,
  hub: null,
  vapidKey: '',
};

const stores: AppStore[] = [];
afterEach(() => {
  while (stores.length) stores.pop()!.dispose();
  jumpTo.mockReset();
});

const createStore = () => {
  const store = new AppStore(config);
  stores.push(store);
  store.sessions.value = [
    {
      id: 's1',
      title: 'Chat',
      name: '',
      mode: 'chat',
      origin: 'web',
      archived: false,
      pinned: false,
      created: 1,
      lastMessageAt: 1,
      messages: [{ id: 'u1', role: 'user', content: 'Question', created: 500 }],
    } satisfies Session,
  ];
  store.activeSessionId.value = 's1';
  store.draftActive.value = false;
  return store;
};

const boundary = (overrides: Partial<Message> = {}): Message => ({
  id: 'c1',
  role: 'compaction',
  content: 'Context compacted',
  created: 1,
  serverSeq: 344,
  ...overrides,
});

const open = async (store: AppStore, message: Message) => {
  await LazyCompactionCard.preload();
  const view = render(
    <StoreContext.Provider value={store}>
      <CompactionDivider message={message} />
    </StoreContext.Provider>,
  );
  const toggle = view.container.querySelector<HTMLButtonElement>('.compaction-toggle')!;
  await act(async () => {
    fireEvent.click(toggle);
  });
  return { ...view, toggle };
};

const turn = (id: number, text: string, whole = 0, shortened = 0, left_out = 0) => ({
  message_id: id,
  text,
  bytes: 100,
  kept_bytes: whole * 10,
  whole,
  shortened,
  left_out,
});

describe('condensed history', () => {
  const message = boundary({
    compaction: { kind: 'condensed', before_tokens: 1_294_182, after_tokens: 350_269 },
  });

  it('shows the sizes, then what each turn kept, and jumps to a turn', async () => {
    const store = createStore();
    const details: CompactionsDetails = {
      raw: '[Context Compaction]\nnote',
      turns: [
        turn(1, 'one', 0, 0, 4),
        turn(2, 'two', 0, 0, 3),
        turn(3, 'three', 0, 0, 2),
        turn(4, 'four', 0, 0, 1),
        turn(5, 'five', 2, 1),
      ],
    };
    store.endpoints.sessionCompaction = vi.fn(async () => details);
    jumpTo.mockResolvedValue({ ok: true, mode: 'mounted' });
    const { toggle } = await open(store, message);

    expect(toggle).toHaveTextContent('Older messages condensed 1.29M to 350K tokens');
    expect(toggle).toHaveAttribute('aria-expanded', 'true');
    expect(store.endpoints.sessionCompaction).toHaveBeenCalledExactlyOnceWith(
      's1',
      344,
      expect.anything(),
    );
    expect(await screen.findByRole('button', { name: 'five: 2 whole, 1 shortened' })).toBeVisible();
    // Newest first, three older turns until asked for the rest.
    const rows = () =>
      [...document.querySelectorAll('.compaction-row-text')].map((row) => row.textContent);
    expect(rows()).toEqual(['five', 'four', 'three', 'two']);
    fireEvent.click(screen.getByRole('button', { name: 'Show 1 more' }));
    expect(rows()).toEqual(['five', 'four', 'three', 'two', 'one']);

    await act(async () => {
      fireEvent.click(document.querySelectorAll('.compaction-row')[1]);
    });
    expect(jumpTo).toHaveBeenCalledExactlyOnceWith(4, { sessionId: 's1' });

    expect(document.querySelector('.compaction-received')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'See what Claude received' }));
    expect(document.querySelector('.compaction-received')).toHaveTextContent('note');
  });

  it('keeps turns in order and maps only those with tool output', async () => {
    const store = createStore();
    store.endpoints.sessionCompaction = vi.fn(async () => ({
      raw: 'raw',
      turns: [
        turn(1, 'one', 0, 0, 1),
        turn(2, 'two', 1),
        { ...turn(3, 'three'), bytes: 0 },
        turn(4, 'four', 0, 0, 1),
      ],
    }));
    await open(store, message);
    await screen.findByText('Recent turns');
    const groups = [...document.querySelectorAll('.compaction-group')].map((group) =>
      [...group.querySelectorAll('h3, .compaction-row-text')].map((node) => node.textContent),
    );
    expect(groups).toEqual([
      ['Recent turns', 'four', 'three', 'two'],
      ['Older turns', 'one'],
    ]);
    expect(
      [...document.querySelectorAll('.compaction-map button')].map((bar) =>
        bar.getAttribute('title'),
      ),
    ).toEqual(['one', 'two', 'four']);
  });

  it('offers a retry when the details do not load', async () => {
    const store = createStore();
    store.endpoints.sessionCompaction = vi
      .fn()
      .mockRejectedValueOnce(new Error('offline'))
      .mockResolvedValue({ raw: 'raw', turns: [turn(5, 'five', 1)] });
    await open(store, message);
    await act(async () => {
      fireEvent.click(await screen.findByRole('button', { name: 'Retry' }));
    });
    expect(await screen.findByRole('button', { name: 'five: 1 whole' })).toBeVisible();
    expect(screen.queryByText('Couldn’t load the details')).toBeNull();
  });
});

describe('summarized conversation', () => {
  const rawContent = `[Context Compaction]
<SUMMARY_AND_NEXT_ACTIONS>
## Objective
- Current objective: Ship it

## Current State
- Half done

## Next Actions
1. Exact next action: run the tests
</SUMMARY_AND_NEXT_ACTIONS>`;
  const message = boundary({
    rawContent,
    compaction: {
      kind: 'summary',
      model: 'gpt-6.3-astra',
      input_tokens: 245_569,
      output_tokens: 2_560,
    },
  });

  it('shows the goal and next steps from the saved row, and links the kept steps', async () => {
    const store = createStore();
    store.endpoints.sessionCompaction = vi.fn(async () => ({
      raw: rawContent,
      kept: { steps: 8, messages: 8, message_id: 90, prompt_id: 80 },
    }));
    jumpTo
      .mockResolvedValueOnce({ ok: false, mode: 'not_found' })
      .mockResolvedValueOnce({ ok: true, mode: 'window' });
    const { toggle } = await open(store, message);

    expect(toggle).toHaveTextContent(/^Conversation summarized$/);
    await waitFor(() => expect(screen.getByText('Ship it')).toBeVisible());
    expect(screen.getByText('run the tests')).toBeVisible();
    expect(screen.queryByText('Half done')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'Current state' }));
    await waitFor(() => expect(screen.getByText('Half done')).toBeVisible());
    expect(screen.getByText('gpt-6.3-astra, 246K tokens in, 2.6K out')).toBeVisible();

    // The steps may be outside the loaded transcript; their prompt always opens.
    await act(async () => {
      fireEvent.click(screen.getByRole('button', { name: /^Last 8 steps/ }));
    });
    expect(jumpTo.mock.calls.map(([id]) => id)).toEqual([90, 80]);
  });

  it('still shows the saved summary when the details fail to load', async () => {
    const store = createStore();
    store.endpoints.sessionCompaction = vi.fn(async () => {
      throw new Error('offline');
    });
    await open(store, message);
    await waitFor(() => expect(screen.getByText('Ship it')).toBeVisible());
    expect(screen.getByRole('button', { name: 'Retry' })).toBeVisible();
  });
});

describe('failed compaction', () => {
  const failed = (overrides: Partial<ServeSessionActivity> = {}): ServeSessionActivity => ({
    id: 'a1',
    revision: 2,
    kind: 'compaction',
    status: 'failed',
    started_at: 1_000,
    error: 'rate limited',
    ...overrides,
  });
  const show = (activity: ServeSessionActivity) => {
    const store = createStore();
    store.sessionStore.activity.observe('s1', activity);
    render(
      <StoreContext.Provider value={store}>
        <CompactionStatus />
      </StoreContext.Provider>,
    );
    return store;
  };

  it('retries a failed /compact until the server dismisses it', async () => {
    const store = show(failed());
    const compact = vi.spyOn(store.selectionStore, 'compactSession').mockResolvedValue();
    expect(screen.getByRole('alert')).toHaveTextContent('Summary failed');
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
    expect(compact).toHaveBeenCalledOnce();

    // Message times come from another clock, so they must not hide it.
    await act(async () => {
      store.sessionStore.update('s1', (entry) => ({
        ...entry,
        messages: entry.messages.map((message) => ({ ...message, created: 2_000 })),
      }));
    });
    expect(screen.getByText('Summary failed')).toBeVisible();

    await act(async () => {
      store.sessionStore.activity.observe('s1', undefined);
    });
    expect(screen.queryByText('Summary failed')).toBeNull();
  });

  it('stays quiet when a run failed to compact on its own', () => {
    show(failed({ automatic: true }));
    expect(screen.queryByText('Summary failed')).toBeNull();
  });

  it('recognizes a recovered run whose conversation no longer fits', () => {
    const { next } = projectSnapshot(
      {
        status: 'failed',
        recovery: {
          messages: [
            { id: 'e1', role: 'error', content: 'Too long', error_type: HISTORY_TOO_LARGE },
          ],
        },
      },
      's1',
      'r1',
      undefined,
      config,
    );
    expect(next.messages).toEqual([
      expect.objectContaining({ role: 'error', errorType: HISTORY_TOO_LARGE }),
    ]);
  });

  it('offers a new chat when the conversation no longer fits', () => {
    const store = createStore();
    const newChat = vi.spyOn(store, 'newChat').mockImplementation(() => {});
    render(
      <StoreContext.Provider value={store}>
        <HistoryTooLarge message={boundary({ role: 'error', content: 'Prompt is too long' })} />
      </StoreContext.Provider>,
    );
    expect(screen.getByRole('alert')).toHaveTextContent('Still too large to send');
    fireEvent.click(screen.getByRole('button', { name: 'New chat' }));
    expect(newChat).toHaveBeenCalledOnce();
  });
});
