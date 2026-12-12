package main

import (
	"sort"
	"strings"
	"time"
)

var ultrafastPromoEnd = time.Date(2027, time.March, 1, 8, 0, 0, 0, time.UTC).Unix()

func isUltrafastTier(tier string) bool {
	switch strings.ToLower(strings.TrimSpace(tier)) {
	case "ultrafast", "ultra_fast", "ultra-fast":
		return true
	}
	return false
}

func (p price) paidUltrafastMultiplier(mode string, requestedAt int64) float64 {
	rate := p.Ultrafast
	if mode == pricingModeCredits {
		rate = p.Codex.Ultrafast
	}
	switch normalizeModel(p.Model) {
	case "gpt-6.2-astra", "gpt-6.2-sol":
		if rate == 0 || rate == 3 || rate == 6 {
			if requestedAt < ultrafastPromoEnd {
				return 3
			}
			return 6
		}
	case "gpt-6-astra", "gpt-6.1-sol":
		if rate == 0 {
			return 6
		}
	}
	return rate
}

func (p price) includedUltrafastMultiplier() float64 {
	if p.Codex.UltrafastIncluded > 0 {
		return p.Codex.UltrafastIncluded
	}
	switch normalizeModel(p.Model) {
	case "gpt-6.2-astra", "gpt-6.2-sol":
		return 6
	case "gpt-6-astra", "gpt-6.1-sol":
		return 8
	}
	return 0
}

func (c config) effectiveUltrafastMultiplier(p price, requestedAt int64) float64 {
	mode := normalizePricingMode(c.PricingMode)
	model := normalizeModel(p.Model)
	if mode == pricingModeCustom {
		if custom := c.CustomPrices[model].UltrafastMultiplier; custom > 0 {
			return custom
		}
	} else if c.LearnedFit != nil && c.LearnedFit.Available {
		if estimate := c.LearnedFit.Ultrafast[model]; appliedWeight(estimate) {
			return estimate.Value
		}
	}
	return p.paidUltrafastMultiplier(mode, requestedAt)
}

func quotaUltrafastApplied(fit *weightFit, model string) float64 {
	model = normalizeModel(model)
	if fit != nil && fit.Available {
		if estimate := fit.Ultrafast[model]; appliedWeight(estimate) || estimate.PriorLocked {
			return estimate.Value
		}
	}
	return (price{Model: model}).includedUltrafastMultiplier()
}

func ultrafastParameter(model string) string {
	return "ultrafast:" + normalizeModel(model)
}

func observedUltrafastModels(segments []quotaSegment) []string {
	seen := make(map[string]bool)
	var models []string
	for _, segment := range segments {
		for _, feature := range segment.Features {
			if !feature.Ultrafast || feature.Tokens <= 0 {
				continue
			}
			model := normalizeModel(feature.Model)
			if !seen[model] {
				seen[model] = true
				models = append(models, model)
			}
		}
	}
	sort.Strings(models)
	return models
}

func ultrafastReferencePrice(model string, prices map[string]price) price {
	model = normalizeModel(model)
	catalogPrice := prices[model]
	catalogPrice.Model = model
	return catalogPrice
}
