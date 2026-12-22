import { effect, untracked, type ReadonlySignal } from '@preact/signals';
import { APIError } from '../api/client';
import type { Endpoints, LiveToolCallResult } from '../api/endpoints';
import {
  CLIENT_TOOL_PREFIX,
  isClientToolName,
  parsePendingToolCalls,
  type ClientToolDefinition,
} from '../domain/client-tools';
import { errorMessage } from '../domain/text';
import type { PendingToolCall } from '../domain/types';
import { delay } from './live-delay';
import type { LiveClientTools, LiveEventData } from './live-store';
import type { ClientToolResult } from './webmcp-store';

/** One round of page tool calls a delegated turn asked this page to run. */
interface LiveToolRound {
  abort: AbortController;
  /** Set once every call ran; a republished round is answered from it, never re-run. */
  result?: LiveToolCallResult;
  posting: boolean;
  /** The server took the answer, or no longer wants one. */
  settled: boolean;
  deadlineTimer?: ReturnType<typeof setTimeout>;
}

// Quick retries for a round's answer; after these the server's republication retries.
const TOOL_RESULT_RETRY_MS = [500, 2_000];

/** The server cannot take these outputs: too large, or not the calls it asked for. */
function unusableAnswer(error: unknown): boolean {
  return error instanceof APIError && (error.status === 400 || error.status === 413);
}

/** A rejection retrying cannot fix: the server no longer wants this answer. */
function definitiveRejection(error: unknown): boolean {
  return (
    error instanceof APIError &&
    error.status >= 400 &&
    error.status < 500 &&
    ![408, 425, 429].includes(error.status)
  );
}

/** Declares the page's tools to a live voice call and runs them for it. Loaded with the first call. */
export class LiveCallTools {
  /** JSON of the page tools the server holds for this call; '' when unknown. */
  private declaration = '[]';
  private sync: Promise<void> = Promise.resolve();
  private retryTimer: ReturnType<typeof setTimeout> | null = null;
  private retryDelay = 1_000;
  private readonly rounds = new Map<string, LiveToolRound>();
  private readonly stopSync: () => void;

  constructor(
    private readonly endpoints: Endpoints,
    private readonly pageTools: LiveClientTools,
    private readonly liveId: ReadonlySignal<string>,
    boundSessionId: ReadonlySignal<string>,
    private readonly allowed: ReadonlySignal<boolean>,
  ) {
    // The server's copy follows the tools the bound conversation may use, as
    // the page's tools, the binding, or that conversation's choice change.
    this.stopSync = effect(() => {
      const id = liveId.value;
      const sessionId = boundSessionId.value;
      if (!id || !sessionId || !allowed.value) return;
      const tools = pageTools.definitions(sessionId);
      untracked(() => this.declareTools(id, tools));
    });
  }

  /** The call is over: stop its page tools and forget its rounds. */
  abandon(): void {
    this.clearRetry();
    this.abandonRounds();
  }

  /** Also forgets what the server was told, so nothing queued is sent. */
  reset(): void {
    this.declaration = '[]';
    this.abandon();
  }

  dispose(): void {
    this.stopSync();
    this.abandon();
  }

  cancelRound(requestId: string): void {
    const round = this.rounds.get(requestId);
    if (!round) return;
    round.abort.abort();
    if (round.deadlineTimer) clearTimeout(round.deadlineTimer);
    this.rounds.delete(requestId);
  }

  /**
   * The page tools the start request declares, recorded as the server's copy.
   * A host-executed call declares none: that host rejects page tools and runs
   * its own delegations, so the page must not offer tools it cannot run.
   */
  startTools(sessionId: string): ClientToolDefinition[] | undefined {
    if (!this.allowed.peek()) {
      this.declaration = '[]';
      return undefined;
    }
    const tools = this.pageTools.definitions(sessionId);
    this.declaration = JSON.stringify(tools);
    return tools;
  }

  /**
   * Keeps the server's copy of the call's page tools equal to the page's.
   * Declarations go out one at a time, so an older one can never land last.
   */
  private declareTools(liveId: string, tools: ClientToolDefinition[]): void {
    if (!this.allowed.peek()) return;
    const declaration = JSON.stringify(tools);
    if (declaration === this.declaration) return;
    if (this.retryTimer) {
      this.clearRetry();
    }
    this.declaration = declaration;
    this.sync = this.sync.then(async () => {
      // Superseded while queued by a newer declaration or another call, or the
      // capability withdrew page tools before this declaration was sent.
      if (!this.allowed.peek() || declaration !== this.declaration || liveId !== this.liveId.peek())
        return;
      try {
        await this.endpoints.liveClientTools(liveId, tools);
        this.retryDelay = 1_000;
      } catch {
        if (declaration === this.declaration && liveId === this.liveId.peek()) {
          this.declaration = '';
          const delay = this.retryDelay;
          this.retryDelay = Math.min(delay * 2, 30_000);
          this.retryTimer = setTimeout(() => {
            this.retryTimer = null;
            if (liveId === this.liveId.peek()) this.declareTools(liveId, tools);
          }, delay);
        }
      }
    });
  }

