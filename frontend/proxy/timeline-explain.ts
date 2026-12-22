import type {
  IntervalBin,
  IntervalLine,
  IntervalParts,
  IntervalSpend,
  RewriteBand,
  TimelineInterval,
} from '../src/api/proxy-timeline';
import { el } from './dom';
import { amountNodes } from './timeline-breakdown';
import {
  atLeast,
  contextTokens,
  counted,
  headerRow,
  isPriced,
  legend,
  legendItem,
  muted,
  noteList,
  priceNotes,
  ratio,
  rowHeader,
  size,
  spendAmount,
  strip,
  swatch,
  writes,
  type IntervalFormat,
  type PartName,
} from './timeline-interval';
import { describe } from './timeline-tip';

/** The time an interval spans, including what is still to come. */
export interface IntervalSpan {
  start: number;
  slots: number;
}

export function explainView(
  interval: TimelineInterval,
  line: IntervalLine,
  span: IntervalSpan,
  format: IntervalFormat,
): HTMLElement {
  const money = el(
    'div',
    el('h3', isPriced(line) ? 'Where the money went' : 'Where the tokens went'),
    receipt(line, format),
  );
  const cache = el(
    'div',
    el('h3', 'How well the cache worked'),
    ...cacheUse(interval, line, format),
  );
  const columns = el('div', money, cache);
  columns.className = 'interval-columns';
  const notes = priceNotes(line);
  if (line.billing === 'plan' && isPriced(line))
    notes.unshift('Covered by a plan. These are estimates at API rates, not charges.');
  const view = el(
    'div',
    columns,
    ...(line.micros ? [costOverTime(interval, line, span, format)] : []),
    facts(line),
    ...noteList(notes),
  );
  view.className = 'interval-explain';
  return view;
}

function receipt(line: IntervalLine, format: IntervalFormat): HTMLElement {
  const { parts } = line;
  const body = el('tbody');
  function row(part: PartName, label: string, spend: IntervalSpend) {
    const rate =
      spend.rate !== undefined ? format.rate(spend.rate) : spend.mixed_rates ? 'mixed' : '—';
    body.append(
      el(
        'tr',
        rowHeader(swatch(part), label),
        el('td', spend.tokens ? size(spend.tokens) : muted('none')),
        el('td', muted(rate)),
        el('td', ...spendAmount(spend, format)),
      ),
    );
  }
  /** Part of the row above it. */
  function share(label: string, spend: IntervalSpend, part?: PartName) {
    const node = el(
      'tr',
      rowHeader(...(part ? [swatch(part)] : []), label),
      el('td', size(spend.tokens)),
      el('td'),
      el('td', ...spendAmount(spend, format)),
    );
    node.className = 'interval-share';
    body.append(node);
  }
  /** Tells context sent for the first time from what a cache had already held. */
  function split(
    { tokens, micros, unpriced = 0 }: IntervalSpend,
    again: IntervalSpend,
    part: PartName,
    label = (text: string) => text,
  ) {
    if (!again.tokens) return;
    const first = {
      tokens: tokens - again.tokens,
      micros: micros - again.micros,
      unpriced: unpriced - (again.unpriced ?? 0),
    };
    share(label('New context'), first, part);
    share(label('Rewritten'), again, 'rewritten');
  }
  if (line.reports_writes || writes(parts).tokens) writeRows(parts, row, split);
  row('cache_read', 'Cache read', parts.cache_read);
  row('output', 'Output', parts.output);
  const { thinking } = parts;
  if (thinking.tokens) share('Thinking', thinking);
  row('input', 'Input', parts.input);
  split(parts.input, parts.resent, 'input');
  if (parts.whole_micros)
    body.append(
      el(
        'tr',
        rowHeader(swatch('whole'), 'Priced per request'),
        el('td'),
        el('td'),
        el('td', format.money(parts.whole_micros)),
      ),
    );
  const total = isPriced(line)
    ? amountNodes(atLeast(format.money(line.micros), line.unpriced))
    : ['Not priced'];
  const kind = el('span', 'Kind');
  kind.className = 'visually-hidden';
  const table = el(
    'table',
    headerRow(kind, 'Tokens', 'Per million', 'Cost'),
    body,
    el('tfoot', el('tr', rowHeader('Total'), el('td'), el('td'), el('td', ...total))),
  );
  table.className = 'interval-receipt';
  return table;
}

