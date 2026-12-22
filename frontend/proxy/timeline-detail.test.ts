import { fireEvent, getByRole, queryByRole, waitFor, within } from '@testing-library/preact';
import { afterEach, expect, it, vi } from 'vitest';
import { ProxyAPIError } from '../src/api/proxy-client';
import type { IntervalLine, IntervalQuery, TimelineInterval } from '../src/api/proxy-timeline';
import { timelineDetail, type DetailContent, type IntervalLoad } from './timeline-detail';
import {
  intervalBar,
  intervalConversation,
  intervalLine,
  intervalParts,
  planLine,
  timelineInterval,
} from './timeline-fixtures';
import type { DetailTab } from './timeline-prefs';

const hour = 3_600_000;
/** 6 PM in Sydney. */
const start = Date.parse('2026-11-16T07:00:00Z');
const interval = (extra?: Partial<TimelineInterval>) => timelineInterval(start, extra);

function query(at = start, extra: Partial<IntervalQuery> = {}): IntervalQuery {
  return {
    start: new Date(at).toISOString(),
    end: new Date(at + hour).toISOString(),
    grain: 'hour',
    currency: 'USD',
    ...extra,
  };
}
function content(extra: Partial<DetailContent> = {}): DetailContent {
  return {
    heading: 'Nov 16, 6 PM',
    total: '≥ US$13.60',
    split: [],
    hasPrevious: true,
    hasNext: true,
    timezone: 'Australia/Sydney',
    open: false,
    query: query(),
    ...extra,
  };
}
function mount(load: IntervalLoad, tab: DetailTab = 'explain') {
  const actions = { dismiss: vi.fn(), step: vi.fn(), chooseTab: vi.fn() };
  const detail = timelineDetail(load, tab, actions);
  document.body.append(detail.view);
  const show = (extra?: Partial<DetailContent>) => detail.show(content(extra), () => 'blue');
  return { ...detail, show, actions };
}
/** The panel showing one interval that has loaded. */
async function open(shown: TimelineInterval, tab?: DetailTab, extra?: Partial<DetailContent>) {
  const panel = mount(vi.fn<IntervalLoad>().mockResolvedValue(shown), tab);
  panel.show(extra);
  await waitFor(() => expect(panel.view).toHaveAttribute('aria-busy', 'false'));
  return panel;
}
function cells(root: ParentNode, table: string): (string | null)[][] {
  return Array.from(root.querySelector(table)!.querySelectorAll('tr'), (row) =>
    Array.from(row.children, (cell) => cell.textContent),
  );
}
const notes = (view: HTMLElement) =>
  Array.from(view.querySelectorAll('.interval-note'), (note) => note.textContent);
const lanes = (view: HTMLElement) => [
  ...view.querySelectorAll<HTMLButtonElement>('.interval-lane'),
];

afterEach(() => {
  document.body.replaceChildren();
  vi.restoreAllMocks();
});

it('explains what each kind of token cost and what losing the cache added', async () => {
  const { view } = await open(interval());
  expect(getByRole(view, 'tab', { name: 'Explain' })).toHaveAttribute('aria-selected', 'true');
  expect(cells(view, '.interval-receipt')).toEqual([
    ['Kind', 'Tokens', 'Per million', 'Cost'],
    ['Cache write, 5m', '1M', '$5.00', '$5.00'],
    ['New context', '200K', '', '$1.00'],
    ['Rewritten', '800K', '', '$4.00'],
    ['Cache write, 1h', 'none', '$8.00', '—'],
    ['Cache read', '9M', '$0.20', '$1.80'],
    ['Output', '100K', '$20.00', '$2.00'],
    ['Thinking', '25K', '', '$0.50'],
    ['Input', '1K', '$4.00', '<$0.01'],
    ['Total', '', '', '$8.80'],
  ]);
  expect(view).toHaveTextContent(
    '90.0% of input was read from cache. It would have been 98.0% without rewrites.',
  );
  expect(cells(view, '.interval-rewrites')).toEqual([
    ['Time since last use', 'Rewrites', 'Tokens', 'Added cost'],
    ['Under 5 minShould still have been cached', '2', '600K', '$2.88'],
    ['5 min to 1 hour1h cache would have kept it', '1', '200K', '$0.96'],
    ['Over 1 hour', '0', '—', '—'],
    ['Total', '3', '800K', '$3.84'],
  ]);
  const chart = getByRole(view, 'img', { name: 'Cost by minute, peak US$5.50 at 6:20 PM' });
  expect(chart.children).toHaveLength(60);
  expect(chart.children[20]!.children).toHaveLength(3); // Output, cache read, rewritten.
  expect(Array.from(view.querySelectorAll('.interval-facts > div'), (f) => f.textContent)).toEqual([
    'Completions1,260',
    'Conversations2',
    'Called tools1,200',
    'Finished turns60',
    'Median context194K',
    'First byte1.1 s',
    'Output speed142 tok/s',
  ]);
  expect(notes(view)).toEqual([]);
});

