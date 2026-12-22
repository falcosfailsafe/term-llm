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
	// Below this size too many unrelated conversations look alike.
	minFollowedCache = 8_000
)

// conversation is the latest known state of an inferred conversation.
type conversation struct {
	turns            int
	cached           int64 // context its latest completion left in the cache
	context          int64
	output, thinking int64
	sent             int64
	started, ended   int64 // of its latest completion
	short, long      int64 // tokens written with each cache lifetime
	resumed          bool
	list             []*completion // within the interval
}

// follow ties completions to the conversations they most likely continue, and
// returns those that reach into list. Conversations have no recorded identity,
// so this relies on how prompt caching works: a follow-up reads exactly what
// its predecessor left in the cache. When that cache was lost, the follow-up
// still sends its predecessor's context and output again, plus a little more.
func follow(earlier, list []*completion) []*conversation {
	live := map[identity][]*conversation{}
	var found []*conversation
	for i, c := range slices.Concat(earlier, list) {
		if !c.followable() {
			continue
		}
		candidates := slices.DeleteFunc(live[c.id], func(v *conversation) bool {
			return c.at-v.ended > maxConversationIdle.Milliseconds()
		})
		v, exact := predecessor(candidates, c)
		if v == nil {
			v = &conversation{resumed: i < len(earlier)}
			candidates = append(candidates, v)
		} else {
			c.idle = c.at - v.started
			if !exact {
				c.rewritten = v.lost(c)
				c.unexpired = c.rewritten > 0 && c.idle <= v.lifetime().Milliseconds()
			}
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

// predecessor finds the conversation c continues, and whether c read back
// exactly what that conversation had cached.
func predecessor(candidates []*conversation, c *completion) (best *conversation, exact bool) {
	idle := func(v *conversation) int64 { return c.at - v.ended }
	if c.tokens.read > 0 {
		for _, v := range candidates {
			if v.cached == c.tokens.read && idle(v) >= -followSkew.Milliseconds() && (best == nil || v.ended > best.ended) {
				best = v
			}
		}
		if best != nil {
			return best, true
		}
	}
	lowest := math.Inf(1)
	for _, v := range candidates {
		if idle(v) < -followSkew.Milliseconds() || v.turns < 2 || v.cached <= minFollowedCache || c.sent < v.sent {
			continue
		}
		// Thinking may be dropped from the context, and new input is limited.
		surplus := c.context() - v.context - v.output
		if surplus < -v.thinking-1_500 || surplus > max(25_000, v.context/4) {
			continue
		}
		// Prefer the closest size, then the most recent use.
		score := math.Abs(float64(surplus))/3_000 + math.Log2(1+float64(max(0, idle(v)))/5_000)
		if score < lowest {
			best, lowest = v, score
		}
	}
	return best, false
}

// lost returns how much of the conversation's cache c had to write again. Small
// differences are ordinary: the end of a context is often reworded.
func (v *conversation) lost(c *completion) int64 {
	lost := min(max(0, v.cached-c.tokens.read), written(c.tokens))
	if lost <= max(2_000, v.cached/10) {
		return 0
	}
	return lost
}

// lifetime is that of most of what the conversation has written to its cache.
func (v *conversation) lifetime() time.Duration {
	if v.long > v.short {
		return longCacheLifetime
	}
	return cacheLifetime
}

func (v *conversation) extend(c *completion) {
	v.turns++
	v.context = c.context()
	v.cached = v.context - c.tokens.input
	v.output, v.thinking, v.sent = c.tokens.output, c.thinking, c.sent
	v.started, v.ended = c.at, c.at+c.duration
	v.short += c.tokens.write5m + c.tokens.writeAny
	v.long += c.tokens.write1h
}
