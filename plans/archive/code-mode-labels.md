# Code-mode script labels, short cell IDs and readable lifecycle rows

Status: implemented

Note: implemented, 2026-12-21, all four phases (built by sol; `make check-changed ARGS=--all`
passes). Deviations are recorded in each phase's "Implementation notes": newline labels are
rejected before normalization, the attention schema moved to `notificationdb` for the
`internal/session` ratchet, roster formatting and receipt budgeting moved to `internal/llm/core`
for the engine limit, the status line also reads a reattached run's own engine, and expanded web
tool details load on demand to stay within embed budgets. Revision 8:

- Revisions 1–4 went through three rounds of fable and astra review. Their corrections on labels,
  receipts, the header pipeline, observation-time rows and the status line are kept here.
- Revision 5 removed folding entirely, at the author's direction. `spawn_script`, `wait_script` and
  `cancel_script` are different tools, and every invocation keeps its own row in transcript order.
  It also replaced the 34-character cell ID with a short, agent-style ID (`s3k9x`).
- Revisions 6 and 7 fold in two more fable and astra reviews: the short ID on every row, earlier-only
  label lookup, web groups split at script calls, the Script cells panel mounted in the Activity
  sheet, historical web status, missing elapsed times, and the package size budgets.
- Revision 8, at the author's direction, stores issued cell IDs on the session (Contract 2), like
  agent handles. This replaces the transcript scan and the process-wide registry from revisions 6
  and 7, and makes IDs unique per session across restarts, branches and surfaces (TUI then web).
- Build order: Phases 1 and 2, then use it, then Phases 3 and 4.

## Problem

Script rows read as machine receipts. This is a real TUI transcript:

```
● ▸ spawn_script · running (observed) · observed at 1s · 1 call in flight · cm_call_SDR3MHYFSESSWZRQXES7VRPQW7 · 1 call
● ▸ wait_script · running (observed) · observed at 48.298s · cm_call_SDR3MHYFSESSWZRQXES7VRPQW7
● ▸ wait_script · running (observed) · observed at 140.606s · cm_call_SDR3MHYFSESSWZRQXES7VRPQW7
● ▸ wait_script · running (observed) · observed at 232.837s · cm_call_SDR3MHYFSESSWZRQXES7VRPQW7
```

- **Nothing says what the script is for.** Once a receipt arrives, the header drops the source
  preview (`codeModeHeader`, structured branch, `internal/ui/codemode_segment.go`).
- **The cell ID is long.** `"cm_" + core.NewSyntheticToolCallID()` (`codeModeSessions.exec`,
  `internal/llm/engine/codemode_session.go`) is 34 characters. It repeats on every row, and the
  model must copy it exactly into every `wait_script` and `cancel_script` call.
- **Every status is stated twice.** "running (observed) · observed at …" also uses millisecond
  precision. Calls are counted twice, as "1 call in flight · 1 call".
- **Old rows look live.** Every `yielded` observation keeps the orange working dot, so four past
  observations look like four things running.

The web has the same gap:

- Script cards are headed by the literal tool name (`frontend/src/components/Transcript.tsx`).
- Collapsed tool groups list tool names only.
- The Script cells panel heads each cell with its raw `cell_id` (`ScriptCells.tsx`).

Subagents already solved most of this (`internal/ui/spawn_agent_row.go`,
`frontend/src/domain/subagent-targets.ts`, `internal/session/agentrundb/handles.go`):

- An optional `label` leads the row in bold. It is a short, user-visible description of the work.
- Metadata follows, muted.
- Lifecycle rows (`wait_agent`, `continue_agent`, `cancel_agent`) name their targets by label.
- Each child has a short handle (`a` plus four symbols, such as `a7k2m`) that every lifecycle tool
  accepts.

This plan applies the same contract to scripts.

## Principle: one invocation, one row

Every `spawn_script`, `wait_script` and `cancel_script` call renders as its own row, in the order it
happened, on every surface. Rows are never merged, hidden, reordered or rewritten from later
information. Anything that happened between two calls (text, reasoning, other tools) stays exactly
where it happened. Labels and short IDs make the rows readable; they do not combine them.

The one existing exception is unchanged: a pending call's row updates in place when that same call
completes.

## Target presentation

### TUI, collapsed

The screenshot above becomes:

```
◌ ▸ Check volume transfer progress  spawn_script · s3k9x · running at 1s
◌ ▸ wait_script (Check volume transfer progress) · s3k9x · running at 48s
◌ ▸ wait_script (Check volume transfer progress) · s3k9x · running at 2m21s
◌ ▸ wait_script (Check volume transfer progress) · s3k9x · running at 3m53s
```

