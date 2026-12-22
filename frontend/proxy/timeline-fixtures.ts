import type {
  IntervalCompletion,
  IntervalConversation,
  IntervalLine,
  IntervalParts,
  IntervalSpend,
  TimelineInterval,
} from '../src/api/proxy-timeline';

const minute = 60_000;
const none: IntervalSpend = { tokens: 0, micros: 0 };
const noBand = { count: 0, tokens: 0, added_micros: 0, unpriced: 0, unexpired: 0 };

export function intervalParts(extra: Partial<IntervalParts> = {}): IntervalParts {
  return {
    input: none,
    output: none,
    thinking: none,
    cache_read: none,
    cache_write_5m: none,
    cache_write_1h: none,
    cache_write: none,
    rewritten: none,
    resent: none,
    whole_micros: 0,
    ...extra,
  };
}

/** A model that wrote a 5-minute cache three times too often. */
export function intervalLine(extra: Partial<IntervalLine> = {}): IntervalLine {
  return {
    provider: 'anthropic',
    model: 'claude-opus-5-6',
    billing: 'pay_as_you_go',
    completions: 1_260,
    micros: 8_804_000,
    unpriced: 0,
    other_currency: 0,
    parts: intervalParts({
      input: { tokens: 1_000, micros: 4_000, rate: 4_000_000 },
      output: { tokens: 100_000, micros: 2_000_000, rate: 20_000_000 },
      thinking: { tokens: 25_000, micros: 500_000 },
      cache_read: { tokens: 9_000_000, micros: 1_800_000, rate: 200_000 },
      cache_write_5m: { tokens: 1_000_000, micros: 5_000_000, rate: 5_000_000 },
      cache_write_1h: { tokens: 0, micros: 0, rate: 8_000_000 },
      rewritten: { tokens: 800_000, micros: 4_000_000 },
    }),
    reports_writes: true,
    traced: 1_260,
    conversations: 2,
    started: 1,
    started_tokens: 40_000,
    called_tools: 1_200,
    finished: 60,
    rewrites: {
      under_5m: { ...noBand, count: 2, tokens: 600_000, added_micros: 2_880_000, unexpired: 2 },
      under_1h: { ...noBand, count: 1, tokens: 200_000, added_micros: 960_000 },
      over_1h: noBand,
    },
    bins: [
      {
        index: 2,
        completions: 1_000,
        input: 4_000,
        output: 500_000,
        cache_read: 800_000,
        new_context: 1_000_000,
        rewritten: 1_000_000,
        whole: 0,
      },
      {
        index: 20,
        completions: 260,
        input: 0,
        output: 1_500_000,
        cache_read: 1_000_000,
        new_context: 0,
        rewritten: 3_000_000,
        whole: 0,
      },
    ],
    median_context: 194_000,
    median_first_byte_ms: 1_140,
    median_tokens_per_second: 142,
    ...extra,
  };
}

/** A subscription that lost its cache four times, seen only from what was read back. */
export function planLine(extra: Partial<IntervalLine> = {}): IntervalLine {
  return intervalLine({
    provider: 'chatgpt',
    model: 'gpt-6.3-astra',
    billing: 'plan',
    completions: 40,
    micros: 4_800_000,
    parts: intervalParts({
      input: { tokens: 500_000, micros: 4_000_000, rate: 8_000_000 },
      output: { tokens: 10_000, micros: 400_000, rate: 40_000_000 },
      cache_read: { tokens: 1_000_000, micros: 400_000, rate: 400_000 },
      resent: { tokens: 400_000, micros: 3_200_000 },
    }),
    reports_writes: false,
    traced: 40,
    conversations: 3,
    started: 1,
    started_tokens: 60_000,
    called_tools: 0,
    finished: 0,
    rewrites: {
      under_5m: { ...noBand, count: 3, tokens: 300_000, added_micros: 2_280_000, unexpired: 3 },
      under_1h: { ...noBand, count: 1, tokens: 100_000, added_micros: 760_000 },
      over_1h: noBand,
    },
    bins: [
      {
        index: 5,
        completions: 40,
        input: 800_000,
        output: 400_000,
        cache_read: 400_000,
        new_context: 0,
        rewritten: 3_200_000,
        whole: 0,
      },
    ],
    median_first_byte_ms: undefined,
    median_tokens_per_second: undefined,
    ...extra,
  });
}

export function intervalBar(at: number, extra: Partial<IntervalCompletion> = {}) {
  const bar: IntervalCompletion = {
    at,
    did: 'read',
    micros: 60_000,
    input: 2,
    cache_read: 100_000,
    cache_write: 1_998,
    output: 500,
    duration_ms: 4_000,
    ...extra,
  };
  return bar;
}

export function intervalConversation(
  bars: IntervalCompletion[],
  extra: Partial<IntervalConversation> = {},
): IntervalConversation {
  return {
    line: 0,
    completions: bars.length,
    rewrites: bars.filter(({ rewritten }) => rewritten).length,
    unpriced: 0,
    micros: bars.reduce((sum, { micros = 0 }) => sum + micros, 0),
    resumed: false,
    bars,
    ...extra,
  };
}

/** One busy hour from `start` on two models. */
export function timelineInterval(
  start: number,
  extra: Partial<TimelineInterval> = {},
): TimelineInterval {
  const began = intervalBar(start + 60 * 1_000, {
    did: 'start',
    micros: 210_000,
    cache_read: 0,
    cache_write: 40_000,
  });
  const lost = intervalBar(start + 20 * minute, {
    did: 'rewrite',
    micros: 540_000,
    cache_read: 0,
    cache_write: 104_998,
    rewritten: 101_998,
    idle_ms: 18 * minute,
  });
  const large = intervalBar(start + 5 * minute, {
    did: 'input',
    micros: 1_900_000,
    input: 230_000,
    cache_read: 7_000,
    cache_write: 0,
    output: 1_200,
    duration_ms: 95_000,
  });
  return {
    currency: 'USD',
    step_ms: minute,
    total: {
      completions: 1_300,
      micros: 13_604_000,
      unpriced: 0,
      other_currency: 0,
      parts: intervalParts({
        input: { tokens: 501_000, micros: 4_004_000, mixed_rates: true },
        output: { tokens: 110_000, micros: 2_400_000, mixed_rates: true },
        thinking: { tokens: 25_000, micros: 500_000 },
        cache_read: { tokens: 10_000_000, micros: 2_200_000, mixed_rates: true },
        cache_write_5m: { tokens: 1_000_000, micros: 5_000_000, rate: 5_000_000 },
        rewritten: { tokens: 800_000, micros: 4_000_000 },
        resent: { tokens: 400_000, micros: 3_200_000 },
      }),
    },
    lines: [intervalLine(), planLine()],
    conversations: [
      intervalConversation([began, intervalBar(start + 2 * minute), lost]),
      intervalConversation([intervalBar(start + 5 * minute)], { resumed: true }),
    ],
    heaviest: [
      { ...large, line: 1 },
      { ...lost, line: 0, conversation: 1 },
      { ...began, line: 0, conversation: 1 },
    ],
    undetailed: 0,
    unfinished: 0,
    uncached: 0,
    other_requests: [],
    ...extra,
  };
}
