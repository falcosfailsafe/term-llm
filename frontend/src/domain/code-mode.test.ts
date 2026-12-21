import { describe, expect, it, vi } from 'vitest';
import {
  codeModeDisplayTool,
  createScriptIndex,
  readCodeModeReceipt,
  scriptCellRecord,
  scriptElapsed,
  scriptTitle,
} from './code-mode';
import type { Message, ToolCall } from './types';

describe('code-mode visible result', () => {
  const output = [{ kind: 'text', value: 'selected result' }];
  const envelope = {
    status: 'completed',
    cell_id: 'cell',
    state_committed: true,
    state: { cursor: 42 },
    output,
    calls: [{ name: 'computer__click' }],
  };
  const result = JSON.stringify(envelope);
  it('omits only the trailing machine envelope and keeps the original audit data intact', () => {
    const tool: ToolCall = {
      id: 'cell',
      name: 'code_mode',
      status: 'done',
      result,
      contentParts: [
        { type: 'text', text: 'selected result' },
        { type: 'image', url: '/frame.png' },
        { type: 'text', text: '\n' + result },
      ],
    };
    const display = codeModeDisplayTool(tool);
    expect(display.contentParts).toEqual(tool.contentParts?.slice(0, 2));
    expect(display.result).toBeUndefined();
    expect(tool.contentParts).toHaveLength(3);
    expect(tool.result).toBe(result);
  });
  it('handles live ordered output without a legacy result field', () => {
    const tool: ToolCall = {
      id: 'cell',
      name: 'code_mode',
      status: 'done',
      contentParts: [
        { type: 'text', text: 'selected result' },
        { type: 'text', text: '\n' + result },
      ],
    };
    expect(codeModeDisplayTool(tool).contentParts).toEqual([
      { type: 'text', text: 'selected result' },
    ]);
  });
  it('preserves deliberately emitted JSON even when it is identical to the envelope', () => {
    const tool: ToolCall = {
      id: 'cell',
      name: 'code_mode',
      status: 'done',
      result,
      contentParts: [
        { type: 'text', text: result },
        { type: 'text', text: '\n' + result },
      ],
    };
    expect(codeModeDisplayTool(tool).contentParts).toEqual([{ type: 'text', text: result }]);
  });
  it('uses emitted output for older results without content parts, not state or call traces', () => {
    expect(
      codeModeDisplayTool({ id: 'cell', name: 'code_mode', status: 'done', result }).contentParts,
    ).toEqual([{ type: 'text', text: 'selected result' }]);
  });
  it('keeps failures visible without exposing the audit envelope', () => {
    const failed = JSON.stringify({ ...envelope, status: 'failed', error: 'deadline exceeded' });
    expect(
      codeModeDisplayTool({ id: 'cell', name: 'code_mode', status: 'error', result: failed })
        .result,
    ).toBe('deadline exceeded');
  });
  it.each(['spawn_script', 'wait_script', 'cancel_script'])(
    'projects %s observations using both call and cell identities',
    (name) => {
      const modern = JSON.stringify({
        ...envelope,
        cell_id: 'original-cell',
        tool_call_id: 'observation',
      });
      const tool: ToolCall = {
        id: 'observation',
        name,
        status: 'done',
        result: modern,
        contentParts: [
          { type: 'text', text: 'selected result' },
          { type: 'text', text: modern },
        ],
      };
      expect(codeModeDisplayTool(tool).contentParts).toEqual([
        { type: 'text', text: 'selected result' },
      ]);
      expect(codeModeDisplayTool(tool).result).toBeUndefined();
      expect(tool.result).toBe(modern);
      expect(codeModeDisplayTool({ ...tool, id: 'foreign-call' })).toEqual({
        ...tool,
        id: 'foreign-call',
      });
    },
  );
  it.each([
    ['running', 'Running when observed.'],
    ['yielded', 'Running when observed.'],
    ['cancelling', 'Cancellation pending when observed.'],
    ['cancelled', 'Script was cancelled.'],
  ])('keeps the %s lifecycle status visible without machine JSON', (status, text) => {
    const raw = JSON.stringify({ ...envelope, tool_call_id: 'observation', status });
    const display = codeModeDisplayTool({
      id: 'observation',
      name: 'wait_script',
      status: 'done',
      result: raw,
    });
    expect(display.contentParts?.at(-1)).toEqual({ type: 'text', text });
    expect(display.result).toBeUndefined();
  });
  it.each([
    ['exec', 'running', 'Running when observed.'],
    ['wait', 'yielded', 'Running when observed.'],
    ['cancel', 'cancelling', 'Cancellation pending when observed.'],
  ])('shows legacy %s receipts as historical and strips machine JSON', (name, status, notice) => {
    const raw = JSON.stringify({
      ...envelope,
      tool_call_id: 'observation',
      status,
      label: 'Ignored',
    });
    expect(
      codeModeDisplayTool({ id: 'observation', name, status: 'done', result: raw }).contentParts,
    ).toEqual([
      { type: 'text', text: 'selected result' },
      { type: 'text', text: notice },
    ]);
  });
  it('keeps output-limit notices visible', () => {
    const raw = JSON.stringify({
      ...envelope,
      tool_call_id: 'observation',
      has_more_output: true,
      output_truncated: true,
    });
    const display = codeModeDisplayTool({
      id: 'observation',
      name: 'wait_script',
      status: 'done',
      result: raw,
    });
    expect(display.contentParts?.slice(-2)).toEqual([
      { type: 'text', text: 'More output is available.' },
      { type: 'text', text: 'Output was truncated.' },
    ]);
  });
  it('does not reinterpret ordinary results or a mismatched cell identity', () => {
    const tool: ToolCall = { id: 'another', name: 'code_mode', status: 'done', result };
    expect(codeModeDisplayTool(tool)).toBe(tool);
    expect(codeModeDisplayTool({ ...tool, name: 'read_file' }).result).toBe(result);
  });
});