const never = { count: 0, tokens: 0, added_micros: 0, unpriced: 0, unexpired: 0 };

it('counts one-hour caches lost within the hour as avoidable', async () => {
  const line = intervalLine({
    parts: intervalParts({
      cache_read: { tokens: 8_000_000, micros: 1_600_000, rate: 200_000 },
      cache_write_5m: { tokens: 500_000, micros: 2_500_000, rate: 5_000_000 },
      cache_write_1h: { tokens: 1_500_000, micros: 9_000_000, mixed_rates: true },
      rewritten: { tokens: 1_000_000, micros: 5_750_000 },
    }),
    rewrites: {
      under_5m: never,
      under_1h: { ...never, count: 3, tokens: 1_000_000, added_micros: 5_550_000, unexpired: 1 },
      over_1h: never,
    },
  });
  const { view } = await open(interval({ lines: [line] }));
  expect(cells(view, '.interval-receipt').slice(1, 5)).toEqual([
    ['Cache write, 5m', '500K', '$5.00', '$2.50'],
    ['Cache write, 1h', '1.5M', 'mixed', '$9.00'],
    ['All writes, new context', '1M', '', '$5.75'],
    ['All writes, rewritten', '1M', '', '$5.75'],
  ]);
  expect(cells(view, '.interval-rewrites')[2]![0]).toBe(
    '5 min to 1 hour1 should still have been cached',
  );
});

it('finds caches lost by a provider that only reports what it read', async () => {
  const { view } = await open(interval({ lines: [planLine()] }));
  expect(cells(view, '.interval-receipt')).toEqual([
    ['Kind', 'Tokens', 'Per million', 'Cost'],
    ['Cache read', '1M', '$0.40', '$0.40'],
    ['Output', '10K', '$40.00', '$0.40'],
    ['Input', '500K', '$8.00', '$4.00'],
    ['New context', '100K', '', '$0.80'],
    ['Rewritten', '400K', '', '$3.20'],
    ['Total', '', '', '$4.80'],
  ]);
  expect(view).toHaveTextContent(
    '66.7% of input was read from cache. It would have been 93.3% without rewrites.',
  );
  // One new conversation sent too little to explain the rest.
  expect(view).not.toHaveTextContent('for the first time');
  // Nobody chose how long this cache lasts.
  expect(cells(view, '.interval-rewrites')).toEqual([
    ['Time since last use', 'Rewrites', 'Tokens', 'Added cost'],
    ['Under 5 minShould still have been cached', '3', '300K', '$2.28'],
    ['5 min to 1 hourMay have expired', '1', '100K', '$0.76'],
    ['Over 1 hour', '0', '—', '—'],
    ['Total', '4', '400K', '$3.04'],
  ]);
  const share = (part: string) =>
    view.querySelector<HTMLElement>(`.interval-strip [data-part='${part}']`)?.style.flexGrow;
  expect(['cache_read', 'rewritten', 'new_context', 'input'].map(share)).toEqual([
    '1000000',
    '400000',
    undefined,
    '100000',
  ]);
  expect(notes(view)).toEqual([
    'Covered by a plan. These are estimates at API rates, not charges.',
  ]);
});

