package main

import (
	"math"
	"testing"
)

func testAnchorFit() *weightFit {
	return &weightFit{ReferenceModel: legacyWeightReferenceModel, ReferenceInputCredits: 100, EligibilityVersion: weightEligibilityVersion, Available: true, Models: []learnedModelWeights{
		{Model: "gpt-5.6-sol", Input: weightEstimate{Value: 1, Low: 1, High: 1, Identified: true}, Cache: weightEstimate{Value: .1, Low: .1, High: .1, Identified: true}, Output: weightEstimate{Value: 5, Low: 5, High: 5, Identified: true}},
		{Model: "gpt-6-astra", Input: weightEstimate{Value: 3, Low: 2.4, High: 3.6, Identified: true}, Cache: weightEstimate{Value: .3, Low: .24, High: .36, Identified: true}, Output: weightEstimate{Value: 15, Low: 12, High: 18, Identified: true}},
		{Model: "gpt-6-sol", Input: weightEstimate{Value: .5, Low: .5, High: .5, PriorLocked: true}},
	}}
}

func legacyPricingConfig() config {
	cfg := defaultConfig()
	cfg.AnchorModel = legacyWeightReferenceModel
	return cfg
}

func TestAnchoredPricesUseOfficialShapeAndRelativeAdjustment(t *testing.T) {
	ref := price{Model: "gpt-5.6-sol", Input: 4, CacheRead: .4, Output: 20, CacheWrite: 5}
	astra := price{Model: "gpt-6-astra", Input: 10, CacheRead: 1, Output: 50, CacheWrite: 12.5}
	sol := price{Model: "gpt-6-sol", Input: 2, CacheRead: .2, Output: 10, CacheWrite: 2.5}
	cfg := legacyPricingConfig()
	cfg.PricingMode = pricingModeAPI
	cfg.AnchorModel = "gpt-5.6-sol"
	cfg.LearnedFit = testAnchorFit()
	cfg.PriceCatalog = map[string]price{"gpt-5.6-sol": ref, "gpt-6-astra": astra, "gpt-6-sol": sol}
	got, adjustment := cfg.effectiveModelPrice(astra)
	for _, check := range []struct{ value, want float64 }{{got.Input, 12}, {got.CacheRead, 1.2}, {got.Output, 60}, {got.CacheWrite, 12.5}} {
		if math.Abs(check.value-check.want) > 1e-9 {
			t.Fatalf("adjusted rate=%f want=%f", check.value, check.want)
		}
	}
	if !adjustment.Calibrated || adjustment.Baseline || math.Abs(adjustment.Factor-1.2) > 1e-9 {
		t.Fatalf("adjustment=%#v", adjustment)
	}
	cfg.AnchorModel = "gpt-6-astra"
	anchor, anchorInfo := cfg.effectiveModelPrice(astra)
	if anchor.Input != astra.Input || anchor.CacheRead != astra.CacheRead || anchor.Output != astra.Output || !anchorInfo.Baseline || anchorInfo.Factor != 1 {
		t.Fatalf("anchor=%#v info=%#v", anchor, anchorInfo)
	}
	other, _ := cfg.effectiveModelPrice(ref)
	if math.Abs(other.Input-4/1.2) > 1e-9 {
		t.Fatalf("relative anchor price=%f", other.Input)
	}
	locked, lockInfo := cfg.effectiveModelPrice(sol)
	if math.Abs(locked.Input-2/1.2) > 1e-9 || lockInfo.Calibrated {
		t.Fatalf("locked target=%#v info=%#v", locked, lockInfo)
	}
	cfg.PricingMode = pricingModeCredits
	cfg.AnchorModel = "gpt-5.6-sol"
	credits, _ := cfg.effectiveModelPrice(astra)
	if math.Abs(credits.Input-300) > 1e-9 || math.Abs(credits.Output-1500) > 1e-9 {
		t.Fatalf("credits=%#v", credits)
	}
	cfg.AnchorModel = "gpt-6-astra"
	anchorCredits, _ := cfg.effectiveModelPrice(astra)
	if anchorCredits.Input != 250 || anchorCredits.Output != 1250 {
		t.Fatalf("credits anchor=%#v", anchorCredits)
	}
}

