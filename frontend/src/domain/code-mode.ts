import { displayLabel, singleLineDisplayLabel, singleLineDisplayText } from './display-label';
import type { ContentPart, Message, ToolCall } from './types';

export function isScriptTool(name: string): boolean {
  return name === 'spawn_script' || name === 'wait_script' || name === 'cancel_script';
}

export function isCodeModeTool(name: string): boolean {
  return isScriptTool(name) || ['code_mode', 'exec', 'wait', 'cancel'].includes(name);
}

interface CodeModeEnvelope extends Record<string, unknown> {
  cell_id: string;
}

function parseEnvelope(tool: ToolCall, raw?: string): CodeModeEnvelope | undefined {
  if (!raw) return;
  try {
    const parsed = JSON.parse(raw) as CodeModeEnvelope | null;
    if (
      parsed &&
      typeof parsed.cell_id === 'string' &&
      (tool.name === 'code_mode' ? parsed.cell_id === tool.id : parsed.tool_call_id === tool.id) &&
      typeof parsed.state_committed === 'boolean'
    )
      return parsed;
  } catch {
    // A plain result is not a receipt, even for a code-mode tool.
  }
}

interface CodeModeReceipt {
  envelope: CodeModeEnvelope;
  trailing: boolean;
}

// Tools are immutable snapshots; cache invalid/incomplete input as well as valid JSON.
const receipts = new WeakMap<ToolCall, CodeModeReceipt | null>();

export function readCodeModeReceipt(tool: ToolCall): CodeModeReceipt | null {
  if (!isCodeModeTool(tool.name)) return null;
  const cached = receipts.get(tool);
  if (cached !== undefined) return cached;
  const receipt = parseReceipt(tool);
  receipts.set(tool, receipt);
  return receipt;
}

function parseReceipt(tool: ToolCall): CodeModeReceipt | null {
  const last = tool.contentParts?.at(-1);
  if (last?.type === 'text') {
    const envelope = parseEnvelope(tool, last.text);
    if (envelope) return { envelope, trailing: true };
    // Preserve the legacy rule: a final text part takes precedence over result.
    if (!isScriptTool(tool.name)) return null;
  }
  const envelope = parseEnvelope(tool, tool.result);
  return envelope ? { envelope, trailing: false } : null;
}

/** The visible output one receipt delivered, without its envelope. */
function receiptOutput(tool: ToolCall, { envelope, trailing }: CodeModeReceipt): ContentPart[] {
  const parts = tool.contentParts;
  if (parts?.length) return trailing ? parts.slice(0, -1) : parts;
  if (!Array.isArray(envelope.output)) return [];
  return envelope.output.flatMap((item: unknown) => {
    if (
      !item ||
      typeof item !== 'object' ||
      (item as Record<string, unknown>).kind !== 'text' ||
      !('value' in item)
    )
      return [];
    return [
      {
        type: 'text' as const,
        text: typeof item.value === 'string' ? item.value : JSON.stringify(item.value),
      },
    ];
  });
}

/** Keep machine state/audit metadata out of the user-facing script result. */
export function codeModeDisplayTool(tool: ToolCall, receipt = readCodeModeReceipt(tool)): ToolCall {
  if (!receipt) return tool;
  const { envelope } = receipt;
  const contentParts = receiptOutput(tool, receipt);
  const notices: string[] = [];
  if (tool.name !== 'code_mode') {
    const status = envelope.status;
    const notice =
      status === 'running' || status === 'yielded'
        ? 'Running when observed.'
        : status === 'cancelling'
          ? 'Cancellation pending when observed.'
          : status === 'cancelled'
            ? 'Script was cancelled.'
            : '';
    if (notice) notices.push(notice);
    if (envelope.has_more_output === true) notices.push('More output is available.');
    if (envelope.output_truncated === true) notices.push('Output was truncated.');
  }
  return {
    ...tool,
    contentParts: [...contentParts, ...notices.map((text) => ({ type: 'text' as const, text }))],
    result: typeof envelope.error === 'string' ? envelope.error : undefined,
  };
}