it('marks a cost as a minimum when part of it had no price', async () => {
  const line = planLine({
    unpriced: 3,
    parts: intervalParts({
      input: { tokens: 500_000, unpriced: 300_000, micros: 1_600_000, rate: 8_000_000 },
      output: { tokens: 10_000, unpriced: 10_000, micros: 0 },
      cache_read: { tokens: 1_000_000, micros: 400_000, rate: 400_000 },
      resent: { tokens: 400_000, unpriced: 300_000, micros: 800_000 },
    }),
    rewrites: {
      under_5m: { count: 3, tokens: 300_000, added_micros: 760_000, unpriced: 2, unexpired: 3 },
      under_1h: { ...never, count: 1, tokens: 100_000, unpriced: 1 },
      over_1h: never,
    },
  });
  const { view } = await open(interval({ lines: [line, intervalLine()], total: line }));
  expect(cells(view, '.interval-receipt').slice(1)).toEqual([
    ['Cache read', '1M', '$0.40', '$0.40'],
    ['Output', '10K', '—', '—'],
    ['Input', '500K', '$8.00', '≥ $1.60'],
    ['New context', '100K', '', '$0.80'],
    ['Rewritten', '400K', '', '≥ $0.80'],
    ['Total', '', '', '≥ $4.80'],
  ]);
  expect(cells(view, '.interval-rewrites').map((row) => row[3])).toEqual([
    'Added cost',
    '≥ $0.76',
    '—',
    '—',
    '≥ $0.76',
  ]);
  expect(notes(view)[1]).toBe(
    '3 of 40 completions had no price on file, so the cost is a minimum.',
  );
  expect(getByRole(view, 'combobox', { name: 'Showing' })).toHaveDisplayValue(
    'gpt-6.3-astra via chatgpt, ≥ US$4.80 plan estimate',
  );
  fireEvent.click(getByRole(view, 'tab', { name: 'Trace' }));
  expect(view.querySelector('.interval-figures')).toHaveTextContent(
    'Cache read $0.40Output —Input ≥ $1.60Cache hit 66.7%',
  );
});

it.each<[string, Partial<IntervalLine>, Partial<TimelineInterval>, string[], string[]]>([
  [
    'an unpriced model',
    planLine({
      micros: 0,
      unpriced: 40,
      started_tokens: 0,
      parts: intervalParts({
        input: { tokens: 400, unpriced: 400, micros: 0 },
        output: { tokens: 9, unpriced: 9, micros: 0 },
      }),
    }),
    {},
    ['Where the tokens went', 'Input400——', 'TotalNot priced'],
    ['No price was on file, so the cost is unknown.'],
  ],
  [
    'amounts in another currency',
    { other_currency: 1, parts: intervalParts({ input: { tokens: 5, micros: 20 } }) },
    {},
    ['0% of input was read from cache.'],
    ['1 completion priced in another currency is not included in the cost.'],
  ],
  [
    'history without request records',
    { traced: 0, parts: intervalParts({ input: { tokens: 5, micros: 20, rate: 4_000_000 } }) },
    { undetailed: 1_300 },
    ['Request details this old aren’t kept, so rewrites can’t be detected.'],
    [],
  ],
  [
    'a model without a cache',
    {
      traced: 0,
      reports_writes: false,
      parts: intervalParts({ input: { tokens: 5, micros: 20, rate: 4_000_000 } }),
    },
    { uncached: 1_260 },
    ['This model hasn’t reported using a cache, so nothing counts as a rewrite.'],
    [],
  ],
  [
    'conversations that only just began',
    {
      reports_writes: false,
      started: 19,
      started_tokens: 380_000,
      parts: intervalParts({ input: { tokens: 381_000, micros: 20, rate: 4_000_000 } }),
    },
    {},
    [
      '0% of input was read from cache. 19 new conversations sent 380K for the first time.',
      'Input381K$4.00',
    ],
    [],
  ],
  [
    'a cache that was never lost',
    { parts: intervalParts({ cache_read: { tokens: 5, micros: 1, rate: 200_000 } }) },
    {},
    ['100% of input was read from cache. Every conversation reused what it had cached.'],
    [],
  ],
  [
    'requests with a price of their own',
    { completions: 7, median_context: 0, parts: intervalParts({ whole_micros: 8_804_000 }) },
    {},
    ['Priced per request$8.80', 'No input tokens were reported.', 'Requests7'],
    [],
  ],
])('says what is unknown about %s', async (_, line, extra, texts, expected) => {
  const { view } = await open(interval({ lines: [intervalLine(line)], ...extra }));
  for (const text of texts) expect(view).toHaveTextContent(text);
  expect(notes(view)).toEqual(expected);
  expect(view.querySelector('.interval-rewrites')).toBeNull();
  // Nothing was read in the other cases, so nothing was reused.
  if (!line.parts?.cache_read.tokens) expect(view).not.toHaveTextContent('reused');
  // One model leaves nothing to choose.
  expect(queryByRole(view, 'combobox', { name: 'Showing' })).toBeNull();
});

