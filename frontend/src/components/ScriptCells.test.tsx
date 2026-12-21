import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/preact';
import { afterEach, expect, it, vi } from 'vitest';
import { StoreContext } from '../app/context';
import { AppStore } from '../stores/app-store';
import { deferred, testConfig } from '../stores/store-test-fixtures';
import type { ScriptCellsResponse } from '../api/endpoints';
import { activityCell, activitySnapshot } from '../test/activity-fixtures';
import { activeExecutionCount } from '../domain/session-activity-summary';
import { ScriptCells } from './ScriptCells';

let store: AppStore;
afterEach(() => {
  store?.dispose();
  vi.restoreAllMocks();
});
it('shows active and done counts, with independent cancel, stop-all, and approval controls', async () => {
  store = new AppStore(testConfig);
  const snapshot: ScriptCellsResponse = {
    cells: [
      {
        cell_id: 'cm_first',
        status: 'awaiting_approval',
        live: true,
        started_at: 1,
        elapsed_ms: 2000,
        has_more_output: false,
        unsettled_calls: 0,
      },
      {
        cell_id: 'cm_second',
        status: 'running',
        live: true,
        started_at: 1,
        elapsed_ms: 2000,
        has_more_output: true,
        unsettled_calls: 1,
      },
      {
        cell_id: 'cm_done',
        status: 'completed',
        live: false,
        started_at: 1,
        elapsed_ms: 1000,
        has_more_output: false,
        unsettled_calls: 0,
      },
    ],
    pending_approvals: [
      {
        approval_id: 'appr_one',
        cell_id: 'cm_first',
        title: 'Read Access Request',
        path: '/private',
        options: [{ index: 0, label: 'Allow once', description: 'One read' }],
      },
    ],
  };
  store.endpoints.scriptCells = vi.fn(async () => snapshot);
  store.endpoints.cancelScripts = vi.fn(async () => ({}));
  store.endpoints.approval = vi.fn(async () => ({}));
  store.childSessionStore.refreshActivity = vi.fn(async () => {});
  render(
    <StoreContext.Provider value={store}>
      <ScriptCells sessionId="session" onOpen={vi.fn()} />
    </StoreContext.Provider>,
  );
  expect(
    await screen.findByRole('heading', { name: /^Scripts,\s*2 active · 1 done$/ }),
  ).toBeVisible();
  expect(screen.getByText('Needs approval')).toBeVisible();
  expect(screen.getByText('Output available to wait_script · 1 unsettled call')).toBeVisible();
  expect(screen.getByText('Completed')).toBeVisible();
  expect(screen.getByText('/private')).toBeVisible();
  expect(screen.queryByRole('button', { name: 'Cancel script cm_done' })).toBeNull();
  fireEvent.click(screen.getByRole('button', { name: 'Cancel script cm_second' }));
  await waitFor(() =>
    expect(store.endpoints.cancelScripts).toHaveBeenCalledWith('session', 'cm_second'),
  );
  await waitFor(() =>
    expect(screen.getByRole('button', { name: 'Stop all scripts' })).not.toBeDisabled(),
  );
  fireEvent.click(screen.getByRole('button', { name: 'Stop all scripts' }));
  await waitFor(() => expect(store.endpoints.cancelScripts).toHaveBeenCalledWith('session'));
  await waitFor(() =>
    expect(screen.getByRole('button', { name: 'Allow once' })).not.toBeDisabled(),
  );
  fireEvent.click(screen.getByRole('button', { name: 'Allow once' }));
  await waitFor(() =>
    expect(store.endpoints.approval).toHaveBeenCalledWith(
      'session',
      { approval_id: 'appr_one', choice: 0 },
      'appr_one_0',
    ),
  );
  expect(activeExecutionCount(activitySnapshot({ agents: [], cells: snapshot.cells || [] }))).toBe(
    0,
  );
});

