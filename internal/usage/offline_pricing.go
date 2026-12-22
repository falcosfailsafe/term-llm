package usage

import (
	"math"
	"time"
)

// OfflineTokenPrices are integer currency micros per million tokens, converted
// from the canonical bundled catalog. They are rates, not a request charge.
type OfflineTokenPrices struct {
	Input, Output, CacheRead, CacheWrite int64
}

// OfflinePricing contains only explicitly dated first-party list-price evidence.
// LongContext applies to the WHOLE request when all input (including caches)
// exceeds LongContextThreshold. CacheWriteTTL names the write price's required
// TTL, not evidence that a particular request used that TTL.
type OfflinePricing struct {
	Currency, Source, AsOf string
	Base                   OfflineTokenPrices
	LongContext            *OfflineTokenPrices
	LongContextThreshold   int64
	CacheWriteTTL          string
	// Intro replaces Base for requests started before IntroEnds.
	Intro     *OfflineTokenPrices
	IntroEnds time.Time
}

// BaseAt returns the ordinary rates in force at a request's start. An unknown
// (zero) time gets the standard rate, never the discount.
func (p OfflinePricing) BaseAt(at time.Time) OfflineTokenPrices {
	if p.Intro != nil && !at.IsZero() && at.Before(p.IntroEnds) {
		return *p.Intro
	}
	return p.Base
}

// OneHourCacheWrite returns the one-hour write price that goes with rates. Only
// Anthropic's list, whose ordinary write price is for five minutes, has one.
func (p OfflinePricing) OneHourCacheWrite(rates OfflineTokenPrices) (int64, bool) {
	return rates.Input * oneHourCacheWriteInputMultiple, p.CacheWriteTTL == "5m"
}

// LookupOfflinePricing reads the bundled map directly: no fetcher, filesystem,
// network, prefix/substring matching, effort aliases or provider-name inference.
// The caller must independently establish the first-party upstream and exact
// service tier. Entries without a recorded verification date are not exposed.
func LookupOfflinePricing(provider, model string) (OfflinePricing, bool) {
	var result OfflinePricing
	switch provider {
	case "typesafe":
		result = OfflinePricing{Currency: "USD", Source: "Bundled TypeSafe list pricing (docs.typesafe.ai/models)", Base: OfflineTokenPrices{Input: 42_000}}
		switch model {
		case "jev-1.13.0", "jev-1.14.0":
			result.AsOf = "2026-11-22"
		case "jev-1.16.0":
			result.AsOf = "2026-12-22"
			result.Intro = &OfflineTokenPrices{Input: 21_000}
			result.IntroEnds = time.Date(2027, time.January, 1, 0, 0, 0, 0, time.UTC)
		default:
			return OfflinePricing{}, false
		}
		return result, true
	case "openai":
		switch model {
		case "gpt-6.3-astra":
			result.AsOf, result.CacheWriteTTL = "2026-12-11", "30m"
		case "gpt-5.5", "gpt-5.6-terra", "gpt-5.3-codex":
			result.AsOf = "2026-09-15"
		default:
			return result, false
		}
		result.Source = "Bundled OpenAI list pricing (developers.openai.com)"
	case "anthropic":
		switch model {
		case "claude-opus-5", "claude-opus-4-8":
		default:
			return result, false
		}
		result.Source = "Bundled Anthropic list pricing"
		result.AsOf = "2026-09-14"
		result.CacheWriteTTL = "5m"
	default:
		return result, false
	}
	p, ok := bundledPricing[model]
	if !ok {
		return OfflinePricing{}, false
	}
	result.Currency = "USD"
	result.Base, ok = offlineTokenPrices(p.InputCostPerToken, p.OutputCostPerToken, p.CacheReadInputTokenCost, p.CacheCreationInputTokenCost)
	if !ok {
		return OfflinePricing{}, false
	}
	if p.WholeRequestTier {
		if p.TieredThreshold <= 0 {
			return OfflinePricing{}, false
		}
		tier, valid := offlineTokenPrices(p.InputCostPerTokenAbove200k, p.OutputCostPerTokenAbove200k, p.CacheReadCostAbove200k, p.CacheCreationCostAbove200k)
		if !valid {
			return OfflinePricing{}, false
		}
		result.LongContext = &tier
		result.LongContextThreshold = int64(p.TieredThreshold)
	}
	return result, true
}
func offlineTokenPrices(input, output, read, write float64) (OfflineTokenPrices, bool) {
	values := []float64{input, output, read, write}
	var micros [4]int64
	for i, v := range values {
		// USD/token -> USD micros/million tokens. Only exact integer-micro rates
		// are admitted; tolerance accommodates representation of the catalog floats.
		scaled := v * 1_000_000_000_000
		rounded := math.Round(scaled)
		if math.IsNaN(scaled) || math.IsInf(scaled, 0) || scaled < 0 || rounded > 9_007_199_254_740_991 || math.Abs(scaled-rounded) > 0.000001 {
			return OfflineTokenPrices{}, false
		}
		micros[i] = int64(rounded)
	}
	return OfflineTokenPrices{Input: micros[0], Output: micros[1], CacheRead: micros[2], CacheWrite: micros[3]}, true
}
