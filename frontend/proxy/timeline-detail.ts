import type { IntervalLine, IntervalQuery, TimelineInterval } from '../src/api/proxy-timeline';
import { ProxyAPIError } from '../src/api/proxy-client';
import { button, el, select } from './dom';
import { providerTabs } from './provider-tabs';
import { amountNodes } from './timeline-breakdown';
import { explainView, type IntervalSpan } from './timeline-explain';
import { atLeast, intervalFormat, isPriced, type IntervalFormat } from './timeline-interval';
import type { PeekRow } from './timeline-peek';
import type { DetailTab } from './timeline-prefs';
import { timelineWork } from './timeline-retry';
import { tipLayer } from './timeline-tip';
import { traceView } from './timeline-trace';

let detailSequence = 0;
/** Steps in an interval that has not ended yet. */
const wholeInterval = { hour: 60, day: 48, week: 56 };

export type IntervalLoad = (query: IntervalQuery, signal: AbortSignal) => Promise<TimelineInterval>;

export interface DetailContent {
  heading: string;
  total?: string;
  /** Amounts by the chart's grouping, where the tabs don't show them. */
  split: PeekRow[];
  hasPrevious: boolean;
  hasNext: boolean;
  timezone: string;
  /** The interval was still in progress when the chart loaded. */
  open: boolean;
  /** Absent without activity to explain. */
  query?: IntervalQuery;
}

