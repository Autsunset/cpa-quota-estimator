package main

import (
	"context"
	"slices"
)

var allowanceModelOrder = []string{
	"gpt-6.3-astra",
	"gpt-6.2-astra",
	"gpt-6.2-sol",
	"gpt-6-astra",
	"gpt-6.1-sol",
	"gpt-6.1-terra",
	"gpt-6-sol",
	"gpt-6-luna",
	"gpt-5.6-sol",
	"gpt-5.6-terra",
	"gpt-5.6-luna",
	"gpt-5.5",
	"gpt-5.4",
	"gpt-5.4-mini",
	"gpt-5.3-codex",
}

func (s *store) modelAllowances(ctx context.Context, capacity estimate, mix cycleUsageMix, cfg config) ([]modelAllowance, error) {
	prices, err := s.listPrices(ctx)
	if err != nil {
		return nil, err
	}
	byModel := make(map[string]price, len(prices))
	models := slices.Clone(allowanceModelOrder)
	for _, p := range prices {
		model := normalizeModel(p.Model)
		byModel[model] = p
		if p.Codex.Input > 0 && !slices.Contains(allowanceModelOrder, model) {
			models = append(models, model)
		}
	}
	out := make([]modelAllowance, 0, len(models))
	for _, model := range models {
		p, ok := byModel[model]
		if !ok {
			continue
		}
		p, _ = cfg.effectiveModelPrice(p)
		if p.Input <= 0 && p.Output <= 0 && p.CacheRead <= 0 {
			continue
		}
		item := modelAllowance{
			Model:               model,
			ModelMultiplier:     1,
			PricingMode:         normalizePricingMode(cfg.PricingMode),
			ValueUnit:           pricingValueUnit(cfg.PricingMode),
			InputRate:           p.Input,
			OutputRate:          p.Output,
			CacheReadRate:       p.CacheRead,
			InputTokens:         tokensForValue(capacity.RemainingCostUSD, p.Input),
			OutputTokens:        tokensForValue(capacity.RemainingCostUSD, p.Output),
			CacheReadTokens:     tokensForValue(capacity.RemainingCostUSD, p.CacheRead),
			FullInputTokens:     tokensForValue(capacity.FullWindowCostUSD, p.Input),
			FullOutputTokens:    tokensForValue(capacity.FullWindowCostUSD, p.Output),
			FullCacheReadTokens: tokensForValue(capacity.FullWindowCostUSD, p.CacheRead),
		}
		if rate := mix.ratePerMillion(p); rate > 0 {
			remaining := tokensForValue(capacity.RemainingCostUSD, rate)
			full := tokensForValue(capacity.FullWindowCostUSD, rate)
			item.MixedTokens, item.FullMixedTokens = &remaining, &full
		}
		out = append(out, item)
	}
	return out, nil
}

func tokensForValue(value, ratePerMillion float64) float64 {
	if value <= 0 || ratePerMillion <= 0 {
		return 0
	}
	return value * 1_000_000 / ratePerMillion
}

// Input already includes cache reads and writes. Price each category once.
func (mix cycleUsageMix) ratePerMillion(p price) float64 {
	if mix.Input <= 0 || mix.Output < 0 || mix.Read < 0 || mix.Write < 0 || mix.Read > mix.Input-mix.Write {
		return 0
	}
	uncached := mix.Input - mix.Read - mix.Write
	if (uncached > 0 && p.Input <= 0) || (mix.Output > 0 && p.Output <= 0) ||
		(mix.Read > 0 && p.CacheRead <= 0) || (mix.Write > 0 && p.CacheWrite <= 0) {
		return 0
	}
	cost := float64(uncached)*p.Input + float64(mix.Read)*p.CacheRead +
		float64(mix.Write)*p.CacheWrite + float64(mix.Output)*p.Output
	return cost / (float64(mix.Input) + float64(mix.Output))
}