A later wait that sees the cell finish adds a fifth row:

```
● ▸ wait_script (Check volume transfer progress) · s3k9x · completed · 4m40s
```

Without a label:

```
● ▸ spawn_script · s3k9x · const r = await tools.read_file({path:'go.mod'})… · completed · 1s
● ▸ wait_script · s3k9x · completed · 4s
```

Row shapes, shared by TUI and web:

| Invocation | With label | Without label |
|---|---|---|
| Spawn with receipt | **label** `spawn_script · <id> · <status>` | `spawn_script · <id> · <source preview> · <status>` |
| Spawn pending, or failed without an ID | **label** `spawn_script` | `spawn_script · <source preview>` |
| Wait | `wait_script (`**label**`) · <id> · <status>` | `wait_script · <id> · <status>` |
| Cancel | `cancel_script (`**label**`) · <id> · <status>` | `cancel_script · <id> · <status>` |

Rules:

- **Layout:**
  - Chevrons stay. They are the existing click and Ctrl+E affordance.
  - The lifecycle tool name always appears. A label never replaces it.
  - A label is bold; everything else is muted.
  - Elapsed time uses `formatElapsed` (whole seconds).
- **Short ID:** shown muted on every row that has one. It is five characters, it is how the model
  refers to the cell in its own prose, and it keeps two cells with the same label apart without
  changing earlier rows when a duplicate appears.
- **Width:** the status, elapsed time and ID are reserved first. The label, then the source
  preview, are truncated to fit. IDs from older transcripts (`cm_call_…`) are truncated like any
  other text.
- **Missing timing:** `elapsed_ms` is optional and absent from `unknown` receipts. A live receipt
  without it reads "running when checked"; a terminal receipt without it shows the status alone.
  Never `0s`.
- **Pending spawns** show the wave over the label or source preview. There is no ID until the
  receipt arrives.
- **Indicator:** a receipt that observed a live cell (`yielded`, `running`, `cancelling`) gets a
  muted `◌` and the wording "running at <elapsed>" or "cancelling at <elapsed>" (Contract 6). The
  orange working dot is used only while a tool call is pending, with the existing wave animation.
- **Call counts:** collapsed rows show `· N running` only while calls are in flight. Call totals
  move to the expanded view, because `Calls` is incremental per observation
  (`internal/llm/core/codemode_session.go`), not a cell total.

### TUI, status line

While any cell in the session is still running, the status line shows one muted segment. It narrows
progressively before it is dropped:

```
1 script · Check volume transfer progress   →   1 script   →   (omitted)
3 scripts                                   →   (omitted)
```

This is the only place in the TUI that claims a script is running now (Contract 7).

### TUI, expanded view and inspector

- **Expanded rows** (Ctrl+E or click) keep everything they show today: `Cell: <id>`, the source and
  the output. The summary line under the header no longer repeats the header.
- **Ctrl+O inspector:** unchanged.

### Web

- **Script cards** use the row shapes in the table above: the card title is the label or tool name,
  and the summary carries the ID and status.
- **Card status:** a `wait_script` that observed a running cell completed as a tool call, so today
  its card shows a checkmark and announces "Complete". For validated live receipts, the card's
  visual and accessible status use the historical indicator and wording instead. Transport status
  in the data model is unchanged.
- **Tool groups split at script calls.** A message's tool list (`ToolGroup` in `Transcript.tsx`) is
  split so that every script lifecycle call renders as its own card, in order. Runs of other tools
  between them stay grouped and collapse as today. No script call is ever inside a collapsed group
  or behind a preview cap.
  - The split runs after `ToolGroup`'s existing visibility filter (nested calls and suppressed
    `update_plan` calls), so it never creates empty groups.
  - Script cards are keyed by call ID and ordinary runs by their first visible call ID, so
    expansion state survives streaming appends.
  - A split-out script card keeps its nested child calls.
- **Script cells panel:**
  - Is the web's live indicator. `ScriptCells.tsx` exists but is not mounted anywhere in
    production today; Phase 4 mounts it in the Activity sheet, keyed by session ID.
  - Heads each cell with its label, with the short `cell_id` muted beside it. Without a label, the
    ID is the heading and is not repeated.
  - Cancel button accessible names: "Cancel script Check transfer (s3k9x)", or "Cancel script
    s3k9x" without a label.

## Contract

### 1. `spawn_script` accepts an optional `label`

- **Schema:** same shape and `maxLength` as `spawn_agent` (`formatutil.MaxDisplayLabelRunes`, 76;
  `internal/tools/agentwait/preview.go`). Normalized with `formatutil.NormalizeDisplayLabel`.
