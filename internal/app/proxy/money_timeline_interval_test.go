package proxy

import (
	"encoding/json"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/term-llm/term-llm/internal/app/proxy/moneytimeline"
	"github.com/term-llm/term-llm/internal/app/proxy/usagetap"
)

func TestTimelineIntervalAPIExplainsABar(t *testing.T) {
	s := testService(t)
	cookie, csrf := loginAdmin(t, s)
	at := time.Now().Add(-time.Second)
	charge := timelineCharge("USD", 1500)
	charge.Provider = "work"
	charge.Usage = &ObservedUsage{Protocol: usagetap.Messages, Usage: usagetap.Usage{Model: "claude", Input: 10, Output: 5, Source: usagetap.Reported}}
	insertTimelineEvidence(t, s, "work", at, charge)
	insertTimelineEvidence(t, s, "other", at, timelineCharge("USD", 9000))

	w := adminRequest(s, http.MethodGet, "timeline?range=7d&timezone=Asia%2FKathmandu&scope_provider=work", nil, cookie, csrf)
	// The client only passes a bucket's own times back.
	var chart struct {
		Grain   string
		Buckets []struct {
			Start, End string
			Series     []moneytimeline.Series
		}
	}
	if err := json.Unmarshal(w.Body.Bytes(), &chart); err != nil || w.Code != http.StatusOK {
		t.Fatalf("timeline status %d: %v", w.Code, err)
	}
	var explained int64
	for _, bucket := range chart.Buckets {
		q := url.Values{"start": {bucket.Start}, "end": {bucket.End}, "grain": {chart.Grain}, "currency": {"USD"}, "scope_provider": {"work"}}
		w := adminRequest(s, http.MethodGet, "timeline/interval?"+q.Encode(), nil, cookie, csrf)
		var got moneytimeline.Interval
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != http.StatusOK {
			t.Fatalf("interval status %d: %s", w.Code, w.Body)
		}
		var want int64
		for _, series := range bucket.Series {
			want += series.Costs[0].Micros
		}
		if got.Total.Micros != want {
			t.Errorf("interval from %s explains %d micros, bar shows %d", bucket.Start, got.Total.Micros, want)
		}
		explained += got.Total.Completions
	}
	if explained != 1 {
		t.Errorf("explained %d completions, want 1", explained)
	}
}

func TestTimelineIntervalAPIRejects(t *testing.T) {
	s := testService(t)
	cookie, csrf := loginAdmin(t, s)
	const valid = "timeline/interval?start=2026-12-22T06%3A00%3A00Z&end=2026-12-22T07%3A00%3A00Z&grain=hour&currency=USD"
	for _, tc := range []struct {
		name, method, path string
		signedIn           bool
		want               int
	}{
		{"valid", http.MethodGet, valid, true, 200},
		{"signed out", http.MethodGet, valid, false, 401},
		{"write", http.MethodPost, valid, true, 405},
		{"no query", http.MethodGet, "timeline/interval", true, 400},
		{"repeated scope", http.MethodGet, valid + "&scope_client=a&scope_client=b", true, 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			session := cookie
			if !tc.signedIn {
				session = nil
			}
			if w := adminRequest(s, tc.method, tc.path, nil, session, csrf); w.Code != tc.want {
				t.Fatalf("status %d, want %d: %s", w.Code, tc.want, w.Body)
			}
		})
	}
}
