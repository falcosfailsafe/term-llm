package modelsdev

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"

	"github.com/term-llm/term-llm/internal/providerhttp"
)

// The stable catalog publishes one cache-write price per model. Only the
// experimental v2 feed splits it by cache lifetime, so it supplements the stable
// catalog with one-hour prices and nothing else. It is best effort: its schema
// may change, and every other rate must survive that.
const cacheWritePath = "/experimental/v2.0/api.json"

type v2Provider struct {
	Models map[string]struct {
		Cost json.RawMessage `json:"cost"`
	} `json:"models"`
}

type v2Cost struct {
	Text struct {
		Input struct {
			v2InputRates
			Overrides []json.RawMessage `json:"overrides"`
		} `json:"input"`
	} `json:"text"`
}

type v2InputRates struct {
	Price *float64 `json:"price"`
	Cache struct {
		// A number, or an object keyed by cache lifetime.
		Write json.RawMessage `json:"write"`
	} `json:"cache"`
}

func (r v2InputRates) writes() (fiveMinutes, oneHour *float64) {
	var byTTL map[string]*float64
	if json.Unmarshal(r.Cache.Write, &byTTL) != nil {
		return nil, nil
	}
	return byTTL["5m"], byTTL["1h"]
}

// decodeCacheWrites projects the v2 feed onto the stable shape. Entries it does
// not understand, or that carry no one-hour price, are left out.
func decodeCacheWrites(r io.Reader) (Catalog, error) {
	body, err := providerhttp.ReadBounded(r, MaxBodyBytes)
	if err != nil {
		return nil, fmt.Errorf("read models.dev cache-write catalog: %w", err)
	}
	var providers map[string]v2Provider
	if err := json.Unmarshal(body, &providers); err != nil {
		return nil, fmt.Errorf("decode models.dev cache-write catalog: %w", err)
	}
	catalog := make(Catalog)
	for id, provider := range providers {
		for model, entry := range provider.Models {
			cost := decodeV2Cost(entry.Cost)
			if cost == nil {
				continue
			}
			if catalog[id].Models == nil {
				catalog[id] = Provider{Models: make(map[string]Model)}
			}
			catalog[id].Models[model] = Model{Cost: cost}
		}
	}
	return catalog, nil
}

func decodeV2Cost(raw json.RawMessage) *Cost {
	var published v2Cost
	if len(raw) == 0 || json.Unmarshal(raw, &published) != nil {
		return nil
	}
	input := published.Text.Input
	cost := &Cost{Input: input.Price}
	cost.CacheWrite, cost.CacheWrite1h = input.writes()
	if cost.CacheWrite1h == nil {
		return nil
	}
	for _, raw := range input.Overrides {
		var override struct {
			v2InputRates
			When map[string]json.RawMessage `json:"when"`
		}
		if json.Unmarshal(raw, &override) != nil {
			continue
		}
		size, ok := contextBoundary(override.When)
		if !ok {
			continue
		}
		tier := Tier{Input: override.Price, Tier: TierBoundary{Type: "context", Size: size}}
		tier.CacheWrite, tier.CacheWrite1h = override.writes()
		cost.Tiers = append(cost.Tiers, tier)
	}
	return cost
}

// contextBoundary accepts only an override whose sole condition is one context
// size. Dates, regions, service tiers and combinations are not catalog tiers.
func contextBoundary(when map[string]json.RawMessage) (int, bool) {
	var bounds map[string]int
	if len(when) != 1 || json.Unmarshal(when["context"], &bounds) != nil || len(bounds) != 1 {
		return 0, false
	}
	size, ok := bounds["gt"]
	if !ok {
		size, ok = bounds["gte"]
	}
	return size, ok && size > 0
}

// addOneHourWrites copies one-hour prices for entries whose input and ordinary
// cache-write prices agree in both catalogs. A mismatch means the two describe
// different price revisions, so the one-hour price stays unpublished.
func addOneHourWrites(catalog, source Catalog) {
	for id, provider := range source {
		for name, model := range provider.Models {
			cost := catalog[id].Models[name].Cost
			if cost == nil || model.Cost == nil {
				continue
			}
			if cost.CacheWrite1h == nil && sameRate(cost.Input, model.Cost.Input) && sameRate(cost.CacheWrite, model.Cost.CacheWrite) {
				cost.CacheWrite1h = validRate(model.Cost.CacheWrite1h)
			}
			for i := range cost.Tiers {
				addTierOneHourWrite(&cost.Tiers[i], model.Cost.Tiers)
			}
		}
	}
}

func addTierOneHourWrite(tier *Tier, source []Tier) {
	for _, candidate := range source {
		if tier.CacheWrite1h == nil && tier.Tier == candidate.Tier && sameRate(tier.Input, candidate.Input) && sameRate(tier.CacheWrite, candidate.CacheWrite) {
			tier.CacheWrite1h = validRate(candidate.CacheWrite1h)
		}
	}
}

func sameRate(a, b *float64) bool {
	return a != nil && b != nil && math.Abs(*a-*b) <= 1e-9
}

func validRate(rate *float64) *float64 {
	if !validRates(rate) {
		return nil
	}
	return cloneRate(rate)
}

// fetchCacheWrites reads the supplement from the same base URL as the default
// catalog. An explicit nondefault endpoint names one document, so it has none.
func fetchCacheWrites(ctx context.Context, client *http.Client, endpoint string) (Catalog, error) {
	if !isDefaultEndpoint(endpoint) {
		return nil, nil
	}
	base, err := baseURL()
	if err != nil {
		return nil, err
	}
	body, err := get(ctx, client, base+cacheWritePath)
	if err != nil {
		return nil, err
	}
	defer body.Close()
	return decodeCacheWrites(body)
}