  private clearRetry(): void {
    if (this.retryTimer) clearTimeout(this.retryTimer);
    this.retryTimer = null;
    this.retryDelay = 1_000;
  }

  /**
   * Runs one round of page tool calls a delegated turn stopped on and posts
   * their outputs, with which the server continues the turn. The server
   * republishes a round until it is answered, so a repeat is answered from the
   * first run's outputs and never runs a tool twice.
   */
  runRound(data: LiveEventData): void {
    const requestId = String(data.request_id || '');
    const liveId = this.liveId.peek();
    // A host-executed call never asks the page to run its tools. If such an
    // event ever arrives, ignoring it is the only safe answer: the host would
    // reject the result, and running device tools would be authority we lack.
    if (!this.allowed.peek() || !requestId || !liveId) return;
    const existing = this.rounds.get(requestId);
    if (existing) {
      void this.postResult(liveId, requestId, existing);
      return;
    }
    const round: LiveToolRound = { abort: new AbortController(), posting: false, settled: false };
    // Deadline comes from the host, not receipt time (reconnects can be late).
    // Leave a margin so a slow batch never starts further side effects after
    // the host has already given up on its answer.
    const deadline = Number(data.deadline_ms);
    if (Number.isFinite(deadline) && deadline > 0) {
      const remaining = deadline - Date.now() - 1_000;
      if (remaining <= 0) return;
      round.deadlineTimer = setTimeout(() => round.abort.abort(), remaining);
    }
    this.rounds.set(requestId, round);
    // Keep a bounded replay history; never evict a still-running/posting round.
    const settled = [...this.rounds].filter(([, entry]) => entry.settled);
    while (settled.length > 64) {
      const [oldId, oldRound] = settled.shift()!;
      if (oldRound.deadlineTimer) clearTimeout(oldRound.deadlineTimer);
      this.rounds.delete(oldId);
    }
    void this.executeRound(liveId, requestId, String(data.session_id || ''), data.calls, round);
  }

  private async executeRound(
    liveId: string,
    requestId: string,
    sessionId: string,
    rawCalls: unknown,
    round: LiveToolRound,
  ): Promise<void> {
    const calls = parsePendingToolCalls(rawCalls) ?? [];
    if (!calls.length || calls.length !== (rawCalls as unknown[]).length) {
      round.result = { error: 'The device could not read the requested tool calls.' };
    } else {
      const outputs: Array<{ call_id: string; output: string }> = [];
      for (const call of calls) {
        const result = await this.runPageTool(sessionId, call, round.abort.signal);
        // The call ended: nobody is waiting for these outputs any more.
        if (round.abort.signal.aborted) return;
        outputs.push({ call_id: call.callId, output: result.output });
      }
      round.result = { outputs };
    }
    await this.postResult(liveId, requestId, round);
  }

  /** Runs one call, but only a page tool the conversation still offers. */
  private async runPageTool(
    sessionId: string,
    call: PendingToolCall,
    signal: AbortSignal,
  ): Promise<ClientToolResult> {
    const tools = this.pageTools;
    // The name comes from the model; what this conversation allows decides.
    if (
      !isClientToolName(call.name) ||
      !tools.definitions(sessionId).some((tool) => tool.name === call.name)
    )
      return { ok: false, output: `Error: ${call.name} is not available in this conversation` };
    try {
      return await tools.run(
        {
          callId: call.callId,
          name: call.name.slice(CLIENT_TOOL_PREFIX.length),
          arguments: call.arguments,
        },
        signal,
      );
    } catch (error) {
      return { ok: false, output: `Error: ${errorMessage(error)}` };
    }
  }

  /** Posts a round's answer with brief retries; a republished round retries later. */
  private async postResult(liveId: string, requestId: string, round: LiveToolRound): Promise<void> {
    if (!round.result || round.posting || round.settled) return;
    round.posting = true;
    try {
      for (let attempt = 0; ;) {
        const result = round.result;
        if (!result || round.abort.signal.aborted || liveId !== this.liveId.peek()) return;
        try {
          await this.endpoints.liveToolResult(liveId, requestId, result);
          round.settled = true;
          if (round.deadlineTimer) clearTimeout(round.deadlineTimer);
          return;
        } catch (error) {
          if (unusableAnswer(error) && 'outputs' in result) {
            // Say so instead, or the delegation waits out its timeout in silence.
            round.result = { error: 'The device could not send its tool results.' };
            continue;
          }
          if (definitiveRejection(error)) {
            round.settled = true;
            if (round.deadlineTimer) clearTimeout(round.deadlineTimer);
            return;
          }
          const wait = TOOL_RESULT_RETRY_MS[attempt++];
          if (wait === undefined) return;
          await delay(wait, round.abort.signal);
        }
      }
    } finally {
      round.posting = false;
    }
  }

  private abandonRounds(): void {
    for (const round of this.rounds.values()) {
      round.abort.abort();
      if (round.deadlineTimer) clearTimeout(round.deadlineTimer);
    }
    this.rounds.clear();
  }
}