const parsedArguments = new WeakMap<ToolCall, Record<string, unknown> | null>();

function scriptArguments(tool: ToolCall): Record<string, unknown> | null {
  const cached = parsedArguments.get(tool);
  if (cached !== undefined) return cached;
  let args = null;
  try {
    args = JSON.parse(tool.arguments || '{}') as Record<string, unknown> | null;
  } catch {
    // Tool arguments can still be streaming.
  }
  parsedArguments.set(tool, args);
  return args;
}

function scriptCellID(tool: ToolCall, envelope?: CodeModeEnvelope): string {
  if (envelope?.cell_id) return envelope.cell_id;
  if (tool.name === 'spawn_script') return '';
  const id = scriptArguments(tool)?.cell_id;
  return typeof id === 'string' ? id : '';
}

interface ScriptLabel {
  label: string;
  pendingCellId?: string;
}

/** Resolve against the latest earlier spawn, including spawns with no label. */
function scriptLabels(tools: ToolCall[]) {
  const spawns = new Map<string, string>();
  const labels = new Map<ToolCall, ScriptLabel>();
  for (const tool of tools) {
    if (tool.parentToolCallId || !isScriptTool(tool.name)) continue;
    const envelope = readCodeModeReceipt(tool)?.envelope;
    const id = scriptCellID(tool, envelope);
    let label = displayLabel(envelope?.label);
    let pendingCellId: string | undefined;
    if (tool.name === 'spawn_script') {
      label ||= singleLineDisplayLabel(scriptArguments(tool)?.label);
      if (id) spawns.set(id, label);
    } else if (id && !label) {
      const earlier = spawns.get(id);
      if (earlier !== undefined) label = earlier;
      else if (!envelope && tool.status === 'running') pendingCellId = id;
    }
    labels.set(tool, { label, pendingCellId });
  }
  return labels;
}

/** Child events can arrive after the group that holds their parent. */
function scriptChildren(tools: ToolCall[]) {
  const nested = new Map<string, Map<string, ToolCall>>();
  for (const tool of tools) {
    if (!tool.parentToolCallId) continue;
    let children = nested.get(tool.parentToolCallId);
    if (!children) nested.set(tool.parentToolCallId, (children = new Map()));
    children.set(tool.id, tool);
  }
  return nested;
}

interface ScriptCard extends ScriptLabel {
  children?: ToolCall[];
}

export type ScriptRow = ReadonlyMap<ToolCall, ScriptCard>;

function sameScriptCard(previous: ScriptCard | undefined, next: ScriptCard): boolean {
  if (!previous || previous.label !== next.label || previous.pendingCellId !== next.pendingCellId)
    return false;
  const { children } = next;
  return (
    previous.children?.length === children?.length &&
    (!children || children.every((child, index) => previous.children?.[index] === child))
  );
}

/** Build from transcript evidence alone; only pending cards subscribe to the roster. */
export function createScriptIndex() {
  let previous: ToolCall[][] = [];
  let rows = new Map<ToolCall[], ScriptRow>();
  return (messages: Message[]) => {
    const groups = messages.flatMap(({ tools }) => (tools?.length ? [tools] : []));
    if (groups.length === previous.length && groups.every((tools, i) => tools === previous[i]))
      return rows;
    const tools = groups.flat();
    const labels = scriptLabels(tools);
    const nested = scriptChildren(tools);
    const next = new Map<ToolCall[], ScriptRow>();
    for (const group of groups) {
      const cards = new Map<ToolCall, ScriptCard>();
      const old = rows.get(group);
      for (const tool of group) {
        const label = labels.get(tool);
        if (!label) continue;
        const children = nested.get(tool.id);
        cards.set(tool, { ...label, children: children && [...children.values()] });
      }
      if (!cards.size) continue;
      next.set(
        group,
        old?.size === cards.size &&
          [...cards].every(([tool, card]) => sameScriptCard(old.get(tool), card))
          ? old
          : cards,
      );
    }
    previous = groups;
    return (rows = next);
  };
}

