import { act, render, screen, waitFor, within } from '@testing-library/preact';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';
import { StoreContext } from '../app/context';
import { AppStore } from '../stores/app-store';
import type { StatsChild } from '../api/endpoints';
import type { ToolCall } from '../domain/types';
import { convertServerMessages } from '../domain/transcript';
import { subagentTargets, subagentTitles } from '../domain/subagent-targets';
import { Transcript } from './Transcript';

const ID_A = '20261219-164233-1a2b3c4df8ac9841';
const ID_B = '20261219-164240-9f9e8d7c6b5a4f3e';

function child(overrides: Partial<StatsChild>): StatsChild {
  return {
    session_id: ID_A,
    parent_session_id: 's1',
    attention: false,
    revision: 1,
    title: '@jarvis: task',
    state: 'active',
    input_tokens: 0,
    output_tokens: 0,
    cached_input_tokens: 0,
    cache_write_tokens: 0,
    tool_calls: 0,
    llm_turns: 0,
    ...overrides,
  };
}

function storeWith(tools: ToolCall[], children: StatsChild[]) {
  const store = new AppStore({
    prefix: '/ui',
    version: 'v1',
    sidebarCategories: ['all'],
    agentName: '',
    agentNames: ['jarvis'],
    title: '',
    locationSharing: true,
    worktrees: true,
    hub: null,
    vapidKey: '',
  });
  store.sessions.value = [
    {
      id: 's1',
      title: 'Test',
      name: '',
      mode: 'chat',
      origin: 'web',
      archived: false,
      pinned: false,
      created: 1,
      lastMessageAt: 1,
      messages: [{ id: 'g', role: 'tool-group', content: '', created: 1, tools }],
    },
  ];
  store.activeSessionId.value = 's1';
  store.draftActive.value = false;
  store.endpoints.diffComments = vi.fn(async () => ({ comments: [], transcript_rev: 0 }));
  store.childSessionStore.children.value = children;
  store.resolveAndSelectSession = vi.fn(async () => null);
  return store;
}

function mount(store: AppStore) {
  return render(
    <StoreContext.Provider value={store}>
      <Transcript />
    </StoreContext.Provider>,
  );
}

