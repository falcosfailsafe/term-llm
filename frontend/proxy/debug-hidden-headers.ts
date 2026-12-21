import type { ProxyClient, ProxyDebugState } from '../src/api/proxy-client';
import { runWhileLive } from './debug-preview';
import { actions, button, disclosure, el, field, type UIContext } from './dom';

const patternLines = (text: string) =>
  text
    .split('\n')
    .map((line) => line.trim())
    .filter(Boolean);

/** Edits which header names have their values hidden in later debug captures. */
export function hiddenHeadersEditor(api: ProxyClient, context: UIContext, live: () => boolean) {
  let saved = '';
  let defaults = '';
  const draft = el('textarea');
  draft.setAttribute('spellcheck', 'false');
  draft.setAttribute('autocapitalize', 'off');
  draft.setAttribute('autocorrect', 'off');
  const save = button('Save patterns');
  save.type = 'submit';
  save.className = 'primary';
  const reset = button('Restore defaults', () => {
    draft.value = defaults;
    update();
    draft.focus();
  });
  const changed = () => patternLines(draft.value).join('\n') !== saved;
  function update() {
    draft.rows = Math.max(4, Math.min(16, draft.value.split('\n').length));
    save.disabled = !changed();
    reset.disabled = draft.value === defaults;
  }
  draft.addEventListener('input', update);
  const form = el(
    'form',
    field(
      'Hide values when the header name matches',
      draft,
      'One regular expression per line; case is ignored. Leave empty to hide no names. Proxy credentials and headers set by your configuration always stay hidden. Request and response bodies are never redacted.',
    ),
    actions(save, reset),
  );
  form.addEventListener('submit', async (event) => {
    event.preventDefault();
    if (save.disabled) return;
    await runWhileLive(
      context,
      live,
      async () => {
        const state = await api.setDebugHiddenHeaders(patternLines(draft.value));
        if (!live()) return;
        saved = draft.value = (state.hidden_headers ?? []).join('\n');
        context.announce('Header patterns saved. Applies to new captures.');
      },
      form,
    );
    update();
  });
  const element = disclosure('Hidden header values', form);
  element.hidden = true;
  return {
    element,
    /** Shows server state without discarding an unsaved edit. */
    show(state: ProxyDebugState) {
      if (!state.hidden_headers) return;
      const keepDraft = !element.hidden && changed();
      saved = state.hidden_headers.join('\n');
      defaults = (state.default_hidden_headers ?? []).join('\n');
      if (!keepDraft) draft.value = saved;
      element.hidden = false;
      update();
    },
  };
}
