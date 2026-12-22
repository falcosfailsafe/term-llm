import { afterEach, expect, it, vi } from 'vitest';
import {
  fireEvent,
  getByLabelText,
  getByRole,
  queryByLabelText,
  waitFor,
} from '@testing-library/preact';
import {
  ProxyClient,
  type ProxyAdminRoute,
  type ProxyPreset,
  type ProxyState,
} from '../src/api/proxy-client';
import type { UIContext } from './dom';
import { openProvider } from './provider-test-helpers';
import { routesView } from './routes';

const auth = { header: 'Authorization', prefix: 'Bearer ' };
const preset: ProxyPreset = {
  family: 'embeddings',
  id: 'openai-embeddings',
  label: 'OpenAI-compatible embeddings',
  upstream: '',
  auth,
  allow: ['POST =/embeddings'],
  named_embedding: true,
};
const route: ProxyAdminRoute = {
  serves: ['embed: tei'],
  profile: 'openai-embeddings',
  provider: 'tei',
  name: 'tei',
  local_prefix: '/tei/',
  upstream: 'srv://_tei._tcp.example.test/v1',
  enabled: true,
  allow_insecure_http: false,
  caller_auth: auth,
  set_headers: {},
  allow: ['POST =/embeddings'],
};

function setup(overrides: Partial<ProxyState> = {}) {
  const api = new ProxyClient(vi.fn());
  const create = vi.spyOn(api, 'createProvider').mockResolvedValue({ revision: 8 });
  const update = vi.spyOn(api, 'updateProviderConfig').mockResolvedValue({ revision: 8 });
  const rename = vi.spyOn(api, 'renameProvider').mockResolvedValue({ revision: 8 });
  const context: UIContext = {
    run: async (action) => {
      await action();
      return true;
    },
    toast: vi.fn(),
    announce: vi.fn(),
    refresh: vi.fn(),
    protectToken: vi.fn(),
    navigate: vi.fn(),
  };
  const state: ProxyState = {
    defaults: null,
    providers: [],
    auth: 'bearer',
    mode: 'ui',
    revision: 7,
    routes: [],
    secrets: [],
    callers: [],
    admin_keys: [],
    csrf: 'csrf-token',
    presets: [preset],
    ...overrides,
  };
  const root = routesView(state, api, context);
  document.body.append(root);
  return { root, create, update, rename, context };
}

afterEach(() => {
  document.body.replaceChildren();
  vi.restoreAllMocks();
});

it('creates a named embeddings provider with its model and no required key', async () => {
  const { root, create } = setup();
  fireEvent.click(getByRole(root, 'button', { name: 'Add provider' }));
  fireEvent.click(getByRole(root, 'button', { name: preset.label }));
  const name = getByLabelText(root, 'Provider name');
  expect(name).not.toHaveAttribute('readonly');
  expect(getByLabelText(root, 'Embedding model')).toBeRequired();
  fireEvent.input(name, { target: { value: 'tei' } });
  fireEvent.input(getByLabelText(root, 'Upstream base URL'), {
    target: { value: route.upstream },
  });
  fireEvent.input(getByLabelText(root, 'Embedding model'), { target: { value: ' qwen3 ' } });
  fireEvent.click(getByRole(root, 'button', { name: 'Create provider' }));
  await waitFor(() =>
    expect(create).toHaveBeenCalledWith(7, {
      name: 'tei',
      label: preset.label,
      preset: preset.id,
      model: 'qwen3',
      routes: [{ name: 'tei', profile: preset.id, upstream: route.upstream }],
    }),
  );
});

it('edits the advertised model in Settings', async () => {
  const { root, update } = setup({
    routes: [route],
    providers: [
      {
        id: 'tei',
        label: preset.label,
        family: 'embeddings',
        status: 'grey',
        reason: '',
        routes: ['tei'],
        config: { model: 'old' },
      },
    ],
  });
  const detail = openProvider(root, 'tei');
  fireEvent.click(getByRole(detail, 'tab', { name: 'Settings' }));
  const model = getByLabelText(detail, 'Embedding model');
  expect(model).toHaveValue('old');
  fireEvent.input(model, { target: { value: 'org/new: "v2"' } });
  fireEvent.click(getByRole(detail, 'button', { name: 'Save model' }));
  await waitFor(() =>
    expect(update).toHaveBeenCalledWith(7, 'tei', 'model: "org/new: \\"v2\\""\n'),
  );
});

it('renames the provider in Settings and keeps it selected', async () => {
  const { root, rename, context } = setup({
    routes: [route],
    providers: [
      {
        id: 'tei',
        label: preset.label,
        family: 'embeddings',
        status: 'grey',
        reason: '',
        routes: ['tei'],
      },
    ],
  });
  const detail = openProvider(root, 'tei');
  fireEvent.click(getByRole(detail, 'tab', { name: 'Settings' }));
  const name = getByLabelText(detail, 'Rename provider');
  expect(name).toHaveValue('tei');
  fireEvent.input(name, { target: { value: 'cdck-embedding' } });
  fireEvent.click(getByRole(detail, 'button', { name: 'Rename' }));
  await waitFor(() => expect(context.refresh).toHaveBeenCalledWith('route:cdck-embedding'));
  expect(rename).toHaveBeenCalledWith(7, 'tei', 'cdck-embedding');
});

it('does not offer to rename a provider with a built-in name', () => {
  const { root } = setup({
    routes: [{ ...route, name: 'jina', provider: 'jina', profile: 'jina' }],
    providers: [
      {
        id: 'jina',
        label: 'Jina',
        family: 'embeddings',
        status: 'grey',
        reason: '',
        routes: ['jina'],
      },
    ],
  });
  const detail = openProvider(root, 'jina');
  fireEvent.click(getByRole(detail, 'tab', { name: 'Settings' }));
  expect(getByLabelText(detail, 'Provider label')).toBeVisible();
  expect(queryByLabelText(detail, 'Rename provider')).toBeNull();
});