func TestCustomPricesIgnoreLearnerAndAnchor(t *testing.T) {
	astra := price{Model: "gpt-6-astra", Input: 10, CacheRead: 1, Output: 50, CacheWrite: 12.5, LongInput: 20, LongRead: 2, LongOutput: 75, LongWrite: 25}
	cfg := legacyPricingConfig()
	cfg.PricingMode = pricingModeCustom
	cfg.LearnedFit = testAnchorFit()
	cfg.CustomFastMultiplier = 3
	cfg.CustomLongContext = false
	cfg.CustomPrices = map[string]customModelPrice{"gpt-6-astra": {Input: 7, CacheRead: .7, Output: 35, CacheWrite: 8}}
	for _, anchor := range []string{"gpt-5.6-sol", "gpt-6-astra"} {
		cfg.AnchorModel = anchor
		p, adjustment := cfg.effectiveModelPrice(astra)
		if p.Input != 7 || p.CacheRead != .7 || p.Output != 35 || p.CacheWrite != 8 || adjustment.Factor != 1 {
			t.Fatalf("custom=%#v adjustment=%#v", p, adjustment)
		}
		cost := calculateCost(astra, usageDetail{InputTokens: 1_000_000}, "fast", cfg)
		if math.Abs(cost-21) > 1e-9 {
			t.Fatalf("custom fast cost=%f", cost)
		}
	}
}

func TestFastIncludedRateIsSeparateFromPaidAndCalibratedRates(t *testing.T) {
	cfg := defaultConfig()
	for model, included := range map[string]float64{
		"gpt-6-astra": 2.5, "gpt-6.1-sol": 2.5, "gpt-6.2-astra": 2, "gpt-6.2-sol": 2, "gpt-6.3-astra": 2,
	} {
		row := cfg.priceRow(price{Model: model})
		if row.IncludedFastMultiplier != included || row.OfficialFastMultiplier != 2 || row.FastMultiplier != 2 {
			t.Fatalf("%s: unexpected Fast rates: %+v", model, row)
		}
	}
	const model = legacyWeightReferenceModel
	catalog := price{Model: model, Codex: codexCreditRates{Input: 100, Cached: 10, Output: 500, Fast: 1.5, FastIncluded: 3}}
	prices := map[string]price{model: catalog}
	feature := segmentFeature{Model: model, Type: "input", Fast: true}
	if rate := referenceFeatureRate(feature, pricingModeCredits, prices); rate != 300 {
		t.Fatalf("quota reference = %g, want 300", rate)
	}
	fit, err := fitQuotaWeights(separateModifierSegments(30), prices, 1800001000, legacyWeightLearnerOptions())
	if err != nil {
		t.Fatal(err)
	}
	fit.Fast = weightEstimate{Identified: true, Value: 2, Low: 1.8, High: 2.2}
	cfg.LearnedFit = &fit
	row := cfg.priceRow(catalog)
	if row.OfficialFastMultiplier != 1.5 || row.IncludedFastMultiplier != 3 || row.FastMultiplier != 2.4 || row.FastSource != "independent" {
		t.Fatalf("Fast fit must scale the included rate, not the paid rate: %+v", row)
	}
}

func TestFastAndLongShowLearnedAgainstOfficial(t *testing.T) {
	p, _ := officialGPT6Price("gpt-6-astra")
	cfg := legacyPricingConfig()
	cfg.PricingMode = pricingModeAPI
	cfg.LearnedFit = testAnchorFit()
	cfg.LearnedFit.Fast = weightEstimate{Value: 3, Low: 2.5, High: 3.5, Identified: true}
	cfg.LearnedFit.LongContext = weightEstimate{Value: 1.2, Low: 1, High: 1.4, Identified: true}
	row := cfg.priceRow(p)
	if row.OfficialFastMultiplier != 2 || row.FastMultiplier != 3 || row.OfficialLongMultiplier != 2 || math.Abs(row.LongMultiplier-1.2) > 1e-9 || math.Abs(row.LongUncertaintyPercent-100.0/6) > 1e-9 {
		t.Fatalf("multipliers=%#v", row)
	}
	got := calculateCost(p, usageDetail{InputTokens: 1_000_000}, "fast", cfg)
	if math.Abs(got-43.2) > 1e-9 {
		t.Fatalf("learned fast/long cost=%f", got)
	}
}

