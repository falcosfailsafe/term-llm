import type { ProxyClient, ProxySecret, ProxyState } from '../src/api/proxy-client';
import { button, card, confirmAction, el, input, type UIContext } from './dom';
import { exchangeIcon } from './exchange-icons';
import { FILTER_THRESHOLD } from './provider-list';
import { secretForm, secretFormat } from './security';

let menuSequence = 0;

interface SecretRow {
  node: HTMLLIElement;
  /** Shows or hides the row's own controls while its replace form is open. */
  setEditing: (form?: HTMLFormElement) => void;
  matches: (query: string) => boolean;
}

function kindBadge(text: string, title: string): HTMLElement {
  const node = el('span', text);
  node.className = 'secret-kind';
  node.title = title;
  return node;
}

function codeList(names: string[]): HTMLElement | string {
  if (!names.length) return 'None detected';
  const list = el('div', ...names.map((name) => el('code', name)));
  list.className = 'secret-field-list';
  return list;
}

function tableRow(key: string, name: HTMLElement, uses: HTMLElement, actions: HTMLElement) {
  name.className = 'secret-name';
  uses.className = 'secret-uses';
  uses.setAttribute('role', 'group');
  uses.setAttribute('aria-label', 'Used by');
  actions.className = 'secret-row-actions';
  const line = el('div', name, uses, actions);
  line.className = 'secret-line';
  const row = el('li', line);
  row.className = 'secret-row';
  row.dataset.focus = key;
  return row;
}

function table(rows: HTMLElement[]): HTMLElement {
  const head = el('div', el('span', 'Name'), el('span', 'Used by'));
  head.className = 'secret-line secret-table-head';
  // Each row names its own cells, so the visual column labels are decorative.
  head.setAttribute('aria-hidden', 'true');
  const node = el('div', head, el('ul', ...rows));
  node.className = 'secret-table';
  return node;
}

/** A small disclosure anchored to its trigger; closes on Escape or an outside press. */
function moreMenu(label: string, items: HTMLElement[]) {
  const panel = el('div', ...items);
  panel.className = 'defaults-popover secret-menu';
  panel.id = `secret-menu-${++menuSequence}`;
  panel.setAttribute('role', 'group');
  panel.setAttribute('aria-label', label);
  panel.tabIndex = -1;
  panel.hidden = true;
  const trigger = button('', () => (panel.hidden ? open() : close()));
  trigger.className = 'secret-more';
  trigger.setAttribute('aria-label', label);
  trigger.setAttribute('aria-expanded', 'false');
  trigger.setAttribute('aria-controls', panel.id);
  trigger.append(exchangeIcon('more'));

  function onPointerDown(event: PointerEvent) {
    const target = event.target as Node;
    if (!trigger.contains(target) && !panel.contains(target)) close(false);
  }
  function open() {
    panel.hidden = false;
    trigger.setAttribute('aria-expanded', 'true');
    document.addEventListener('pointerdown', onPointerDown);
    panel.focus();
  }
  function close(returnFocus = true) {
    if (panel.hidden) return;
    panel.hidden = true;
    trigger.setAttribute('aria-expanded', 'false');
    document.removeEventListener('pointerdown', onPointerDown);
    if (returnFocus) trigger.focus();
  }
  function onKeyDown(event: KeyboardEvent) {
    if (event.key === 'Escape') close();
  }
  trigger.addEventListener('keydown', onKeyDown);
  panel.addEventListener('keydown', onKeyDown);
  return { trigger, panel, close };
}

function secretRow(
  secret: ProxySecret,
  api: ProxyClient,
  context: UIContext,
  onReplace: () => void,
): SecretRow {
  const format = secretFormat(secret);
  const routes = secret.routes ?? [];
  const exchanges = secret.exchanges ?? [];
  const users = [...routes, ...exchanges];
  const stored = secret.source === 'stored';

  const heading = el('h2', secret.name);
  heading.tabIndex = -1;
  const name = el('div', heading);
  if (format === 'json') {
    name.append(
      kindBadge('JSON', secret.key_fields?.length ? 'JSON signing key' : 'JSON credential'),
    );
  } else if (format === 'pem') {
    name.append(kindBadge('PEM', 'PEM signing key'));
  }
  if (!stored) name.append(kindBadge('File', 'Loaded from a file on the server'));

  function useLink(user: string, kind: 'route' | 'exchange') {
    const link = button(user, () =>
      context.navigate(kind === 'route' ? 'Routes' : 'Exchanges', `${kind}:${user}`),
    );
    link.className = 'secret-use';
    link.title = `Open ${kind} ${user}`;
    link.setAttribute('aria-label', link.title);
    return link;
  }
  const uses = el(
    'div',
    ...routes.map((route) => useLink(route, 'route')),
    ...exchanges.map((exchange) => useLink(exchange, 'exchange')),
  );
  if (!users.length) {
    const unused = el('span', 'Unused');
    unused.className = 'secret-unused';
    uses.append(unused);
  }

  const rowActions = el('div');
  const row = tableRow(`secret:${secret.name}`, name, uses, rowActions);

  if (stored) {
    const replace = button('Replace', onReplace);
    replace.setAttribute('aria-label', `Replace ${secret.name}`);
    rowActions.append(replace);
  } else {
    const readOnly = el('span', 'Read-only');
    readOnly.className = 'secret-read-only';
    readOnly.title = 'Change this secret’s file on the server to rotate it.';
    rowActions.append(readOnly);
  }

  const items: HTMLElement[] = [];
  if (format === 'json') {
    const facts = el(
      'dl',
      el('dt', 'Signing key fields'),
      el('dd', codeList(secret.key_fields ?? [])),
      el('dt', 'Claimable public fields'),
      el('dd', codeList(secret.public_fields ?? [])),
    );
    facts.className = 'route-facts';
    facts.hidden = true;
    row.append(facts);
    const toggle = button('Show key fields', () => {
      facts.hidden = !facts.hidden;
      toggle.textContent = facts.hidden ? 'Show key fields' : 'Hide key fields';
      more.close();
    });
    items.push(toggle);
  }
  if (stored) {
    const remove = confirmAction(
      'Delete secret',
      async () => {
        await api.deleteSecret(secret.name);
        await context.refresh();
        context.announce(`Deleted secret ${secret.name}. Its value cannot be recovered.`);
      },
      context,
      `Delete secret ${secret.name}? Its value cannot be recovered.`,
    );
    remove.setAttribute('aria-label', `Delete secret ${secret.name}`);
    items.push(remove);
    if (users.length) {
      remove.disabled = true;
      items.push(el('p', `In use by ${users.join(', ')}. Remove it there first.`));
    }
  }
  const more = moreMenu(`More actions for ${secret.name}`, items);
  if (items.length) rowActions.append(more.trigger, more.panel);

  let editor: HTMLFormElement | undefined;
  return {
    node: row,
    setEditing(form) {
      editor?.remove();
      editor = form;
      row.classList.toggle('editing', !!form);
      rowActions.hidden = !!form;
      if (form) row.append(form);
    },
    matches: (query) => [secret.name, ...users].some((text) => text.toLowerCase().includes(query)),
  };
}