it('spans a whole interval that is still in progress, and names days within a week', async () => {
  const day = 24 * hour;
  const midnight = Date.parse('2026-11-15T13:00:00Z');
  const shown = timelineInterval(midnight, { step_ms: 3 * hour });
  const week = {
    query: query(midnight, { grain: 'week', end: new Date(midnight + 2.4 * day).toISOString() }),
  };
  const now = await open(shown, 'explain', { ...week, open: true });
  const chart = getByRole(now.view, 'img', { name: /^Cost every 3 hours, peak/ });
  expect(chart).toHaveAccessibleName('Cost every 3 hours, peak US$5.50 at Wed 12:00 PM');
  expect(chart.children).toHaveLength(56);
  const ticks = now.view.querySelectorAll('.interval-ticks > span');
  expect(Array.from(ticks, (tick) => tick.textContent)).toEqual([
    '16 Mon',
    '17 Tue',
    '18 Wed',
    '19 Thu',
    '20 Fri',
    '21 Sat',
    '22 Sun',
  ]);
  now.view.remove();
  const past = await open(shown, 'explain', week);
  expect(past.view.querySelector('.interval-bins')!.children).toHaveLength(20);
});

it('names each day once in a week that gains an hour', async () => {
  const monday = Date.parse('2027-03-28T13:00:00Z');
  const end = new Date(monday + 169 * hour).toISOString();
  const shown = timelineInterval(monday, { step_ms: 3 * hour });
  const { view } = await open(shown, 'explain', {
    query: query(monday, { grain: 'week', end }),
  });
  expect(view.querySelector('.interval-bins')!.children).toHaveLength(57);
  const ticks = view.querySelectorAll('.interval-ticks > span');
  expect(ticks).toHaveLength(7);
  expect(ticks[6]).toHaveTextContent('4 Sun');
});

it('traces conversations and the costliest completions', async () => {
  const { view, actions } = await open(interval());
  fireEvent.click(getByRole(view, 'tab', { name: 'Trace' }));
  expect(actions.chooseTab).toHaveBeenCalledExactlyOnceWith('trace');
  expect(view.querySelector('.interval-receipt')).toBeNull();
  expect(view.querySelector('.interval-figures')).toHaveTextContent(
    'Cache write $5.00Cache read $2.20Output $2.40Input $4.00Cache hit 86.9%',
  );
  expect(getByRole(view, 'heading', { name: /^2 conversations, one bar per/ })).toBeVisible();
  expect(lanes(view).map((lane) => lane.querySelector('.interval-lane-name')!.textContent)).toEqual(
    ['#1 $0.813 completions, 1 rewritestarted 6:01 PM', '#2 $0.061 completioncontinued 6:05 PM'],
  );
  // One bar per completion, and a mark where the cache had time to expire.
  expect(
    Array.from(lanes(view)[0]!.querySelectorAll('.interval-sequence > i'), (i) => i.className),
  ).toEqual(['interval-bar', 'interval-bar', 'interval-gap', 'interval-bar']);
  expect(cells(view, '.interval-costliest table')).toEqual([
    ['Time', 'In', 'What it did', 'Context', 'Output', 'Took', 'Cost'],
    ['6:05:00 PM', 'gpt-6.3-astra', 'Sent 230K uncached', '237K', '1.2K', '2 min', '$1.90'],
    ['6:20:00 PM', '#1', 'Rewrote 102K, 18 min after last use', '105K', '500', '4 s', '$0.54'],
    ['6:01:00 PM', '#1', 'Started a conversation, wrote 40K', '40K', '500', '4 s', '$0.21'],
  ]);
  expect(notes(view)).toEqual([]);
});

