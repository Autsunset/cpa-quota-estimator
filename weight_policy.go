package main

const fastFitBaseline = 2.5

// Paid API/Credits and included quota use different Fast defaults.
// Keep these separate even though their Standard token-price shapes overlap.
func builtInFastMultipliers(model string) (paid, included float64) {
	switch normalizeModel(model) {
	case "gpt-5.4", "gpt-6.3-astra", "gpt-6.2-astra", "gpt-6.2-sol":
		return 2, 2
	case "gpt-6-astra", "gpt-6.1-sol", "gpt-6.1-terra", "gpt-6-sol", "gpt-6-luna",
		"gpt-5.6", "gpt-5.6-sol", "gpt-5.6-terra", "gpt-5.6-luna", "gpt-5.5":
		return 2, 2.5
	}
	return 0, 0
}

func (p price) codexFastMultiplier() float64 {
	if p.Codex.Fast > 0 {
		return p.Codex.Fast
	}
	paid, _ := builtInFastMultipliers(p.Model)
	return paid
}

func includedFastMultiplier(model string, synced float64) float64 {
	if synced > 0 {
		return synced
	}
	_, included := builtInFastMultipliers(model)
	return included
}

func quotaFastPrior(model string, synced float64) float64 {
	if included := includedFastMultiplier(model, synced); included > 0 {
		return included
	}
	return fastFitBaseline
}

func (fit *weightFit) fastPrior(model string) float64 {
	if fit != nil {
		return quotaFastPrior(model, fit.FastIncluded[normalizeModel(model)])
	}
	return quotaFastPrior(model, 0)
}

func quotaFastApplied(fit *weightFit, model string) float64 {
	prior := fit.fastPrior(model)
	if fit != nil && fit.Available && appliedWeight(fit.Fast) {
		return prior * fit.Fast.Value / fastFitBaseline
	}
	return prior
}

func quotaLongApplied(fit *weightFit) float64 {
	if fit != nil && fit.Available && appliedWeight(fit.LongContext) {
		return fit.LongContext.Value
	}
	return 1
}

func quotaFastLongApplied(fit *weightFit, model string) (weightEstimate, bool) {
	if fit == nil || !fit.Available || fit.FastLong == nil || !appliedWeight(*fit.FastLong) {
		return weightEstimate{}, false
	}
	result := *fit.FastLong
	ratio := fit.fastPrior(model) / fastFitBaseline
	result.Value, result.Low, result.High = result.Value*ratio, result.Low*ratio, result.High*ratio
	return result, true
}

func apiFastTokenMultiplier(p price, typ string) float64 {
	standard, fast := p.Input, p.FastInput
	if typ == "cache" {
		standard, fast = p.CacheRead, p.FastRead
	}
	if typ == "output" {
		standard, fast = p.Output, p.FastOutput
	}
	if standard > 0 && fast > 0 {
		return fast / standard
	}
	return 2
}