export function secretsView(state: ProxyState, api: ProxyClient, context: UIContext): HTMLElement {
  const heading = el('h2', 'Secrets');
  heading.tabIndex = -1;
  const composer = el('div');
  let editing: SecretRow | undefined;

  function closeEditor() {
    composer.replaceChildren();
    editing?.setEditing();
    editing = undefined;
  }
  function add() {
    closeEditor();
    const form = secretForm(state, api, context, {
      formats: ['text', 'json', 'pem'],
      defaultFormat: 'text',
      cancel: () => {
        closeEditor();
        addButton.focus();
      },
    });
    composer.append(card('Store secret', form));
    form.querySelector<HTMLElement>('input')?.focus();
  }
  function replace(secret: ProxySecret, row: SecretRow) {
    closeEditor();
    const text = secretFormat(secret) === 'text';
    const form = secretForm(state, api, context, {
      existing: secret,
      cancel: () => {
        closeEditor();
        row.node.querySelector<HTMLElement>('.secret-row-actions > button')?.focus();
        applyFilter();
      },
    });
    if (text) form.classList.add('secret-replace-text');
    row.setEditing(form);
    editing = row;
    form.querySelector<HTMLElement>(`input[type=${text ? 'password' : 'file'}]`)?.focus();
  }

  const addButton = button('Add secret', add);
  addButton.className = 'primary';
  const introActions = el('div', addButton);
  introActions.className = 'providers-intro-actions';
  const intro = el(
    'section',
    el('div', heading, el('p', 'Stored values can be replaced but never viewed.')),
    introActions,
  );
  intro.className = 'page-intro providers-intro';
  const view = el('div', intro, composer);

  const rows = state.secrets.map((secret) => {
    const row: SecretRow = secretRow(secret, api, context, () => replace(secret, row));
    return row;
  });
  const filter = input('', 'search');
  const count = el('span');
  count.setAttribute('role', 'status');
  const noMatch = el('p', 'No secrets match.');
  noMatch.className = 'secret-empty';
  noMatch.hidden = true;
  function applyFilter() {
    const query = filter.value.trim().toLowerCase();
    // Never hide a row whose replacement value is being typed.
    for (const row of rows) row.node.hidden = row !== editing && !row.matches(query);
    const shown = rows.filter((row) => !row.node.hidden).length;
    count.textContent = query ? `${shown} of ${rows.length} secrets` : `${rows.length} secrets`;
    secretTable.hidden = !shown;
    noMatch.hidden = shown > 0;
  }
  const secretTable = table(rows.map((row) => row.node));

  if (rows.length) {
    if (rows.length >= FILTER_THRESHOLD) {
      filter.placeholder = 'Filter by name or use…';
      filter.setAttribute('aria-label', 'Filter secrets');
      filter.addEventListener('input', applyFilter);
      applyFilter();
      const tools = el('div', filter, count);
      tools.className = 'secret-tools';
      view.append(tools);
    }
    view.append(secretTable, noMatch);
  }

  const mcpRegistered = (state.mcp ?? []).filter(
    (server) => server.status !== 'draft' && server.client_id,
  );
  if (!rows.length && !mcpRegistered.length) {
    const empty = el(
      'p',
      'No secrets stored yet. Add a plain text API key for routes or a JSON/PEM signing key for credential exchanges.',
    );
    empty.className = 'secret-empty';
    view.append(empty);
  }
  if (mcpRegistered.length) {
    const mcpHeading = el('h3', 'MCP client secrets');
    mcpHeading.className = 'mcp-secrets-heading';
    const mcpNote = el(
      'p',
      'Each works only for its own MCP server. Replace it on that provider’s Connection tab.',
    );
    mcpNote.className = 'secret-meta';
    const mcpRows = mcpRegistered.map((server) => {
      const name = el('h2', server.label || server.id);
      name.tabIndex = -1;
      const open = button('View provider', () =>
        context.navigate('Routes', `mcp:${server.id}:connection`),
      );
      return tableRow(
        `mcp-secret:${server.id}`,
        el('div', name),
        el('div', server.id),
        el('div', open),
      );
    });
    view.append(mcpHeading, mcpNote, table(mcpRows));
  }
  return view;
}
