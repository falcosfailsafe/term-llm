package moneytimeline

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/term-llm/term-llm/internal/app/proxy/pricing"
	"github.com/term-llm/term-llm/internal/app/proxy/usagetap"
)

var intervalStart = time.Date(2026, 12, 22, 6, 0, 0, 0, time.UTC)

// Prices per million tokens: 4 in, 20 out, 0.20 read, 5 and 8 written.
var testCard = pricing.MoneyRate{
	Provider: "p", Model: "claude", Tier: "standard", Currency: "USD", Source: "fixture", AsOf: "2026-10-01",
	Input: new(int64(4_000_000)), Output: new(int64(20_000_000)), CacheRead: new(int64(200_000)),
	CacheWrite: new(int64(5_000_000)), CacheWrite1h: new(int64(8_000_000)),
}

// call is one completion in a test, a number of seconds into the interval.
type call struct {
	at, took                    int
	client, provider, model     string
	input, read, w5, w1h, out   int64
	thinking                    int64
	sent                        int64
	finish                      string
	protocol                    usagetap.Protocol
	plan, noRequest, noLifetime bool
	metaOnlyLifetime            bool
	edit                        func(*MoneyRecord)
}

func intervalFixture(t *testing.T) *sql.DB {
	t.Helper()
	db := rollupFixture(t)
	execRollup(t, db, `CREATE TABLE requests(seq INTEGER PRIMARY KEY AUTOINCREMENT,id TEXT UNIQUE NOT NULL,started INTEGER NOT NULL,caller TEXT NOT NULL,route TEXT NOT NULL,data TEXT NOT NULL);
 CREATE INDEX requests_time ON requests(started,seq);`)
	return db
}

func insertCall(t *testing.T, db *sql.DB, id string, c call) {
	t.Helper()
	if c.client == "" {
		c.client = "laptop"
	}
	if c.provider == "" {
		c.provider = "p"
	}
	if c.model == "" {
		c.model = "claude"
	}
	if c.protocol == "" {
		c.protocol = usagetap.Messages
	}
	if c.took == 0 {
		c.took = 2
	}
	at := intervalStart.Add(time.Duration(c.at) * time.Second)
	usage := &usagetap.ObservedUsage{Protocol: c.protocol, Usage: usagetap.Usage{
		Input: c.input, CachedInput: c.read, CacheWrite: c.w5 + c.w1h, CacheWrite1h: &c.w1h, Output: c.out,
		Reasoning: c.thinking, Model: c.model, Tier: "standard", Source: usagetap.Reported, Turns: 1,
	}}
	if c.noLifetime || c.metaOnlyLifetime {
		usage.Usage.CacheWrite1h = nil
	}
	if c.protocol != usagetap.Messages {
		usage.Usage.Input += c.read // these protocols count cached input twice
		usage.Usage.CacheWrite, usage.Usage.CacheWrite1h = -1, nil
	}
	card := testCard
	card.Provider, card.Model = c.provider, c.model
	in := pricing.InputFromUsage(pricing.MoneyInput{Billing: "pay_as_you_go", Provider: c.provider}, *usage)
	money := pricing.CalculateMoney(in, []pricing.MoneyRate{card})
	if c.plan {
		in.Billing = "plan"
		money = pricing.CalculateMoney(in, []pricing.MoneyRate{card})
	}
	rec := MoneyRecord{Started: at, DeviceID: c.client, Device: c.client, Provider: c.provider, Money: money, Usage: usage}
	if c.edit != nil {
		c.edit(&rec)
	}
	data, err := json.Marshal(rec)
	if err != nil {
		t.Fatal(err)
	}
	execRollup(t, db, "INSERT INTO money_history VALUES(?,?,?,?,?)", id, at.UnixMilli(), c.client, c.provider, string(data))
	if c.noRequest {
		return
	}
	detail := map[string]any{
		"caller_id": c.client, "provider": c.provider, "outcome": "complete", "sent": c.sent,
		"first_byte_ms": 500, "total_ms": c.took * 1000, "usage": rec.Usage,
		"response_meta": usagetap.ResponseMetadata{State: "observed", Finish: c.finish},
	}
	if c.metaOnlyLifetime {
		detail["response_meta"] = usagetap.ResponseMetadata{State: "observed", CacheWrite5m: &c.w5, CacheWrite1h: &c.w1h}
	}
	raw, err := json.Marshal(detail)
	if err != nil {
		t.Fatal(err)
	}
	execRollup(t, db, "INSERT INTO requests(id,started,caller,route,data) VALUES(?,?,?,?,?)", id, at.UnixMilli(), c.client, c.provider, string(raw))
}

