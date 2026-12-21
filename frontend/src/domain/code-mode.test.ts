import { describe, expect, it, vi } from 'vitest';
import {
  codeModeDisplayTool,
  createScriptIndex,
  readCodeModeReceipt,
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
    expect(scriptTitle(spawn, '', readCodeModeReceipt(spawn)?.envelope).preview).toBe('text(42)');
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