it('heads cells with the label or the ID and gives each cancel button its own name', async () => {
  store = new AppStore(testConfig);
  vi.spyOn(store.endpoints, 'scriptCells').mockResolvedValue({
    cells: [
      activityCell({
        cell_id: 's3k9x',
        label: 'Check \u202Etrans\u2066fer\u2069',
        elapsed_ms: 140_606,
      }),
      activityCell({ cell_id: 's0001', label: 'Check transfer', elapsed_ms: -1 }),
      activityCell({ cell_id: 's0002', elapsed_ms: 240 }),
    ],
    pending_approvals: [],
  });
  render(
    <StoreContext.Provider value={store}>
      <ScriptCells sessionId="session" onOpen={vi.fn()} />
    </StoreContext.Provider>,
  );
  const [heading, sameLabel] = await screen.findAllByRole('heading', { name: 'Check transfer' });
  expect(heading.querySelector('bdi')).toHaveTextContent('Check transfer');
  const row = within(heading.closest('.activity-row') as HTMLElement);
  expect(row.getByRole('status')).toHaveTextContent('Running · s3k9x');
  expect(row.getByText('2m21s')).toHaveClass('activity-duration');
  expect(row.getByRole('status')).not.toHaveTextContent('2m21s');
  const fallback = screen.getByRole('heading', { name: 's0002' });
  expect(fallback).toBeVisible();
  expect(sameLabel.closest('.activity-row')?.querySelector('.activity-duration')).toBeNull();
  expect(fallback.closest('.activity-row')?.querySelector('.activity-duration')).toBeNull();
  expect(screen.queryByText('0s')).toBeNull();
  expect(screen.getAllByText('s3k9x')).toHaveLength(1);
  expect(screen.getAllByText('s0002')).toHaveLength(1);
  expect(
    screen.getByRole('button', { name: 'Cancel script Check transfer (s3k9x)' }),
  ).toBeEnabled();
  expect(
    screen.getByRole('button', { name: 'Cancel script Check transfer (s0001)' }),
  ).toBeEnabled();
  expect(screen.getByRole('button', { name: 'Cancel script s0002' })).toBeEnabled();
});

it('shows done-only counts and one stopped status, but keeps meaningful failure codes', async () => {
  store = new AppStore(testConfig);
  vi.spyOn(store.endpoints, 'scriptCells').mockResolvedValue({
    cells: [
      activityCell({
        cell_id: 's3k9x',
        status: 'cancelled',
        error_code: 'cancelled',
        live: false,
        elapsed_ms: 4000,
      }),
      activityCell({ cell_id: 's0002', status: 'failed', error_code: 'memory_limit', live: false }),
    ],
    pending_approvals: [],
  });
  render(
    <StoreContext.Provider value={store}>
      <ScriptCells sessionId="session" onOpen={vi.fn()} />
    </StoreContext.Provider>,
  );
  expect(await screen.findByRole('heading', { name: /^Scripts,\s*2 done$/ })).toBeVisible();
  const panel = screen.getByRole('region', { name: 'Scripts' });
  const stopped = screen.getByRole('heading', { name: 's3k9x' }).closest('.activity-row')!;
  expect(stopped.querySelector('.activity-state')).toHaveAttribute('data-icon', 'stopped');
  expect(within(panel).getAllByText('Stopped')).toHaveLength(1);
  expect(within(panel).getByText('4s')).toHaveClass('activity-duration');
  expect(within(panel).queryByText(/cancelled|0 active|\/8/)).toBeNull();
  expect(within(panel).getByText('memory_limit')).toBeVisible();
  // Finished scripts can still be opened, but offer no lifecycle controls.
  const buttons = within(panel).getAllByRole('button');
  expect(buttons.map((button) => button.getAttribute('aria-label'))).toEqual([
    'Open script s3k9x',
    'Open script s0002',
  ]);
});

it('opens a script from its whole row while Cancel stays an independent sibling', async () => {
  store = new AppStore(testConfig);
  const live = activityCell({ cell_id: 's3k9x', label: 'Check transfer' });
  const done = activityCell({ cell_id: 's0002', status: 'completed', live: false });
  vi.spyOn(store.endpoints, 'scriptCells').mockResolvedValue({
    cells: [live, done],
    pending_approvals: [],
  });
  const cancel = vi.spyOn(store.endpoints, 'cancelScripts').mockResolvedValue({});
  vi.spyOn(store.childSessionStore, 'refreshActivity').mockResolvedValue();
  const onOpen = vi.fn();
  const openerRef = vi.fn();
  const { container } = render(
    <StoreContext.Provider value={store}>
      <ScriptCells sessionId="session" onOpen={onOpen} openerRef={openerRef} />
    </StoreContext.Provider>,
  );
  const opener = await screen.findByRole('button', { name: 'Open script Check transfer (s3k9x)' });
  const row = screen.getByRole('heading', { name: 'Check transfer' }).closest('.activity-row')!;
  expect(opener.parentElement).toBe(row);
  expect(row.querySelector('.activity-chevron')).toHaveAttribute('aria-hidden', 'true');
  expect(container.querySelector('button button')).toBeNull();
  expect(openerRef).toHaveBeenCalledWith('s3k9x', opener);
  fireEvent.click(opener);
  expect(onOpen).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ cell_id: 's3k9x' }));
  fireEvent.click(screen.getByRole('button', { name: 'Cancel script Check transfer (s3k9x)' }));
  await waitFor(() => expect(cancel).toHaveBeenCalledWith('session', 's3k9x'));
  fireEvent.click(screen.getByRole('button', { name: 'Open script s0002' }));
  expect(onOpen).toHaveBeenLastCalledWith(expect.objectContaining({ cell_id: 's0002' }));
  expect(onOpen).toHaveBeenCalledTimes(2);
});

