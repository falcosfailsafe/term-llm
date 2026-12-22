package moneytimeline

import (
	"cmp"
	"maps"
	"math"
	"slices"
)

const (
	maxHeaviest = 6
	// A busy day has hundreds of conversations and over ten thousand
	// completions. These keep its reply well under a megabyte.
	maxConversations = 40
	maxBars          = 4_000
)

// typicalPrice ranks completions without a price among those that have one, in
// micros per token. It never contributes to a reported cost.
var typicalPrice = tokenSplit[float64]{input: 4, output: 20, read: 0.2, write5m: 5, write1h: 8, writeAny: 5}

// sumSafe adds nonnegative amounts, stopping at the largest JSON-safe integer.
func sumSafe(a, b int64) int64 { return min(a, maxMoneyMicros-b) + b }

func wholeMicros(v float64) int64 { return int64(min(math.Round(v), float64(maxMoneyMicros))) }

// rates are the prices per million behind an itemized amount. For one-hour
// writes that is the ordinary write price if their share was not known when the
// completion was priced, and the listed price if there were none.
func (c *completion) rates() tokenSplit[*int64] {
	if c.card == nil {
		return tokenSplit[*int64]{}
	}
	rates := tokenSplit[*int64]{
		input: c.card.Input, output: c.card.Output, read: c.card.CacheRead,
		write5m: c.card.CacheWrite, write1h: c.card.CacheWrite1h, writeAny: c.card.CacheWrite,
	}
	if c.tokens.write1h > 0 && (!c.pricedLifetimes || rates.write1h == nil) {
		rates.write1h = c.card.CacheWrite
	}
	return rates
}

// costs splits an itemized amount over its tokens. Fractions of a micro are
// kept because the stored amount was only rounded once, in total.
func (c *completion) costs() tokenSplit[float64] {
	cost := func(tokens int64, rate *int64) float64 {
		if rate == nil {
			return 0
		}
		return float64(tokens) * float64(*rate) / 1e6
	}
	t, rates := c.tokens, c.rates()
	return tokenSplit[float64]{
		input: cost(t.input, rates.input), output: cost(t.output, rates.output), read: cost(t.read, rates.read),
		write5m: cost(t.write5m, rates.write5m), write1h: cost(t.write1h, rates.write1h), writeAny: cost(t.writeAny, rates.writeAny),
	}
}

// repeated is the context that c sent although a cache had already held it.
func (c *completion) repeated() int64 { return c.rewritten + c.resent }

// repeatCosts is what that context cost as cache writes and as input, and how
// much of it reading the cache would have saved.
func (c *completion) repeatCosts(costs tokenSplit[float64]) (rewritten, resent, added float64) {
	if c.repeated() == 0 || c.card == nil {
		return 0, 0, 0
	}
	if c.rewritten > 0 {
		rewritten = written(costs) * float64(c.rewritten) / float64(written(c.tokens))
	}
	if c.resent > 0 {
		resent = costs.input * float64(c.resent) / float64(c.tokens.input)
	}
	if c.card.CacheRead != nil {
		added = max(0, rewritten+resent-float64(c.repeated())*float64(*c.card.CacheRead)/1e6)
	}
	return rewritten, resent, added
}

// weight ranks a completion by its cost, or by its size when that is unknown.
func (c *completion) weight() float64 {
	if c.amount != nil {
		return float64(*c.amount)
	}
	t := c.typical()
	return t.input + t.output + t.read + written(t)
}

func (c *completion) typical() tokenSplit[float64] {
	t, p := c.tokens, typicalPrice
	return tokenSplit[float64]{
		input: float64(t.input) * p.input, output: float64(t.output) * p.output, read: float64(t.read) * p.read,
		write5m: float64(t.write5m) * p.write5m, write1h: float64(t.write1h) * p.write1h, writeAny: float64(t.writeAny) * p.writeAny,
	}
}

// starts reports whether c is the first completion of its conversation.
func (c *completion) starts() bool {
	return c.conversation != nil && c.conversation.list[0] == c && !c.conversation.resumed
}

