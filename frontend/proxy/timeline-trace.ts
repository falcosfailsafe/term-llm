import type {
  IntervalCompletion,
  IntervalConversation,
  IntervalSpend,
  TimelineInterval,
} from '../src/api/proxy-timeline';
import { button, el, type Child } from './dom';
import { amountNodes } from './timeline-breakdown';
import {
  atLeast,
  completionContext,
  contextTokens,
  counted,
  duration,
  headerRow,
  isPriced,
  legend,
  legendItem,
  muted,
  noteList,
  priceNotes,
  ratio,
  size,
  spendAmount,
  strip,
  swatch,
  writes,
  type IntervalFormat,
  type PartName,
} from './timeline-interval';
import { describe } from './timeline-tip';

/** Lanes shown before asking for more. */
const leadingLanes = 6;
/** Completions listed for one conversation. */
const listedCompletions = 6;
/** The shortest time a cache lasts. */
const cacheLifetime = 5 * 60_000;
const laneHeight = 46;
const gapWidth = 12;
const pitch = { least: 3, most: 11 };

export function traceView(interval: TimelineInterval, format: IntervalFormat): HTMLElement {
  const { conversations, heaviest, lines } = interval;
  const parts: HTMLElement[] = [spending(interval, format)];
  if (conversations.length) parts.push(lanes(interval, format));
  if (heaviest.length) {
    const table = completionTable(heaviest, format, ({ conversation, line }) =>
      conversation ? unbroken(`#${conversation}`) : (lines[line]?.model ?? ''),
    );
    const costliest = el('div', el('h3', `${superlative(heaviest)} completions`), table);
    costliest.className = 'interval-costliest';
    parts.push(costliest);
  }
  const view = el('div', ...parts, ...noteList(notes(interval)));
  view.className = 'interval-trace';
  return view;
}

/** Completions without a price can still be ranked by size. */
const superlative = (list: IntervalCompletion[]) =>
  list.some(({ micros }) => micros === undefined) ? 'Heaviest' : 'Costliest';

/** Ranks by cost or, as the server does, by typical prices where there is none. */
const weight = ({ micros, input, cache_read, cache_write, output }: IntervalCompletion) =>
  micros ?? 4 * input + 0.2 * cache_read + 5 * cache_write + 20 * output;

function completionTable<T extends IntervalCompletion>(
  list: T[],
  format: IntervalFormat,
  source?: (completion: T) => Child,
): HTMLElement {
  const table = el(
    'table',
    headerRow(
      'Time',
      ...(source ? ['In'] : []),
      'What it did',
      'Context',
      'Output',
      'Took',
      'Cost',
    ),
    el(
      'tbody',
      ...list.map((completion) =>
        el(
          'tr',
          el('td', format.second(completion.at)),
          ...(source ? [el('td', source(completion))] : []),
          el('td', did(completion)),
          el('td', size(completionContext(completion))),
          el('td', size(completion.output)),
          el('td', completion.duration_ms ? duration(completion.duration_ms) : '—'),
          el('td', completion.micros === undefined ? muted('—') : format.money(completion.micros)),
        ),
      ),
    ),
  );
  table.className = 'interval-completions';
  return table;
}

function spending({ total }: TimelineInterval, format: IntervalFormat): HTMLElement {
  const { parts } = total;
  const priced = isPriced(total);
  const items: [PartName, string, IntervalSpend][] = [
    ['cache_write', 'Cache write', writes(parts)],
    ['cache_read', 'Cache read', parts.cache_read],
    ['output', 'Output', parts.output],
    ['input', 'Input', parts.input],
    ['whole', 'Per request', { tokens: 0, micros: parts.whole_micros }],
  ];
  const context = contextTokens(parts);
  const figures = items.flatMap(([part, label, spend]) => {
    if (!spend.micros && !spend.tokens) return [];
    const amount = priced ? spendAmount(spend, format) : [size(spend.tokens)];
    return [el('span', swatch(part), `${label} `, el('b', ...amount))];
  });
  if (context)
    figures.push(el('span', 'Cache hit ', el('b', ratio(parts.cache_read.tokens, context))));
  const row = el('div', ...figures);
  row.className = 'interval-figures';
  return el(
    'div',
    strip(items.map(([part, , { tokens, micros }]) => [part, priced ? micros : tokens])),
    row,
  );
}