- **Invalid labels are dropped, not rejected.** The call runs as if no label were given. This
  differs from `spawn_agent` on purpose:
  - The label is cosmetic.
  - `NormalizeDisplayLabel` rejects any `@`, so a label like "rsync to backup@host" would be
    invalid.
  - A rejected spawn makes the model re-send the whole `code` body.
  - The schema description states the rule: one line, at most 76 characters, no `@`.
- **Lifecycle calls:** `wait_script` and `cancel_script` take no label. Labels are immutable per
  cell.
- **Preview:** `ExecTool.Preview` returns the normalized label when present, so other hosts that
  render tool previews get it for free.

### 2. Cells get short IDs

- **Format:** `s` followed by four symbols from the agent-handle alphabet (lowercase Crockford
  base32), for example `s3k9x`.
  - The `s` prefix keeps cell IDs distinct from agent handles (`a…`) and session IDs (which start
    with a digit).
  - Symbols are uniformly random, as in `agentrundb.NewHandle`. They never derive from order,
    labels or code.
- **Issued IDs are stored on the session.** A cell ID is never reissued within a session, so a
  stale `wait_script` or `cancel_script` can never reach a different cell.
  - New table `session_code_cells (session_id, cell_id, PRIMARY KEY(session_id, cell_id))`, added by
    one migration, following `session_agent_handles` (`internal/session/agentrundb/handles.go`) and
    `internal/sqliteutil/README.md`.
  - Reserving is one `INSERT … ON CONFLICT DO NOTHING`; one affected row means the ID is ours.
  - Branching copies the source session's rows into the branch, like `InheritHandlesSQL`
    (`internal/session/branch.go`), because the branch transcript carries the same IDs.
  - Because the reservation lives on the session, it holds across restarts, engine replacement and
    surfaces: a session started in the TUI and continued in the web keeps one ID space.
- **Engine hook:** the engine does not know about session storage. A
  `core.CodeModeCellIDReserver` (`func(ctx, sessionID, cellID string) (bool, error)`) is installed
  with `Engine.SetCodeModeCellIDReserver`, next to `SetCodeModeAuthorityCapture`. Hosts that own a
  session store install it: the TUI chat and serve. The implementation confirms the exact call
  sites.
- **Fallback:** with no reserver, no persisted session row, or a store error (logged), the engine
  reserves in an in-memory per-session set on `codeModeSessions`. Ephemeral runs such as `ask`
  have no history to collide with.
- **Minting:** replaces `"cm_" + core.NewSyntheticToolCallID()` at the same point in `exec`, before
  `s.mu` is taken, so the database write never runs under the engine lock. An ID whose admission
  later fails stays reserved; that is harmless. At most 8 draws; if every draw collides, the spawn
  fails with `error_code: "cell_id_unavailable"`.
- **Lookup** stays an exact match scoped by session (`codeModeSessions.lookup`). IDs remain opaque
  strings everywhere; the minting format is checked in tests, never during lookup, wait,
  cancel or receipt parsing. Transcripts with old `cm_call_…` IDs keep rendering.
- **Session scoping of other cell-keyed state:**
  - The engine keys cells by session.
  - The TUI approval path keys by its result channel, not cell ID (`codemode_approval.go`).
  - Serve pending cell approvals gain `SessionID` from `ref.SessionID`, and
    `codeCellSummaries`/`handleCodeCells` match on session and cell, not cell alone
    (`internal/app/serve/serve_codemode_cells.go`).
  - The implementation also audits `internal/app/chat/codemode.go` and
    `internal/tools/codemode_binding_owner.go`.
- **Descriptions:** the `wait_script` and `cancel_script` schemas say "cell_id from a spawn_script
  receipt, for example s3k9x".
- **Unchanged:** the nested `call_…` IDs in a receipt's `calls` audit and the envelope's
  `tool_call_id`. The model does not address either.

### 3. The engine keeps the label on the cell and echoes it

- **Storage:** `codeModeAsyncCell` gains `label`.
- **Receipts:** `CodeModeCallResult.Label` and `CodeModeEnvelope.Label` (`json:"label,omitempty"`)
  make spawn, wait and cancel receipts self-describing.
- **Budgeting:** the label is set in the observation result literal, before
  `budget.textBytes(result)` reserves envelope space. This is the `core.CodeModeCallResult{` literal
  that precedes `drainPartsLocked` in `internal/llm/engine/codemode_session.go`. The expired-recall
  constructors in `codemode_recall_retention.go` set it too.
- **Compaction:** `label` and `elapsed_ms` join the minimal-envelope allow-list in
  `projectControlOutput` (`internal/llm/core/codemode_control_projection.go`).