/** Pinned interval details, laid out under the chart so they never cover a bar. */
export function timelineDetail(
  load: IntervalLoad,
  initial: DetailTab,
  actions: {
    dismiss: () => void;
    step: (delta: -1 | 1) => void;
    chooseTab: (tab: DetailTab) => void;
  },
) {
  const view = el('div');
  view.className = 'timeline-detail';
  view.role = 'region';
  view.hidden = true;
  const card = el('div');
  card.className = 'timeline-detail-card';
  view.append(card, tipLayer(view));
  const startWork = timelineWork(view);
  const title = el('strong');
  title.id = `timeline-detail-title-${++detailSequence}`;
  title.setAttribute('aria-live', 'polite');
  view.setAttribute('aria-labelledby', title.id);
  const previous = button('‹', () => actions.step(-1));
  previous.className = 'timeline-detail-step';
  previous.setAttribute('aria-label', 'Previous interval');
  const next = button('›', () => actions.step(1));
  next.className = 'timeline-detail-step';
  next.setAttribute('aria-label', 'Next interval');
  const total = el('b');
  total.className = 'timeline-detail-total';
  const close = button('×', actions.dismiss);
  close.className = 'timeline-detail-step timeline-detail-close';
  close.setAttribute('aria-label', 'Dismiss bucket details');
  const head = el('div', previous, title, next, total, close);
  head.className = 'timeline-detail-head';
  const split = el('ul');
  split.className = 'timeline-detail-split';

  let tab = initial;
  const panels: Record<DetailTab, HTMLElement> = { explain: el('div'), trace: el('div') };
  const tabs = providerTabs(
    'Interval details',
    [
      { id: 'explain', label: 'Explain', panel: panels.explain },
      { id: 'trace', label: 'Trace', panel: panels.trace },
    ],
    initial,
    (id) => {
      tab = id === 'trace' ? 'trace' : 'explain';
      render();
      actions.chooseTab(tab);
      return true;
    },
  );
  const picker = el('label');
  picker.className = 'timeline-detail-picker';
  const tools = el('div', tabs, picker);
  tools.className = 'timeline-detail-tools';
  const message = el('div');
  message.className = 'timeline-detail-message';
  const content = el('div', tools, message, panels.explain, panels.trace);
  content.className = 'timeline-detail-content';
  card.append(head, split, content);

  /** The interval on show, or being loaded. */
  let current: { key: string; detail: DetailContent & { query: IntervalQuery } } | undefined;
  let shown: { interval: TimelineInterval; format: IntervalFormat; span: IntervalSpan } | undefined;
  const loaded = new Map<string, TimelineInterval>();
  /** An explicitly chosen model, kept while stepping through intervals. */
  let preferred: string | undefined;
  const lineKey = ({ provider, model, billing }: IntervalLine) =>
    JSON.stringify([provider, model, billing]);

  function say(...children: (Node | string)[]) {
    // Don't strand the focus on a control that is about to go.
    if (content.contains(document.activeElement)) close.focus();
    shown = undefined;
    message.replaceChildren(...children);
    render();
  }

  /** Fill the active tab only: the other one may never be opened. */
  function render() {
    message.hidden = !!shown;
    tools.hidden = !shown;
    picker.hidden = true;
    for (const panel of Object.values(panels)) panel.replaceChildren();
    if (!shown) return;
    const { interval, format, span } = shown;
    if (tab === 'trace') {
      panels.trace.append(traceView(interval, format));
      return;
    }
    const { lines } = interval;
    const line = lines.find((line) => lineKey(line) === preferred) ?? lines[0];
    if (!line) return;
    panels.explain.append(explainView(interval, line, span, format));
    if (lines.length < 2) return;
    const providers = new Set(lines.map(({ provider }) => provider)).size;
    const control = select(
      lines.map((line) => [lineKey(line), lineName(line, providers > 1, format)]),
      lineKey(line),
    );
    control.addEventListener('change', () => {
      preferred = control.value;
      render();
      picker.querySelector('select')?.focus();
    });
    picker.replaceChildren('Showing', control);
    picker.hidden = false;
  }

  function present(
    interval: TimelineInterval,
    { query, timezone, open }: DetailContent & { query: IntervalQuery },
  ) {
    const start = Date.parse(query.start);
    const elapsed = Math.ceil((Date.parse(query.end) - start) / interval.step_ms);
    shown = {
      interval,
      format: intervalFormat(query.currency, timezone, query.grain),
      span: { start, slots: Math.max(1, elapsed, open ? wholeInterval[query.grain] : 0) },
    };
    if (!interval.lines.length) say('Nothing here reported any usage.');
    else render();
  }

  async function explain() {
    const target = current;
    if (!target) return;
    const { signal, finish } = startWork();
    view.setAttribute('aria-busy', 'true');
    if (!shown) say('Loading…');
    try {
      const interval = loaded.get(target.key) ?? (await load(target.detail.query, signal));
      if (signal.aborted) return;
      loaded.set(target.key, interval);
      present(interval, target.detail);
    } catch (error) {
      if (signal.aborted) return;
      const crowded = error instanceof ProxyAPIError && error.status === 422;
      say(
        el(
          'p',
          crowded
            ? 'There are too many requests here to explain at once. Choose a shorter range or a single provider.'
            : 'These details couldn’t be loaded.',
        ),
        ...(crowded ? [] : [button('Retry', () => void explain())]),
      );
    } finally {
      if (!signal.aborted) view.setAttribute('aria-busy', 'false');
      finish();
    }
  }

  return {
    view,
    show(detail: DetailContent, colour: (key: string) => string) {
      title.textContent = detail.heading;
      // Stepping onto the first or last interval disables the focused button.
      const stranded =
        (document.activeElement === previous && !detail.hasPrevious) ||
        (document.activeElement === next && !detail.hasNext);
      previous.disabled = !detail.hasPrevious;
      next.disabled = !detail.hasNext;
      if (stranded) close.focus();
      total.replaceChildren(...amountNodes(detail.total ?? ''));
      split.replaceChildren(
        ...detail.split.map((row) => {
          const mark = el('i');
          mark.className = 'timeline-swatch';
          mark.style.backgroundColor = colour(row.key);
          return el('li', mark, row.label, el('b', ...amountNodes(row.amount)));
        }),
      );
      split.hidden = !detail.split.length;
      view.hidden = false;
      const { query } = detail;
      if (!query) {
        startWork().finish();
        current = undefined;
        view.setAttribute('aria-busy', 'false');
        say('No activity');
        return;
      }
      // Redrawing the chart for another measure leaves the explanation as it is.
      const key = JSON.stringify(query);
      if (current?.key === key) return;
      current = { key, detail: { ...detail, query } };
      void explain();
    },
    hide() {
      if (view.hidden) return;
      startWork().finish();
      current = undefined;
      shown = undefined;
      view.hidden = true;
      view.setAttribute('aria-busy', 'false');
      render();
    },
    /** Drop explanations of a chart that is about to be replaced. */
    forget() {
      loaded.clear();
    },
  };
}

function lineName(line: IntervalLine, withProvider: boolean, format: IntervalFormat): string {
  const cost = isPriced(line)
    ? `${atLeast(format.amount(line.micros), line.unpriced)}${line.billing === 'plan' ? ' plan estimate' : ''}`
    : 'not priced';
  return `${line.model}${withProvider ? ` via ${line.provider}` : ''}, ${cost}`;
}