describe('subagent assignments', () => {
  it('labels a watch by its targets, resolving in-flight handles for this parent only', async () => {
    const wait: ToolCall = {
      id: 'wait',
      name: 'wait_agent',
      status: 'running',
      arguments: `{"agent_ids":["ak7m4","${ID_B}"],"mode":"watch"}`,
    };
    const store = storeWith(
      [wait, { id: 'other', name: 'shell', status: 'done' }],
      [
        child({ session_id: ID_A, handle: 'ak7m4', label: 'Review cancellation races' }),
        child({ session_id: ID_B, handle: 'ap9x2', label: 'Test wake delivery after restart' }),
        child({ session_id: 'foreign', parent_session_id: 'other', handle: 'ak7m4', label: 'X' }),
      ],
    );
    const { container } = mount(store);
    const card = container.querySelector('.tool-group-card') as HTMLElement;
    expect(card).not.toHaveTextContent('2 subagents');
    await userEvent.click(within(card).getByRole('button', { name: /2 tool calls/ }));
    const row = within(card).getByRole('button', { name: /^wait_agent/ });
    expect(row.querySelector('.tool-summary')).toHaveTextContent('2 subagents · Completion watch');
    expect(row).toHaveAttribute('aria-expanded', 'false');
    expect(
      within(card).queryByRole('button', { name: /^Open subagent: / }),
    ).not.toBeInTheDocument();
    for (const hidden of ['ak7m4', 'ap9x2', ID_A, ID_B, 'Review cancellation races']) {
      expect(card).not.toHaveTextContent(hidden);
    }
    await userEvent.click(row);
    const links = await within(card).findAllByRole('button', { name: /^Open subagent: / });
    expect(links.map((link) => link.textContent)).toEqual([
      'Review cancellation races',
      'Test wake delivery after restart',
    ]);
    expect(card.querySelector('.subagent-identity')).toHaveTextContent(ID_B);
    expect(card).not.toHaveTextContent('foreign');
    await userEvent.click(links[0]);
    expect(store.resolveAndSelectSession).toHaveBeenCalledWith(ID_A, false, { prepend: false });
    store.dispose();
  });

  it('keeps each historical call on its own point-in-time assignment after relabeling', () => {
    const messages = convertServerMessages([
      {
        id: 1,
        role: 'assistant',
        parts: [
          {
            type: 'function_call',
            call_id: 'steer',
            name: 'continue_agent',
            arguments: '{"agent_id":"ak7m4","instructions":"focus","label":"Old assignment"}',
          },
        ],
      },
      {
        id: 2,
        role: 'tool',
        parts: [
          {
            type: 'tool_result',
            name: 'continue_agent',
            call_id: 'steer',
            agent_session_ids: [ID_A],
            agent_targets: [
              {
                agent_id: ID_A,
                handle: 'ak7m4',
                label: 'Old assignment',
                intervention_disposition: 'queued',
              },
            ],
          },
        ],
      },
    ] as never);
    const tool = messages.flatMap((message) => message.tools || [])[0];
    const children = [child({ session_id: ID_A, label: 'New assignment', handle: 'ak7m4' })];
    expect(subagentTitles(subagentTargets(tool, children, 's1'))).toEqual(['Old assignment']);
    // Legacy history without a receipt label never borrows the current label.
    const legacy: ToolCall = { ...tool, agentTargets: undefined, status: 'done' };
    expect(subagentTargets(legacy, children, 's1')[0].label).toBe('');
  });

  it('heads spawn rows with the assignment and distinguishes repeated labels', async () => {
    const spawn = (id: string, label: string, sessionId: string): ToolCall => ({
      id,
      name: 'spawn_agent',
      status: 'done',
      arguments: JSON.stringify({ agent_name: 'jarvis', prompt: 'secret instructions', label }),
      subagent: { childSessionId: sessionId, agentName: 'jarvis', label, handle: 'ak7m4' },
    });
    const store = storeWith(
      [spawn('s-a', 'Eric', ID_A), spawn('s-b', 'Eric', ID_B)],
      [
        child({ session_id: ID_A, task_summary: 'Implement durable watches', model: 'sol-high' }),
        child({ session_id: ID_B, task_summary: 'Review cancellation races', model: 'sol-low' }),
      ],
    );
    const { container } = mount(store);
    expect(container).not.toHaveTextContent('Eric');
    expect(screen.queryByRole('button', { name: /^Open subagent/ })).toBeNull();
    await userEvent.click(screen.getByRole('button', { name: /2 tool calls/ }));
    const titles = [...container.querySelectorAll('.tool-summary')].map((n) => n.textContent);
    expect(titles).toEqual(['Eric · sol-high', 'Eric · sol-low']);
    // Each row's shortcut carries the same told-apart assignment as its summary.
    const links = screen.getAllByRole('button', { name: /^Open subagent/ });
    expect(links.map((link) => link.getAttribute('aria-label'))).toEqual([
      'Open subagent: Eric · sol-high',
      'Open subagent: Eric · sol-low',
    ]);
    expect(container.querySelector('.tool-progress')).toBeNull();
    expect(container).not.toHaveTextContent('secret instructions');
    expect(container).not.toHaveTextContent(ID_A);
    const tool = store.sessions.peek()[0].messages[0].tools!;
    const targets = tool.flatMap((t) =>
      subagentTargets(t, store.childSessionStore.children.peek(), 's1'),
    );
    expect(subagentTitles(targets)).toEqual(['Eric · sol-high', 'Eric · sol-low']);
    // Nothing distinguishes the repeats: an ordinal does, never a summary or ID.
    const same = targets.map((target) => ({ ...target, model: '' }));
    expect(subagentTitles(same)).toEqual(['Eric (1)', 'Eric (2)']);
    await userEvent.click(screen.getByRole('button', { name: /^spawn_agent.*Eric · sol-high/ }));
    expect(container.querySelector('.tool-progress')).toHaveTextContent('jarvis');
    expect(container.querySelector('.tool-progress')).not.toHaveTextContent('sol-high');
    const details = (await screen.findByText(ID_A)).closest('.subagent-identity') as HTMLElement;
    expect(details).toHaveTextContent(`ak7m4 · ${ID_A}`);
    expect(within(details).queryByRole('button')).toBeNull();
    expect(screen.getAllByRole('button', { name: /^Open subagent/ })).toEqual(links);
    expect(container).not.toHaveTextContent(ID_B);
    await userEvent.click(links[1]);
    expect(store.resolveAndSelectSession).toHaveBeenCalledWith(ID_B, false, { prepend: false });
    store.dispose();
  });

  it('links a saved cancel from its row and keeps its identity behind the standalone toggle', async () => {
    const [cancel] = convertServerMessages([
      {
        id: 1,
        role: 'assistant',
        parts: [{ type: 'function_call', call_id: 'c', name: 'cancel_agent', arguments: '{}' }],
      },
      {
        id: 2,
        role: 'tool',
        parts: [
          {
            type: 'tool_result',
            name: 'cancel_agent',
            call_id: 'c',
            agent_session_ids: [ID_A],
            agent_targets: [{ agent_id: ID_A, label: 'Stopped work' }],
          },
        ],
      },
    ] as never).flatMap((message) => message.tools || []);
    const store = storeWith([cancel], [child({ label: 'New work' })]);
    const { container } = mount(store);
    const row = screen.getByRole('button', { name: /^cancel_agent/ });
    expect(row.querySelector('.tool-summary')).toHaveTextContent('Stopped work');
    expect(row.querySelector('.tool-status')).toHaveAttribute('aria-label', 'Complete');
    expect(container).not.toHaveTextContent(ID_A);
    await userEvent.click(screen.getByRole('button', { name: 'Open subagent: Stopped work' }));
    expect(store.resolveAndSelectSession).toHaveBeenCalledWith(ID_A, false, { prepend: false });
    expect(row).toHaveAttribute('aria-expanded', 'false');
    await userEvent.click(row);
    expect(await screen.findByText(ID_A)).toBeVisible();
    expect(screen.getAllByRole('button', { name: /^Open subagent/ })).toHaveLength(1);
    store.dispose();
  });

  it('shows a safe standalone spawn summary before its child exists', async () => {
    const store = storeWith(
      [
        {
          id: 'pending',
          name: 'spawn_agent',
          status: 'running',
          arguments:
            '{"agent_name":"reviewer","prompt":"private prompt","label":"Audit the queue"}',
        },
      ],
      [],
    );
    const { container } = mount(store);
    const row = screen.getByRole('button', { name: /^spawn_agent/ });
    expect(row.querySelector('.tool-summary')).toHaveTextContent('Audit the queue');
    expect(row.querySelector('.tool-status')).toHaveAttribute('aria-label', 'Running');
    expect(row.querySelector('.tool-entry-icon')).not.toBeInTheDocument();
    expect(container).not.toHaveTextContent('private prompt');
    expect(container.querySelector('.tool-progress')).toBeNull();
    await userEvent.click(row);
    expect(container.querySelector('.tool-details .tool-progress')).toHaveTextContent('reviewer');
    expect(screen.queryByRole('button', { name: /^Open subagent/ })).not.toBeInTheDocument();
    expect(container.querySelector('.subagent-identity')).toBeNull();
    store.dispose();
  });

  it('renders hostile labels as plain text', async () => {
    const store = storeWith(
      [
        {
          id: 'spawn',
          name: 'spawn_agent',
          status: 'running',
          arguments: '{"agent_name":"jarvis","label":"<img src=x onerror=alert(1)> **bold**"}',
        },
      ],
      [child({ parent_spawn_call_id: 'spawn' })],
    );
    const { container } = mount(store);
    expect(container.querySelector('.tool-summary')).toHaveTextContent('<img src=x');
    expect(container.querySelector('.tool-summary b')).toBeNull();
    const link = screen.getByRole('button', { name: /^Open subagent: <img/ });
    expect(link).toHaveAttribute('title', link.getAttribute('aria-label'));
    expect(link.textContent).toBe('');
    expect(container.querySelector('img[src="x"]')).toBeNull();
    store.dispose();
  });
});