function lanes(interval: TimelineInterval, format: IntervalFormat): HTMLElement {
  const { conversations, lines, more_conversations: more } = interval;
  const several = {
    models: new Set(conversations.map(({ line }) => lines[line]?.model)).size > 1,
    providers: new Set(conversations.map(({ line }) => lines[line]?.provider)).size > 1,
  };
  const tallest = Math.max(
    1,
    ...conversations.flatMap(({ bars }) => bars.map((bar) => completionContext(bar))),
  );
  const count = conversations.length + (more?.conversations ?? 0);
  const heading = el(
    'h3',
    el('span', `${counted(count, 'conversation')}, one bar per completion`),
    legend(
      legendItem('cache_read', 'Read from cache'),
      legendItem('new_context', 'New context'),
      legendItem('rewritten', 'Rewritten'),
      el('span', gapMark(), 'Gap over 5 min'),
    ),
  );

  function lane(conversation: IntervalConversation, index: number) {
    const line = lines[conversation.line];
    const source = [
      several.models ? line?.model : undefined,
      several.providers ? line?.provider : undefined,
    ].filter(Boolean);
    const { completions, rewrites, unpriced, bars, resumed } = conversation;
    const priced = bars.some(({ micros }) => micros !== undefined);
    const cost = priced ? atLeast(format.money(conversation.micros), unpriced) : 'Not priced';
    const name = el('span', el('span', `#${index + 1}`), ' ', el('b', ...amountNodes(cost)));
    const activity = el('small', counted(completions, 'completion'));
    if (rewrites) {
      const lost = el('span', counted(rewrites, 'rewrite'));
      lost.className = 'interval-warn';
      activity.append(', ', lost);
    }
    const started = `${resumed ? 'continued' : 'started'} ${format.time(bars[0]?.at ?? 0)}`;
    const who = el(
      'span',
      name,
      activity,
      el('small', source.length ? `${source.join(' via ')}, ` : '', unbroken(started)),
    );
    who.className = 'interval-lane-name';
    let costliest: HTMLElement | undefined;
    const node = button('', () => {
      if (costliest) {
        costliest.remove();
        costliest = undefined;
      } else {
        costliest = costliestBars(bars);
        item.append(costliest);
      }
      node.setAttribute('aria-expanded', String(!!costliest));
    });
    node.className = 'interval-lane';
    node.setAttribute('aria-expanded', 'false');
    node.append(who, sequence(bars, !!line?.reports_writes));
    const item = el('div', node);
    return item;
  }

  function costliestBars(bars: IntervalCompletion[]) {
    const list = [...bars].sort((a, b) => weight(b) - weight(a)).slice(0, listedCompletions);
    const table = completionTable(list, format);
    if (list.length < bars.length)
      table.prepend(
        el(
          'caption',
          `${superlative(list)} ${list.length} of ${counted(bars.length, 'completion')}`,
        ),
      );
    return table;
  }

  function sequence(bars: IntervalCompletion[], chosen: boolean) {
    const node = el('span');
    node.className = 'interval-sequence';
    node.setAttribute('aria-hidden', 'true');
    for (const completion of bars) {
      const idle = completion.idle_ms ?? 0;
      if (idle > cacheLifetime) {
        const mark = gapMark();
        describe(mark, () => [
          el('b', `${duration(idle)} since last use`),
          el('span', chosen ? 'Longer than a 5-minute cache lasts' : 'The cache may have expired'),
        ]);
        node.append(mark);
      }
      node.append(bar(completion));
    }
    return node;
  }

  function bar(completion: IntervalCompletion) {
    const node = el('i');
    node.className = 'interval-bar';
    const context = completionContext(completion);
    const reach = (tokens: number) => `${((100 * tokens) / Math.max(1, context)).toFixed(1)}%`;
    const height = Math.max(2, (laneHeight * context) / tallest);
    node.style.setProperty('--height', `${height.toFixed(1)}px`);
    node.style.setProperty('--read-to', reach(completion.cache_read));
    node.style.setProperty(
      '--known-to',
      reach(completion.cache_read + (completion.rewritten ?? 0)),
    );
    describe(node, () => [
      el(
        'b',
        [
          format.second(completion.at),
          completion.micros === undefined ? '' : format.amount(completion.micros),
        ]
          .filter(Boolean)
          .join(', '),
      ),
      el('span', did(completion)),
      el(
        'span',
        `${size(context)} context, ${size(completion.output)} output, ${duration(completion.duration_ms)}`,
      ),
    ]);
    return node;
  }

  const rows = el('div', ...conversations.slice(0, leadingLanes).map(lane));
  const view = el('div', heading, rows);
  view.className = 'interval-lanes';
  const hidden = conversations.slice(leadingLanes);
  const unlisted = more?.conversations ?? 0;
  if (hidden.length) {
    const all = {
      conversations: hidden.length + unlisted,
      micros: hidden.reduce((sum, { micros }) => sum + micros, more?.micros ?? 0),
      unpriced: hidden.reduce((sum, { unpriced }) => sum + unpriced, more?.unpriced ?? 0),
    };
    const toggle = button(remainder(all), () => {
      rows.append(...hidden.map((conversation, index) => lane(conversation, leadingLanes + index)));
      if (more) toggle.replaceWith(...noteList([`${remainder(more)}, not listed.`]));
      else toggle.remove();
      fit();
      rows.querySelectorAll<HTMLElement>('.interval-lane')[leadingLanes]?.focus();
    });
    toggle.className = 'interval-more';
    view.append(toggle);
  } else if (more) view.append(...noteList([`${remainder(more)}, not listed.`]));
  function remainder(left: { conversations: number; micros: number; unpriced: number }): string {
    const cost = left.micros ? `, ${atLeast(format.amount(left.micros), left.unpriced)}` : '';
    return `${counted(left.conversations, 'more conversation')}${cost}`;
  }

  let fitted = 0;
  /** One scale for all lanes: the longest fits, unless its bars would vanish. */
  function fit() {
    const shown = [...rows.querySelectorAll<HTMLElement>('.interval-sequence')];
    const room = shown[0]?.clientWidth || 560;
    fitted = room;
    let width: number = pitch.most;
    for (const node of shown) {
      const gaps = node.querySelectorAll('.interval-gap').length;
      const bars = node.childElementCount - gaps;
      if (bars) width = Math.min(width, Math.floor((room - gaps * gapWidth) / bars));
    }
    width = Math.max(pitch.least, width);
    const space = width > 4 ? 2 : 1;
    rows.style.setProperty('--bar', `${width - space}px`);
    rows.style.setProperty('--space', `${space}px`);
  }
  // Measure once in place, before the first paint, and then only new widths.
  queueMicrotask(fit);
  if (typeof ResizeObserver !== 'undefined')
    new ResizeObserver(() => {
      const width = rows.querySelector('.interval-sequence')?.clientWidth;
      if (width && width !== fitted) fit();
    }).observe(view);
  return view;
}