func readTestInterval(t *testing.T, db *sql.DB, scope Scope) Interval {
	t.Helper()
	out, err := ReadInterval(t.Context(), db, IntervalQuery{Start: intervalStart, End: intervalStart.Add(time.Hour), Step: time.Minute, Currency: "USD", Scope: scope})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// A bar and its explanation must never disagree about what was spent.
func TestIntervalReconcilesWithItsBar(t *testing.T) {
	db := intervalFixture(t)
	start := time.Date(2026, 10, 30, 0, 0, 0, 0, time.UTC)
	rng := rand.New(rand.NewPCG(3, 9))
	for i := range 400 {
		insertRollup(t, db, fmt.Sprintf("%04d", i), start.UnixMilli()+rng.Int64N(2*86_400_000), rng.IntN(60))
	}
	execRollup(t, db, "INSERT INTO money_history VALUES('bad',?,'c','r','{')", start.UnixMilli()+5)
	for _, scope := range []Scope{nil, {"provider": "p1"}, {"client": "d1\x00tag1"}, {"model": "model:m2", "provider": "p0"}} {
		sel := Selection{Range: "custom", From: "2026-10-30", To: "2026-10-31"}
		chart, err := sel.Calendar(time.Date(2026, 11, 3, 0, 0, 0, 0, time.UTC), time.UTC)
		if err != nil {
			t.Fatal(err)
		}
		if chart, err = Read(t.Context(), db, chart, "total", scope); err != nil {
			t.Fatal(err)
		}
		for _, bucket := range chart.Buckets {
			for _, currency := range []string{"USD", "AUD", "EUR"} {
				got, err := ReadInterval(t.Context(), db, IntervalQuery{Start: bucket.Start, End: bucket.End, Step: 30 * time.Minute, Currency: currency, Scope: scope})
				if err != nil {
					t.Fatal(err)
				}
				var want int64
				for _, series := range bucket.Series {
					for _, cost := range series.Costs {
						if cost.Currency == currency {
							want += cost.Micros
						}
					}
				}
				var lines, bins int64
				for _, line := range got.Lines {
					lines += line.Micros
					for _, bin := range line.Bins {
						bins += bin.Input + bin.Output + bin.CacheRead + bin.NewContext + bin.Rewritten + bin.Whole
					}
				}
				if got.Total.Micros != want || lines != want || bins != want {
					t.Errorf("%v %s %s: total %d, lines %d, bins %d, bar %d", scope, bucket.Label, currency, got.Total.Micros, lines, bins, want)
				}
			}
		}
	}
}

func TestIntervalItemizesFrozenCosts(t *testing.T) {
	spend := func(tokens, micros, rate int64) IntervalSpend {
		return IntervalSpend{Tokens: tokens, Micros: micros, Rate: &rate}
	}
	for _, tc := range []struct {
		name  string
		calls []call
		want  func(*IntervalSummary)
	}{
		{"every kind of token", []call{{input: 1000, read: 50_000, w5: 2000, w1h: 3000, out: 400, thinking: 100}}, func(s *IntervalSummary) {
			s.Micros = 4000 + 10_000 + 10_000 + 24_000 + 8000
			s.Parts.Input, s.Parts.CacheRead = spend(1000, 4000, 4_000_000), spend(50_000, 10_000, 200_000)
			s.Parts.CacheWrite5m, s.Parts.CacheWrite1h = spend(2000, 10_000, 5_000_000), spend(3000, 24_000, 8_000_000)
			s.Parts.Output, s.Parts.Thinking = spend(400, 8000, 20_000_000), IntervalSpend{Tokens: 100, Micros: 2000}
		}},
		{"plan estimates", []call{{plan: true, read: 50_000}}, func(s *IntervalSummary) {
			s.Micros, s.Parts.CacheRead = 10_000, spend(50_000, 10_000, 200_000)
		}},
		// Priced before lifetimes were known, so the 1h writes cost the ordinary rate.
		{"lifetimes known only afterwards", []call{{metaOnlyLifetime: true, w1h: 3000}}, func(s *IntervalSummary) {
			s.Micros, s.Parts.CacheWrite1h = 15_000, spend(3000, 15_000, 5_000_000)
		}},
		{"unknown lifetimes", []call{{noLifetime: true, w5: 3000}}, func(s *IntervalSummary) {
			s.Micros, s.Parts.CacheWrite = 15_000, spend(3000, 15_000, 5_000_000)
		}},
		{"two prices for one kind", []call{{metaOnlyLifetime: true, w1h: 1000}, {at: 5, w1h: 1000}}, func(s *IntervalSummary) {
			s.Completions, s.Micros = 2, 13_000
			s.Parts.CacheWrite1h = IntervalSpend{Tokens: 2000, Micros: 13_000, MixedRates: true}
		}},
		{"charges stay whole", []call{{input: 1000, edit: func(r *MoneyRecord) {
			r.Money = pricing.Money{Billing: "pay_as_you_go", Kind: "charged", Amount: new(int64(777)), Currency: "USD", Source: "invoice", AsOf: "2026-10-01"}
		}}}, func(s *IntervalSummary) {
			s.Micros, s.Parts.WholeMicros, s.Parts.Input = 777, 777, IntervalSpend{Tokens: 1000}
		}},
		// A split that does not add up to what was stored would be a guess.
		{"unreproducible amounts stay whole", []call{{input: 1000, edit: func(r *MoneyRecord) { *r.Money.Amount++ }}}, func(s *IntervalSummary) {
			s.Micros, s.Parts.WholeMicros, s.Parts.Input = 4001, 4001, IntervalSpend{Tokens: 1000}
		}},
		{"no price", []call{{input: 1000, edit: func(r *MoneyRecord) { r.Money = pricing.Money{Billing: "pay_as_you_go", Kind: "unpriced"} }}}, func(s *IntervalSummary) {
			s.Unpriced, s.Parts.Input = 1, IntervalSpend{Tokens: 1000}
		}},
		{"another currency", []call{{input: 1000, edit: func(r *MoneyRecord) { r.Money.Currency = "AUD" }}}, func(s *IntervalSummary) {
			s.OtherCurrency, s.Parts.Input = 1, IntervalSpend{Tokens: 1000}
		}},
		{"local models are free", []call{{input: 1000, edit: func(r *MoneyRecord) { r.Money = pricing.Money{Billing: "local", Kind: "none"} }}}, func(s *IntervalSummary) {
			s.Parts.Input = IntervalSpend{Tokens: 1000}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := intervalFixture(t)
			for i, c := range tc.calls {
				insertCall(t, db, fmt.Sprint(i), c)
			}
			want := IntervalSummary{Completions: 1}
			tc.want(&want)
			got := readTestInterval(t, db, nil).Total
			// Only the parts under test need their listed prices spelled out.
			for _, part := range reflect.ValueOf(&got.Parts).Elem().Fields() {
				if spend, ok := part.Interface().(IntervalSpend); ok && spend.Tokens == 0 {
					part.SetZero()
				}
			}
			if !reflect.DeepEqual(got, want) {
				g, _ := json.Marshal(got)
				w, _ := json.Marshal(want)
				t.Errorf("got  %s\nwant %s", g, w)
			}
		})
	}
}

func TestIntervalListsThePriceOfUnusedWrites(t *testing.T) {
	for _, metaOnly := range []bool{false, true} {
		db := intervalFixture(t)
		insertCall(t, db, "a", call{w5: 3000, metaOnlyLifetime: metaOnly})
		long := readTestInterval(t, db, nil).Lines[0].Parts.CacheWrite1h
		if long.Rate == nil || *long.Rate != 8_000_000 || long.Tokens != 0 {
			t.Errorf("one-hour writes = %+v, want no tokens at the listed price", long)
		}
	}
}

func TestIntervalFollowsConversations(t *testing.T) {
	type link struct {
		conversation int // 0 when not followed
		did          Did
		rewritten    int64
	}
	for _, tc := range []struct {
		name    string
		calls   []call
		want    []link // of the completions inside the interval
		resumed bool
		bands   IntervalRewrites
	}{
		{"reads what the last one cached", []call{
			{at: 0, w5: 20_000, out: 500, sent: 1},
			{at: 10, read: 20_000, w5: 1000, out: 500, sent: 2},
			{at: 20, read: 21_000, w5: 1000, out: 500, sent: 3},
		}, []link{{1, DidStart, 0}, {1, DidOutput, 0}, {1, DidOutput, 0}}, false, IntervalRewrites{}},
		{"writes it again while still cached", []call{
			{at: 0, w5: 20_000, out: 500, sent: 1},
			{at: 10, read: 20_000, w5: 1000, out: 500, sent: 2},
			{at: 100, w5: 22_000, out: 500, sent: 3},
		}, []link{{1, DidStart, 0}, {1, DidOutput, 0}, {1, DidRewrite, 21_000}}, false,
			IntervalRewrites{Under5m: RewriteBand{Count: 1, Tokens: 21_000, AddedMicros: 100_800, Unexpired: 1}}},
		{"writes it again after a short cache expired", []call{
			{at: 0, w5: 20_000, out: 500, sent: 1},
			{at: 10, read: 20_000, w5: 1000, out: 500, sent: 2},
			{at: 600, read: 5000, w5: 17_000, out: 500, sent: 3},
		}, []link{{1, DidStart, 0}, {1, DidOutput, 0}, {1, DidRewrite, 16_000}}, false,
			IntervalRewrites{Under1h: RewriteBand{Count: 1, Tokens: 16_000, AddedMicros: 76_800}}},
		{"should have kept a one-hour cache", []call{
			{at: 0, w1h: 20_000, out: 500, sent: 1},
			{at: 10, read: 20_000, w1h: 1000, out: 500, sent: 2},
			{at: 600, w1h: 22_000, out: 500, sent: 3},
		}, []link{{1, DidStart, 0}, {1, DidOutput, 0}, {1, DidRewrite, 21_000}}, false,
			IntervalRewrites{Under1h: RewriteBand{Count: 1, Tokens: 21_000, AddedMicros: 163_800, Unexpired: 1}}},
		{"resumes from before the interval", []call{
			{at: -7300, w5: 20_000, out: 500, sent: 1},
			{at: -7200, read: 20_000, w5: 1000, out: 500, sent: 2},
			{at: 60, w5: 22_000, out: 500, sent: 3},
		}, []link{{1, DidRewrite, 21_000}}, true,
			IntervalRewrites{Over1h: RewriteBand{Count: 1, Tokens: 21_000, AddedMicros: 100_800}}},
		{"forgets a conversation after a day", []call{
			{at: -86_390, w5: 20_000, out: 500, sent: 1},
			{at: -86_380, read: 20_000, w5: 1000, out: 500, sent: 2},
			{at: 60, w5: 22_000, out: 500, sent: 3},
		}, []link{{1, DidStart, 0}}, false, IntervalRewrites{}},
		{"needs more than a similar size", []call{
			{at: 0, w5: 20_000, out: 500, sent: 5},
			{at: 10, w5: 21_000, out: 500, sent: 6}, // a single completion proves too little
			{at: 20, read: 21_000, w5: 100, out: 500, sent: 7},
			{at: 30, w5: 21_700, out: 500, sent: 1}, // requests only grow
		}, []link{{1, DidStart, 0}, {2, DidStart, 0}, {2, DidOutput, 0}, {3, DidStart, 0}}, false, IntervalRewrites{}},
		{"keeps clients, models and concurrent calls apart", []call{
			{at: 0, took: 60, w5: 20_000, sent: 1},
			{at: 10, read: 20_000, w5: 100, sent: 2}, // the first has not finished
			{at: 90, client: "phone", read: 20_000, w5: 100, sent: 2},
			{at: 91, model: "haiku", read: 20_000, w5: 100, sent: 2},
		}, []link{{1, DidStart, 0}, {2, DidStart, 0}, {3, DidStart, 0}, {4, DidStart, 0}}, false, IntervalRewrites{}},
		{"does not trace other protocols or partial usage", []call{
			{at: 0, protocol: usagetap.Responses, input: 100, read: 5000, out: 900},
			{at: 1, w5: 20_000, edit: func(r *MoneyRecord) { r.Usage.Usage.Source = usagetap.Partial }},
			{at: 2, w5: 20_000, noRequest: true},
		}, []link{{0, DidOutput, 0}, {0, DidWrite, 0}, {0, DidWrite, 0}}, false, IntervalRewrites{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := intervalFixture(t)
			for i, c := range tc.calls {
				insertCall(t, db, fmt.Sprintf("%02d", i), c)
			}
			query := IntervalQuery{Start: intervalStart, End: intervalStart.Add(time.Hour), Step: time.Minute, Currency: "USD"}
			tx, err := db.Begin()
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback()
			list, _, err := intervalCompletions(t.Context(), tx, query)
			if err != nil {
				t.Fatal(err)
			}
			earlier, err := earlierCompletions(t.Context(), tx, query.Start, list)
			if err != nil {
				t.Fatal(err)
			}
			found := follow(earlier, list)
			number := map[*conversation]int{}
			for i, v := range found {
				number[v] = i + 1
				if v.resumed != tc.resumed {
					t.Errorf("conversation %d resumed = %v", i+1, v.resumed)
				}
			}
			var got []link
			for _, c := range list {
				got = append(got, link{number[c.conversation], c.did(), c.rewritten})
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("links = %+v\nwant    %+v", got, tc.want)
			}
			var bands IntervalRewrites
			for _, line := range summarizeInterval(query, list, found, nil).Lines {
				if line.Rewrites != (IntervalRewrites{}) {
					bands = line.Rewrites
				}
			}
			if bands != tc.bands {
				t.Errorf("rewrites = %+v\nwant       %+v", bands, tc.bands)
			}
		})
	}
}

func TestIntervalSummarizesLines(t *testing.T) {
	db := intervalFixture(t)
	insertCall(t, db, "a", call{at: 0, took: 2, w5: 20_000, out: 300, sent: 1, finish: "tool_use"})
	insertCall(t, db, "b", call{at: 61, took: 3, read: 20_000, w5: 1000, out: 600, sent: 2, finish: "tool_use"})
	insertCall(t, db, "c", call{at: 65, took: 4, read: 21_000, w5: 1000, out: 20, sent: 3, finish: "end_turn"})
	insertCall(t, db, "gemini", call{at: 70, provider: "g", model: "gemini", protocol: usagetap.Gemini, input: 100, finish: "STOP"})
	insertCall(t, db, "old1", call{at: 80, provider: "g", model: "gemini", protocol: usagetap.Gemini, input: 100, noRequest: true})
	insertCall(t, db, "old2", call{at: 81, provider: "g", model: "gemini", protocol: usagetap.Gemini, input: 100, noRequest: true})
	insertCall(t, db, "error", call{at: 90, provider: "g", edit: func(r *MoneyRecord) { r.Usage, r.Money = nil, pricing.Money{Billing: "plan", Kind: "unmeasured"} }})
	got := readTestInterval(t, db, nil)
	if len(got.Lines) != 2 || got.Lines[0].Model != "claude" || got.Total.Completions != 6 || got.Undetailed != 2 {
		t.Fatalf("lines = %+v, undetailed %d", got.Lines, got.Undetailed)
	}
	if want := []ProviderCount{{"g", 1}}; !reflect.DeepEqual(got.OtherRequests, want) {
		t.Errorf("other requests = %v, want %v", got.OtherRequests, want)
	}
	claude, gemini := got.Lines[0], got.Lines[1]
	if claude.CalledTools != 2 || claude.Finished != 1 || claude.Conversations != 1 || claude.Traced != 3 || !claude.ReportsWrites {
		t.Errorf("claude = %+v", claude)
	}
	if claude.MedianContext != 21_000 || *claude.MedianFirstByteMS != 500 || *claude.MedianTokensPerSecond != 240 {
		t.Errorf("medians = %d %d %d", claude.MedianContext, *claude.MedianFirstByteMS, *claude.MedianTokensPerSecond)
	}
	if len(claude.Bins) != 2 || claude.Bins[1].Index != 1 || claude.Bins[1].Completions != 2 || claude.Bins[1].NewContext != 10_000 {
		t.Errorf("bins = %+v", claude.Bins)
	}
	// Gemini says STOP even when it calls a tool.
	if gemini.Finished != 0 || gemini.ReportsWrites || gemini.Traced != 0 || gemini.Completions != 3 {
		t.Errorf("gemini = %+v", gemini)
	}
	if gemini.MedianFirstByteMS != nil {
		t.Errorf("first byte = %d ms from one of three completions", *gemini.MedianFirstByteMS)
	}
	if first := got.Heaviest[0]; first.Did != DidStart || first.Conversation != 1 || first.Line != 0 || first.DurationMS != 2000 {
		t.Errorf("heaviest = %+v", first)
	}
	if scoped := readTestInterval(t, db, Scope{"provider": "g"}); len(scoped.Lines) != 1 || len(scoped.Conversations) != 0 {
		t.Errorf("scoped = %+v", scoped)
	}
}

func TestIntervalBoundsConversations(t *testing.T) {
	db := intervalFixture(t)
	for i := range maxConversations + 3 {
		insertCall(t, db, fmt.Sprintf("%03d", i), call{at: i, client: fmt.Sprint("client", i), w5: int64(100_000 - i*1000), sent: 1})
	}
	got := readTestInterval(t, db, nil)
	if len(got.Conversations) != maxConversations || got.Conversations[0].Micros != 500_000 {
		t.Fatalf("%d conversations, first costs %d", len(got.Conversations), got.Conversations[0].Micros)
	}
	want := MoreConversations{Conversations: 3, ConversationSummary: ConversationSummary{Completions: 3, Micros: (60_000 + 59_000 + 58_000) * 5}}
	if got.More == nil || *got.More != want {
		t.Errorf("more = %+v, want %+v", got.More, want)
	}
	if got.Lines[0].Conversations != maxConversations+3 {
		t.Errorf("line counts %d conversations", got.Lines[0].Conversations)
	}
}

func TestIntervalCancelled(t *testing.T) {
	db := intervalFixture(t)
	insertCall(t, db, "a", call{w5: 10})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := ReadInterval(ctx, db, IntervalQuery{Start: intervalStart, End: intervalStart.Add(time.Hour), Step: time.Minute, Currency: "USD"}); !errors.Is(err, ctx.Err()) {
		t.Errorf("error = %v, want %v", err, ctx.Err())
	}
}

func TestParseIntervalQuery(t *testing.T) {
	const valid = "start=2026-12-22T17%3A00%3A00%2B11%3A00&end=2026-12-22T18%3A00%3A00%2B11%3A00&grain=hour&currency=USD"
	parse := func(raw string) (IntervalQuery, error) {
		query, err := url.ParseQuery(raw)
		if err != nil {
			t.Fatal(err)
		}
		return ParseIntervalQuery(query)
	}
	got, err := parse(valid + "&scope_client=a%00b&scope_model=")
	if err != nil {
		t.Fatal(err)
	}
	if !got.Start.Equal(intervalStart) || got.End.Sub(got.Start) != time.Hour || got.Step != time.Minute || !reflect.DeepEqual(got.Scope, Scope{"client": "a\x00b", "model": ""}) {
		t.Errorf("query = %+v", got)
	}
	for name, raw := range map[string]string{
		"missing":         strings.Replace(valid, "currency=USD", "", 1),
		"repeated":        valid + "&grain=day",
		"repeated scope":  valid + "&scope_client=a&scope_client=a",
		"not a time":      strings.Replace(valid, "start=2026", "start=soon", 1),
		"backwards":       strings.Replace(valid, "18%3A00", "16%3A00", 1),
		"too long":        strings.Replace(valid, "end=2026-12-22", "end=2026-12-31", 1),
		"unknown grain":   strings.Replace(valid, "grain=hour", "grain=month", 1),
		"not a currency":  strings.Replace(valid, "USD", "usd", 1),
		"empty parameter": strings.Replace(valid, "USD", "", 1),
	} {
		t.Run(name, func(t *testing.T) {
			if got, err := parse(raw); err == nil {
				t.Errorf("accepted %+v", got)
			}
		})
	}
}
