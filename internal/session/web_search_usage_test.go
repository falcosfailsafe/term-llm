package session

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/term-llm/term-llm/internal/llm/core"
	"github.com/term-llm/term-llm/internal/session/modelusagedb"
	"github.com/term-llm/term-llm/internal/sqliteutil"
)

func TestWebSearchMigrationV84(t *testing.T) {
	store, path := newPromptCacheStore(t, "chat")
	ctx := context.Background()
	fresh, err := sqliteutil.SchemaSignature(ctx, store.db)
	if err != nil {
		t.Fatal(err)
	}
	usage := NewModelUsage("claude-opus-5-6", ModelUsageMain, core.Usage{InputTokens: 1, CacheWriteTokens: 40, CacheWrite1hTokens: 30}, 1, 0)
	if err := store.RecordModelUsage(ctx, "chat", usage); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec(`ALTER TABLE session_model_usage DROP COLUMN web_search_requests; UPDATE schema_version SET version = 83`); err != nil {
		t.Fatal(err)
	}

	// A read-only connection can't migrate, and must still list usage.
	readOnly, err := NewSQLiteStore(Config{Enabled: true, Path: path, ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	rows, err := readOnly.ListModelUsage(ctx, "chat")
	if err != nil || len(rows) != 1 || rows[0].CacheWrite1hTokens != 30 || rows[0].WebSearchRequests != 0 {
		t.Fatalf("read-only v83 usage=%+v err=%v", rows, err)
	}
	_ = readOnly.Close()

	// A failed migration leaves v83 intact, then the retry completes.
	original := migrations
	t.Cleanup(func() { migrations = original })
	migrations = append([]migration(nil), original...)
	for i := range migrations {
		if migrations[i].version == 84 {
			migrations[i].up = func(db schemaExecutor) error {
				if err := modelusagedb.MigrateV84(db); err != nil {
					return err
				}
				return errors.New("injected v84 failure after DDL")
			}
		}
	}
	if err := initSchema(store.db); err == nil {
		t.Fatal("injected migration failure was ignored")
	}
	var version int
	if err := store.db.QueryRow(`SELECT version FROM schema_version`).Scan(&version); err != nil || version != 83 {
		t.Fatalf("version after failure = %d %v", version, err)
	}
	if exists, err := sqliteutil.ColumnExists(store.db, "session_model_usage", "web_search_requests"); err != nil || exists {
		t.Fatalf("v84 column survived rollback: %v %v", exists, err)
	}
	migrations = original
	if err := initSchema(store.db); err != nil {
		t.Fatal(err)
	}
	upgraded, err := sqliteutil.SchemaSignature(ctx, store.db)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(fresh, upgraded) {
		t.Fatalf("upgraded schema differs:\n%v\n%v", fresh, upgraded)
	}

	usage.WebSearchRequests = 2
	for range 2 {
		if err := store.RecordModelUsage(ctx, "chat", usage); err != nil {
			t.Fatal(err)
		}
	}
	rows, err = store.ListModelUsage(ctx, "chat")
	if err != nil || len(rows) != 1 || rows[0].WebSearchRequests != 4 || rows[0].CacheWrite1hTokens != 90 {
		t.Fatalf("usage=%+v err=%v", rows, err)
	}
}

func TestChildWebSearches(t *testing.T) {
	store, _ := newPromptCacheStore(t, "parent")
	ctx := context.Background()
	for id, parent := range map[string]string{"searched": "parent", "quiet": "parent", "other": ""} {
		if err := store.Create(ctx, &Session{ID: id, ParentID: parent, Provider: "mock", Model: "mock"}); err != nil {
			t.Fatal(err)
		}
	}
	for id, searches := range map[string]int{"parent": 1, "searched": 2, "quiet": 0, "other": 5} {
		for _, kind := range []ModelUsageKind{ModelUsageMain, ModelUsageSubagent} {
			if err := store.RecordModelUsage(ctx, id, NewModelUsage("m", kind, core.Usage{InputTokens: 1, WebSearchRequests: searches}, 1, 0)); err != nil {
				t.Fatal(err)
			}
		}
	}
	got, err := ChildWebSearches(ctx, NewLoggingStore(store, nil), "parent")
	if err != nil || !reflect.DeepEqual(got, map[string]int{"searched": 4}) {
		t.Fatalf("searches=%v err=%v", got, err)
	}
	if got, err := ChildWebSearches(ctx, &NoopStore{}, "parent"); err != nil || len(got) != 0 {
		t.Fatalf("noop searches=%v err=%v", got, err)
	}
}