it('parses immutable receipts and arguments once, and reuses unaffected script rows', () => {
  const spawn: ToolCall = {
    id: 'spawn',
    name: 'spawn_script',
    status: 'done',
    arguments: JSON.stringify({ code: 'text(42)' }),
    result: JSON.stringify({ cell_id: 's0001', tool_call_id: 'spawn', state_committed: true }),
  };
  const wait: ToolCall = {
    id: 'wait',
    name: 'wait_script',
    status: 'running',
    arguments: JSON.stringify({ cell_id: 's0001' }),
  };
  const group = (tool: ToolCall): Message => ({
    id: tool.id,
    role: 'tool-group',
    content: '',
    created: 1,
    tools: [tool],
  });
  const spawnRow = group(spawn);
  const waitRow = group(wait);
  const index = createScriptIndex();
  const parse = vi.spyOn(JSON, 'parse');
  try {
    const first = index([spawnRow, waitRow]);
    expect(first.get(waitRow.tools!)?.get(wait)?.pendingCellId).toBeUndefined();
    expect(scriptTitle(spawn, '', readCodeModeReceipt(spawn)?.envelope).summary).toBe(
      's0001 · text(42)',
    );
    const next = index([spawnRow, group({ ...wait })]);
    expect(next.get(spawnRow.tools!)).toBe(first.get(spawnRow.tools!));
    expect(parse.mock.calls.filter(([raw]) => raw === spawn.arguments)).toHaveLength(1);
    expect(parse.mock.calls.filter(([raw]) => raw === spawn.result)).toHaveLength(1);

    const changedSpawn = group({ ...spawn, arguments: JSON.stringify({ label: 'Earlier label' }) });
    const withLabel = index([changedSpawn, waitRow]);
    expect(withLabel.get(waitRow.tools!)?.get(wait)?.label).toBe('Earlier label');
    const withoutEarlierRow = index([waitRow]);
    expect(withoutEarlierRow.get(waitRow.tools!)?.get(wait)?.pendingCellId).toBe('s0001');
  } finally {
    parse.mockRestore();
  }
});