func TestLongContextUsesLearnedOrOfficialTier(t *testing.T) {
	p, _ := officialGPT6Price("gpt-6-astra")
	detail := usageDetail{InputTokens: 1_000_000, CacheReadTokens: 200_000, CacheCreationTokens: 100_000, OutputTokens: 50_000}
	for _, tc := range []struct {
		name, mode string
		locked     bool
		want       float64
		multiplier float64
	}{
		{"api_learned", pricingModeAPI, false, (700_000*12 + 200_000*1.2 + 100_000*12.5 + 50_000*60) / 1_000_000 * 1.2, 1.2},
		{"api_locked", pricingModeAPI, true, (700_000*24 + 200_000*2.4 + 100_000*25 + 50_000*90) / 1_000_000, 2},
		{"credits_learned", pricingModeCredits, false, (700_000*300 + 200_000*30 + 100_000*0 + 50_000*1500) / 1_000_000 * 1.2, 1.2},
		{"credits_locked", pricingModeCredits, true, (700_000*300 + 200_000*30 + 100_000*0 + 50_000*1500) / 1_000_000, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := legacyPricingConfig()
			cfg.PricingMode = tc.mode
			cfg.PriceCatalog = map[string]price{"gpt-5.6-sol": {Model: "gpt-5.6-sol", Input: 4}, p.Model: p}
			cfg.LearnedFit = testAnchorFit()
			cfg.LearnedFit.LongContext = weightEstimate{Value: 1.2, Low: 1, High: 1.4, PriorLocked: tc.locked, Identified: !tc.locked}
			got := calculateCost(p, detail, "", cfg)
			if math.Abs(got-tc.want) > 1e-9 {
				t.Fatalf("cost=%f want=%f", got, tc.want)
			}
			row := cfg.priceRow(p)
			if math.Abs(row.LongMultiplier-tc.multiplier) > 1e-9 || (row.LongUncertaintyPercent > 0) == tc.locked {
				t.Fatalf("long price row=%#v", row)
			}
		})
	}
}

func TestFastUsesLearnedOrOfficialMultiplierWithoutStacking(t *testing.T) {
	p, _ := officialGPT6Price("gpt-6-astra")
	for _, mode := range []string{pricingModeAPI, pricingModeCredits} {
		for _, locked := range []bool{false, true} {
			cfg := legacyPricingConfig()
			cfg.PricingMode = mode
			cfg.LongContextThreshold = 2_000_000
			cfg.PriceCatalog = map[string]price{"gpt-5.6-sol": {Model: "gpt-5.6-sol", Input: 4}, p.Model: p}
			cfg.LearnedFit = testAnchorFit()
			cfg.LearnedFit.Fast = weightEstimate{Value: 3, PriorLocked: locked, Identified: !locked}
			standard := calculateCost(p, usageDetail{InputTokens: 1_000_000}, "", cfg)
			got := calculateCost(p, usageDetail{InputTokens: 1_000_000}, "fast", cfg)
			want := 3.0
			if locked {
				want = cfg.officialFastMultiplier(p)
			}
			if math.Abs(got-standard*want) > 1e-9 {
				t.Fatalf("mode=%s locked=%v fast=%f standard=%f want ratio=%f", mode, locked, got, standard, want)
			}
		}
	}
}

func TestUnlistedCreditsPriceIsMarkedAsEstimate(t *testing.T) {
	cfg := legacyPricingConfig()
	row := cfg.priceRow(price{Model: "gpt-unlisted", Input: 3, CacheRead: .3, Output: 15, CacheWrite: 4})
	if row.OfficialListed || row.Official.Input != 75 || row.Official.CacheWrite != 0 {
		t.Fatalf("fallback row=%#v", row)
	}
}

func TestAdjustmentKeepsCreditLearningUnitsWhenAPICatalogChanges(t *testing.T) {
	cfg := legacyPricingConfig()
	cfg.PricingMode = pricingModeAPI
	cfg.LearnedFit = testAnchorFit()
	astra := price{Model: "gpt-6-astra", Input: 10, CacheRead: 1, Output: 50}
	cfg.PriceCatalog = map[string]price{"gpt-5.6-sol": {Model: "gpt-5.6-sol", Input: 5}, "gpt-6-astra": astra}
	p, _ := cfg.effectiveModelPrice(astra)
	if math.Abs(p.Input-12) > 1e-9 {
		t.Fatalf("input=%f want 12; API catalog prices must not change the Credits learning unit", p.Input)
	}
	delete(cfg.PriceCatalog, "gpt-5.6-sol")
	p, _ = cfg.effectiveModelPrice(astra)
	if math.Abs(p.Input-12) > 1e-9 {
		t.Fatalf("fallback input=%f want 12", p.Input)
	}
}