function writeRows(
  parts: IntervalParts,
  row: (part: PartName, label: string, spend: IntervalSpend) => void,
  split: (
    spend: IntervalSpend,
    again: IntervalSpend,
    part: PartName,
    label: (text: string) => string,
  ) => void,
) {
  const rows: [string, IntervalSpend][] = [
    ['Cache write, 5m', parts.cache_write_5m],
    ['Cache write, 1h', parts.cache_write_1h],
    ['Cache write', parts.cache_write],
  ];
  const used = rows.filter(([, spend]) => spend.tokens);
  for (const [label, spend] of used.length ? used : rows.slice(0, 1))
    row('cache_write', label, spend);
  split(writes(parts), parts.rewritten, 'new_context', (text) =>
    used.length > 1 ? `All writes, ${text.toLowerCase()}` : text,
  );
  // An unused one-hour cache is the alternative, so keep its price in view.
  if (!parts.cache_write_1h.tokens && !parts.cache_write.tokens)
    row('cache_write', 'Cache write, 1h', parts.cache_write_1h);
}

function cacheUse(
  interval: TimelineInterval,
  line: IntervalLine,
  format: IntervalFormat,
): HTMLElement[] {
  const { parts, rewrites } = line;
  const context = contextTokens(parts);
  if (!context) return [el('p', 'No input tokens were reported.')];
  const read = parts.cache_read.tokens;
  const rewritten = parts.rewritten.tokens + parts.resent.tokens;
  const bar = strip([
    ['cache_read', read],
    ['rewritten', rewritten],
    ['new_context', writes(parts).tokens - parts.rewritten.tokens],
    ['input', parts.input.tokens - parts.resent.tokens],
  ]);
  const summary = el('p', el('b', ratio(read, context)), ' of input was read from cache.');
  if (!line.traced && !read && !line.reports_writes)
    summary.append(' This model hasn’t reported using a cache, so nothing counts as a rewrite.');
  else if (!line.traced)
    summary.append(
      interval.undetailed
        ? ' Request details this old aren’t kept, so rewrites can’t be detected.'
        : ' No completion reported enough to detect rewrites.',
    );
  else if (rewritten)
    summary.append(
      ' It would have been ',
      el('b', ratio(read + rewritten, context)),
      ' without rewrites.',
    );
  else if (read) summary.append(' Every conversation reused what it had cached.');
  // The other reason for a low share, unless it is too small to matter.
  if (line.started_tokens >= context / 10)
    summary.append(
      ` ${counted(line.started, 'new conversation')} sent ${size(line.started_tokens)} for the first time.`,
    );
  if (!rewritten) return [bar, summary];

  // Other caches are automatic, and promise no lifetime.
  const chosen = line.reports_writes;
  const expiry = 'May have expired';
  const bands: [string, RewriteBand, string][] = [
    ['Under 5 min', rewrites.under_5m, 'Should still have been cached'],
    ['5 min to 1 hour', rewrites.under_1h, chosen ? '1h cache would have kept it' : expiry],
    ['Over 1 hour', rewrites.over_1h, chosen ? 'Expired either way' : expiry],
  ];
  const sum = (key: 'count' | 'added_micros' | 'unpriced') =>
    bands.reduce((total, [, band]) => total + band[key], 0);
  const cost = (micros: number, unpriced: number) =>
    micros ? amountNodes(atLeast(format.money(micros), unpriced)) : ['—'];
  const table = el(
    'table',
    headerRow('Time since last use', 'Rewrites', 'Tokens', 'Added cost'),
    el(
      'tbody',
      ...bands.map(([label, band, expired]) => {
        const kept =
          band.unexpired === band.count
            ? 'Should still have been cached'
            : `${band.unexpired.toLocaleString()} should still have been cached`;
        const row = el(
          'tr',
          rowHeader(label, ...(band.count ? [el('small', band.unexpired ? kept : expired)] : [])),
          el('td', band.count.toLocaleString()),
          el('td', band.count ? size(band.tokens) : '—'),
          el('td', ...cost(band.added_micros, band.unpriced)),
        );
        if (!band.count) row.className = 'interval-muted';
        return row;
      }),
    ),
    el(
      'tfoot',
      el(
        'tr',
        rowHeader('Total'),
        el('td', sum('count').toLocaleString()),
        el('td', size(rewritten)),
        el('td', ...cost(sum('added_micros'), sum('unpriced'))),
      ),
    ),
  );
  table.className = 'interval-rewrites';
  return [bar, summary, table];
}