func (c *completion) did() Did {
	switch {
	case c.repeated() > 0:
		return DidRewrite
	case c.starts():
		return DidStart
	case c.amount != nil && c.card == nil:
		return DidWhole
	}
	costs := c.typical()
	if c.card != nil {
		costs = c.costs()
	}
	did, most := DidNothing, 0.0
	for _, part := range []struct {
		did  Did
		cost float64
	}{{DidWrite, written(costs)}, {DidRead, costs.read}, {DidOutput, costs.output}, {DidInput, costs.input}} {
		if part.cost > most {
			did, most = part.did, part.cost
		}
	}
	return did
}

func (c *completion) wire() Completion {
	return Completion{
		At: c.at, Did: c.did(), Micros: c.amount, Input: c.tokens.input, CacheRead: c.tokens.read,
		CacheWrite: written(c.tokens), Rewritten: c.repeated(), Output: c.tokens.output, DurationMS: c.duration, IdleMS: c.idle,
	}
}

// oneRate remembers a price until a different one is seen.
type oneRate struct {
	rate  *int64
	mixed bool
}

func (r *oneRate) see(rate *int64) {
	if r.rate == nil {
		r.rate = rate
	} else if rate != nil && *rate != *r.rate {
		r.mixed = true
	}
}

type spendSum struct {
	tokens, unpriced int64
	micros           float64
	paid, listed     oneRate
}

func (s *spendSum) add(c *completion, tokens int64, micros float64, rate *int64) {
	s.tokens = sumSafe(s.tokens, tokens)
	if c.card == nil {
		s.unpriced = sumSafe(s.unpriced, tokens)
	}
	s.micros += micros
	if tokens > 0 {
		s.paid.see(rate)
	} else {
		s.listed.see(rate)
	}
}

func (s *spendSum) wire() IntervalSpend {
	out := IntervalSpend{Tokens: s.tokens, Unpriced: s.unpriced, Micros: wholeMicros(s.micros)}
	rate := s.paid
	if rate.rate == nil {
		rate = s.listed
	}
	if out.MixedRates = rate.mixed; !rate.mixed {
		out.Rate = rate.rate
	}
	return out
}

type summarySum struct {
	out                           IntervalSummary
	input, output, thinking, read spendSum
	write5m, write1h, writeAny    spendSum
	rewritten, resent             spendSum
	whole                         int64
	weight                        float64
}

func (s *summarySum) add(c *completion) {
	s.out.Completions++
	s.weight += c.weight()
	switch {
	case c.amount != nil && *c.amount <= maxMoneyMicros-s.out.Micros:
		s.out.Micros += *c.amount
	case c.elsewhere:
		s.out.OtherCurrency++
	case !c.free:
		s.out.Unpriced++
	}
	t, costs, card := c.tokens, c.costs(), c.rates()
	if c.card == nil && c.amount != nil {
		s.whole = sumSafe(s.whole, *c.amount)
	}
	s.input.add(c, t.input, costs.input, card.input)
	s.output.add(c, t.output, costs.output, card.output)
	s.read.add(c, t.read, costs.read, card.read)
	s.write5m.add(c, t.write5m, costs.write5m, card.write5m)
	s.write1h.add(c, t.write1h, costs.write1h, card.write1h)
	s.writeAny.add(c, t.writeAny, costs.writeAny, card.writeAny)
	if t.output > 0 {
		s.thinking.add(c, c.thinking, costs.output*float64(c.thinking)/float64(t.output), nil)
	}
	rewritten, resent, _ := c.repeatCosts(costs)
	s.rewritten.add(c, c.rewritten, rewritten, nil)
	s.resent.add(c, c.resent, resent, nil)
}

func (s *summarySum) wire() IntervalSummary {
	s.out.Parts = IntervalParts{
		Input: s.input.wire(), Output: s.output.wire(), Thinking: s.thinking.wire(), CacheRead: s.read.wire(),
		CacheWrite5m: s.write5m.wire(), CacheWrite1h: s.write1h.wire(), CacheWrite: s.writeAny.wire(),
		Rewritten: s.rewritten.wire(), Resent: s.resent.wire(), WholeMicros: s.whole,
	}
	return s.out
}