it('explains a full roster without fractions and keeps quarantined outcome warnings', async () => {
  store = new AppStore(testConfig);
  vi.spyOn(store.endpoints, 'scriptCells').mockResolvedValue({
    cells: [
      activityCell({
        cell_id: 'quarantine',
        status: 'quarantined',
        error_code: 'cancelled',
        unsettled_calls: 2,
      }),
      ...Array.from({ length: 7 }, (_, i) => activityCell({ cell_id: `live${i}` })),
    ],
    pending_approvals: [],
  });
  render(
    <StoreContext.Provider value={store}>
      <ScriptCells sessionId="session" onOpen={vi.fn()} />
    </StoreContext.Provider>,
  );
  expect(
    await screen.findByRole('heading', { name: /^Scripts,\s*8 active · limit reached$/ }),
  ).toBeVisible();
  expect(screen.getByText('Stopped')).toBeVisible();
  expect(
    screen.getByText('External call still running (outcome unknown) · 2 unsettled calls'),
  ).toBeVisible();
  expect(screen.queryByText(/cancelled|0 done|\/8/)).toBeNull();
  expect(screen.getByRole('button', { name: 'Cancel script quarantine' })).toBeEnabled();
});

it('keeps roster controls after refresh errors and clears action errors on a successful poll', async () => {
  store = new AppStore(testConfig);
  vi.useFakeTimers();
  const cell = activityCell({ cell_id: 's3k9x', label: 'Check transfer' });
  vi.spyOn(store.endpoints, 'scriptCells')
    .mockRejectedValueOnce(new Error('refresh failed'))
    .mockResolvedValue({
      cells: [{ ...cell, status: 'cancelled', live: false }],
      pending_approvals: [],
    });
  vi.spyOn(store.endpoints, 'cancelScripts').mockRejectedValue(new Error('request failed'));
  const { unmount } = render(
    <StoreContext.Provider value={store}>
      <ScriptCells sessionId="session" roster={[cell]} onOpen={vi.fn()} />
    </StoreContext.Provider>,
  );
  try {
    await act(async () => {});
    expect(screen.getByRole('alert')).toHaveTextContent('Could not refresh scripts.');
    const cancel = screen.getByRole('button', { name: 'Cancel script Check transfer (s3k9x)' });
    expect(cancel).toBeEnabled();
    await act(async () => {
      fireEvent.click(cancel);
    });
    expect(screen.getByRole('alert')).toHaveTextContent('The request could not be confirmed.');
    await act(async () => {
      await vi.advanceTimersByTimeAsync(1500);
    });
    expect(screen.queryByRole('alert')).toBeNull();
    expect(screen.getByText('Stopped')).toBeVisible();
    expect(screen.queryByRole('button', { name: 'Stop all scripts' })).toBeNull();
  } finally {
    unmount();
    vi.useRealTimers();
  }
});

it.each([false, true])(
  'ignores A’s late cancel refresh in B even when the cell ID matches (reject: %s)',
  async (reject) => {
    store = new AppStore(testConfig);
    store.childSessionStore.activitySessionId.value = 'A';
    const pending = deferred<ScriptCellsResponse>();
    const snapshot = (label: string): ScriptCellsResponse => ({
      cells: [activityCell({ cell_id: 's3k9x', label })],
      pending_approvals: [],
    });
    const getCells = vi
      .spyOn(store.endpoints, 'scriptCells')
      .mockResolvedValueOnce(snapshot('Session A'))
      .mockImplementationOnce(() => pending.promise)
      .mockResolvedValue(snapshot('Session B'));
    const cancel = vi.spyOn(store.endpoints, 'cancelScripts').mockResolvedValue({});
    const refresh = vi.spyOn(store.childSessionStore, 'refreshActivity').mockResolvedValue();
    const view = (id: string) => (
      <StoreContext.Provider value={store}>
        <ScriptCells sessionId={id} onOpen={vi.fn()} />
      </StoreContext.Provider>
    );
    const { rerender } = render(view('A'));
    const buttonA = await screen.findByRole('button', { name: 'Cancel script Session A (s3k9x)' });
    fireEvent.click(buttonA);
    expect(buttonA).toBeDisabled();
    await waitFor(() => expect(getCells).toHaveBeenCalledTimes(2));
    expect(cancel).toHaveBeenCalledWith('A', 's3k9x');
    store.childSessionStore.activitySessionId.value = 'B';
    rerender(view('B'));
    const buttonB = await screen.findByRole('button', { name: 'Cancel script Session B (s3k9x)' });
    expect(buttonB).toBeEnabled();
    await act(async () => {
      if (reject) pending.reject(new Error('stale refresh'));
      else pending.resolve(snapshot('Late Session A'));
    });
    expect(screen.getByRole('heading', { name: 'Session B' })).toBeVisible();
    expect(screen.queryByText(/Session A/)).toBeNull();
    expect(screen.queryByRole('alert')).toBeNull();
    expect(refresh).not.toHaveBeenCalled();
  },
);