describe('subagent row shortcuts', () => {
  it('opens the child from a sibling of the row toggle, independently of disclosure', async () => {
    const label = 'Check transcript layout';
    const store = storeWith(
      [
        {
          id: 'spawn',
          name: 'spawn_agent',
          status: 'done',
          arguments: JSON.stringify({ agent_name: 'reviewer', prompt: 'private prompt', label }),
          subagent: { childSessionId: ID_A, agentName: 'reviewer', label, handle: 'ak7m4' },
        },
      ],
      [],
    );
    const { container } = mount(store);
    const row = screen.getByRole('button', { name: /^spawn_agent/ });
    const link = screen.getByRole('button', { name: `Open subagent: ${label}` });
    // A real sibling control beside the row's status, which stays in the toggle.
    expect(link).toHaveAttribute('title', `Open subagent: ${label}`);
    expect(link.querySelector('[data-icon="arrow-up-right"]')).not.toBeNull();
    expect(link.parentElement).toBe(row.parentElement);
    expect(row.contains(link)).toBe(false);
    expect(container.querySelector('button button')).toBeNull();
    expect(row.querySelector('.tool-status')).toHaveAttribute('aria-label', 'Complete');
    for (const hidden of [ID_A, 'ak7m4', 'private prompt']) {
      expect(container).not.toHaveTextContent(hidden);
    }

    await userEvent.click(link);
    expect(store.resolveAndSelectSession).toHaveBeenCalledOnce();
    expect(store.resolveAndSelectSession).toHaveBeenCalledWith(ID_A, false, { prepend: false });
    expect(row).toHaveAttribute('aria-expanded', 'false');

    // The rest of the row, status included, still discloses its details:
    // raw identity once, and no second action for the same child.
    await userEvent.click(row.querySelector('.tool-status')!);
    expect(row).toHaveAttribute('aria-expanded', 'true');
    const identity = (await screen.findByText(ID_A)).closest('.subagent-identity') as HTMLElement;
    expect(identity).toHaveTextContent(`ak7m4 · ${ID_A}`);
    expect(within(identity).queryByRole('button')).toBeNull();
    expect(screen.getAllByRole('button', { name: /^Open subagent/ })).toEqual([link]);
    expect(store.resolveAndSelectSession).toHaveBeenCalledOnce();

    // Keyboard: the shortcut is the next stop after the toggle and acts alone.
    row.focus();
    await userEvent.tab();
    expect(link).toHaveFocus();
    await userEvent.keyboard('{Enter}');
    expect(store.resolveAndSelectSession).toHaveBeenCalledTimes(2);
    expect(row).toHaveAttribute('aria-expanded', 'true');
    await userEvent.tab({ shift: true });
    expect(row).toHaveFocus();
    await userEvent.keyboard('{Enter}');
    expect(row).toHaveAttribute('aria-expanded', 'false');
    expect(container).not.toHaveTextContent(ID_A);
    expect(screen.getByRole('button', { name: /^Open subagent/ })).toBe(link);
    expect(store.resolveAndSelectSession).toHaveBeenCalledTimes(2);
    store.dispose();
  });

  it('links single-target waits, continues and cancels; multi-agent waits link in details', async () => {
    const ID_C = '20261219-164301-0a1b2c3d4e5f6a7b';
    const store = storeWith(
      [
        {
          id: 'wait-one',
          name: 'wait_agent',
          status: 'done',
          arguments: JSON.stringify({ agent_ids: [ID_A] }),
          agentTargets: [{ agentId: ID_A, label: 'Review' }],
        },
        {
          id: 'steer',
          name: 'continue_agent',
          status: 'done',
          arguments: JSON.stringify({ agent_id: ID_A, instructions: 'private steering' }),
          agentTargets: [{ agentId: ID_A, label: 'Review' }],
        },
        {
          id: 'stop',
          name: 'cancel_agent',
          status: 'done',
          arguments: JSON.stringify({ agent_id: ID_B }),
          agentTargets: [{ agentId: ID_B, label: 'Verify' }],
        },
        {
          // Only one of the two requested children has resolved so far.
          id: 'wait-partial',
          name: 'wait_agent',
          status: 'running',
          arguments: JSON.stringify({ agent_ids: ['ak7m4', ID_C] }),
        },
        {
          id: 'wait-many',
          name: 'wait_agent',
          status: 'done',
          arguments: JSON.stringify({ agent_ids: [ID_A, ID_B] }),
          agentTargets: [
            { agentId: ID_A, label: 'Eric' },
            { agentId: ID_B, label: 'Eric' },
          ],
        },
      ],
      [
        child({ session_id: ID_A, handle: 'ak7m4', label: 'Review', model: 'sol-high' }),
        child({ session_id: ID_B, handle: 'ap9x2', label: 'Verify', model: 'sol-low' }),
      ],
    );
    const { container } = mount(store);
    const card = container.querySelector('.tool-group-card') as HTMLElement;
    expect(within(card).getAllByRole('button')).toHaveLength(1);
    await userEvent.click(within(card).getByRole('button', { name: /5 tool calls/ }));
    const shortcut = (id: string) =>
      container.querySelector(`[data-tool-id="${id}"] .tool-row > .subagent-link`);
    expect(
      [...container.querySelectorAll('.tool-row > .subagent-link')].map((link) => [
        link.closest('[data-tool-id]')?.getAttribute('data-tool-id'),
        link.getAttribute('aria-label'),
      ]),
    ).toEqual([
      ['wait-one', 'Open subagent: Review'],
      ['steer', 'Open subagent: Review'],
      ['stop', 'Open subagent: Verify'],
    ]);
    expect(shortcut('wait-partial')).toBeNull();
    expect(shortcut('wait-many')).toBeNull();
    const summary = (id: string) =>
      container.querySelector(`[data-tool-id="${id}"] .tool-summary`)?.textContent;
    expect(summary('wait-one')).toBe('1 subagent');
    expect(summary('wait-partial')).toBe('2 subagents');
    expect(summary('wait-many')).toBe('2 subagents');
    for (const hidden of [ID_A, ID_B, 'ak7m4', 'ap9x2', 'private steering']) {
      expect(card).not.toHaveTextContent(hidden);
    }
    await userEvent.click(shortcut('stop') as HTMLElement);
    expect(store.resolveAndSelectSession).toHaveBeenLastCalledWith(ID_B, false, {
      prepend: false,
    });

    // Several requested children open individually, by told-apart name, from details.
    for (const id of ['wait-partial', 'wait-many'])
      await userEvent.click(
        within(container.querySelector(`[data-tool-id="${id}"]`) as HTMLElement).getByRole(
          'button',
          { name: /^wait_agent/ },
        ),
      );
    const detailLinks = async (id: string) => {
      const identity = await waitFor(() => {
        const node = container.querySelector(`[data-tool-id="${id}"] .subagent-identity`);
        expect(node).not.toBeNull();
        return node as HTMLElement;
      });
      return within(identity)
        .getAllByRole('button', { name: /^Open subagent/ })
        .map((link) => link.textContent);
    };
    expect(await detailLinks('wait-partial')).toEqual(['Review']);
    expect(await detailLinks('wait-many')).toEqual(['Eric · sol-high', 'Eric · sol-low']);
    const many = container.querySelector('[data-tool-id="wait-many"]') as HTMLElement;
    await userEvent.click(
      within(many).getByRole('button', { name: 'Open subagent: Eric · sol-low' }),
    );
    expect(store.resolveAndSelectSession).toHaveBeenLastCalledWith(ID_B, false, {
      prepend: false,
    });
    // The unresolved child has no action or identity until it resolves.
    expect(
      container.querySelector('[data-tool-id="wait-partial"] .subagent-identity'),
    ).not.toHaveTextContent(ID_C);
    store.dispose();
  });

  it('adds a single-target wait shortcut in flight once its own child resolves', async () => {
    const store = storeWith(
      [
        {
          id: 'wait',
          name: 'wait_agent',
          status: 'running',
          arguments: '{"agent_ids":["ak7m4"]}',
        },
      ],
      [],
    );
    const { container } = mount(store);
    const row = screen.getByRole('button', { name: /^wait_agent/ });
    expect(row.querySelector('.tool-summary')).toHaveTextContent('1 subagent');
    expect(screen.queryByRole('button', { name: /^Open subagent/ })).toBeNull();
    act(() => {
      store.childSessionStore.children.value = [
        child({ session_id: 'foreign', parent_session_id: 'other', handle: 'ak7m4', label: 'X' }),
      ];
    });
    expect(screen.queryByRole('button', { name: /^Open subagent/ })).toBeNull();
    act(() => {
      store.childSessionStore.children.value = [
        ...store.childSessionStore.children.peek(),
        child({ session_id: ID_A, handle: 'ak7m4', label: 'Review cancellation races' }),
      ];
    });
    const link = screen.getByRole('button', { name: 'Open subagent: Review cancellation races' });
    expect(screen.getByRole('button', { name: /^wait_agent/ })).toBe(row);
    await userEvent.click(link);
    expect(store.resolveAndSelectSession).toHaveBeenCalledWith(ID_A, false, { prepend: false });
    expect(row).toHaveAttribute('aria-expanded', 'false');
    expect(container).not.toHaveTextContent(/ak7m4|foreign/);
    store.dispose();
  });

  it('links a spawn nested in a script once the script is open', async () => {
    const store = storeWith(
      [
        {
          id: 'cell',
          name: 'spawn_script',
          status: 'done',
          arguments: JSON.stringify({ code: 'await tools.spawn_agent({})', label: 'Delegate' }),
        },
        {
          id: 'nested-spawn',
          name: 'spawn_agent',
          status: 'done',
          parentToolCallId: 'cell',
          subagent: { childSessionId: ID_A, agentName: 'reviewer', label: 'Nested review' },
        },
      ],
      [],
    );
    mount(store);
    expect(screen.queryByRole('button', { name: /^Open subagent/ })).toBeNull();
    await userEvent.click(screen.getByRole('button', { name: /^spawn_script/ }));
    const nested = screen.getByRole('button', { name: /^spawn_agent/ });
    const link = screen.getByRole('button', { name: 'Open subagent: Nested review' });
    expect(link.parentElement).toBe(nested.parentElement);
    await userEvent.click(link);
    expect(store.resolveAndSelectSession).toHaveBeenCalledWith(ID_A, false, { prepend: false });
    expect(nested).toHaveAttribute('aria-expanded', 'false');
    store.dispose();
  });
});
