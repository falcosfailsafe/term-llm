package moneytimeline

import (
	"context"
	"database/sql"
	"encoding/json"
	"maps"
	"slices"
	"time"

	"github.com/term-llm/term-llm/internal/app/proxy/pricing"
	"github.com/term-llm/term-llm/internal/app/proxy/usagetap"
)

const (
	maxIntervalRows = maxRawRows
	// A conversation left alone for longer than this counts as a new one, so
	// no more than this much history is needed to recognise an earlier one.
	maxConversationIdle = 24 * time.Hour
	maxEarlierRows      = 60_000
)

// tokenSplit divides something over the kinds of token a provider bills apart.
type tokenSplit[T any] struct {
	input, output, read, write5m, write1h, writeAny T
}

func written[T int64 | float64](s tokenSplit[T]) T { return s.write5m + s.write1h + s.writeAny }

// completion is one model response reduced to counts. Unknown counts are zero.
type completion struct {
	id       identity
	route    string
	billing  string
	at       int64 // Unix milliseconds
	tokens   tokenSplit[int64]
	thinking int64 // part of the output

	amount          *int64             // in the interval's currency
	elsewhere       bool               // priced in another currency
	free            bool               // no price to expect
	card            *pricing.MoneyRate // only if it reproduces amount
	pricedLifetimes bool               // the share of one-hour writes was known when priced

	reportsWrites bool // the provider reports cache writes
	automatic     bool // it caches all context, and only reports what was read
	partial       bool // it ended before reporting its usage in full
	reported      bool // all token counts are known
	calledTools   bool
	finished      bool

	// From the request record, if it still exists.
	detailed                  bool
	connection                string // the WebSocket it shared with others
	sent, firstByte, duration int64

	// Set by follow.
	conversation *conversation
	rewritten    int64 // cache writes that repeat what was already cached
	resent       int64 // input that does, from a provider that reports no writes
	idle         int64 // milliseconds since the conversation last used its cache
	unexpired    bool  // lost its cache within the lifetime of that cache
}

func (c *completion) context() int64 { return c.tokens.input + c.tokens.read + written(c.tokens) }

// followable completions can be tied to a conversation by how they used a cache.
func (c *completion) followable() bool {
	return (c.reportsWrites || c.automatic) && c.reported && c.detailed
}

// requestDetail is the part of a request record that money_history lacks.
type requestDetail struct {
	CallerID     string                     `json:"caller_id"`
	Tag          string                     `json:"tag"`
	Provider     string                     `json:"provider"`
	Outcome      string                     `json:"outcome"`
	Connection   string                     `json:"websocket_connection_id"`
	Sent         int64                      `json:"sent"`
	FirstByteMS  int64                      `json:"first_byte_ms"`
	TotalMS      int64                      `json:"total_ms"`
	Usage        *usagetap.ObservedUsage    `json:"usage"`
	ResponseMeta *usagetap.ResponseMetadata `json:"response_meta"`
}

// Money and tokens come from money_history, exactly as in the chart. Request
// records only add timing and are deleted sooner.
const intervalRows = `SELECT m.started,m.caller,m.route,m.data,r.data FROM money_history m INDEXED BY money_history_started
 LEFT JOIN requests r ON r.id=m.request_id WHERE m.started BETWEEN ? AND ? ORDER BY m.started,m.request_id LIMIT ?`

func intervalCompletions(ctx context.Context, tx *sql.Tx, query IntervalQuery) ([]*completion, map[string]int64, error) {
	rows, err := tx.QueryContext(ctx, intervalRows, ceilMillis(query.Start), query.End.Add(-time.Nanosecond).UnixMilli(), maxIntervalRows+1)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var list []*completion
	others := map[string]int64{}
	for n := 0; rows.Next(); n++ {
		if n == maxIntervalRows {
			return nil, nil, ErrIntervalTooLarge
		}
		var row rawRow
		var money, request []byte
		if err := rows.Scan(&row.ms, &row.caller, &row.route, &money, &request); err != nil {
			return nil, nil, err
		}
		if json.Unmarshal(money, &row.rec) != nil {
			row.rec.Money = pricing.Money{Kind: "unmeasured", Billing: "unspecified"}
		}
		if !row.matches(query.Scope) {
			continue
		}
		var detail *requestDetail
		if request != nil {
			detail = &requestDetail{}
			if json.Unmarshal(request, detail) != nil {
				detail = nil
			}
		}
		c := newCompletion(row, detail)
		c.price(row.rec, query.Currency)
		if c.id.model == "model:" && c.amount == nil && !c.elsewhere && c.context()+c.tokens.output == 0 {
			others[staticLabel("provider", c.id.provider)]++
			continue
		}
		list = append(list, c)
	}
	return list, others, rows.Err()
}

const earlierRows = `SELECT started,caller,route,data FROM requests INDEXED BY requests_time
 WHERE started>=? AND started<? AND route IN (SELECT value FROM json_each(?)) ORDER BY started DESC,seq DESC LIMIT ?`

