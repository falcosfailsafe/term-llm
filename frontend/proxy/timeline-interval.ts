import type {
  IntervalCompletion,
  IntervalParts,
  IntervalSpend,
  IntervalSummary,
  TimelineGrain,
} from '../src/api/proxy-timeline';
import { el, type Child } from './dom';
import { moneyAmount } from './home';
import { amountNodes } from './timeline-breakdown';

const compact = new Intl.NumberFormat(undefined, {
  notation: 'compact',
  maximumSignificantDigits: 3,
});
const percent = new Intl.NumberFormat(undefined, { style: 'percent' });
const finePercent = new Intl.NumberFormat(undefined, {
  style: 'percent',
  minimumFractionDigits: 1,
  maximumFractionDigits: 1,
});

/** A token count to three digits, e.g. 8.74M. */
export const size = (tokens: number) => compact.format(tokens);

export function ratio(part: number, whole: number): string {
  return (part > 0 && part < whole ? finePercent : percent).format(whole ? part / whole : 0);
}

export function counted(count: number, one: string, many = `${one}s`): string {
  return `${count.toLocaleString()} ${count === 1 ? one : many}`;
}

export function duration(ms: number): string {
  const seconds = Math.round(ms / 1_000);
  if (seconds < 1) return '<1 s';
  if (seconds < 90) return `${seconds} s`;
  if (seconds < 90 * 60) return `${Math.round(seconds / 60)} min`;
  return `${(seconds / 3_600).toFixed(1)} h`;
}

/** Writes an interval's amounts and times in the chart's currency and timezone. */
export function intervalFormat(currency: string, timezone: string, grain: TimelineGrain) {
  const symbol = { style: 'currency', currency, currencyDisplay: 'narrowSymbol' } as const;
  const cents = new Intl.NumberFormat(undefined, symbol);
  const price = new Intl.NumberFormat(undefined, { ...symbol, maximumFractionDigits: 4 });
  const clock = {
    ...(grain === 'week' ? ({ weekday: 'short' } as const) : {}),
    hour: 'numeric',
    minute: '2-digit',
    timeZone: timezone,
  } as const;
  const minute = new Intl.DateTimeFormat(undefined, clock);
  const second = new Intl.DateTimeFormat(undefined, { ...clock, second: '2-digit' });
  const day = new Intl.DateTimeFormat(undefined, {
    weekday: 'short',
    day: 'numeric',
    timeZone: timezone,
  });
  return {
    /** For places where the currency is already clear. */
    money: (micros: number) =>
      micros > 0 && micros < 5_000 ? `<${cents.format(0.01)}` : cents.format(micros / 1_000_000),
    amount: (micros: number) => moneyAmount(micros, currency),
    rate: (micros: number) => price.format(micros / 1_000_000),
    time: (ms: number) => minute.format(ms),
    second: (ms: number) => second.format(ms),
    day: (ms: number) => day.format(ms),
  };
}
export type IntervalFormat = ReturnType<typeof intervalFormat>;

/** Cache writes of any lifetime. */
export function writes(parts: IntervalParts): IntervalSpend {
  const all = [parts.cache_write_5m, parts.cache_write_1h, parts.cache_write];
  return {
    tokens: all.reduce((sum, { tokens }) => sum + tokens, 0),
    micros: all.reduce((sum, { micros }) => sum + micros, 0),
    unpriced: all.reduce((sum, { unpriced = 0 }) => sum + unpriced, 0),
  };
}
export const contextTokens = (parts: IntervalParts) =>
  parts.input.tokens + parts.cache_read.tokens + writes(parts).tokens;
export const completionContext = (completion: IntervalCompletion) =>
  completion.input + completion.cache_read + completion.cache_write;

/** Marks an amount as a minimum if something it should cover had no price. */
export const atLeast = (amount: string, unpriced = 0) => (unpriced ? `≥ ${amount}` : amount);

/** What tokens of one kind cost, if any of them had a price. */
export function spendAmount(
  { tokens, micros, unpriced = 0 }: IntervalSpend,
  format: IntervalFormat,
): Child[] {
  if (!micros && unpriced >= tokens) return [muted('—')];
  return amountNodes(atLeast(format.money(micros), unpriced));
}

/** False when no completion has a price in the chart's currency. */
export const isPriced = (summary: IntervalSummary) =>
  summary.completions > summary.unpriced + summary.other_currency;

/** Names a colour in timeline-detail.css. */
export type PartName =
  'input' | 'output' | 'cache_read' | 'cache_write' | 'new_context' | 'rewritten' | 'whole';

export function swatch(part: PartName): HTMLElement {
  const node = el('i');
  node.className = 'interval-swatch';
  node.dataset.part = part;
  return node;
}

/** A proportional bar. The figures it shows are always written out beside it. */
export function strip(segments: [PartName, number][]): HTMLElement {
  const node = el('div');
  node.className = 'interval-strip';
  node.setAttribute('aria-hidden', 'true');
  for (const [part, value] of segments) {
    if (value <= 0) continue;
    const segment = el('i');
    segment.dataset.part = part;
    segment.style.flexGrow = String(value);
    node.append(segment);
  }
  return node;
}

export function legend(...items: Child[]): HTMLElement {
  const node = el('span', ...items);
  node.className = 'interval-key';
  return node;
}

export const legendItem = (part: PartName, label: string) => el('span', swatch(part), label);

export function muted(text: string): HTMLElement {
  const node = el('span', text);
  node.className = 'interval-muted';
  return node;
}

export function headerRow(...labels: Child[]): HTMLElement {
  const row = el('tr', ...labels.map((label) => el('th', label)));
  for (const cell of row.children) cell.setAttribute('scope', 'col');
  return el('thead', row);
}

export function rowHeader(...children: Child[]): HTMLElement {
  const cell = el('th', ...children);
  cell.setAttribute('scope', 'row');
  return cell;
}

export function noteList(notes: string[]): HTMLElement[] {
  return notes.map((text) => {
    const note = el('p', text);
    note.className = 'interval-note';
    return note;
  });
}

/** Why the cost of a set of completions may not be the whole cost. */
export function priceNotes(summary: IntervalSummary): string[] {
  const { completions, unpriced, other_currency } = summary;
  const notes: string[] = [];
  if (unpriced && !isPriced(summary)) notes.push('No price was on file, so the cost is unknown.');
  else if (unpriced)
    notes.push(
      `${unpriced.toLocaleString()} of ${counted(completions, 'completion')} had no price on file, so the cost is a minimum.`,
    );
  if (other_currency)
    notes.push(
      `${counted(other_currency, 'completion')} priced in another currency ${other_currency === 1 ? 'is' : 'are'} not included in the cost.`,
    );
  return notes;
}