describe('script cell record', () => {
  const receipt = (id: string, cell: string, extra: Record<string, unknown> = {}) =>
    JSON.stringify({ tool_call_id: id, cell_id: cell, state_committed: false, ...extra });
  const call = (
    id: string,
    name: string,
    cell: string,
    parts: ToolCall['contentParts'] = [],
    extra: Record<string, unknown> = {},
  ): ToolCall => ({
    id,
    name,
    status: 'done',
    arguments: JSON.stringify(
      name === 'spawn_script' ? { code: `text(${JSON.stringify(id)})` } : { cell_id: cell },
    ),
    contentParts: [...(parts || []), { type: 'text', text: receipt(id, cell, extra) }],
  });
  const rows = (...tools: ToolCall[]): Message[] =>
    tools.map((tool) => ({
      id: tool.id,
      role: 'tool-group',
      content: '',
      created: 1,
      tools: [tool],
    }));

  it('joins one cell’s source and delivered output without receipts or unrelated calls', () => {
    const text = (value: string) => ({ type: 'text' as const, text: value });
    const messages = rows(
      call('spawn', 'spawn_script', 's3k9x', [text('one\n')], { status: 'yielded' }),
      call('other', 'spawn_script', 's0002', [text('unrelated')]),
      call('wait', 'wait_script', 's3k9x', [
        text('two'),
        { type: 'image', url: '/frame.png' },
        text('\nthree'),
      ]),
      call('wait-other', 'wait_script', 's0002', [text('unrelated wait')]),
      // A receipt naming another call is not evidence for this one.
      { ...call('wait', 'wait_script', 's3k9x', [text('forged')]), id: 'forged' },
      { ...call('nested', 'wait_script', 's3k9x', [text('nested')]), parentToolCallId: 'spawn' },
    );
    const record = scriptCellRecord(messages, 's3k9x');
    expect(record.spawn?.id).toBe('spawn');
    expect(record.source).toBe('text("spawn")');
    expect(record.output).toEqual([
      text('one\ntwo'),
      { type: 'image', url: '/frame.png' },
      text('\nthree'),
    ]);
    expect(JSON.stringify(record.output)).not.toMatch(/cell_id|unrelated|forged|nested/);
    expect(record).toMatchObject({ error: '', truncated: false });
  });

  it('correlates a live spawn by call ID before its receipt, never by label', () => {
    const live = (id: string): ToolCall => ({
      id,
      name: 'spawn_script',
      status: 'running',
      arguments: JSON.stringify({ code: `await sleep(${id.length})`, label: 'Check transfer' }),
    });
    // Some providers reuse call IDs across responses; a receipt for another cell never matches.
    const reused = call('call_live', 'spawn_script', 's0001', [{ type: 'text', text: 'first' }]);
    const messages = rows(reused, live('call_live'), live('call_other'));
    const record = scriptCellRecord(messages, 's3k9x', 'call_live');
    expect(record.spawn).toBe(messages[1].tools![0]);
    expect(record).toMatchObject({ source: 'await sleep(9)', output: [] });
    expect(scriptCellRecord(messages, 's3k9x').spawn).toBeUndefined();
    expect(scriptCellRecord(messages, 's0001', 'call_live').spawn).toBe(reused);
  });

  it('starts at the latest spawn of a reused ID and keeps its error and truncation', () => {
    const messages = rows(
      call('old', 'spawn_script', 's3k9x', [{ type: 'text', text: 'stale' }]),
      call('new', 'spawn_script', 's3k9x', [{ type: 'text', text: 'fresh ' }]),
      call('wait', 'wait_script', 's3k9x', [{ type: 'text', text: 'partial' }], {
        status: 'failed',
        error: 'boom',
        output_truncated: true,
      }),
    );
    expect(scriptCellRecord(messages, 's3k9x')).toMatchObject({
      spawn: messages[1].tools![0],
      output: [{ type: 'text', text: 'fresh partial' }],
      error: 'boom',
      truncated: true,
    });
  });
});

it('hides sub-second and invalid cell ages in scriptElapsed while preserving >=1s formatting', () => {
  for (const value of [undefined, null, '1000', Number.NaN, -1, 0, 499, 500, 999]) {
    expect(scriptElapsed(value)).toBe('');
  }
  expect(scriptElapsed(1_000)).toBe('1s');
  expect(scriptElapsed(59_500)).toBe('1m');
  expect(scriptElapsed(140_606)).toBe('2m21s');
});