// earlierCompletions returns, oldest first, what may have begun the
// conversations that list continues.
func earlierCompletions(ctx context.Context, tx *sql.Tx, start time.Time, list []*completion) ([]*completion, error) {
	routes, wanted := map[string]bool{}, map[identity]bool{}
	for _, c := range list {
		if c.followable() {
			wanted[c.id] = true
			routes[c.route] = true
		}
	}
	if len(wanted) == 0 {
		return nil, nil
	}
	names, err := json.Marshal(slices.Sorted(maps.Keys(routes)))
	if err != nil {
		return nil, err
	}
	from := ceilMillis(start)
	rows, err := tx.QueryContext(ctx, earlierRows, from-maxConversationIdle.Milliseconds(), from, string(names), maxEarlierRows)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var earlier []*completion
	for rows.Next() {
		var row rawRow
		var data []byte
		if err := rows.Scan(&row.ms, &row.caller, &row.route, &data); err != nil {
			return nil, err
		}
		var detail requestDetail
		if json.Unmarshal(data, &detail) != nil {
			continue
		}
		row.rec = MoneyRecord{DeviceID: detail.CallerID, Tag: detail.Tag, Provider: detail.Provider, Usage: detail.Usage}
		if c := newCompletion(row, &detail); c.followable() && wanted[c.id] {
			earlier = append(earlier, c)
		}
	}
	slices.Reverse(earlier)
	return earlier, rows.Err()
}

func newCompletion(row rawRow, detail *requestDetail) *completion {
	id, _ := row.identity()
	c := &completion{id: id, route: row.route, billing: row.rec.Money.Billing, at: row.ms, detailed: detail != nil}
	if row.rec.Usage != nil {
		c.count(*row.rec.Usage, detail)
	}
	if detail == nil {
		return c
	}
	c.connection, c.sent = detail.Connection, detail.Sent
	c.firstByte, c.duration = max(0, detail.FirstByteMS), max(0, detail.TotalMS)
	if meta := detail.ResponseMeta; meta != nil && detail.Outcome == "complete" && row.rec.Usage != nil {
		c.ended(row.rec.Usage.Protocol, meta.Finish)
	}
	return c
}

func (c *completion) count(usage usagetap.ObservedUsage, detail *requestDetail) {
	in := pricing.InputFromUsage(pricing.MoneyInput{}, usage)
	known := func(n int64) int64 { return min(max(0, n), maxMoneyMicros) }
	c.tokens = tokenSplit[int64]{input: known(in.InputTokens), output: known(in.OutputTokens), read: known(in.CacheReadTokens)}
	c.thinking = min(known(usage.Usage.Reasoning), c.tokens.output)
	switch usage.Protocol {
	case usagetap.Messages, usagetap.Bedrock:
		c.reportsWrites = true
	case usagetap.Responses, usagetap.ChatCompletions, usagetap.Gemini:
		c.automatic = true
	}
	c.partial = (c.reportsWrites || c.automatic) && usage.Usage.Source != usagetap.Reported
	c.reported = in.UsageState == string(usagetap.Reported) && in.Model != ""
	written := known(in.CacheWriteTokens)
	long := in.CacheWrite1hTokens
	if long == nil && detail != nil && detail.ResponseMeta != nil {
		// Older records only kept the lifetimes as a diagnostic, which describes
		// the write but never decided its price.
		long = detail.ResponseMeta.CacheWrite1h
	}
	if long == nil || *long < 0 || *long > written {
		c.tokens.writeAny = written
	} else {
		c.tokens.write1h, c.tokens.write5m = *long, written-*long
	}
}

// ended reads a finish reason. Gemini and Ollama report "stop" for tool calls
// too, so theirs say nothing about the turn.
func (c *completion) ended(protocol usagetap.Protocol, finish string) {
	switch protocol {
	case usagetap.Messages, usagetap.Bedrock, usagetap.ChatCompletions:
		c.calledTools = finish == "tool_use" || finish == "tool_calls" || finish == "function_call"
		c.finished = finish == "end_turn" || finish == "stop" || finish == "stop_sequence"
	}
}

// price attaches the frozen amount, and the rate card behind it when repricing
// the reported tokens reproduces that amount. Provider charges and per-request
// prices have no such split and stay whole.
func (c *completion) price(rec MoneyRecord, currency string) {
	m := rec.Money
	amount, in, card := m.Amount, m.Currency, m.Rate
	switch {
	case m.Kind == "no_charge_expected" || m.Billing == "local":
		c.free = true
		return
	case m.Billing == "plan":
		if !validPlanEstimate(m.APIEquivalent) {
			return
		}
		amount, in, card = m.APIEquivalent.Amount, m.APIEquivalent.Currency, m.APIEquivalent.Rate
	case !validPaidAmount(m):
		return
	}
	if in != currency {
		c.elsewhere = true
		return
	}
	c.amount = amount
	if card == nil || rec.Usage == nil {
		return
	}
	counts := pricing.InputFromUsage(pricing.MoneyInput{}, *rec.Usage)
	if cost, ok := pricing.TokenCost(counts, *card); ok && cost == *amount {
		c.card, c.pricedLifetimes = card, counts.CacheWrite1hTokens != nil
	}
}