// Bottom to top.
const layers: [PartName, keyof IntervalBin, string][] = [
  ['whole', 'whole', 'Per request'],
  ['output', 'output', 'Output'],
  ['input', 'input', 'Input'],
  ['cache_read', 'cache_read', 'Cache read'],
  ['new_context', 'new_context', 'New context'],
  ['rewritten', 'rewritten', 'Rewritten'],
];
const binCost = (bin: IntervalBin) => layers.reduce((sum, [, key]) => sum + bin[key], 0);

function costOverTime(
  interval: TimelineInterval,
  line: IntervalLine,
  span: IntervalSpan,
  format: IntervalFormat,
): HTMLElement {
  const step = interval.step_ms;
  const at = (index: number) => span.start + index * step;
  const peak = line.bins.reduce((best, bin) => (binCost(bin) > binCost(best) ? bin : best));
  const most = binCost(peak);
  // A sliver of input in a busy hour would only add an invisible colour to the key.
  const shown = layers.filter(
    ([, key]) => line.bins.reduce((sum, bin) => sum + bin[key], 0) >= line.micros / 200,
  );
  const [title, weekly] =
    step < 3_600_000
      ? [step === 60_000 ? 'Cost by minute' : 'Cost by half hour', false]
      : ['Cost every 3 hours', true];
  const summary = `peak ${format.amount(most)} at ${format.time(at(peak.index))}`;
  const heading = el(
    'h3',
    el('span', title, muted(`, ${summary}`)),
    legend(...shown.map(([part, , label]) => legendItem(part, label)).reverse()),
  );

  const chart = el('div');
  chart.className = 'interval-bins';
  chart.role = 'img';
  chart.setAttribute('aria-label', `${title}, ${summary}`);
  const bins = new Map(line.bins.map((bin) => [bin.index, bin]));
  for (let index = 0; index < span.slots; index++) {
    const column = el('span');
    const bin = bins.get(index);
    if (bin) {
      for (const [part, key] of layers) {
        if (!bin[key]) continue;
        const layer = el('i');
        layer.dataset.part = part;
        layer.style.height = `${(100 * bin[key]) / Math.max(1, most)}%`;
        column.append(layer);
      }
      describe(column, () => [
        el('b', `${format.time(at(index))}, ${format.amount(binCost(bin))}`),
        el('span', counted(bin.completions, 'completion')),
        ...(bin.rewritten
          ? [el('span', `${format.money(bin.rewritten)} rewriting cached context`)]
          : []),
      ]);
    }
    chart.append(column);
  }

  const length = span.slots * step;
  const ticks = el('div');
  ticks.className = 'interval-ticks';
  ticks.setAttribute('aria-hidden', 'true');
  const day = 86_400_000;
  // A week can gain an hour, which is no day of its own.
  const offsets = weekly
    ? Array.from({ length: Math.floor(length / day) }, (_, index) => index * day)
    : [0, 0.25, 0.5, 0.75, 1].map((part) => part * length);
  for (const offset of offsets) {
    const tick = el('span', (weekly ? format.day : format.time)(span.start + offset));
    tick.style.left = `${(100 * offset) / length}%`;
    // Keep the outer labels inside the chart.
    tick.style.transform = `translateX(${offset === length ? -100 : offset ? (weekly ? 0 : -50) : 0}%)`;
    ticks.append(tick);
  }
  const view = el('div', heading, chart, ticks);
  view.className = 'interval-time';
  return view;
}

function facts(line: IntervalLine): HTMLElement {
  const count = (n: number) => (n ? n.toLocaleString() : undefined);
  const firstByte = line.median_first_byte_ms;
  const speed = line.median_tokens_per_second;
  const items: [string, string | undefined][] = [
    [contextTokens(line.parts) ? 'Completions' : 'Requests', count(line.completions)],
    ['Conversations', count(line.conversations)],
    ['Called tools', count(line.called_tools)],
    ['Finished turns', count(line.finished)],
    ['Median context', line.median_context ? size(line.median_context) : undefined],
    ['First byte', firstByte === undefined ? undefined : `${(firstByte / 1_000).toFixed(1)} s`],
    ['Output speed', speed === undefined ? undefined : `${speed.toLocaleString()} tok/s`],
  ];
  const list = el(
    'dl',
    ...items.flatMap(([label, value]) =>
      value === undefined ? [] : [el('div', el('dt', label), el('dd', value))],
    ),
  );
  list.className = 'interval-facts';
  return list;
}