- **Panel data:** `CodeModeCellSummary.Label` (`json:"label,omitempty"`) is filled through the
  roster (`codemode_roster.go`). It feeds the Script cells panel and the TUI status line.
- **Model-facing roster text:** unchanged apart from the shorter IDs.
- **Restarts:** after a restart, a wait on a lost cell returns `unknown` with no label, and
  renderers fall back to the label map (Contract 4), then the short ID.

### 4. Label resolution

Labels come only from evidence at or before the row. Later information never relabels a row.

Resolution order for a row:

1. the row's own receipt `label`;
2. for `spawn_script`, its own valid argument `label` (pending rows, and failed spawns with no
   receipt label: argument errors, capacity rejection, startup failure);
3. for `wait_script` and `cancel_script` without a receipt label (pending, `unknown`, or older
   receipts): the label of the most recent earlier `spawn_script` with that `cell_id`;
4. for pending rows only, the label of that `cell_id` in the live roster (TUI: engine
   `CodeModeCellSummary`; web: the session activity `cells` field,
   `internal/app/serve/sessionactivity/activity.go`). This covers waits whose spawn was compacted
   away;
5. otherwise, no label: the row shows its short ID (see the table above).

Implementation:

- Each surface builds one `cell_id → (position, label)` index per transcript version. IDs are
  unique per session (Contract 2), so each ID has at most one spawn.
- Step 3 uses the entry only if the spawn comes before the row. An unlabelled spawn resolves to
  "no label" and does not fall through to the roster.
- **Never** index an empty cell ID, and never match by label equality.
- **History windows:** a wait whose spawn is outside the loaded window gains its label when the
  window grows to include that earlier spawn. That is earlier evidence, so it is allowed; the block
  cache key covers it (Phase 2).

Labels are untrusted plain text, never rendered as Markdown:

- **TUI:** apply `NormalizeDisplayLabel`, then the existing `codeModeSafe` path. One sanitizer
  covers all script header text.
- **Web:** use `displayLabel`.

### 5. Header vocabulary

- **Terminal receipts:** one status word (`completed`, `failed`, `cancelled`, `unknown`, and so
  on) and the elapsed time, as `· completed · 3m53s`.
- **Live receipts** (`yielded`, `running`, `cancelling`): the status is attached to its
  observation time, as `running at 2m21s` or `cancelling at 4s`. This says "was", not "is".
- **Removed:** "(observed)" and "observed at".
- **In-flight calls:** `· N running` only while calls are in flight in that observation.
- **Expanded summary only:** output part counts, call totals and "more output".
- **Warning rows:** errors, `outcome_unknown`, failed calls and truncation keep today's wording, on
  the row whose receipt reported them.

### 6. Rows record what was observed

A receipt row is a historical fact about one moment, never a claim about now.

- **Indicators:**
  - Live receipts render a muted `◌`, distinct from `PendingCircle`'s `○`, with the wording from
    Contract 5. TextMode gets an equivalent plain glyph.
  - Pending tool calls keep today's orange working dot and wave.
  - Errors, uncertain effects and the cancelled `■` are unchanged.
- **Independence:** a row's indicator depends only on its own receipt and tool status. Never on
  later rows, liveness, or restarts.
- **Web:**
  - Live receipts render muted, with historical wording.
  - In `codeModeDisplayTool`, "Script is still running." becomes "Running when observed.", and
    "Script cancellation is pending." becomes "Cancellation pending when observed."
  - Transport-level tool status is unchanged.

### 7. One live-scripts indicator per surface

- **What it shows:** a TUI status-line segment for cells in the current session that are still
  running.
  - Taken from `m.engine.CodeModeCells(sessionID)` entries with `Live` set and a non-terminal
    `Status`.
  - Quarantined and expired-recall summaries are excluded. Unsettled effects already surface as
    warning rows.
- **Variants,** in the order `fitStatusLine` tries them:
  - one cell: `1 script · <label>`, then `1 script`, then omitted;
  - several cells: `N scripts`, then omitted.
  - Built with `statusTextOptions`-style variants, placed beside `N bg`, muted and non-essential.
- **Snapshot:** View never calls the engine.
  - The roster snapshot is cached on the model. `CodeModeCells` takes the sessions lock plus
    per-cell locks, and View runs every 50 ms during waves.
  - The snapshot is refreshed by `Update` only: on each tick, and immediately on each start trigger
    below. So there is no one-second lag after a spawn, and no stale label after a switch.
