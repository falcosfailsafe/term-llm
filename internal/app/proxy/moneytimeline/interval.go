package moneytimeline

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"time"

	"github.com/term-llm/term-llm/internal/app/proxy/pricing"
)

var scopeGroups = []string{"client", "provider", "model"}

// ValidGroup reports whether a chart can be split by group.
func ValidGroup(group string) bool {
	return group == "total" || slices.Contains(scopeGroups, group)
}

// ParseScope reads the scope_* parameters. A present empty value is an exact key.
func ParseScope(query url.Values) (Scope, error) {
	scope := Scope{}
	for _, group := range scopeGroups {
		param := "scope_" + group
		if len(query[param]) > 1 {
			return nil, fmt.Errorf("duplicate timeline parameter: %s", param)
		}
		if query.Has(param) {
			scope[group] = query.Get(param)
		}
	}
	return scope, nil
}

// IntervalQuery selects one bucket of a chart and the currency it plots.
type IntervalQuery struct {
	Start, End time.Time
	Step       time.Duration
	Currency   string
	Scope      Scope
}

// A calendar week can gain an hour.
const maxIntervalSpan = 8 * 24 * time.Hour

// ParseIntervalQuery reads a bucket's start and end exactly as the chart
// reported them, so that both cover the same requests.
func ParseIntervalQuery(query url.Values) (IntervalQuery, error) {
	scope, err := ParseScope(query)
	if err != nil {
		return IntervalQuery{}, err
	}
	for _, param := range []string{"start", "end", "grain", "currency"} {
		if len(query[param]) != 1 {
			return IntervalQuery{}, fmt.Errorf("interval requires one %s", param)
		}
	}
	q := IntervalQuery{Currency: query.Get("currency"), Scope: scope}
	var startErr, endErr error
	q.Start, startErr = time.Parse(time.RFC3339Nano, query.Get("start"))
	q.End, endErr = time.Parse(time.RFC3339Nano, query.Get("end"))
	if startErr != nil || endErr != nil {
		return IntervalQuery{}, errors.New("interval start and end must be RFC 3339 times")
	}
	if span := q.End.Sub(q.Start); span < 0 || span > maxIntervalSpan {
		return IntervalQuery{}, errors.New("interval must end after its start and cannot exceed 8 days")
	}
	if !pricing.ValidCurrency(q.Currency) {
		return IntervalQuery{}, errors.New("interval currency must be a three-letter code")
	}
	switch query.Get("grain") {
	case "hour":
		q.Step = time.Minute
	case "day":
		q.Step = 30 * time.Minute
	case "week":
		q.Step = 3 * time.Hour
	default:
		return IntervalQuery{}, errors.New("interval grain must be hour, day or week")
	}
	return q, nil
}

// Interval explains one bucket of a chart: what its completions cost, how well
// they reused their caches, and which conversations they most likely form.
type Interval struct {
	Currency string `json:"currency"`
	// StepMS is the width of the time bins in Lines.
	StepMS int64           `json:"step_ms"`
	Total  IntervalSummary `json:"total"`
	Lines  []IntervalLine  `json:"lines"` // heaviest first
	// Conversations are inferred, heaviest first. More sums up those left out.
	Conversations []Conversation     `json:"conversations"`
	More          *MoreConversations `json:"more_conversations,omitempty"`
	Heaviest      []HeavyCompletion  `json:"heaviest"`
	// Undetailed completions outlived their request record, which leaves
	// their cost and tokens but not their timing or conversation.
	Undetailed int64 `json:"undetailed"`
	// Unfinished completions reported too little usage to be followed.
	Unfinished int64 `json:"unfinished"`
	// Uncached completions came from models that reported no use of a cache,
	// which leaves nothing to follow.
	Uncached      int64           `json:"uncached"`
	OtherRequests []ProviderCount `json:"other_requests"` // reported no usage
}

// ProviderCount is a number of requests to one provider.
type ProviderCount struct {
	Provider string `json:"provider"`
	Requests int64  `json:"requests"`
}

// IntervalSummary splits the tokens and cost of a set of completions.
type IntervalSummary struct {
	Completions   int64         `json:"completions"`
	Micros        int64         `json:"micros"`
	Unpriced      int64         `json:"unpriced"`
	OtherCurrency int64         `json:"other_currency"` // priced, but not in this one
	Parts         IntervalParts `json:"parts"`
}

// IntervalParts holds disjoint token counts, except that Thinking is a part of
// Output. Context that a cache had already held is Rewritten as a part of the
// cache writes, or Resent as a part of Input if the provider reports no writes.
type IntervalParts struct {
	Input        IntervalSpend `json:"input"`
	Output       IntervalSpend `json:"output"`
	Thinking     IntervalSpend `json:"thinking"`
	CacheRead    IntervalSpend `json:"cache_read"`
	CacheWrite5m IntervalSpend `json:"cache_write_5m"`
	CacheWrite1h IntervalSpend `json:"cache_write_1h"`
	CacheWrite   IntervalSpend `json:"cache_write"` // lifetime not reported
	Rewritten    IntervalSpend `json:"rewritten"`
	Resent       IntervalSpend `json:"resent"`
	// WholeMicros was charged or priced per request, not per token.
	WholeMicros int64 `json:"whole_micros"`
}

// IntervalSpend is what tokens of one kind cost, apart from the Unpriced ones.
// Rate is their frozen price in micros per million, or the listed price when
// there were none.
type IntervalSpend struct {
	Tokens     int64  `json:"tokens"`
	Unpriced   int64  `json:"unpriced,omitempty"` // tokens without a price of their own
	Micros     int64  `json:"micros"`
	Rate       *int64 `json:"rate,omitempty"`
	MixedRates bool   `json:"mixed_rates,omitempty"`
}

