package main

import (
	"context"
	"math"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestGPT63AstraXhighPricing(t *testing.T) {
	ctx := context.Background()
	store, err := openStore(filepath.Join(t.TempDir(), "astra.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.close()
	if err := seedPrices(ctx, store); err != nil {
		t.Fatal(err)
	}
	cfg := defaultConfig()
	for _, name := range []string{"gpt-6.3-astra", " GPT-6.3 Astra xhigh ", "OpenAI/GPT-6.3-Astra(xhigh)", "gpt-6.3-astra-xhigh"} {
		catalog, found, err := store.getPrice(ctx, name)
		if err != nil || !found || catalog.Model != "gpt-6.3-astra" || catalog.Input != 8 || catalog.CacheRead != .4 || catalog.CacheWrite != 10 || catalog.Output != 40 {
			t.Fatalf("%s: %+v %v", name, catalog, err)
		}
		row := cfg.priceRow(catalog)
		if !row.OfficialListed || row.Official.Input != 200 || row.Official.CacheRead != 10 || row.Official.Output != 1000 || row.FastMultiplier != 2 || row.UltrafastMultiplier != 0 {
			t.Fatalf("unexpected credit row: %+v", row)
		}
	}
	allowances, err := store.modelAllowances(ctx, estimate{RemainingCostUSD: 200}, cycleUsageMix{}, cfg)
	if err != nil || len(allowances) == 0 || allowances[0].Model != "gpt-6.3-astra" || allowances[0].InputTokens != 1_000_000 {
		t.Fatalf("allowances: %+v %v", allowances, err)
	}
	plugin := &app{cfg: cfg, store: store}
	for _, tier := range []string{"default", "priority"} {
		err = plugin.recordUsage(usageRecord{AuthID: "example", Model: "gpt-6.3-astra", ServiceTier: tier, ReasoningEffort: "xhigh",
			Detail: usageDetail{InputTokens: 200_000, CachedTokens: 100_000, OutputTokens: 10_000, ReasoningTokens: 8_000}})
		if err != nil {
			t.Fatal(err)
		}
	}
	usage, err := store.usageBreakdown(ctx, "example", 0, time.Now().Unix()+60, 1, cfg)
	if err != nil || usage.CurrentValue != 93 || usage.OfficialCredits != 93 || usage.UnpricedRequests != 0 {
		t.Fatalf("xhigh must not double-count reasoning or add a tier: %+v %v", usage, err)
	}
	if _, ok := officialCreditsForUsage("gpt-6.3-astra", "ultrafast", 200_000, 0, 0, 0); ok {
		t.Fatal("invented an unpublished Ultrafast price")
	}
}

func TestUltrafastPaidAndIncludedRates(t *testing.T) {
	for _, model := range []string{"gpt-6.2-astra", "gpt-6.2-sol", "gpt-6-astra", "gpt-6.1-sol"} {
		paid, included := 3.0, 6.0
		if model == "gpt-6-astra" || model == "gpt-6.1-sol" {
			paid, included = 6, 8
		}
		catalog, _ := officialGPT6Price(model)
		cfg := defaultConfig()
		detail := usageDetail{InputTokens: 400_000, CacheReadTokens: 100_000, CacheCreationTokens: 50_000, OutputTokens: 10_000}
		combined := weightEstimate{Value: 12, Identified: true}
		cfg.LearnedFit = &weightFit{Available: true, Fast: weightEstimate{Value: 4, Identified: true}, FastLong: &combined,
			Models: []learnedModelWeights{{Model: model, Input: weightEstimate{Value: 1}}}}
		for _, mode := range []string{pricingModeCredits, pricingModeAPI, pricingModeCustom} {
			cfg.PricingMode = mode
			standard := calculateCost(catalog, detail, "default", cfg)
			for _, tier := range []string{"ultrafast", " UltraFast ", "ultra_fast", "ultra-fast"} {
				for timestamp, multiplier := range map[int64]float64{ultrafastPromoEnd - 1: paid, ultrafastPromoEnd: 6} {
					got := calculateCostAt(catalog, detail, tier, cfg, timestamp)
					if standard <= 0 || math.Abs(got-standard*multiplier) > 1e-9 {
						t.Fatalf("%s/%s/%s: %g, want %g", model, mode, tier, got, standard*multiplier)
					}
				}
			}
		}
		value, ok := learnedEquivalentForUsage(cfg.LearnedFit, model, detail, "ultrafast", 272000)
		if !ok || math.Abs(value-.3*included) > 1e-9 {
			t.Fatalf("included usage took a paid or Fast+long multiplier: %g", value)
		}
		cfg.CustomPrices = map[string]customModelPrice{model: {Input: 5, UltrafastMultiplier: 4.5}}
		if got := calculateCost(catalog, usageDetail{InputTokens: 100_000}, "ultrafast", cfg); got != 2.25 {
			t.Fatalf("custom multiplier: %g", got)
		}
	}
}

func TestUltrafastHistoricalRepricingAndMigration(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "old.sqlite")
	store, err := openStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = seedPrices(ctx, store); err != nil {
		t.Fatal(err)
	}
	_, err = store.db.Exec(`ALTER TABLE model_prices DROP COLUMN ultrafast;
		ALTER TABLE codex_credit_prices DROP COLUMN ultrafast;
		ALTER TABLE codex_credit_prices DROP COLUMN ultrafast_included;
		DELETE FROM metadata WHERE key=?;
		INSERT INTO metadata(key,value) VALUES ('quota_segments_v3','complete'),('pricing_settings','{"pricing_mode":"credits"}'),('pricing_formula_v0192_pooling','applied')`, segmentBackfillKey)
	if err != nil {
		t.Fatal(err)
	}
	_, err = store.db.Exec(`INSERT INTO usage_events(requested_at,account,model,service_tier,input_tokens,total_tokens,cost_usd) VALUES
		(?,'test','gpt-6.2-sol','ultrafast',100000,100000,5),
		(?,'test','gpt-6.2-sol','ULTRA_FAST',100000,100000,5),
		(?,'test','openai/gpt-6.3-astra(xhigh)','priority',100000,100000,0)`, ultrafastPromoEnd-1, ultrafastPromoEnd, ultrafastPromoEnd+1)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.close(); err != nil {
		t.Fatal(err)
	}
	store, err = openStore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.close()
	cfg := defaultConfig()
	settings, err := store.loadPricingSettings(ctx, cfg.pricingSettings())
	if err != nil || !settings.Migrated {
		t.Fatalf("missing pricing migration: %+v %v", settings, err)
	}
	if _, err = store.recalculatePricing(ctx, settings, cfg, nil); err != nil {
		t.Fatal(err)
	}
	data, err := store.usageBreakdown(ctx, "test", ultrafastPromoEnd-10, ultrafastPromoEnd+10, 1, cfg)
	if err != nil || data.CurrentValue != 85 || data.OfficialCredits != 85 || data.UnpricedRequests != 0 || len(data.Rows) != 2 ||
		data.Rows[0].ServiceTier != "ultrafast" || data.Rows[0].Requests != 2 || *data.Rows[0].OfficialCredits != 45 {
		t.Fatalf("historical price mismatch: %+v %v", data, err)
	}
	if settings, err = store.loadPricingSettings(ctx, cfg.pricingSettings()); err != nil || settings.Migrated {
		t.Fatalf("migration ran more than once: %+v %v", settings, err)
	}
}

func TestUltrafastCatalogPreservesIndependentRates(t *testing.T) {
	ctx := context.Background()
	store, err := openStore(filepath.Join(t.TempDir(), "catalog.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.close()
	const model = "gpt-7-sol"
	api, err := decodeCatalog(strings.NewReader(`{"providers":{"openai":{"models":{"gpt-7-sol":{"cost":{"input":2,"output":10},"experimental":{"modes":{"ultrafast":{"cost":{"input":8}}}}}}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	card, err := decodeCodexCredits("## Speed multipliers\nFast\n| GPT-7 Sol | 2x | 1.5x |\nUltrafast\n| GPT-7 Sol | 7x | 3.5x |\n## Token rates\n| GPT-7 Sol | 50 | 2.5 | 250 |\n")
	if err != nil {
		t.Fatal(err)
	}
	if err = store.writePriceCatalog(ctx, api, card, false, true); err != nil {
		t.Fatal(err)
	}
	api[0].Ultrafast = 0
	card[model] = codexCreditRates{Input: 50, Cached: 2.5, Output: 250}
	if err = store.writePriceCatalog(ctx, api, card, false, true); err != nil {
		t.Fatal(err)
	}
	catalog, found, err := store.getPrice(ctx, model)
	if err != nil || !found || catalog.Ultrafast != 4 || catalog.Codex.Fast != 1.5 || catalog.Codex.FastIncluded != 2 || catalog.Codex.Ultrafast != 3.5 || catalog.Codex.UltrafastIncluded != 7 {
		t.Fatalf("partial sync lost cached rates: %+v %v", catalog, err)
	}
	previous, err := store.pendingPriceCatalogRevision(ctx)
	if err != nil || previous != 1 {
		t.Fatalf("missing rates triggered repricing: %d %v", previous, err)
	}
	card[model] = codexCreditRates{Input: 50, Cached: 2.5, Output: 250, UltrafastIncluded: 8}
	if err = store.writePriceCatalog(ctx, nil, card, false, true); err != nil {
		t.Fatal(err)
	}
	if revision, err := store.pendingPriceCatalogRevision(ctx); err != nil || revision != previous+1 {
		t.Fatalf("quota-only change did not trigger refit: %d %v", revision, err)
	}
	card, err = decodeCodexCredits("## Speed multipliers\nFast\n| GPT-7 Sol | 3x | — |\n## Token rates\n| GPT-7 Sol | 50 | 2.5 | 250 |\n")
	if err != nil {
		t.Fatal(err)
	}
	if err = store.writePriceCatalog(ctx, nil, card, false, true); err != nil {
		t.Fatal(err)
	}
	if revision, err := store.pendingPriceCatalogRevision(ctx); err != nil || revision != previous+2 {
		t.Fatalf("Fast quota change did not trigger refit: %d %v", revision, err)
	}
	catalog, found, err = store.getPrice(ctx, model)
	if err != nil || !found || catalog.Codex.Fast != 1.5 || catalog.Codex.FastIncluded != 3 {
		t.Fatalf("Fast quota update lost independent paid rate: %+v %v", catalog, err)
	}
}

func TestUltrafastCalibrationIsPerModel(t *testing.T) {
	const astra, sol = "gpt-6.2-astra", "gpt-6.2-sol"
	const now = int64(1_800_000_000)
	options := defaultWeightLearnerOptions()
	options.ReferenceModel = astra
	var segments []quotaSegment
	for index := 0; index < 600; index++ {
		model := astra
		weight := 1.0
		ultra := 4.5
		if index%2 == 1 {
			model, weight, ultra = sol, .25, 8
		}
		feature := segmentFeature{Model: model, Type: "input"}
		switch index % 6 {
		case 2, 3:
			feature.Ultrafast = true
			weight *= ultra
		case 4, 5:
			feature.Fast = true
			weight *= 2
		}
		feature.Tokens = int64(54_000 / weight)
		segments = append(segments, quotaSegment{Account: "test", Window: mainQuotaScope, CycleID: 1, EndAt: now - 600 + int64(index),
			DP: 1, BoundaryWeight: 1, Features: []segmentFeature{feature}})
	}
	fit, err := fitQuotaWeights(segments, nil, now, options)
	if err != nil {
		t.Fatal(err)
	}
	cfg := defaultConfig()
	cfg.AnchorModel, cfg.LearnedFit = astra, &fit
	for model, want := range map[string]float64{astra: 4.5, sol: 8} {
		estimate := fit.Ultrafast[model]
		if !supportedWeight(estimate) || math.Abs(estimate.Value/want-1) > .04 {
			t.Fatalf("%s: expected an independent multiplier near %g, got %+v", model, want, estimate)
		}
		catalog, _ := officialGPT6Price(model)
		row := cfg.priceRow(catalog)
		if row.UltrafastMultiplier != estimate.Value || row.UltrafastSource != "independent" || row.IncludedUltrafastMultiplier != 6 || math.Abs(row.FastMultiplier-2) > .05 {
			t.Fatalf("wrong modifier in pricing preview: %+v", row)
		}
		if credits, ok := catalog.officialCreditsForUsageAt("ultrafast", 1_000_000, 0, 0, 0, ultrafastPromoEnd-1); !ok || credits != 3*row.Official.Input {
			t.Fatal("calibration changed official spend")
		}
	}
	for _, segment := range segments[:6] {
		feature := segment.Features[0]
		tier := "standard"
		if feature.Ultrafast {
			tier = "ultrafast"
		} else if feature.Fast {
			tier = "priority"
		}
		request, ok := learnedEquivalentForUsage(&fit, feature.Model, usageDetail{InputTokens: feature.Tokens}, tier, 272000)
		if !ok || math.Abs(request-learnedSegmentEquivalent(segment, fit)) > 1e-8 || math.Abs(request*fit.CycleScales[0].Scale.Value-fit.predict(segment, nil)) > 1e-6 {
			t.Fatalf("inconsistent request, segment or fitted value for %s/%s", feature.Model, tier)
		}
	}
}

func TestUltrafastSegmentSeparatesTiers(t *testing.T) {
	const model = "gpt-6.2-astra"
	var events []segmentEvent
	for index, tier := range []string{"default", "fast", "default", "ultrafast"} {
		events = append(events, segmentEvent{ID: int64(index + 1), RequestedAt: 100 + int64(index), Model: model, ServiceTier: tier,
			InputTokens: 100_000, HasUsed: true, UsedPercent: float64(index / 3), ResetAt: 1000})
	}
	segments := buildQuotaSegments(segmentKey{Account: "a", Window: mainQuotaScope, CycleID: 1}, events, 0, nil, 272000, nil)
	if len(segments) != 1 || len(segments[0].Features) != 3 || !segments[0].Features[2].Ultrafast || segments[0].Features[2].Fast {
		t.Fatalf("tiers were combined: %+v", segments)
	}
	if got := referenceEquivalent(segments[0], pricingModeCredits, nil, model); math.Abs(got-.9) > 1e-9 {
		t.Fatalf("expected included 1x + 2x + 6x, got %g", got)
	}
	segments[0].Features[2].Model = "gpt-6.3-astra"
	if got := referenceEquivalent(segments[0], pricingModeCredits, nil, model); got != 0 {
		t.Fatalf("unknown Ultrafast must not bias a mixed segment: %g", got)
	}
}