- **Tick:**
  - A `scriptCellsTickMsg` is scheduled with `m.presentationTick(time.Second, …)`, as
    `BackgroundRunsMsg` is (`internal/tui/chat/chat.go`).
  - The tick carries a generation number. The model bumps the generation and clears the snapshot
    and the `scriptCellsTickPending` guard on session switch and on engine replacement.
  - On receipt, a tick from an old generation is ignored without touching the guard. A current tick
    clears the guard, refreshes for the current session, and reschedules only while a running cell
    remains. At most one current-generation tick is ever outstanding.
  - The schedule does not depend on footer visibility.
- **Start triggers:** each one refreshes the snapshot, then schedules a tick unless a
  current-generation tick is already pending:
  - any script lifecycle tool end;
  - session load or resume;
  - session switch;
  - `replaceEngine`;
  - process reload.
- **Engine ownership:** the implementation must confirm that `m.engine` owns the cells of
  backgrounded or re-attached runs. `chat_stop.go` already assumes it does. If it does not, read
  through the run's engine instead.
- **Web:** the Script cells panel is the indicator. No new element.

## Changes

Each phase ships on its own. Phase 1 helps the model immediately, before any renderer changes.

**Size and complexity ratchets** (`ledger/`) apply to every phase:

- Recorded oversize files (`internal/ui/tool_tracker.go`, `internal/ui/segment.go`,
  `internal/tui/chat/chat.go`, `internal/tui/chat/render.go`) stay within their recorded
  baselines. New code goes in new files; edits to those files are call lines only.
- Packages over 15,000 lines may grow at most 2%, and unrecorded packages may not cross 15,000.
  Current counts (non-test lines, 2026-12-21; re-measure before each phase):

  | Package | Lines | Limit | Consequence |
  |---|---|---|---|
  | `internal/llm/engine` | 14,999 | 15,000 (unrecorded) | engine edits must be net zero |
  | `internal/tui/chat` | 34,492 | ≈34,560 (33,883 + 2%) | wiring only: ≤ 25 lines in Phase 2, ≤ 35 in Phase 3 |
  | `internal/ui` | 11,516 | 15,000 | room for row and status logic |
  | `internal/llm/core` | 5,629 | 15,000 | room for the reserver type and roster formatting |
  | `internal/codemode` | 1,679 | 15,000 | room for IDs and the bounded draw |
  | `internal/session` | 17,709 recorded | +2% (≈354) | SQL lives in a new subpackage; the store gets one method and one migration entry |

- Every phase runs `make complexity` before finishing.
- Functions in `ledger/go-complexity-baseline.json` (for example `exec` and `codeModeHeader`, if
  recorded) may not get more complex. New branches go in helpers.

### Phase 1: engine and tool

Implementation notes: The shared normalizer folds newlines, so `spawn_script`
rejects line breaks before normalization to keep the specified single-line
rule. The store uses one insert and disambiguates a zero-row result as a
collision or a missing session. TUI chat installs the hook when building or
replacing an engine; serve installs it in the store-aware runner when it owns
the engine. The `internal/session` package was already above its 2% allowance;
the unchanged current attention schema moved to `notificationdb`. The engine
also moved its stateless receipt-budget calculation to `core` alongside the
roster formatting. The out-of-scope note below excludes cell records, not the
ID reservations explicitly required by revision 8. As specified, fallback is
engine-local; IDs issued while storage is unavailable are not guaranteed to
stay reserved after engine replacement or restart. Read-only and unsupported stores
use fallback silently; unexpected reservation errors go to the debug log. The
reservation retains request values but not request cancellation, like the cell.

- **New `internal/codemode/cellid.go`:** `NewCellID()`. The alphabet is a local
  constant, because `internal/codemode` has no in-repo dependencies and must not import the SQLite
  stack. A test in `internal/codemode` (test-only import of `agentrundb`) pins it equal to
  `agentrundb.HandleAlphabet`.
- **`internal/codemode/cellid.go`** also holds the bounded draw: `MintCellID(reserve func(string)
  (bool, error))`, which tries at most 8 candidates.
- **New `internal/session/codecelldb`:** the `session_code_cells` schema, migration, reserve and
  branch-inherit SQL, modelled on `agentrundb/handles.go`. The SQLite store gains
  `ReserveCodeCellID(ctx, sessionID, cellID) (bool, error)` as an optional interface
  (`session.CodeCellIDStore`), plus one line in branch creation.
- **`internal/llm/core`:** the `CodeModeCellIDReserver` type.
- **`internal/llm/engine`:** `SetCodeModeCellIDReserver`, the in-memory fallback set, and the
  minting call in `exec` replacing `"cm_" + core.NewSyntheticToolCallID()` (Contract 2).
