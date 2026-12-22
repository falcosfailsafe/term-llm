import { describe, expect, it } from 'vitest';
import { compactionTitle, compactionTokens } from './compaction';
import { parseCompactionSummary } from './compaction-summary';
import { convertServerMessages } from './transcript';
import { initialProjection, reduceResponse } from './response';

describe('compaction facts', () => {
  it.each([
    [1_294_182, '1.29M'],
    [1_000_000, '1M'],
    [350_269, '350K'],
    [100_000, '100K'],
    [18_270, '18K'],
    [2_560, '2.6K'],
    [2_000, '2K'],
    [640, '640'],
  ])('shortens %i tokens to %s', (value, want) => expect(compactionTokens(value)).toBe(want));

  it('names each kind and falls back for older rows', () => {
    expect(compactionTitle({ kind: 'condensed' })).toBe('Older messages condensed');
    expect(compactionTitle({ kind: 'summary' })).toBe('Conversation summarized');
    expect(compactionTitle()).toBe('Context compacted');
  });

  it('carries the server facts from saved rows and live events', () => {
    const compaction = { kind: 'condensed', before_tokens: 900, after_tokens: 100 };
    const [saved] = convertServerMessages([
      {
        id: 7,
        sequence: 3,
        role: 'user',
        parts: [{ type: 'text', text: '[Context Compaction]\nx', compaction }],
      },
    ]);
    expect(saved).toMatchObject({ role: 'compaction', serverSeq: 3, compaction });

    const live = reduceResponse(
      initialProjection({
        responseId: 'r1',
        sessionId: 's1',
        epoch: 1,
        status: 'streaming',
        lastSequence: 0,
        startedRev: 0,
        reconnects: 0,
      }),
      {
        type: 'response.compaction',
        response_id: 'r1',
        sequence_number: 1,
        run_epoch: 1,
        compaction_seq: 2,
        compaction,
      },
    );
    expect(live.messages.at(-1)).toMatchObject({ compactionSeq: 2, compaction });
  });

  it('keeps the error type of a saved failure', () => {
    const [saved] = convertServerMessages([
      {
        id: 8,
        role: 'event',
        parts: [{ type: 'error', text: 'Prompt is too long', kind: 'history_too_large' }],
      },
    ]);
    expect(saved).toMatchObject({ role: 'error', errorType: 'history_too_large' });
  });
});

describe('parseCompactionSummary', () => {
  it('reads the goal, next steps and the sections worth showing', () => {
    const summary = parseCompactionSummary(`## Objective
- Current objective: Ship the divider
- Latest real user instruction: "go"

## Constraints & Preferences
- No filler text

## Current State
\`\`\`
## not a heading
\`\`\`

## Relevant Files & Symbols
- None.

## Control State
- Active

## Next Actions
1. Exact next action: run the tests
2. Then: take screenshots
`);
    expect(summary).toEqual({
      goal: 'Ship the divider',
      next: '1. run the tests\n2. take screenshots',
      sections: [
        { title: 'Your preferences and constraints', body: '- No filler text' },
        { title: 'Current state', body: '```\n## not a heading\n```' },
      ],
    });
  });

  it('rejects text without the expected headings', () => {
    expect(parseCompactionSummary('Just some notes.\n\n## Other\ntext')).toBeNull();
  });
});