it('traces a conversation from what was read back alone', async () => {
  const bars = [
    intervalBar(start, { did: 'start', input: 40_000, cache_read: 0, cache_write: 0 }),
    intervalBar(start + 18 * 60_000, {
      did: 'rewrite',
      input: 40_000,
      cache_read: 10_000,
      cache_write: 0,
      rewritten: 30_000,
      idle_ms: 18 * 60_000,
    }),
  ];
  const { view } = await open(
    interval({ conversations: [intervalConversation(bars, { line: 1 })] }),
    'trace',
  );
  const [lane] = lanes(view);
  const lost = lane!.querySelectorAll<HTMLElement>('.interval-bar')[1]!;
  expect(lost.style.getPropertyValue('--read-to')).toBe('20.0%');
  expect(lost.style.getPropertyValue('--known-to')).toBe('80.0%');
  fireEvent.pointerOver(lane!.querySelector('.interval-gap')!);
  expect(view.querySelector('.timeline-tip')).toHaveTextContent(
    '18 min since last useThe cache may have expired',
  );
  fireEvent.click(lane!);
  expect(cells(lane!.parentElement!, 'table').map((row) => row[1])).toEqual([
    'What it did',
    'Started a conversation, sent 40K',
    'Rewrote 30K, 18 min after last use',
  ]);
});

it('opens a conversation in place to list its costliest completions', async () => {
  const bars = Array.from({ length: 8 }, (_, i) =>
    intervalBar(start + i * 60_000, { micros: (i + 1) * 10_000 }),
  );
  const unpriced = intervalBar(start, { micros: undefined, did: 'output', output: 7_000 });
  const { view } = await open(
    interval({
      conversations: [
        intervalConversation(bars),
        intervalConversation([unpriced], { line: 1, unpriced: 1 }),
      ],
    }),
    'trace',
  );
  const [first, second] = lanes(view);
  // Conversations of several models and providers name theirs.
  expect(first).toHaveTextContent('claude-opus-5-6 via anthropic, started 6:00 PM');
  expect(second).toHaveTextContent('#2 Not priced1 completiongpt-6.3-astra via chatgpt, started');
  expect(first).toHaveAttribute('aria-expanded', 'false');
  fireEvent.click(first!);
  fireEvent.click(second!);
  expect(first).toHaveAttribute('aria-expanded', 'true');
  const list = first!.nextElementSibling as HTMLElement;
  expect(list.querySelector('caption')).toHaveTextContent('Costliest 6 of 8 completions');
  const rows = cells(list.parentElement!, 'table');
  expect(rows).toHaveLength(7);
  expect(rows.slice(0, 2)).toEqual([
    ['Time', 'What it did', 'Context', 'Output', 'Took', 'Cost'],
    ['6:07:00 PM', 'Read 100K from cache', '102K', '500', '4 s', '$0.08'],
  ]);
  expect(cells(second!.parentElement!, 'table')).toEqual([
    ['Time', 'What it did', 'Context', 'Output', 'Took', 'Cost'],
    ['6:00:00 PM', 'Wrote 7K of output', '102K', '7K', '4 s', '—'],
  ]);
  expect(second!.parentElement!.querySelector('caption')).toBeNull();
  fireEvent.click(first!);
  expect(first).toHaveAttribute('aria-expanded', 'false');
  expect(list).not.toBeInTheDocument();
  expect(second).toHaveAttribute('aria-expanded', 'true');
});

