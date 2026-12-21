package session

import "github.com/term-llm/term-llm/internal/session/promptcachedb"

// PromptCache returns the per-session prompt cache settings of store, or nil
// without writable session storage.
func PromptCache(store Store) *promptcachedb.Store {
	switch s := store.(type) {
	case *LoggingStore:
		return PromptCache(s.Store)
	case *SQLiteStore:
		if s != nil && !s.ReadOnly() {
			return promptcachedb.New(s.db)
		}
	}
	return nil
}