type lineID struct{ provider, model, billing string }

type binSum struct {
	completions                                       int64
	input, output, read, newContext, rewritten, whole float64
}

type lineSum struct {
	summarySum
	id                           lineID
	line                         IntervalLine
	bins                         map[int64]*binSum
	added                        [3]float64
	contexts, firstBytes, speeds []int64
}

func (l *lineSum) add(c *completion, start, step int64) {
	l.summarySum.add(c)
	l.line.ReportsWrites = l.line.ReportsWrites || c.reportsWrites
	if c.conversation != nil {
		l.line.Traced++
	}
	if c.starts() {
		l.line.Started++
		l.line.StartedTokens = sumSafe(l.line.StartedTokens, c.tokens.input+written(c.tokens))
	}
	if c.calledTools {
		l.line.CalledTools++
	}
	if c.finished {
		l.line.Finished++
	}
	if n := c.context(); n > 0 {
		l.contexts = append(l.contexts, n)
	}
	if c.firstByte > 0 {
		l.firstBytes = append(l.firstBytes, c.firstByte)
		// Short answers say more about latency than about speed.
		if streamed := c.duration - c.firstByte; streamed > 200 && c.tokens.output > 50 {
			l.speeds = append(l.speeds, int64(math.Round(float64(c.tokens.output)*1000/float64(streamed))))
		}
	}
	costs := c.costs()
	rewritten, resent, added := c.repeatCosts(costs)
	l.lostCache(c, added)
	index := (c.at - start) / step
	bin := l.bins[index]
	if bin == nil {
		bin = &binSum{}
		l.bins[index] = bin
	}
	bin.completions++
	bin.input += costs.input - resent
	bin.output += costs.output
	bin.read += costs.read
	bin.newContext += written(costs) - rewritten
	bin.rewritten += rewritten + resent
	if c.card == nil && c.amount != nil {
		bin.whole += float64(*c.amount)
	}
}

func (l *lineSum) lostCache(c *completion, added float64) {
	if c.repeated() == 0 {
		return
	}
	band, index := &l.line.Rewrites.Under5m, 0
	if c.idle >= longCacheLifetime.Milliseconds() {
		band, index = &l.line.Rewrites.Over1h, 2
	} else if c.idle >= cacheLifetime.Milliseconds() {
		band, index = &l.line.Rewrites.Under1h, 1
	}
	band.Count++
	band.Tokens = sumSafe(band.Tokens, c.repeated())
	if c.card == nil {
		band.Unpriced++
	}
	if c.unexpired {
		band.Unexpired++
	}
	l.added[index] += added
}

func (l *lineSum) wire() IntervalLine {
	out := l.line
	out.Provider, out.Model = staticLabel("provider", l.id.provider), staticLabel("model", l.id.model)
	out.Billing = l.id.billing
	out.IntervalSummary = l.summarySum.wire()
	for i, band := range []*RewriteBand{&out.Rewrites.Under5m, &out.Rewrites.Under1h, &out.Rewrites.Over1h} {
		band.AddedMicros = wholeMicros(l.added[i])
	}
	if context := median(l.contexts); context != nil {
		out.MedianContext = *context
	}
	// A provider that rarely reports a first byte has no typical one.
	if 2*int64(len(l.firstBytes)) >= out.Completions {
		out.MedianFirstByteMS, out.MedianTokensPerSecond = median(l.firstBytes), median(l.speeds)
	}
	out.Bins = make([]IntervalBin, 0, len(l.bins))
	for _, index := range slices.Sorted(maps.Keys(l.bins)) {
		b := l.bins[index]
		out.Bins = append(out.Bins, IntervalBin{
			Index: index, Completions: b.completions, Input: wholeMicros(b.input), Output: wholeMicros(b.output), CacheRead: wholeMicros(b.read),
			NewContext: wholeMicros(b.newContext), Rewritten: wholeMicros(b.rewritten), Whole: wholeMicros(b.whole),
		})
	}
	return out
}

func median(values []int64) *int64 {
	if len(values) == 0 {
		return nil
	}
	slices.Sort(values)
	return &values[len(values)/2]
}

