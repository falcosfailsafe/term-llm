package moneytimeline

import (
	"math"
	"slices"
	"time"
)

const (
	cacheLifetime     = 5 * time.Minute
	longCacheLifetime = time.Hour
	// Clocks and buffering can make a follow-up appear to start slightly
	// before the completion it answers has ended.
	followSkew = 250 * time.Millisecond
	// Many conversations have a context of a similar size while it is small.
	// Up to the first limit size says nothing, from the second it is enough, and
	// from the third a context is too large for a conversation to begin with.
	minFollowedContext = 8_000
	largeContext       = 40_000
	hugeContext        = 100_000
)

// conversation is the latest known state of an inferred conversation.
type conversation struct {
	context, output int64
	cached          int64 // context its latest completion left in the cache
	reused          bool  // a completion found what an earlier one had cached
	sent            int64 // bytes, or negative if unknown
	connection      string
	started, ended  int64 // of its latest completion
	short, long     int64 // tokens written with each cache lifetime
	resumed         bool
	list            []*completion // within the interval
}

// follow ties completions to the conversations they most likely continue, and
// returns those that reach into list. Conversations have no recorded identity,
// so this relies on how prompt caching works: a follow-up reads what its
// predecessor left in the cache. When that cache was lost, the follow-up still
// sends its predecessor's context and output again, plus a little more.
func follow(earlier, list []*completion) []*conversation {
	all := slices.Concat(earlier, list)
	type servedModel struct{ provider, model string }
	caches := map[servedModel]bool{}
	for _, c := range all {
		if c.tokens.read > 0 {
			caches[servedModel{c.id.provider, c.id.model}] = true
		}
	}
	live := map[identity][]*conversation{}
	var found []*conversation
	for i, c := range all {
		// Reading nothing only means something if the model has a cache at all.
		if !c.followable() || c.automatic && !caches[servedModel{c.id.provider, c.id.model}] {
			continue
		}
		candidates := slices.DeleteFunc(live[c.id], func(v *conversation) bool {
			return c.at-v.ended > maxConversationIdle.Milliseconds()
		})
		v := predecessor(candidates, c)
		if v == nil {
			v = &conversation{resumed: i < len(earlier)}
			candidates = append(candidates, v)
		} else {
			c.idle = c.at - v.started
			v.compare(c)
		}
		live[c.id] = candidates
		v.extend(c)
		if i < len(earlier) {
			continue
		}
		if len(v.list) == 0 {
			found = append(found, v)
		}
		c.conversation = v
		v.list = append(v.list, c)
	}
	return found
}

// predecessor finds the conversation that c most likely continues.
func predecessor(candidates []*conversation, c *completion) *conversation {
	if c.connection != "" {
		for _, v := range slices.Backward(candidates) {
			if v.connection != c.connection {
				continue
			}
			if v.shrank(c) {
				return nil // It was compacted or cleared, and starts afresh.
			}
			return v
		}
	}
	var best *conversation
	var bestRead bool
	lowest := math.Inf(1)
	for _, v := range candidates {
		idle := c.at - v.ended
		if idle < -followSkew.Milliseconds() {
			continue
		}
		read := v.readBy(c)
		if !read && (bestRead || !v.resembles(c, idle)) {
			continue
		}
		// Prefer the closest size and text, then the most recent use.
		score := math.Abs(float64(v.growth(c)))/3_000 + 20*v.drift(c) + math.Log2(1+float64(max(0, idle))/5_000)
		if read && !bestRead || score < lowest {
			best, bestRead, lowest = v, read, score
		}
	}
	return best
}

// growth is what c adds to the context and output of v.
func (v *conversation) growth(c *completion) int64 { return c.context() - v.context - v.output }

// shrank allows for the end of a context being reworded.
func (v *conversation) shrank(c *completion) bool { return c.context() < v.context-v.context/16 }

// measured reports whether the size in bytes of both v and c is known.
func (v *conversation) measured(c *completion) bool { return v.sent > 0 && c.sent > 0 }

// drift is the relative change in bytes per token, if known. Within a
// conversation it is slight, unless images were added or dropped.
func (v *conversation) drift(c *completion) float64 {
	if !v.measured(c) {
		return 0
	}
	return math.Abs(float64(c.sent)/float64(v.sent)*float64(v.context)/float64(c.context()) - 1)
}

// readBy reports whether c found what v left in the cache. Automatic caches
// work in blocks, so they can fall a little short, and may include the output.
func (v *conversation) readBy(c *completion) bool {
	switch missing := v.cached - c.tokens.read; {
	case c.tokens.read == 0:
		return false
	case !c.automatic:
		return missing == 0
	default:
		return missing >= -v.output && missing <= max(600, v.cached/50)
	}
}

// resembles reports whether c could continue v, judging by its size alone.
func (v *conversation) resembles(c *completion, idle int64) bool {
	growth := v.growth(c)
	switch {
	case v.context <= minFollowedContext:
		return false
	case v.context >= largeContext && c.context() >= hugeContext:
		// It must continue something. Clients like to drop old images and tool
		// output once the cache is gone, so it may have changed a lot.
		return c.context() >= v.context/2 && growth <= max(25_000, v.context/4)
	case v.drift(c) > 0.1:
		return false
	case v.context >= largeContext:
		return !v.shrank(c) && growth <= 25_000
	case growth < 0 || !v.reused && c.tokens.read == 0:
		return false // Something must show that there was a cache to lose.
	}
	// A small context has to follow at once or hardly grow.
	return idle <= 15_000 && growth <= v.context/4 ||
		v.measured(c) && idle <= longCacheLifetime.Milliseconds() && growth <= v.context/16
}

// compare works out how much of the conversation's cache c had to send again.
// Small differences are ordinary: the end of a context is often reworded.
func (v *conversation) compare(c *completion) {
	written := written(c.tokens)
	sent := written
	if c.automatic {
		sent += c.tokens.input
	}
	lost := min(max(0, v.cached-c.tokens.read), sent)
	if lost <= max(2_000, v.cached/10) {
		v.reused = v.reused || c.tokens.read > 0
		return
	}
	c.rewritten = min(lost, written)
	c.resent = lost - c.rewritten
	c.unexpired = c.idle <= v.lifetime().Milliseconds()
}

// lifetime is that of most of what the conversation has written to its cache.
// Automatic caches promise nothing, but usually last at least five minutes.
func (v *conversation) lifetime() time.Duration {
	if v.long > v.short {
		return longCacheLifetime
	}
	return cacheLifetime
}

func (v *conversation) extend(c *completion) {
	v.context, v.output = c.context(), c.tokens.output
	v.cached = v.context
	if !c.automatic {
		v.cached -= c.tokens.input
	}
	v.sent, v.connection = c.sent, c.connection
	v.started, v.ended = c.at, c.at+c.duration
	v.short += c.tokens.write5m + c.tokens.writeAny
	v.long += c.tokens.write1h
}
