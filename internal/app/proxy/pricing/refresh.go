package pricing

import (
	"context"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/term-llm/term-llm/internal/modelsdev"
)

const refreshTimeout = 30 * time.Second

func offline() bool { return strings.TrimSpace(os.Getenv("TERM_LLM_OFFLINE")) != "" }

// StartRefresh runs the background catalog worker until the returned function is
// called. Opening the proxy and finishing requests only load/read snapshots.
// Failed refreshes leave cached rates available and retry without delaying traffic.
func StartRefresh(ctx context.Context, catalog *modelsdev.Client) func() {
	if catalog == nil || offline() {
		return func() {}
	}
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		tick := time.NewTicker(time.Minute)
		defer tick.Stop()
		warned := false
		for {
			refresh, c := context.WithTimeout(ctx, refreshTimeout)
			err := catalog.Refresh(refresh)
			c()
			if err != nil && ctx.Err() == nil {
				if !warned {
					log.Print("proxy: models.dev refresh unavailable; keeping cached or bundled rates")
				}
				warned = true
			} else if err == nil {
				warned = false
			}
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
		}
	}()
	return func() { cancel(); <-done }
}

// RefreshNow picks up newly published models without waiting for the catalog
// TTL. On failure it returns an HTTP status and a message safe to show.
func RefreshNow(ctx context.Context, catalog *modelsdev.Client) (int, string) {
	if catalog == nil || offline() {
		return http.StatusConflict, "Price refresh is disabled by TERM_LLM_OFFLINE"
	}
	ctx, cancel := context.WithTimeout(ctx, refreshTimeout)
	defer cancel()
	before := catalog.FetchedAt()
	if err := catalog.ForceRefresh(ctx); err != nil {
		if !catalog.FetchedAt().After(before) {
			return http.StatusBadGateway, "Could not fetch prices from models.dev; keeping the current prices"
		}
		// The new prices are active; only saving them for the next start failed.
		log.Printf("proxy: %v", err)
	}
	return http.StatusOK, ""
}

// FetchedAt formats the catalog's retrieval time, or "" before the first fetch.
func FetchedAt(catalog *modelsdev.Client) string {
	if catalog == nil || catalog.FetchedAt().IsZero() {
		return ""
	}
	return catalog.FetchedAt().UTC().Format(time.RFC3339)
}