- **Hosts:** the TUI chat and serve install a reserver backed by their session store.
- **Engine line budget:** every engine edit in this phase (minting call, label parameter, label on
  the cell, result literal, roster) must be offset within the package. Offset by moving an existing
  code-mode helper with no engine state out of the package, for example the roster text formatting
  in `codemode_roster.go` into `internal/llm/core`.
- **`internal/codemode/tool/exec.go`:**
  - add `label` to the `spawn_script` schema, keeping `additionalProperties: false`;
  - parse and normalize it, and drop it when invalid;
  - pass it to the controller;
  - return it from `Preview`;
  - update the `cell_id` descriptions with a short example.
- **`internal/llm/core/codemode_session.go`:**
  - `CodeModeController.ExecCodeMode` gains `label string`. It has two implementations: the engine
    `codeModeController` and the fake in `exec_test.go`.
  - `codeModeSessions.exec` gains the parameter.
  - `Engine.ExecCodeMode` keeps its signature and passes `""`, because it has 45+ positional test
    callers.
  - `CodeModeCallResult` and `CodeModeCellSummary` gain `Label`.
- **`internal/llm/core/codemode_envelope.go`:** add `CodeModeEnvelope.Label`, copied in
  `CodeModeEnvelopeFor`.
- **`internal/llm/engine`:** store the label at cell creation and copy it as described in
  Contract 3.
- **Serve:** pending cell approvals carry `SessionID` and match on session and cell (Contract 2).
- **Docs:**
  - the schema descriptions and `internal/codemode/README.md`;
  - one line in the `spawn_script` guidance in
    `internal/agents/builtin/{developer,sysadmin}/system.md` and
    `internal/contain/images/agent/bootstrap/system.md`: "give long-running cells a short `label`";
  - `docs-site/content/guides/code-mode.md`, including the ID format;
  - run `make docs` if generated references change, and `make api-types` for
    `CoreCodeModeCellSummary`.

### Phase 2: TUI rows and labels

Implementation notes: Phase 2 keeps each invocation separate and resolves titles
from its receipt or earlier spawn evidence. The tracker consults the session
roster lazily, only when starting a pending wait or cancel without earlier
evidence, and reads the same roster as the status line (including a reattached run's
engine). TUI history resolves titles in a single forward pass, retaining the latest
spawn label (even when empty) for tracker seeding. It memoizes script hashes by
message, with only matching tool results contributing script hashes. Loading or
dropping earlier history and changing a receipt invalidate the right blocks.
Histories with no saved result show `○` and `no receipt`; only live pending calls
show the working dot and wave. Untimed live receipts preserve the observed status
(e.g. `cancelling when checked`). Pending waves preserve grapheme boundaries and empty-history separators
are unstyled so script headers stay on their own clickable line. No status-line
or web changes in this phase.

- **New `internal/ui/codemode_labels.go`:** the ordered label index (Contract 4), its builder from
  `[]session.Message`, and resolution.
- **Header pipeline in `codemode_segment.go`:**
  - Build the header from plain parts: indicator, disclosure, title (label or tool name), and muted
    metadata (tool name for labelled spawns, short ID, source preview for unlabelled spawns, status,
    elapsed time).
  - Sanitize and measure the plain text, reserve the ID, status and elapsed time, then truncate the
    label and the preview.
  - Style last: bold label, muted metadata, or the pending wave. Follow the truncation approach in
    `spawn_agent_row.go` (`minSpawnLabelWidth`).
  - Truncate only plain text, before adding styles.
  - The expand-hint width check and `ScriptHeaderSpan` still see a single unwrapped first row.
  - The expanded summary line drops what the header already says.
- **Lifecycle target info:** rename `Segment.AgentTargetInfo` to `LifecycleTargetInfo`.
  - Dispatch script and agent target lookups from `tool_tracker.go`. Resolve `wait_script` and
    `cancel_script` per Contract 4 through the tracker's earlier segments, then the seeded map,
    then the roster for pending rows.
  - Refresh from the receipt on completion (`tool_tracker_codemode.go`).
- **Tracker seeding:** add `ToolTracker.SetScriptLabels(index)`. It stores the index in a small
  new-file type, the only new `ToolTracker` field.
- **Chat:**
  - Move `resetTracker` from `internal/tui/chat/chat.go` into a new
    `internal/tui/chat/script_cells.go`.
  - It seeds from the history index plus roster labels.
  - Build the history index once per message-list version, not per reset. All nine
    `resetTracker()` call sites stay unchanged.