function unbroken(text: string): HTMLElement {
  const node = el('span', text);
  node.className = 'interval-unbroken';
  return node;
}

function gapMark(): HTMLElement {
  const node = el('i');
  node.className = 'interval-gap';
  return node;
}

function did(completion: IntervalCompletion): string {
  const { cache_read, cache_write, input, output, rewritten = 0, idle_ms = 0 } = completion;
  switch (completion.did) {
    case 'rewrite':
      return `Rewrote ${size(rewritten)}, ${duration(idle_ms)} after last use`;
    case 'start':
      return `Started a conversation, ${cache_write ? `wrote ${size(cache_write)}` : `sent ${size(input)}`}`;
    case 'write':
      return `Added ${size(cache_write)} of context`;
    case 'read':
      return `Read ${size(cache_read)} from cache`;
    case 'output':
      return `Wrote ${size(output)} of output`;
    case 'input':
      return `Sent ${size(input)} uncached`;
    case 'whole':
      return 'Priced per request';
    case 'nothing':
      return 'Reported no tokens';
  }
}

function notes(interval: TimelineInterval): string[] {
  const { total, undetailed, unfinished, uncached, other_requests: others } = interval;
  const list: string[] = [];
  if (undetailed && undetailed === total.completions)
    list.push(
      'Request details this old aren’t kept, so these completions can’t be traced to conversations.',
    );
  else if (undetailed)
    list.push(
      `${counted(undetailed, 'completion')} can’t be traced to a conversation because request details that old aren’t kept.`,
    );
  if (uncached)
    list.push(
      `${counted(uncached, 'completion')} came from models that didn’t report using a cache, so ${uncached === 1 ? 'it' : 'they'} can’t be traced to a conversation.`,
    );
  if (unfinished)
    list.push(
      `${counted(unfinished, 'completion')} ended before reporting full usage and ${unfinished === 1 ? 'isn’t' : 'aren’t'} traced.`,
    );
  list.push(...priceNotes(total));
  const requests = others.reduce((sum, { requests }) => sum + requests, 0);
  if (requests) {
    const named = others
      .slice(0, 4)
      .map(({ provider, requests }) => `${provider} ${requests.toLocaleString()}`);
    if (others.length > named.length)
      named.push(counted(others.length - named.length, 'more provider'));
    list.push(`${counted(requests, 'other request')} reported no usage: ${named.join(', ')}.`);
  }
  return list;
}