it('ranks completions without a price by their size', async () => {
  const bars = Array.from({ length: 8 }, (_, i) =>
    intervalBar(start + i * 60_000, { micros: undefined, output: (i + 1) * 1_000 }),
  );
  const conversations = [intervalConversation(bars, { unpriced: 8 })];
  const { view } = await open(interval({ conversations }), 'trace');
  const [lane] = lanes(view);
  fireEvent.click(lane!);
  const list = lane!.parentElement!;
  expect(list.querySelector('caption')).toHaveTextContent('Heaviest 6 of 8 completions');
  expect(cells(list, 'table').map((row) => row[3])).toEqual([
    'Output',
    '8K',
    '7K',
    '6K',
    '5K',
    '4K',
    '3K',
  ]);
});

it('shows six conversations first, then the rest, and counts those not listed', async () => {
  const conversations = Array.from({ length: 8 }, (_, i) =>
    intervalConversation([intervalBar(start)], { unpriced: i ? 0 : 1 }),
  );
  const more = { conversations: 3, completions: 4, rewrites: 0, unpriced: 2, micros: 50_000 };
  const { view } = await open(interval({ conversations, more_conversations: more }), 'trace');
  expect(getByRole(view, 'heading', { name: /^11 conversations/ })).toBeVisible();
  expect(lanes(view)).toHaveLength(6);
  expect(lanes(view)[0]).toHaveTextContent('#1 ≥ $0.06');
  expect(lanes(view)[1]).toHaveTextContent('#2 $0.06');
  fireEvent.click(getByRole(view, 'button', { name: '5 more conversations, ≥ US$0.17' }));
  expect(lanes(view)).toHaveLength(8);
  expect(lanes(view)[6]).toHaveFocus();
  expect(lanes(view)[6]).toHaveTextContent('#7');
  expect(notes(view)[0]).toBe('3 more conversations, ≥ US$0.05, not listed.');
  expect(queryByRole(view, 'button', { name: /more conversations/ })).toBeNull();
});

it('draws all conversations to one scale that fits the longest, down to a visible minimum', async () => {
  vi.spyOn(Element.prototype, 'clientWidth', 'get').mockReturnValue(300);
  const bars = async (count: number) => {
    const conversations = [
      intervalConversation(Array.from({ length: count }, () => intervalBar(start))),
      intervalConversation([intervalBar(start, { cache_read: 23_000, cache_write: 25_000 })]),
    ];
    const { view } = await open(interval({ conversations }), 'trace');
    const rows = lanes(view)[0]!.parentElement!.parentElement!;
    const small = lanes(view)[1]!.querySelector<HTMLElement>('.interval-bar')!;
    view.remove();
    return {
      bar: rows.style.getPropertyValue('--bar'),
      space: rows.style.getPropertyValue('--space'),
      height: small.style.getPropertyValue('--height'),
      read: small.style.getPropertyValue('--read-to'),
    };
  };
  expect(await bars(3)).toEqual({ bar: '9px', space: '2px', height: '21.6px', read: '47.9%' });
  expect(await bars(50)).toMatchObject({ bar: '4px', space: '2px' });
  expect(await bars(500)).toMatchObject({ bar: '2px', space: '1px' });
});

it.each<[string, Partial<TimelineInterval>, string[]]>([
  [
    'old',
    { undetailed: 1_300, conversations: [] },
    [
      'Request details this old aren’t kept, so these completions can’t be traced to conversations.',
    ],
  ],
  [
    'partly old',
    { undetailed: 5, unfinished: 1, lines: [intervalLine()] },
    [
      '5 completions can’t be traced to a conversation because request details that old aren’t kept.',
      '1 completion ended before reporting full usage and isn’t traced.',
    ],
  ],
  [
    'partly without a cache',
    { uncached: 40 },
    [
      '40 completions came from models that didn’t report using a cache, so they can’t be traced to a conversation.',
    ],
  ],
  [
    'accompanied by other requests',
    {
      lines: [intervalLine()],
      other_requests: [
        { provider: 'a', requests: 1_005 },
        { provider: 'b', requests: 3 },
        { provider: 'c', requests: 1 },
        { provider: 'd', requests: 1 },
        { provider: 'e', requests: 1 },
      ],
    },
    ['1,011 other requests reported no usage: a 1,005, b 3, c 1, d 1, 1 more provider.'],
  ],
])('notes what a trace leaves out when it is %s', async (_, extra, expected) => {
  const { view } = await open(interval(extra), 'trace');
  expect(getByRole(view, 'tab', { name: 'Trace' })).toHaveAttribute('aria-selected', 'true');
  expect(notes(view)).toEqual(expected);
});

