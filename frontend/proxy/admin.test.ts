import { afterEach, expect, it, vi } from 'vitest';
import { fireEvent, getByRole, getByText, waitFor } from '@testing-library/preact';
import { ProxyClient, type ProxyState } from '../src/api/proxy-client';
import { adminView } from './admin';
import { dateTime, type UIContext } from './dom';

afterEach(() => {
  document.body.replaceChildren();
});

function setup(mode: 'ui' | 'file', response: Response) {
  const fetcher = vi.fn<typeof fetch>().mockResolvedValue(response);
  const toast = vi.fn();
  const announce = vi.fn();
  const context: UIContext = {
    run: async (action) => {
      try {
        await action();
        return true;
      } catch (error) {
        announce((error as Error).message);
        return false;
      }
    },
    toast,
    announce,
    refresh: vi.fn(),
    navigate: vi.fn(),
    protectToken: vi.fn(),
  };
  const state = { mode, admin_keys: [], routes: [], pricing_fetched_at: before };
  const view = adminView(state as unknown as ProxyState, new ProxyClient(fetcher), context);
  document.body.append(view);
  fireEvent.click(getByRole(view, 'button', { name: 'Refresh prices' }));
  return { view, fetcher, toast, announce };
}
const before = '2026-12-21T17:56:07Z';
const after = '2026-12-22T04:30:00Z';

it.each(['ui', 'file'] as const)('refreshes model prices in %s mode', async (mode) => {
  const { view, fetcher, toast } = setup(mode, new Response(JSON.stringify({ fetched_at: after })));
  expect(getByText(view, `Last updated: ${dateTime(before)}`)).toBeTruthy();
  await waitFor(() => expect(getByText(view, `Last updated: ${dateTime(after)}`)).toBeTruthy());
  expect(fetcher).toHaveBeenCalledWith(
    '/_proxy/api/pricing/refresh',
    expect.objectContaining({ method: 'POST' }),
  );
  expect(toast).toHaveBeenCalledWith('Model prices refreshed.', 'success');
});

it('keeps the shown date and explains a failed price refresh', async () => {
  const { view, toast, announce } = setup('ui', new Response('{}', { status: 502 }));
  await waitFor(() =>
    expect(announce).toHaveBeenCalledWith(
      'Could not reach models.dev. Current prices are unchanged.',
    ),
  );
  expect(getByText(view, `Last updated: ${dateTime(before)}`)).toBeTruthy();
  expect(toast).not.toHaveBeenCalled();
});
