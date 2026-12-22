import { fireEvent, render, screen } from '@testing-library/preact';
import { expect, it, vi } from 'vitest';
import { StoreContext } from '../app/context';
import { AppStore } from '../stores/app-store';
import { testConfig, testSession } from '../stores/store-test-fixtures';
import { Composer } from './Composer';
import { Transcript } from './Transcript';

vi.mock('./UnconfirmedSends', () => {
  throw new TypeError('Failed to fetch dynamically imported module');
});

it('discards an unconfirmed send while the server cannot serve the recovery chunk', async () => {
  const store = new AppStore(testConfig);
  store.sessions.value = [testSession()];
  store.activeSessionId.value = 's1';
  store.draftActive.value = false;
  store.startupDone.value = true;
  store.runEngine.trackIntent('s1', {
    id: 'pending-one',
    clientMessageId: 'client-one',
    content: 'posted while down',
    created: Date.now(),
    state: 'unconfirmed',
  });
  const view = render(
    <StoreContext.Provider value={store}>
      <Transcript />
      <Composer />
    </StoreContext.Provider>,
  );
  try {
    expect(screen.getByText('posted while down')).toBeInTheDocument();
    fireEvent.click(await screen.findByRole('button', { name: 'Discard message' }));
    expect(screen.queryByText('posted while down')).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Discard message' })).not.toBeInTheDocument();
    expect(store.pendingIntents.value).toEqual({});
  } finally {
    view.unmount();
    store.dispose();
  }
});
