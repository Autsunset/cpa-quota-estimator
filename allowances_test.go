package main

import (
	"context"
	"math"
	"path/filepath"
	"testing"
)

func TestModelAllowancesFollowSelectedPricingMode(t *testing.T) {
	s, err := openStore(filepath.Join(t.TempDir(), "allowances.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.close()
	ctx := context.Background()
	if err = s.upsertPrices(ctx, []price{
		{Model: "gpt-5.6-sol", Input: 4, Output: 20, CacheRead: .4},
		{Model: "gpt-5.6-terra", Input: 2, Output: 12, CacheRead: .2},
		{Model: "gpt-5.6-luna", Input: .2, Output: 1.2, CacheRead: .02},
	}); err != nil {
		t.Fatal(err)
	}
	cfg := defaultConfig()
	cfg.PricingMode = pricingModeCredits
	rows, err := s.modelAllowances(ctx, estimate{RemainingCostUSD: 125, FullWindowCostUSD: 500}, cycleUsageMix{Input: 900, Read: 800, Output: 100}, cfg)
	if err != nil {
		t.Fatal(err)
	}
	byModel := make(map[string]modelAllowance)
	for _, row := range rows {
		byModel[row.Model] = row
	}
	checks := []struct {
		model                 string
		input, output, cached float64
	}{
		{"gpt-5.6-sol", 125.0e6 / 100, 125.0e6 / 500, 125.0e6 / 10},
		{"gpt-5.6-terra", 125.0e6 / 50, 125.0e6 / 300, 125.0e6 / 5},
		{"gpt-5.6-luna", 125.0e6 / 5, 125.0e6 / 30, 125.0e6 / .5},
	}
	for _, check := range checks {
		row, ok := byModel[check.model]
		if !ok {
			t.Fatalf("missing allowance for %s", check.model)
		}
		if row.ValueUnit != "credits" || math.Abs(row.InputTokens-check.input) > 1e-6 || math.Abs(row.OutputTokens-check.output) > 1e-6 || math.Abs(row.CacheReadTokens-check.cached) > 1e-6 {
			t.Fatalf("%s allowance = %#v", check.model, row)
		}
		if row.FullInputTokens != 4*check.input || row.FullOutputTokens != 4*check.output || row.FullCacheReadTokens != 4*check.cached {
			t.Fatalf("%s full cycle = %#v", check.model, row)
		}
	}

	// 100 uncached inputs, 800 reads and 100 outputs cost 68 credits per million Tokens.
	sol := byModel["gpt-5.6-sol"]
	if sol.MixedTokens == nil || sol.FullMixedTokens == nil || *sol.MixedTokens != 125e6/68 || *sol.FullMixedTokens != 500e6/68 {
		t.Fatalf("mixed allowance = %+v", sol)
	}
}

func TestCycleUsageRate(t *testing.T) {
	p := price{Input: 4, CacheRead: 1, CacheWrite: 5, Output: 20}
	for mix, want := range map[cycleUsageMix]float64{
		{}:                      0,
		{Input: 100}:            4,
		{Input: 100, Read: 100}: 1,
		{Input: 100, Read: 101}: 0,
		{Input: 90, Read: 60, Write: 10, Output: 10}: 3.9,
	} {
		if got := mix.ratePerMillion(p); got != want {
			t.Errorf("%+v: got %v, want %v", mix, got, want)
		}
	}
}