it('describes a mark to pointer users', async () => {
  const { view } = await open(interval());
  const tip = view.querySelector<HTMLElement>('.timeline-tip')!;
  const lines = () => Array.from(tip.children, (line) => line.textContent);
  fireEvent.pointerOver(view.querySelector('.interval-bins')!.children[20]!);
  expect(tip).not.toHaveAttribute('hidden');
  expect(lines()).toEqual([
    '6:20 PM, US$5.50',
    '260 completions',
    '$3.00 rewriting cached context',
  ]);
  fireEvent.click(getByRole(view, 'tab', { name: 'Trace' }));
  expect(tip).toHaveAttribute('hidden');
  fireEvent.pointerOver(lanes(view)[0]!.querySelector('.interval-gap')!);
  expect(lines()).toEqual(['18 min since last use', 'Longer than a 5-minute cache lasts']);
  fireEvent.pointerOver(lanes(view)[0]!.querySelectorAll('.interval-bar')[2]!);
  expect(lines()).toEqual([
    '6:20:00 PM, US$0.54',
    'Rewrote 102K, 18 min after last use',
    '105K context, 500 output, 4 s',
  ]);
  fireEvent.pointerOver(lanes(view)[0]!);
  expect(tip).toHaveAttribute('hidden');
});

it('keeps the chosen model while stepping and otherwise shows the heaviest', async () => {
  const load = vi
    .fn<IntervalLoad>()
    .mockResolvedValueOnce(interval())
    .mockResolvedValueOnce(interval({ lines: [intervalLine(), planLine({ micros: 9_900_000 })] }))
    .mockResolvedValueOnce(interval({ lines: [intervalLine(), intervalLine({ model: 'haiku' })] }));
  const { view, show } = mount(load);
  const total = () => view.querySelector('.interval-receipt tfoot')?.textContent;
  const names = () =>
    within(getByRole(view, 'combobox', { name: 'Showing' }))
      .getAllByRole('option')
      .map((option) => option.textContent);
  const step = async (hours: number, expected: string) => {
    show({ query: query(start + hours * hour) });
    await waitFor(() => expect(view).toHaveAttribute('aria-busy', 'false'));
    expect(total()).toBe(expected);
  };
  await step(0, 'Total$8.80');
  expect(names()).toEqual([
    'claude-opus-5-6 via anthropic, US$8.80',
    'gpt-6.3-astra via chatgpt, US$4.80 plan estimate',
  ]);
  const picker = getByRole<HTMLSelectElement>(view, 'combobox', { name: 'Showing' });
  fireEvent.change(picker, { target: { value: picker.options[1]!.value } });
  expect(total()).toBe('Total$4.80');
  expect(getByRole(view, 'combobox', { name: 'Showing' })).toHaveFocus();
  await step(1, 'Total$9.90');
  await step(2, 'Total$8.80');
  expect(names()).toEqual(['claude-opus-5-6, US$8.80', 'haiku, US$8.80']);
  await step(0, 'Total$4.80');
  // The last step returned to an interval that had already been loaded.
  expect(load).toHaveBeenCalledTimes(3);
});

function deferred() {
  const calls: {
    signal: AbortSignal;
    resolve: (interval: TimelineInterval) => void;
  }[] = [];
  const load: IntervalLoad = (_, signal) =>
    new Promise((resolve) => {
      calls.push({ signal, resolve });
    });
  return { load, calls };
}

