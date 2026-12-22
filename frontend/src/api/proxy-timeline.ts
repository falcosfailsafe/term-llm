export type ChartRange = 'today' | '7d' | '30d' | 'custom';
export interface TimelineDates {
  from: string;
  to: string;
  grain?: 'day';
}
export type ChartGroup = 'total' | 'client' | 'provider' | 'model';
export type TimelineScope = Partial<Record<Exclude<ChartGroup, 'total'>, string>>;

/** Disjoint, normalized components of measured tokens; counted exactly once in `tokens`. */
export interface TimelineTokenParts {
  input: number;
  output: number;
  cache_read: number;
  cache_write: number;
}

export interface TimelineSeries {
  key: string;
  label: string;
  costs: { currency: string; micros: number; estimated: boolean; plan_estimate_micros?: number }[];
  tokens?: number;
  /** Absent for legacy totals or unmeasured usage, not equivalent to four zeros. */
  token_parts?: TimelineTokenParts;
  unknown_cost: number;
  unknown_tokens: number;
  plan: number;
}
export interface TimelineBucket {
  start: string;
  end: string;
  label: string;
  series: TimelineSeries[];
}
export interface MoneyTimeline {
  timezone: string;
  range: ChartRange;
  start: string;
  end: string;
  grain?: 'hour' | 'day' | 'week';
  history_start?: string | null;
  from?: string;
  to?: string;
  currencies: string[];
  buckets: TimelineBucket[];
  /** Totals for the equal-length window before `start`; absent without covering history. */
  previous?: TimelineSeries;
}

export type TimelineGrain = NonNullable<MoneyTimeline['grain']>;

/** One bucket of a timeline, identified by the times the server reported for it. */
export interface IntervalQuery {
  start: string;
  end: string;
  grain: TimelineGrain;
  currency: string;
  scope?: TimelineScope;
}

/** What tokens of one kind cost, at a frozen price in micros per million. */
export interface IntervalSpend {
  tokens: number;
  /** Tokens without a price of their own, which `micros` leaves out. */
  unpriced?: number;
  micros: number;
  /** The listed price when `tokens` is zero; absent when unknown or mixed. */
  rate?: number;
  mixed_rates?: boolean;
}
export interface IntervalParts {
  input: IntervalSpend;
  output: IntervalSpend;
  /** Part of `output`. */
  thinking: IntervalSpend;
  cache_read: IntervalSpend;
  cache_write_5m: IntervalSpend;
  cache_write_1h: IntervalSpend;
  /** Cache writes whose lifetime was not reported. */
  cache_write: IntervalSpend;
  /** Part of the cache writes: context that a cache had already held. */
  rewritten: IntervalSpend;
  /** The same as a part of `input`, for providers that don't report cache writes. */
  resent: IntervalSpend;
  /** Charged or priced per request rather than per token. */
  whole_micros: number;
}
export interface IntervalSummary {
  completions: number;
  micros: number;
  unpriced: number;
  /** Priced, but not in the requested currency. */
  other_currency: number;
  parts: IntervalParts;
}
export interface RewriteBand {
  count: number;
  tokens: number;
  /** Cost of sending the tokens again, beyond what reading them would have cost. */
  added_micros: number;
  /** Rewrites without a price, which `added_micros` leaves out. */
  unpriced: number;
  /** Caches that were lost within their lifetime. */
  unexpired: number;
}
/** `input` and `new_context` leave out what is `rewritten`. */
export interface IntervalBin {
  index: number;
  completions: number;
  input: number;
  output: number;
  cache_read: number;
  new_context: number;
  rewritten: number;
  whole: number;
}
/** One model as served and billed by one provider. */
export interface IntervalLine extends IntervalSummary {
  provider: string;
  model: string;
  billing: string;
  reports_writes: boolean;
  /** Completions tied to a conversation. */
  traced: number;
  conversations: number;
  /** Conversations that began here. */
  started: number;
  /** Context they began with, apart from what was read from a shared cache. */
  started_tokens: number;
  called_tools: number;
  finished: number;
  /** By time since the conversation last used its cache. */
  rewrites: Record<'under_5m' | 'under_1h' | 'over_1h', RewriteBand>;
  bins: IntervalBin[];
  median_context: number;
  median_first_byte_ms?: number;
  median_tokens_per_second?: number;
}
export interface IntervalCompletion {
  /** Unix milliseconds. */
  at: number;
  /** What it mostly paid for. */
  did: 'rewrite' | 'start' | 'write' | 'read' | 'output' | 'input' | 'whole' | 'nothing';
  micros?: number;
  input: number;
  cache_read: number;
  cache_write: number;
  /** Part of `cache_write`, or else of `input`. */
  rewritten?: number;
  output: number;
  duration_ms: number;
  /** Time since the conversation last used its cache. */
  idle_ms?: number;
}
export interface ConversationSummary {
  completions: number;
  rewrites: number;
  unpriced: number;
  micros: number;
}
/** Inferred from how completions reused each other's cache. */
export interface IntervalConversation extends ConversationSummary {
  /** Index into `lines`. */
  line: number;
  /** Began before the interval. */
  resumed: boolean;
  bars: IntervalCompletion[];
}
export interface TimelineInterval {
  currency: string;
  step_ms: number;
  total: IntervalSummary;
  lines: IntervalLine[];
  conversations: IntervalConversation[];
  /** Conversations too small to list. */
  more_conversations?: ConversationSummary & { conversations: number };
  heaviest: (IntervalCompletion & {
    line: number;
    /** Position in `conversations`, from 1. */
    conversation?: number;
  })[];
  /** Completions whose request record is no longer kept. */
  undetailed: number;
  /** Completions that ended before reporting full usage. */
  unfinished: number;
  /** Completions by models that reported no use of a cache, which leaves nothing to trace. */
  uncached: number;
  /** Requests that reported no usage. */
  other_requests: { provider: string; requests: number }[];
}
