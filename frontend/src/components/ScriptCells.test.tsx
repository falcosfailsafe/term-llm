import { act, fireEvent, render, screen, waitFor } from '@testing-library/preact';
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
it('shows per-session capacity, approval and terminal states with independent cancel and idle Stop', async () => {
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
      <ScriptCells sessionId="session" />
    </StoreContext.Provider>,
  );
  expect(await screen.findByText('Scripts (2/8)')).toBeVisible();
  expect(screen.getByText(/Needs approval/)).toBeVisible();
  expect(screen.getByText(/Output available/)).toBeVisible();
  expect(screen.getByText(/Completed/)).toBeVisible();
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
      activityCell({ cell_id: 's0002', elapsed_ms: -1 }),
    ],
    pending_approvals: [],
  });
  render(
    <StoreContext.Provider value={store}>
      <ScriptCells sessionId="session" />
    </StoreContext.Provider>,
  );
  const heading = await screen.findByRole('heading', { name: 'Check transfer' });
  expect(heading).toBeVisible();
  expect(heading.querySelector('bdi')).toHaveTextContent('Check transfer');
  expect(screen.getAllByRole('status').map((status) => status.textContent)).toEqual([
    expect.stringMatching(/ · 2m21s$/),
    expect.stringMatching(/^[^·]+$/),
  ]);
  expect(screen.getByRole('heading', { name: 's0002' })).toBeVisible();
  expect(screen.getAllByText('s3k9x')).toHaveLength(1);
  expect(screen.getAllByText('s0002')).toHaveLength(1);
  expect(
    screen.getByRole('button', { name: 'Cancel script Check transfer (s3k9x)' }),
  ).toBeEnabled();
  expect(screen.getByRole('button', { name: 'Cancel script s0002' })).toBeEnabled();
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
        <ScriptCells sessionId={id} />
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