func summarizeInterval(query IntervalQuery, list []*completion, conversations []*conversation, others map[string]int64) Interval {
	out := Interval{Currency: query.Currency, StepMS: query.Step.Milliseconds(), Lines: []IntervalLine{}, Conversations: []Conversation{}, Heaviest: []HeavyCompletion{}, OtherRequests: []ProviderCount{}}
	var total summarySum
	lines := map[lineID]*lineSum{}
	for _, c := range list {
		id := lineID{c.id.provider, c.id.model, c.billing}
		line := lines[id]
		if line == nil {
			line = &lineSum{id: id, bins: map[int64]*binSum{}}
			lines[id] = line
		}
		line.add(c, ceilMillis(query.Start), out.StepMS)
		total.add(c)
		switch {
		case !c.detailed:
			out.Undetailed++
		case c.partial:
			out.Unfinished++
		case c.conversation == nil:
			out.Uncached++
		}
	}
	out.Total = total.wire()

	ranked := slices.SortedFunc(maps.Values(lines), func(a, b *lineSum) int {
		return cmp.Or(cmp.Compare(b.weight, a.weight), cmp.Compare(a.id.provider, b.id.provider), cmp.Compare(a.id.model, b.id.model), cmp.Compare(a.id.billing, b.id.billing))
	})
	position := map[lineID]int{}
	for i, line := range ranked {
		position[line.id] = i
	}
	lineOf := func(c *completion) int { return position[lineID{c.id.provider, c.id.model, c.billing}] }

	weights := make(map[*conversation]float64, len(conversations))
	for _, v := range conversations {
		ranked[lineOf(v.list[0])].line.Conversations++
		for _, c := range v.list {
			weights[v] += c.weight()
		}
	}
	slices.SortStableFunc(conversations, func(a, b *conversation) int { return cmp.Compare(weights[b], weights[a]) })
	number, bars := map[*conversation]int{}, 0
	for i, v := range conversations {
		if bars += len(v.list); i > 0 && (i >= maxConversations || bars > maxBars) {
			out.More = moreConversations(conversations[i:])
			break
		}
		number[v] = i + 1
		out.Conversations = append(out.Conversations, v.wire(lineOf(v.list[0])))
	}
	for _, line := range ranked {
		out.Lines = append(out.Lines, line.wire())
	}

	heaviest := slices.Clone(list)
	slices.SortStableFunc(heaviest, func(a, b *completion) int { return cmp.Compare(b.weight(), a.weight()) })
	for _, c := range heaviest[:min(maxHeaviest, len(heaviest))] {
		out.Heaviest = append(out.Heaviest, HeavyCompletion{Completion: c.wire(), Line: lineOf(c), Conversation: number[c.conversation]})
	}
	for _, provider := range slices.Sorted(maps.Keys(others)) {
		out.OtherRequests = append(out.OtherRequests, ProviderCount{provider, others[provider]})
	}
	slices.SortStableFunc(out.OtherRequests, func(a, b ProviderCount) int { return cmp.Compare(b.Requests, a.Requests) })
	return out
}

func (v *conversation) wire(line int) Conversation {
	out := Conversation{Line: line, Resumed: v.resumed, ConversationSummary: v.summary(), Bars: make([]Completion, 0, len(v.list))}
	for _, c := range v.list {
		out.Bars = append(out.Bars, c.wire())
	}
	return out
}

func (v *conversation) summary() ConversationSummary {
	out := ConversationSummary{Completions: int64(len(v.list))}
	for _, c := range v.list {
		if c.repeated() > 0 {
			out.Rewrites++
		}
		if c.amount != nil {
			out.Micros = sumSafe(out.Micros, *c.amount)
		} else if !c.free && !c.elsewhere {
			out.Unpriced++
		}
	}
	return out
}

func moreConversations(list []*conversation) *MoreConversations {
	out := MoreConversations{Conversations: int64(len(list))}
	for _, v := range list {
		s := v.summary()
		out.Completions += s.Completions
		out.Rewrites += s.Rewrites
		out.Unpriced += s.Unpriced
		out.Micros = sumSafe(out.Micros, s.Micros)
	}
	return &out
}
