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

func (s *store) remainingModelAllowances(ctx context.Context, remainingValue float64, cfg config) ([]modelAllowance, error) {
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
			Model:           model,
			ModelMultiplier: 1,
			PricingMode:     normalizePricingMode(cfg.PricingMode),
			ValueUnit:       pricingValueUnit(cfg.PricingMode),
			InputRate:       p.Input,
			OutputRate:      p.Output,
			CacheReadRate:   p.CacheRead,
		}
		if remainingValue > 0 {
			item.InputTokens = tokensForValue(remainingValue, p.Input)
			item.OutputTokens = tokensForValue(remainingValue, p.Output)
			item.CacheReadTokens = tokensForValue(remainingValue, p.CacheRead)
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
