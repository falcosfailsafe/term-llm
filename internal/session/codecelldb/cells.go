// Package codecelldb owns the durable, session-scoped script cell ID reservations.
package codecelldb

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/term-llm/term-llm/internal/sqliteutil"
)

// SchemaV82 stores only issued IDs, not cell state or output.
const SchemaV82 = `
CREATE TABLE IF NOT EXISTS session_code_cells (
 session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
 cell_id TEXT NOT NULL,
 PRIMARY KEY (session_id, cell_id)
);`

// MigrateV82 introduces script cell reservations without backfilling legacy IDs.
func MigrateV82(db sqliteutil.Executor) error {
	if _, err := db.Exec(SchemaV82); err != nil {
		return fmt.Errorf("create session_code_cells: %w", err)
	}
	return nil
}

// Reserve claims a candidate. A conflict returns false; a missing session
// returns sql.ErrNoRows. The insert itself requires the session row to exist.
func Reserve(ctx context.Context, db *sql.DB, sessionID, cellID string) (bool, error) {
	result, err := db.ExecContext(ctx, `INSERT INTO session_code_cells (session_id, cell_id)
 SELECT id, ? FROM sessions WHERE id = ? ON CONFLICT (session_id, cell_id) DO NOTHING`, cellID, sessionID)
	if err != nil {
		return false, fmt.Errorf("reserve script cell ID: %w", err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("count reserved script cell IDs: %w", err)
	}
	if rows == 1 {
		return true, nil
	}
	var exists bool
	if err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM sessions WHERE id = ?)`, sessionID).Scan(&exists); err != nil {
		return false, fmt.Errorf("check script cell session: %w", err)
	}
	if !exists {
		return false, sql.ErrNoRows
	}
	return false, nil
}

type execer interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

// Inherit records all source reservations in a new branch transaction.
func Inherit(ctx context.Context, q execer, branchID, sourceID string) error {
	if _, err := q.ExecContext(ctx, `INSERT INTO session_code_cells (session_id, cell_id)
 SELECT ?, cell_id FROM session_code_cells WHERE session_id = ?`, branchID, sourceID); err != nil {
		return fmt.Errorf("inherit branch script cell IDs: %w", err)
	}
	return nil
}