it('keeps the previous explanation until the next arrives, ignoring overtaken ones', async () => {
  const { load, calls } = deferred();
  const { view, show, hide } = mount(load);
  const settled = () => waitFor(() => expect(view).toHaveAttribute('aria-busy', 'false'));
  const total = () => view.querySelector('.interval-receipt tfoot')?.textContent;
  show();
  expect(view).toHaveAttribute('aria-busy', 'true');
  expect(view).toHaveTextContent('Loading…');
  expect(queryByRole(view, 'tab', { name: 'Explain' })).toBeNull();
  calls[0]!.resolve(interval());
  await settled();
  expect(view.querySelector('.timeline-detail-message')).not.toBeVisible();
  show({ heading: 'Nov 16, 7 PM', query: query(start + hour) });
  show({ heading: 'Nov 16, 8 PM', query: query(start + 2 * hour) });
  expect(calls[1]!.signal.aborted).toBe(true);
  expect(view).toHaveAttribute('aria-busy', 'true');
  expect(view).toHaveAccessibleName('Nov 16, 8 PM');
  expect(total()).toBe('Total$8.80');
  calls[2]!.resolve(interval({ lines: [planLine()] }));
  await settled();
  expect(total()).toBe('Total$4.80');
  calls[1]!.resolve(interval());
  await Promise.resolve();
  expect(total()).toBe('Total$4.80');
  show({ query: query(start + 3 * hour) });
  hide();
  expect(calls[3]!.signal.aborted).toBe(true);
  expect(view).not.toBeVisible();
});

it('loads an interval once until the chart is replaced', async () => {
  const load = vi.fn<IntervalLoad>().mockResolvedValue(interval());
  const { view, show, hide, forget } = mount(load);
  const settled = () => waitFor(() => expect(view).toHaveAttribute('aria-busy', 'false'));
  show();
  await settled();
  // The chart now plots another measure of the same requests.
  show({ total: '1,500 tokens' });
  expect(view.querySelector('.timeline-detail-total')).toHaveTextContent('1,500 tokens');
  hide();
  show();
  await settled();
  expect(load).toHaveBeenCalledTimes(1);
  show({ query: query(start, { currency: 'AUD' }) });
  await settled();
  show({ query: query(start, { scope: { model: 'model:a' } }) });
  await settled();
  expect(load).toHaveBeenCalledTimes(3);
  hide();
  forget();
  show();
  await settled();
  expect(load).toHaveBeenCalledTimes(4);
});

it('offers to retry a failure, but not an interval that is too large', async () => {
  const load = vi
    .fn<IntervalLoad>()
    .mockRejectedValueOnce(new ProxyAPIError(503, 'Unavailable'))
    .mockRejectedValueOnce(new ProxyAPIError(422, 'Too large'))
    .mockResolvedValue(interval());
  const { view, show } = mount(load);
  show();
  const retry = await waitFor(() => getByRole(view, 'button', { name: 'Retry' }));
  expect(view).toHaveTextContent('These details couldn’t be loaded.');
  expect(view).toHaveAttribute('aria-busy', 'false');
  retry.focus();
  fireEvent.click(retry);
  // The button is gone, so its focus moves to one that stays.
  expect(getByRole(view, 'button', { name: 'Dismiss bucket details' })).toHaveFocus();
  await waitFor(() => expect(view).toHaveTextContent('There are too many requests here'));
  expect(queryByRole(view, 'button', { name: 'Retry' })).toBeNull();
  show({ query: query(start + hour) });
  await waitFor(() => expect(view.querySelector('.interval-receipt')).not.toBeNull());
  expect(view).not.toHaveTextContent('There are too many requests here');
});

it('tells an interval without activity from one that reported no usage', async () => {
  const load = vi
    .fn<IntervalLoad>()
    .mockResolvedValue(interval({ lines: [], conversations: [], heaviest: [] }));
  const { view, show } = mount(load);
  show({ query: undefined, total: undefined });
  expect(view).toHaveTextContent('No activity');
  expect(view).toHaveAttribute('aria-busy', 'false');
  expect(load).not.toHaveBeenCalled();
  show();
  await waitFor(() => expect(view).toHaveTextContent('Nothing here reported any usage.'));
  expect(queryByRole(view, 'tablist')).toBeNull();
});
