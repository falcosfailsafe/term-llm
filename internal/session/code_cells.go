package session

import (
	"context"
	"database/sql"
	"errors"

	"github.com/term-llm/term-llm/internal/llm/core"
	"github.com/term-llm/term-llm/internal/session/codecelldb"
)

// CodeCellIDStore is the optional session store interface for script cell IDs.
// ReserveCodeCellID returns false on collision or ErrNotFound if sessions cannot reserve IDs.
type CodeCellIDStore interface {
	ReserveCodeCellID(ctx context.Context, sessionID, cellID string) (bool, error)
}

func (s *SQLiteStore) ReserveCodeCellID(ctx context.Context, sessionID, cellID string) (bool, error) {
	if s.ReadOnly() || !s.hasCodeCellIDs {
		return false, ErrNotFound
	}
	ok, err := codecelldb.Reserve(ctx, s.db, sessionID, cellID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, ErrNotFound
	}
	return ok, err
}

// CodeCellIDReserver adapts optional store support to the engine hook.
func CodeCellIDReserver(store Store) core.CodeModeCellIDReserver {
	if logging, ok := store.(*LoggingStore); ok {
		return CodeCellIDReserver(logging.Store)
	}
	cells, ok := store.(CodeCellIDStore)
	if !ok {
		return nil
	}
	return func(ctx context.Context, sessionID, cellID string) (bool, error) {
		ok, err := cells.ReserveCodeCellID(ctx, sessionID, cellID)
		if errors.Is(err, ErrNotFound) {
			return false, core.ErrCodeModeCellSessionMissing
		}
		return ok, err
	}
}