- **History:**
  - The `Renderer` (`internal/render/chat/renderer.go`) builds the index once per history signature
    and hands it to `MessageBlockRenderer`.
  - Script rows render through `RenderCodeModeToolCall` with a new options argument that carries
    the resolved title.
  - Each block's resolved script titles are fingerprinted once, when the index is built, and the
    fingerprint joins `blockCacheKey` next to `scriptExpansionSignature`. That covers a wait gaining
    its label when the loaded window grows.
  - `renderer.go` changes go in a new `internal/render/chat/script_labels.go` wherever possible.
- **`internal/app/ask`:** uses the same tracker and gets the live behaviour. It is single-turn, so
  no seeding is needed.

### Phase 3: TUI live-scripts indicator

Implementation notes: The chat Update boundary refreshes the snapshot when the
visible session or engine changes; agent-wake Update uses the same check because
it bypasses `Model.Update`. Reattached runs can retain a different engine, so
refresh includes its roster for the current session. Expired-recall cells can
report `cancelling` just like ordinary cells; a process-local summary flag
distinguishes them without changing the wire format or growing the engine.

- **New `internal/ui/script_status.go`:** the logic, testable without a chat model:
  - a `ScriptCellsStatus` type holding the snapshot, the generation counter and the pending guard;
  - filtering summaries to running cells;
  - the segment variants.
- **`internal/tui/chat`** holds wiring only, within the package budget above:
  - `scriptCellsTickMsg` and a short handler in a new `status_scripts.go`;
  - one case line in `Update`;
  - one call line in `appendStatusModeSegments`;
  - one call per start trigger.

### Phase 4: web

Implementation note: Script cards and their summaries render eagerly; expanded tool details
load on demand to stay within the existing embedded asset budgets. The Activity sheet uses its
scoped roster immediately and polls the controls endpoint only while script cells are listed.
No Go or API changes were needed. Frontend, embed, and focused browser checks replaced
`make check-changed` while Phase 2 was being edited in the same working tree.
Review follow-up: script display text strips format controls and isolates labels from adjacent
punctuation. Legacy `exec`/`wait`/`cancel` notices are historical too; envelope stripping is
unchanged. Parsed tool snapshots and unchanged row data are reused, and only pending cards
without earlier evidence subscribe to their own roster label. Ordinary runs now split before
filtering and are keyed by their first unfiltered call, so hiding that call does not collapse the
run. Nested ordinary calls still render under their script card. Styles used only in expanded
ask-user details load with the details chunk to keep the eager CSS within budget. The cells
panel shares the cards' elapsed formatter.

- **`frontend/src/domain/code-mode.ts`:**
  - Extract one validated envelope reader. It checks `tool_call_id === tool.id` (`cell_id` for
    legacy `code_mode`) and reads the final content part or the restored result.
    - Existing envelope stripping and notices for the legacy `code_mode`/`exec`/`wait`/`cancel`
      names are retained.
    - Labels, short-ID metadata and historical wording apply only to `spawn_script`,
      `wait_script` and `cancel_script`.
  - `codeModeDisplayTool` consumes it, as do new `scriptLabels(tools, cells)` (ordered, per
    Contract 4) and `scriptTitle(tool, labels)`.
- **`frontend/src/components/Transcript.tsx`:**
  - Build the label index once per transcript, as `groupSpawnTitles` does.
  - Split each message's tool list at script lifecycle calls (Target presentation). Each script
    call renders as its own `Tool` card; other tools stay grouped.
  - Script cards get a title and summary per the row-shape table, instead of the forced `''`
    summary.
  - For validated live receipts, the card's status indicator, `done` styling and accessible status
    use the historical presentation, not "Complete".
  - Elapsed time comes from the receipt `elapsed_ms`.
  - Live receipts render muted, with "running at …" wording. The two present-tense notices become
    historical (Contract 6).
- **`frontend/src/components/ScriptCells.tsx`:**
  - The heading is the label, with the ID beside it; without a label, the ID is the heading.
  - Accessible names as in Target presentation.
  - Mount it in the Activity sheet (`ActivitySheet.tsx`), keyed by the active session ID. It is
    not mounted anywhere in production today.
  - The sheet's empty state ("No related activity in this snapshot") must not show while script
    cells are listed.
  - Short IDs repeat across sessions, so asynchronous action completions are generation-guarded
    like polling already is. Busy and error state clear on session switch.
- Follow `frontend/AGENTS.md` for formatting, lint, typecheck and build contracts.

## Tests

- **Tool:**
  - The schema includes `label` with `maxLength`.
  - An invalid label (`@`, newline, too long) runs the cell with no label.
  - `Preview` returns the label.