export function scriptElapsed(value: unknown): string {
  if (typeof value !== 'number' || !Number.isFinite(value) || value < 1_000) return '';
  // Match Go's formatElapsed: round to seconds and keep minutes even past an hour.
  const seconds = Math.round(value / 1000);
  const minutes = Math.floor(seconds / 60);
  const remainder = seconds % 60;
  if (!minutes) return `${seconds}s`;
  return `${minutes}m${remainder ? `${remainder}s` : ''}`;
}

export function scriptTitle(tool: ToolCall, label: string, envelope?: CodeModeEnvelope) {
  const id = scriptCellID(tool, envelope);
  const source = !label && tool.name === 'spawn_script' ? scriptArguments(tool)?.code : '';
  const line = typeof source === 'string' ? singleLineDisplayText(source) : '';
  const preview = line.length > 120 ? `${line.slice(0, 119)}…` : line;
  const state = typeof envelope?.status === 'string' ? envelope.status : '';
  const live = state === 'yielded' || state === 'running' || state === 'cancelling';
  const inFlight =
    live && Array.isArray(envelope?.calls)
      ? envelope.calls.filter((call) => call?.status === 'executing').length
      : 0;
  // The receipt describes the cell when observed, not the duration of this call.
  // The ordinary tool checkmark already conveys a successful completion.
  const observation = live
    ? `${state === 'cancelling' ? 'cancelling' : 'running'} when checked`
    : state !== 'completed' && (id || tool.name !== 'spawn_script')
      ? state
      : '';
  const summary = [id, label || preview, observation, inFlight ? `${inFlight} running` : '']
    .filter(Boolean)
    .join(' · ');
  return { id, summary, observedLive: live };
}

export interface ScriptCellRecord {
  spawn?: ToolCall;
  source: string;
  /** Output delivered to spawn, wait and cancel calls, without receipts or notices. */
  output: ContentPart[];
  /** The latest observation's error. */
  error: string;
  truncated: boolean;
}

/**
 * Read one cell from transcript evidence, never by label. A receipt names both
 * its own call and the cell; before the spawn receipt lands, the roster names
 * the starting call. Output still queued for wait_script is not read.
 */
export function scriptCellRecord(
  messages: readonly Message[],
  cellId: string,
  spawnCallId = '',
): ScriptCellRecord {
  const tools = messages.flatMap(({ tools }) =>
    (tools || []).filter((tool) => !tool.parentToolCallId && isScriptTool(tool.name)),
  );
  let start = -1;
  let pending = -1;
  tools.forEach((tool, index) => {
    if (tool.name !== 'spawn_script') return;
    const receipt = readCodeModeReceipt(tool);
    if (receipt?.envelope.cell_id === cellId) start = index;
    else if (!receipt && spawnCallId && tool.id === spawnCallId) pending = index;
  });
  // Observations before the latest spawn belong to an earlier use of the ID.
  if (start < 0) start = pending;
  const spawn = start >= 0 ? tools[start] : undefined;
  const output: ContentPart[] = [];
  let error = '';
  let truncated = false;
  for (const tool of tools.slice(Math.max(0, start))) {
    const receipt = readCodeModeReceipt(tool);
    if (receipt?.envelope.cell_id !== cellId) continue;
    for (const part of receiptOutput(tool, receipt)) {
      const last = output.at(-1);
      // Successive chunks of one stream; the engine already separates text() calls.
      if (part.type === 'text' && last?.type === 'text')
        output[output.length - 1] = { ...last, text: `${last.text || ''}${part.text || ''}` };
      else output.push(part);
    }
    error = typeof receipt.envelope.error === 'string' ? receipt.envelope.error : '';
    truncated ||= receipt.envelope.output_truncated === true;
  }
  const code = spawn && scriptArguments(spawn)?.code;
  return { spawn, source: typeof code === 'string' ? code : '', output, error, truncated };
}
