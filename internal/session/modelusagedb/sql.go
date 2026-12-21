// Package modelusagedb owns the per-model session usage table and its SQL.
package modelusagedb

import (
	"fmt"

	"github.com/term-llm/term-llm/internal/sqliteutil"
)

// SchemaV58 is applied as the v58 migration, as part of the canonical
// schema for fresh databases, and again by the v59 migration for databases that
// reached 58 without it. It carries the v59 timing columns too, so the v59
// migration only has to ALTER a table that predates them.
const SchemaV58 = `
CREATE TABLE IF NOT EXISTS session_model_usage (
 session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
 model TEXT NOT NULL,
 kind TEXT NOT NULL,
 input_tokens INTEGER NOT NULL DEFAULT 0,
 output_tokens INTEGER NOT NULL DEFAULT 0,
 cached_input_tokens INTEGER NOT NULL DEFAULT 0,
 cache_write_tokens INTEGER NOT NULL DEFAULT 0,
 llm_turns INTEGER NOT NULL DEFAULT 0,
 tool_calls INTEGER NOT NULL DEFAULT 0,
 llm_ms INTEGER NOT NULL DEFAULT 0,
 tool_ms INTEGER NOT NULL DEFAULT 0,
 updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
 PRIMARY KEY(session_id, model, kind)
);
`

// oneHourColumn counts the part of cache_write_tokens written to a one-hour
// cache. Rows from before v83 only had five-minute writes.
const oneHourColumn = "cache_write_1h_tokens"

// AddOneHourColumnV83 follows SchemaV58, whose released text is frozen.
const AddOneHourColumnV83 = `
ALTER TABLE session_model_usage ADD COLUMN ` + oneHourColumn + ` INTEGER NOT NULL DEFAULT 0;`

// MigrateV83 adds the one-hour cache write counter without a backfill.
func MigrateV83(db sqliteutil.Executor) error {
	exists, err := sqliteutil.ColumnExists(db, "session_model_usage", oneHourColumn)
	if err != nil {
		return fmt.Errorf("inspect session_model_usage.%s: %w", oneHourColumn, err)
	}
	if exists {
		return nil
	}
	if _, err := db.Exec(AddOneHourColumnV83); err != nil {
		return fmt.Errorf("add session_model_usage.%s: %w", oneHourColumn, err)
	}
	return nil
}

// RecordSQL adds one share of usage to a session, model and kind.
const RecordSQL = `
INSERT INTO session_model_usage (
       session_id, model, kind,
       input_tokens, output_tokens, cached_input_tokens, cache_write_tokens, cache_write_1h_tokens,
       llm_turns, tool_calls, llm_ms, tool_ms, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(session_id, model, kind) DO UPDATE SET
       input_tokens = input_tokens + excluded.input_tokens,
       output_tokens = output_tokens + excluded.output_tokens,
       cached_input_tokens = cached_input_tokens + excluded.cached_input_tokens,
       cache_write_tokens = cache_write_tokens + excluded.cache_write_tokens,
       cache_write_1h_tokens = cache_write_1h_tokens + excluded.cache_write_1h_tokens,
       llm_turns = llm_turns + excluded.llm_turns,
       tool_calls = tool_calls + excluded.tool_calls,
       llm_ms = llm_ms + excluded.llm_ms,
       tool_ms = tool_ms + excluded.tool_ms,
       updated_at = excluded.updated_at`

// ListSQL selects a session's rows, largest first. A read-only connection can
// be open on an older schema without the one-hour counter.
func ListSQL(db sqliteutil.Executor, readOnly bool) string {
	oneHour := oneHourColumn
	if readOnly {
		if exists, err := sqliteutil.ColumnExists(db, "session_model_usage", oneHourColumn); err == nil && !exists {
			oneHour = "0"
		}
	}
	return `
SELECT model, kind, input_tokens, output_tokens, cached_input_tokens,
       cache_write_tokens, ` + oneHour + `, llm_turns, tool_calls, llm_ms, tool_ms
FROM session_model_usage
WHERE session_id = ?
ORDER BY (input_tokens + output_tokens + cached_input_tokens + cache_write_tokens) DESC,
         model ASC, kind ASC`
}