- **Cell IDs (`internal/codemode`, `internal/llm/engine`):**
  - New IDs match `^s[0-9a-hjkmnp-tv-z]{4}$`, and the alphabet equals `agentrundb.HandleAlphabet`.
  - With a forced generator:
    - an ID already stored for the session is redrawn, including after replacing the engine and
      after reopening the store (restart);
    - a branch inherits its source's IDs, and a new ID in the branch does not appear in the source;
    - without a reserver, the in-memory set still prevents reuse within the engine;
    - a store error falls back to the in-memory set;
    - eight collisions fail the spawn with `cell_id_unavailable`.
  - The migration applies to an existing database, following `internal/sqliteutil/README.md`.
  - Two sessions can hold the same ID without crossing: wait, cancel, roster and serve approvals
    each stay in their own session.
  - Wait and cancel on an unknown short ID, or an old `cm_call_…` ID, return `unknown`, as today.
- **Engine:**
  - The label is echoed on spawn, wait and cancel envelopes, roster summaries, expired-recall
    observations and the compaction projection.
  - An absent label omits the field.
  - The label is counted in the output budget.
- **TUI rows (`internal/ui`):**
  - Every row shape in the table, with and without a label.
  - The ID, status and elapsed time stay visible at narrow widths; the label truncates first.
  - Two cells with the same label render distinguishably.
  - A wait resolves its target from its receipt, then the latest earlier spawn, then, if pending,
    the roster.
  - A wait on an unlabelled cell stays unlabelled and shows the short ID.
  - A wait never takes a label from a spawn that appears after it.
  - Missing `elapsed_ms`: "running when checked" for live receipts, the status alone for terminal
    ones, never `0s`.
  - Live receipts get `◌` and "running at …" / "cancelling at …", including in TextMode.
  - A row's indicator depends only on its own receipt.
  - Vocabulary: no "observed", whole seconds, no collapsed call totals, no repeated summary line
    when expanded.
  - Hostile labels (ANSI, bidi, newline) are sanitized, with no escaped ANSI in headers.
  - `ScriptHeaderSpan` stays valid at narrow widths; a 34-character legacy ID stays width-bounded.
  - A failed spawn shows its argument label.
  - A spawn followed by four waits renders five rows in order, with intervening text or reasoning
    left where it was.
- **History (`internal/render/chat/codemode_test.go`):**
  - A pending or `unknown` wait in a later message resolves the earlier spawn's label.
  - Live tracker and history render the same turn identically.
  - A label-less wait whose spawn is outside the loaded window shows its ID, gains the label when
    the window expands to include the spawn, and loses it when the window shrinks (cache key).
  - Changed receipt content re-renders its block.
- **Chat (`internal/tui/chat`):**
  - A pending wait in a later turn shows the label, from history and from the roster.
  - The status-line segment narrows progressively, from label to count to omitted, and excludes
    quarantined and expired cells.
  - At most one current-generation tick is pending at a time.
  - Rapid A → B → A switching never strands the guard or shows another session's label.
  - A stale-generation tick is ignored, and the tick stops when no cell is running.
  - Start triggers refresh the snapshot immediately.
  - View never calls the engine.
- **Web:**
  - `components.test.tsx`:
    - every row shape, with label and short-ID fallbacks;
    - five script calls interleaved with ordinary tools and delegations: every script call is its
      own visible card, in order, and the ordinary tools between them stay grouped;
    - muted live receipts with historical notices, and no "Complete" indicator or accessible status;
    - an unlabelled cell's waits show the short ID;
    - missing `elapsed_ms`;
    - streaming appends keep an expanded ordinary group expanded, and nested child calls render once
      under their script card;
    - live content-parts-only versus restored results.
  - The Activity sheet renders the Script cells panel for the active session, including a live cell
    after its spawn response has ended, and a scripts-only session shows no empty-state notice.
  - `ScriptCells.test.tsx`:
    - label heading, ID shown once, both accessible-name forms;
    - switching A → B while A's cancel refresh is pending, with the same cell ID in both sessions,
      never shows A's cells under B.
  - Legacy `code_mode` envelopes are still stripped, with no labels.
- **Checks:** `make check-changed`, `make complexity`, `make plans-lint`.

## Out of scope

- Merging, folding or hiding rows of different tool calls, on any surface. This is a design
  decision, not a deferral (see Principle).
- Grouping nested child calls under the script row in the TUI. The web already nests them.
- Shortening the nested `call_…` IDs in receipts or the envelope's `tool_call_id`.
- Persisting cell records (as opposed to issued ID reservations) in the session store.
- Relabelling a running cell, and labels on `wait_script` and `cancel_script`.
- Printing labels in the model-facing developer roster.
- Nudging the model when a long cell is unlabelled, beyond the one-line guidance.