// IntervalLine covers one model as served and billed by one provider.
type IntervalLine struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
	Billing  string `json:"billing"`
	IntervalSummary
	// ReportsWrites is false for providers whose cache writes are unknown.
	ReportsWrites bool  `json:"reports_writes"`
	Traced        int64 `json:"traced"` // completions tied to a conversation
	Conversations int64 `json:"conversations"`
	// Started counts the conversations that began here, and StartedTokens the
	// context they began with, apart from what was read from a shared cache.
	Started       int64            `json:"started"`
	StartedTokens int64            `json:"started_tokens"`
	CalledTools   int64            `json:"called_tools"`
	Finished      int64            `json:"finished"`
	Rewrites      IntervalRewrites `json:"rewrites"`
	Bins          []IntervalBin    `json:"bins"`
	MedianContext int64            `json:"median_context"`
	// Absent unless most completions were timed.
	MedianFirstByteMS     *int64 `json:"median_first_byte_ms,omitempty"`
	MedianTokensPerSecond *int64 `json:"median_tokens_per_second,omitempty"`
}

// IntervalRewrites groups cache rewrites by the time since the conversation
// last used its cache, split at the two lifetimes a cache can be written with.
type IntervalRewrites struct {
	Under5m RewriteBand `json:"under_5m"`
	Under1h RewriteBand `json:"under_1h"`
	Over1h  RewriteBand `json:"over_1h"`
}

// RewriteBand sums up lost caches. AddedMicros is what sending the tokens again
// cost beyond reading them, apart from the Unpriced rewrites; Unexpired counts
// caches lost within their lifetime.
type RewriteBand struct {
	Count       int64 `json:"count"`
	Tokens      int64 `json:"tokens"`
	AddedMicros int64 `json:"added_micros"`
	Unpriced    int64 `json:"unpriced"`
	Unexpired   int64 `json:"unexpired"`
}

// IntervalBin is the cost of the completions that started in one step. Input
// and NewContext leave out what is Rewritten, which here includes Resent.
type IntervalBin struct {
	Index       int64 `json:"index"`
	Completions int64 `json:"completions"`
	Input       int64 `json:"input"`
	Output      int64 `json:"output"`
	CacheRead   int64 `json:"cache_read"`
	NewContext  int64 `json:"new_context"`
	Rewritten   int64 `json:"rewritten"`
	Whole       int64 `json:"whole"`
}

// Conversation is a chain of completions that each built on the previous one.
type Conversation struct {
	Line int `json:"line"` // index into Interval.Lines
	ConversationSummary
	// Resumed conversations began before the interval.
	Resumed bool         `json:"resumed"`
	Bars    []Completion `json:"bars"`
}

// ConversationSummary counts completions of the conversation in the interval.
type ConversationSummary struct {
	Completions int64 `json:"completions"`
	Rewrites    int64 `json:"rewrites"`
	Unpriced    int64 `json:"unpriced"`
	Micros      int64 `json:"micros"`
}

// MoreConversations sums up the conversations that are not listed.
type MoreConversations struct {
	Conversations int64 `json:"conversations"`
	ConversationSummary
}

// Completion is one model response.
type Completion struct {
	At         int64  `json:"at"` // Unix milliseconds
	Did        Did    `json:"did"`
	Micros     *int64 `json:"micros,omitempty"`
	Input      int64  `json:"input"`
	CacheRead  int64  `json:"cache_read"`
	CacheWrite int64  `json:"cache_write"`
	Rewritten  int64  `json:"rewritten,omitempty"` // of the writes or the input
	Output     int64  `json:"output"`
	DurationMS int64  `json:"duration_ms"`
	// IdleMS is the time since the conversation last used its cache.
	IdleMS int64 `json:"idle_ms,omitempty"`
}

// HeavyCompletion is one of the interval's costliest completions.
type HeavyCompletion struct {
	Completion
	Line int `json:"line"`
	// Conversation is a position in Interval.Conversations, from 1. It is
	// absent for a completion that is not in a listed conversation.
	Conversation int `json:"conversation,omitempty"`
}

// Did names what a completion mostly paid for.
type Did string

const (
	DidRewrite Did = "rewrite" // sent context the cache had already held
	DidStart   Did = "start"   // began a conversation
	DidWrite   Did = "write"
	DidRead    Did = "read"
	DidOutput  Did = "output"
	DidInput   Did = "input"
	DidWhole   Did = "whole" // priced per request
	DidNothing Did = "nothing"
)

// ErrIntervalTooLarge means that an interval holds more requests than one
// response should decode.
var ErrIntervalTooLarge = errors.New("interval has too many requests")

// ReadInterval explains the requests of one interval from a single snapshot.
func ReadInterval(ctx context.Context, db *sql.DB, query IntervalQuery) (Interval, error) {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return Interval{}, err
	}
	defer tx.Rollback()
	list, others, err := intervalCompletions(ctx, tx, query)
	if err != nil {
		return Interval{}, fmt.Errorf("read interval: %w", err)
	}
	earlier, err := earlierCompletions(ctx, tx, query.Start, list)
	if err != nil {
		return Interval{}, fmt.Errorf("read earlier conversations: %w", err)
	}
	conversations := follow(earlier, list)
	return summarizeInterval(query, list, conversations, others), nil
}
