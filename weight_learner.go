package main

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	legacyWeightReferenceModel = "gpt-5.6-sol"
	weightObservationSD        = 0.35
	weightHuberDelta           = 0.6
	weightEligibilityVersion   = 9
)

type weightLearnerOptions struct {
	ctx                       context.Context
	onBacktestFit             func()
	ReferenceModel            string
	DisablePooled             bool
	PooledDiagnosticOnly      bool
	ApprovedPooledModels      map[string]bool
	SkipPooledValidation      bool
	HalfLifeDays              float64
	MaxIterations             int
	RandomWalkSigma           float64
	CacheShareMinSD           float64
	OutputShareMinSD          float64
	TypeMinFisher             float64
	ModelShareMinSD           float64
	ModelMinFisher            float64
	IncludeInterrupted        bool
	FitInterruptedCoefficient bool
	FixedModelFactors         map[string]float64
	CacheCycleRatioMinRange   float64
	OutputCycleRatioMinRange  float64
}

func defaultWeightLearnerOptions() weightLearnerOptions {
	return weightLearnerOptions{ReferenceModel: defaultConfig().AnchorModel, HalfLifeDays: 21, MaxIterations: 80, RandomWalkSigma: .35,
		CacheShareMinSD: .08, OutputShareMinSD: .02, TypeMinFisher: 20,
		ModelShareMinSD: .05, ModelMinFisher: 10,
		CacheCycleRatioMinRange: .10, OutputCycleRatioMinRange: .02}
}

type identifiabilityDiagnostic struct {
	Name               string   `json:"name"`
	Model              string   `json:"model,omitempty"`
	TokenType          string   `json:"token_type,omitempty"`
	TokenTypes         []string `json:"token_types,omitempty"`
	Scope              string   `json:"scope,omitempty"`
	Unlocked           bool     `json:"unlocked"`
	WithinCycleShareSD float64  `json:"within_cycle_share_sd"`
	ConditionalFisher  float64  `json:"conditional_fisher"`
	MinShareSD         float64  `json:"min_share_sd"`
	MinFisher          float64  `json:"min_fisher"`
	CycleRatioRange    float64  `json:"cycle_ratio_range,omitempty"`
	MinCycleRatioRange float64  `json:"min_cycle_ratio_range,omitempty"`
	CyclesCompared     int      `json:"cycles_compared,omitempty"`
}

type learnedCycleScale struct {
	Account           string         `json:"account"`
	Window            string         `json:"window"`
	CycleID           int64          `json:"cycle_id"`
	RegimeResetAt     int64          `json:"regime_reset_at"`
	StartedAt         int64          `json:"started_at"`
	Scale             weightEstimate `json:"scale"`
	CreditsPerPercent weightEstimate `json:"credits_per_percent"`
}

type weightEstimate struct {
	Source      string          `json:"source,omitempty"`
	Applied     bool            `json:"applied"`
	Candidate   *weightEstimate `json:"candidate,omitempty"`
	Value       float64         `json:"value"`
	Low         float64         `json:"low"`
	High        float64         `json:"high"`
	Identified  bool            `json:"identified"`
	DataShare   float64         `json:"data_share"`
	Correlated  bool            `json:"correlated,omitempty"`
	PriorLocked bool            `json:"prior_locked,omitempty"`
}

type learnedModelWeights struct {
	Model  string         `json:"model"`
	Input  weightEstimate `json:"input"`
	Cache  weightEstimate `json:"cache"`
	Output weightEstimate `json:"output"`
}

type weightFit struct {
	ReferenceModel        string                      `json:"reference_model,omitempty"`
	ReferenceInputCredits float64                     `json:"reference_input_credits,omitempty"`
	EligibilityVersion    int                         `json:"eligibility_version"`
	Available             bool                        `json:"available"`
	FittedAt              int64                       `json:"fitted_at"`
	Lag                   int                         `json:"lag"`
	SegmentCount          int                         `json:"segment_count"`
	EffectiveCount        float64                     `json:"effective_count"`
	MeanAbsError          float64                     `json:"mean_abs_error"`
	Objective             float64                     `json:"objective"`
	Models                []learnedModelWeights       `json:"models"`
	Fast                  weightEstimate              `json:"fast"`
	FastIncluded          map[string]float64          `json:"fast_included,omitempty"`
	Ultrafast             map[string]weightEstimate   `json:"ultrafast,omitempty"`
	LongContext           weightEstimate              `json:"long_context"`
	FastLong              *weightEstimate             `json:"fast_long,omitempty"`
	ParameterNames        []string                    `json:"parameter_names"`
	LogParameters         []float64                   `json:"log_parameters"`
	Covariance            [][]float64                 `json:"covariance"`
	HalfLifeDays          float64                     `json:"half_life_days"`
	RandomWalkSigma       float64                     `json:"random_walk_sigma"`
	TypeDiagnostics       []identifiabilityDiagnostic `json:"type_diagnostics"`
	ComponentDiagnostics  []identifiabilityDiagnostic `json:"component_diagnostics"`
	PooledModels          []pooledModelEstimate       `json:"pooled_models"`
	ModifierDiagnostics   []identifiabilityDiagnostic `json:"modifier_diagnostics"`
	Guidance              []calibrationGuidance       `json:"guidance"`
	ObservedModels        []string                    `json:"observed_models"`
	ModelDiagnostics      []identifiabilityDiagnostic `json:"model_diagnostics"`
	CycleScales           []learnedCycleScale         `json:"cycle_scales"`
	MaxEndEventID         int64                       `json:"max_end_event_id"`
	Interrupted           weightEstimate              `json:"interrupted,omitempty"`
}

type randomWalkEdge struct {
	Previous, Current int
	Sigma             float64
}

type learningCycle struct {
	Key           string
	Group         string
	Account       string
	Window        string
	CycleID       int64
	RegimeResetAt int64
	StartedAt     int64
}

type weightModel struct {
	referenceModel       string
	names                []string
	index                map[string]int
	priorMean            []float64
	priorSigma           []float64
	prices               map[string]price
	randomWalk           []randomWalkEdge
	cycles               []learningCycle
	typeDiagnostics      []identifiabilityDiagnostic
	componentDiagnostics []identifiabilityDiagnostic
	modelDiagnostics     []identifiabilityDiagnostic
	includeInterrupted   bool
	referenceMode        string
	fixedModels          map[string]float64
	rejectedParameters   map[string]weightEstimate
	pooledDiagnostics    []identifiabilityDiagnostic
	modifierDiagnostics  []identifiabilityDiagnostic
	pooledModels         map[string]pooledModelEstimate
}

func modelGroup(segment quotaSegment) string { return segment.Account + "|" + segment.Window }

func modelCycle(segment quotaSegment) string {
	return modelGroup(segment) + "|" + strconv.FormatInt(segment.CycleID, 10) + "|" + strconv.FormatInt(segment.RegimeResetAt, 10)
}

func referencePrice(model, mode string, prices map[string]price) (price, bool) {
	model = normalizeModel(model)
	p, ok := prices[model]
	if !ok {
		if mode == pricingModeCredits {
			return officialCodexCreditPrice(model)
		}
		return price{}, false
	}
	return priceForPricingMode(p, mode), true
}

func referenceFeatureRate(feature segmentFeature, mode string, prices map[string]price) float64 {
	return referenceFeatureRateAt(feature, mode, prices, 0)
}

func referenceFeatureRateAt(feature segmentFeature, mode string, prices map[string]price, requestedAt int64) float64 {
	p, ok := referencePrice(feature.Model, mode, prices)
	if !ok {
		return 0
	}
	var rate float64
	switch feature.Type {
	case "input":
		rate = p.Input
		if feature.Long && mode != pricingModeCredits && p.LongInput > 0 {
			rate = p.LongInput
		}
	case "cache":
		rate = p.CacheRead
		if feature.Long && mode != pricingModeCredits && p.LongRead > 0 {
			rate = p.LongRead
		}
	case "output":
		rate = p.Output
		if feature.Long && mode != pricingModeCredits && p.LongOutput > 0 {
			rate = p.LongOutput
		}
	}
	if feature.Ultrafast {
		catalogPrice := ultrafastReferencePrice(feature.Model, prices)
		if mode == pricingModeAPI {
			if requestedAt == 0 {
				requestedAt = time.Now().Unix()
			}
			return rate * catalogPrice.paidUltrafastMultiplier(mode, requestedAt)
		}
		return rate * catalogPrice.includedUltrafastMultiplier()
	}
	if feature.Fast {
		if mode == pricingModeAPI {
			rate *= apiFastTokenMultiplier(p, feature.Type)
		} else {
			rate *= quotaFastPrior(feature.Model, prices[normalizeModel(feature.Model)].Codex.FastIncluded)
		}
	}
	return rate
}

// Missing reference metadata belongs to persisted fits from before v0.20.
func fitReferenceModel(fit *weightFit) string {
	if fit != nil && normalizeModel(fit.ReferenceModel) != "" {
		return normalizeModel(fit.ReferenceModel)
	}
	return legacyWeightReferenceModel
}

func (fit weightFit) referenceCredits() float64 {
	if fit.ReferenceInputCredits > 0 {
		return fit.ReferenceInputCredits
	}
	if fitReferenceModel(&fit) == legacyWeightReferenceModel {
		// The old serialization used a 100-credit unit without storing it.
		return 100
	}
	return referenceInputRate(pricingModeCredits, nil, fitReferenceModel(&fit))
}

func referenceInputRate(mode string, prices map[string]price, reference string) float64 {
	p, ok := referencePrice(reference, mode, prices)
	if !ok {
		return 0
	}
	return p.Input
}

func referenceEquivalent(segment quotaSegment, mode string, prices map[string]price, reference string) float64 {
	denominator := referenceInputRate(mode, prices, reference)
	if denominator <= 0 {
		return 0
	}
	var total float64
	for _, feature := range segment.Features {
		rate := referenceFeatureRateAt(feature, mode, prices, segment.EndAt)
		if feature.Ultrafast && rate <= 0 && feature.Tokens > 0 {
			return 0
		}
		total += float64(feature.Tokens) / 1_000_000 * rate / denominator
	}
	return total
}

func collectLearningCycles(segments []quotaSegment) []learningCycle {
	cyclesByKey := make(map[string]learningCycle)
	for _, segment := range segments {
		key := modelCycle(segment)
		cycle, ok := cyclesByKey[key]
		if !ok || segment.StartAt < cycle.StartedAt {
			cyclesByKey[key] = learningCycle{Key: key, Group: modelGroup(segment), Account: segment.Account,
				Window: segment.Window, CycleID: segment.CycleID, RegimeResetAt: segment.RegimeResetAt, StartedAt: segment.StartAt}
		}
	}
	cycles := make([]learningCycle, 0, len(cyclesByKey))
	for _, cycle := range cyclesByKey {
		cycles = append(cycles, cycle)
	}
	sort.Slice(cycles, func(i, j int) bool {
		if cycles[i].Group != cycles[j].Group {
			return cycles[i].Group < cycles[j].Group
		}
		if cycles[i].StartedAt != cycles[j].StartedAt {
			return cycles[i].StartedAt < cycles[j].StartedAt
		}
		return cycles[i].Key < cycles[j].Key
	})
	return cycles
}

func newWeightModel(segments []quotaSegment, prices map[string]price, now int64, opts weightLearnerOptions) weightModel {
	opts = weightOptionsWithDefaults(opts)
	cycles := collectLearningCycles(segments)
	typeDiagnostics, modelDiagnostics := assessWeightIdentifiability(segments, prices, now, opts)
	componentDiagnostics := assessComponentIdentifiability(segments, prices, now, opts)
	pooledDiagnostics, modifierDiagnostics := assessPooledAndModifierContrasts(segments, prices, now, opts, componentDiagnostics)
	// Keep legacy diagnostic shapes available without presenting a removed
	// shared-model/global-type parameter as independently calibrated.
	for i := range typeDiagnostics {
		typeDiagnostics[i].Unlocked = false
	}
	for i := range modelDiagnostics {
		d := &modelDiagnostics[i]
		d.Unlocked = true
		d.ConditionalFisher, d.WithinCycleShareSD = math.Inf(1), math.Inf(1)
		for _, component := range componentDiagnostics {
			if component.Model == strings.TrimPrefix(d.Name, "model:") {
				d.Unlocked = d.Unlocked && component.Unlocked
				d.ConditionalFisher = math.Min(d.ConditionalFisher, component.ConditionalFisher)
				d.WithinCycleShareSD = math.Min(d.WithinCycleShareSD, component.WithinCycleShareSD)
			}
		}
	}
	m := weightModel{referenceModel: opts.ReferenceModel, index: make(map[string]int), prices: prices, cycles: cycles, referenceMode: pricingModeCredits, fixedModels: opts.FixedModelFactors,
		typeDiagnostics: typeDiagnostics, modelDiagnostics: modelDiagnostics, componentDiagnostics: componentDiagnostics, includeInterrupted: opts.IncludeInterrupted,
		pooledDiagnostics: pooledDiagnostics, modifierDiagnostics: modifierDiagnostics, pooledModels: make(map[string]pooledModelEstimate)}
	add := func(name string, mean, sigma float64) {
		m.index[name] = len(m.names)
		m.names = append(m.names, name)
		m.priorMean = append(m.priorMean, mean)
		m.priorSigma = append(m.priorSigma, sigma)
	}
	var previousGroup string
	previousIndex := -1
	for _, cycle := range cycles {
		var ratios []float64
		for _, segment := range segments {
			if modelCycle(segment) != cycle.Key {
				continue
			}
			value := referenceEquivalent(segment, pricingModeCredits, prices, opts.ReferenceModel)
			if value > 0 && segment.DP > 0 {
				ratios = append(ratios, segment.DP/value)
			}
		}
		sort.Float64s(ratios)
		initial := 1.0
		if len(ratios) > 0 {
			initial = ratios[len(ratios)/2]
		}
		sigma := 2.5
		if cycle.Group == previousGroup && previousIndex >= 0 {
			sigma = 1e6
		}
		add("scale:"+cycle.Key, math.Log(initial), sigma)
		currentIndex := m.index["scale:"+cycle.Key]
		if cycle.Group == previousGroup && previousIndex >= 0 {
			m.randomWalk = append(m.randomWalk, randomWalkEdge{Previous: previousIndex, Current: currentIndex, Sigma: opts.RandomWalkSigma})
		}
		previousGroup, previousIndex = cycle.Group, currentIndex
	}
	for _, diagnostic := range componentDiagnostics {
		if diagnostic.Unlocked && opts.FixedModelFactors[diagnostic.Model] <= 0 {
			add(diagnostic.Name, 0, .5)
		}
	}
	for _, diagnostic := range pooledDiagnostics {
		m.pooledModels[diagnostic.Model] = pooledModelEstimate{Model: diagnostic.Model, Diagnostic: diagnostic,
			Scope: diagnostic.Scope, TokenTypes: append([]string(nil), diagnostic.TokenTypes...),
			Estimate: priorWeightEstimate(1, .5), Composition: observedPooledComposition(diagnostic.Model, segments, prices),
			Evidence: pooledValidationEvidence{Reason: "insufficient_identifiability"}}
		if diagnostic.Unlocked && !opts.DisablePooled && opts.FixedModelFactors[diagnostic.Model] <= 0 {
			add(diagnostic.Name, 0, .5)
		}
	}
	for _, diagnostic := range modifierDiagnostics {
		if diagnostic.Unlocked || (diagnostic.ConditionalFisher > 1e-10 && diagnostic.WithinCycleShareSD > 1e-10) {
			mean := 0.0
			if diagnostic.Name == "fast" || diagnostic.Name == "fast_long" {
				mean = math.Log(fastFitBaseline)
			}
			sigma := .5
			if diagnostic.Name == "fast_long" {
				sigma = math.Sqrt(.5)
			}
			add(diagnostic.Name, mean, sigma)
		}
	}
	if opts.IncludeInterrupted && opts.FitInterruptedCoefficient {
		add("interrupt", math.Log(.02), 1.5)
	}
	return m
}

func (m weightModel) predict(segment quotaSegment, x []float64) (float64, []float64) {
	grad := make([]float64, len(x))
	scaleIndex, ok := m.index["scale:"+modelCycle(segment)]
	if !ok {
		prefix := "scale:" + modelGroup(segment) + "|"
		for i, name := range m.names {
			if strings.HasPrefix(name, prefix) {
				scaleIndex, ok = i, true
			}
		}
	}
	if !ok {
		return 0, grad
	}
	scale := math.Exp(x[scaleIndex])
	mode := m.referenceMode
	if mode == "" {
		mode = pricingModeCredits
	}
	denominator := referenceInputRate(mode, m.prices, m.referenceModel)
	if denominator <= 0 {
		return 0, grad
	}
	var value float64
	for _, feature := range segment.Features {
		rate := referenceFeatureRateAt(feature, mode, m.prices, segment.EndAt)
		if rate <= 0 {
			continue
		}
		term := float64(feature.Tokens) / 1_000_000 * rate / denominator
		modelIndex, hasModel := m.index[componentParameter(feature.Model, feature.Type)]
		if !hasModel {
			modelIndex, hasModel = m.index[pooledParameter(feature.Model)]
			if hasModel && m.pooledModels != nil && !m.pooledModels[normalizeModel(feature.Model)].appliesToTokenType(feature.Type) {
				hasModel = false
			}
		}
		if hasModel {
			term *= math.Exp(x[modelIndex])
		} else if fixed := m.fixedModels[normalizeModel(feature.Model)]; fixed > 0 {
			term *= fixed
		}
		fastIndex, hasFast := m.index["fast"]
		ultrafastIndex, hasUltrafast := 0, false
		if feature.Ultrafast {
			ultrafastIndex, hasUltrafast = m.index[ultrafastParameter(feature.Model)]
		}
		combinedIndex, hasCombined := m.index["fast_long"]
		combined := feature.Fast && feature.Long && hasCombined
		if hasUltrafast {
			term *= math.Exp(x[ultrafastIndex])
		} else if combined {
			term *= math.Exp(x[combinedIndex] - math.Log(fastFitBaseline))
		} else if feature.Fast && hasFast {
			term *= math.Exp(x[fastIndex] - math.Log(fastFitBaseline))
		}
		longIndex, hasLong := m.index["long"]
		if !combined && feature.Long && hasLong {
			term *= math.Exp(x[longIndex])
		}
		value += term
		weighted := scale * term
		if hasModel {
			grad[modelIndex] += weighted
		}
		if hasUltrafast {
			grad[ultrafastIndex] += weighted
		} else if combined {
			grad[combinedIndex] += weighted
		} else if feature.Fast && hasFast {
			grad[fastIndex] += weighted
		}
		if !combined && feature.Long && hasLong {
			grad[longIndex] += weighted
		}
	}
	prediction := scale * value
	grad[scaleIndex] = prediction
	if interruptIndex, exists := m.index["interrupt"]; exists && segment.InterruptedCount > 0 {
		contribution := math.Exp(x[interruptIndex]) * float64(segment.InterruptedCount)
		prediction += contribution
		grad[interruptIndex] = contribution
	}
	return prediction, grad
}

func segmentFitWeight(segment quotaSegment, now int64, halfLifeDays float64) float64 {
	if halfLifeDays <= 0 {
		halfLifeDays = 21
	}
	ageDays := math.Max(0, float64(now-segment.EndAt)/86400)
	return math.Max(.05, segment.BoundaryWeight) * math.Exp(-math.Ln2*ageDays/halfLifeDays)
}

func huberLoss(residual, delta float64) float64 {
	a := math.Abs(residual)
	if a <= delta {
		return .5 * a * a
	}
	return delta * (a - .5*delta)
}

func weightObjective(m weightModel, segments []quotaSegment, x []float64, now int64, opts weightLearnerOptions) float64 {
	var total float64
	for _, segment := range segments {
		prediction, _ := m.predict(segment, x)
		residual := segment.DP - prediction
		total += segmentFitWeight(segment, now, opts.HalfLifeDays) * huberLoss(residual, weightHuberDelta) / (weightObservationSD * weightObservationSD)
	}
	for i := range x {
		d := (x[i] - m.priorMean[i]) / m.priorSigma[i]
		total += .5 * d * d
	}
	for _, edge := range m.randomWalk {
		d := (x[edge.Current] - x[edge.Previous]) / edge.Sigma
		total += .5 * d * d
	}
	return total
}

func weightNormalEquations(m weightModel, segments []quotaSegment, x []float64, now int64, opts weightLearnerOptions) ([][]float64, []float64, float64) {
	n := len(x)
	h := make([][]float64, n)
	for i := range h {
		h[i] = make([]float64, n)
	}
	b := make([]float64, n)
	var effective float64
	for _, segment := range segments {
		prediction, grad := m.predict(segment, x)
		residual := segment.DP - prediction
		weight := segmentFitWeight(segment, now, opts.HalfLifeDays)
		effective += weight
		if a := math.Abs(residual); a > weightHuberDelta {
			weight *= weightHuberDelta / a
		}
		weight /= weightObservationSD * weightObservationSD
		for i := 0; i < n; i++ {
			if grad[i] == 0 {
				continue
			}
			b[i] += weight * grad[i] * residual
			for j := 0; j <= i; j++ {
				h[i][j] += weight * grad[i] * grad[j]
			}
		}
	}
	for i := 0; i < n; i++ {
		for j := i + 1; j < n; j++ {
			h[i][j] = h[j][i]
		}
		precision := 1 / (m.priorSigma[i] * m.priorSigma[i])
		h[i][i] += precision
		b[i] -= precision * (x[i] - m.priorMean[i])
	}
	for _, edge := range m.randomWalk {
		precision := 1 / (edge.Sigma * edge.Sigma)
		delta := x[edge.Current] - x[edge.Previous]
		h[edge.Current][edge.Current] += precision
		h[edge.Previous][edge.Previous] += precision
		h[edge.Current][edge.Previous] -= precision
		h[edge.Previous][edge.Current] -= precision
		b[edge.Current] -= precision * delta
		b[edge.Previous] += precision * delta
	}
	return h, b, effective
}

func solveDense(matrix [][]float64, rhs []float64) ([]float64, bool) {
	n := len(rhs)
	a := make([][]float64, n)
	b := append([]float64(nil), rhs...)
	for i := range a {
		a[i] = append([]float64(nil), matrix[i]...)
	}
	for col := 0; col < n; col++ {
		pivot := col
		for row := col + 1; row < n; row++ {
			if math.Abs(a[row][col]) > math.Abs(a[pivot][col]) {
				pivot = row
			}
		}
		if math.Abs(a[pivot][col]) < 1e-12 {
			return nil, false
		}
		a[col], a[pivot] = a[pivot], a[col]
		b[col], b[pivot] = b[pivot], b[col]
		factor := a[col][col]
		for j := col; j < n; j++ {
			a[col][j] /= factor
		}
		b[col] /= factor
		for row := 0; row < n; row++ {
			if row == col {
				continue
			}
			factor = a[row][col]
			for j := col; j < n; j++ {
				a[row][j] -= factor * a[col][j]
			}
			b[row] -= factor * b[col]
		}
	}
	return b, true
}

func invertDense(matrix [][]float64) ([][]float64, bool) {
	n := len(matrix)
	inverse := make([][]float64, n)
	for i := range inverse {
		inverse[i] = make([]float64, n)
	}
	for col := 0; col < n; col++ {
		rhs := make([]float64, n)
		rhs[col] = 1
		solution, ok := solveDense(matrix, rhs)
		if !ok {
			return nil, false
		}
		for row := 0; row < n; row++ {
			inverse[row][col] = solution[row]
		}
	}
	return inverse, true
}

func optimizeWeightModel(m weightModel, segments []quotaSegment, now int64, opts weightLearnerOptions) ([]float64, [][]float64, float64, float64, error) {
	x := append([]float64(nil), m.priorMean...)
	damping := .01
	objective := weightObjective(m, segments, x, now, opts)
	for iteration := 0; iteration < opts.MaxIterations; iteration++ {
		if err := opts.contextError(); err != nil {
			return nil, nil, 0, 0, err
		}
		h, b, _ := weightNormalEquations(m, segments, x, now, opts)
		for i := range h {
			h[i][i] += damping * (1 + h[i][i])
		}
		step, ok := solveDense(h, b)
		if !ok {
			return nil, nil, 0, 0, errors.New("weight LM normal equations are singular")
		}
		candidate := append([]float64(nil), x...)
		var stepNorm float64
		for i := range candidate {
			candidate[i] = math.Max(-20, math.Min(20, candidate[i]+step[i]))
			stepNorm += step[i] * step[i]
		}
		newObjective := weightObjective(m, segments, candidate, now, opts)
		if newObjective < objective {
			x, objective = candidate, newObjective
			damping = math.Max(1e-8, damping/2)
			if stepNorm < 1e-12 {
				break
			}
		} else {
			damping *= 4
			if damping > 1e12 {
				break
			}
		}
	}
	h, _, effective := weightNormalEquations(m, segments, x, now, opts)
	covariance, ok := invertDense(h)
	if !ok {
		return nil, nil, 0, 0, errors.New("weight posterior Hessian is singular")
	}
	return x, covariance, effective, objective, nil
}

func fitQuotaWeights(all []quotaSegment, prices map[string]price, now int64, opts weightLearnerOptions) (weightFit, error) {
	if err := opts.contextError(); err != nil {
		return weightFit{}, err
	}
	opts = weightOptionsWithDefaults(opts)
	segments := make([]quotaSegment, 0, len(all))
	for _, segment := range all {
		eligible := segment.eligible()
		if opts.IncludeInterrupted {
			eligible = segment.eligibleWithInterrupted()
		}
		if eligible && segment.DP > 0 && referenceEquivalent(segment, pricingModeCredits, prices, opts.ReferenceModel) > 0 {
			segments = append(segments, segment)
		}
	}
	referenceCredits := referenceInputRate(pricingModeCredits, prices, opts.ReferenceModel)
	if referenceCredits <= 0 {
		return weightFit{}, fmt.Errorf("reference model %q has no positive input price", opts.ReferenceModel)
	}
	fit := weightFit{ReferenceModel: opts.ReferenceModel, ReferenceInputCredits: referenceCredits, EligibilityVersion: weightEligibilityVersion, FittedAt: now, SegmentCount: len(segments), HalfLifeDays: opts.HalfLifeDays, RandomWalkSigma: opts.RandomWalkSigma}
	observed := make(map[string]bool)
	for _, segment := range segments {
		for _, feature := range segment.Features {
			if feature.Tokens > 0 {
				observed[normalizeModel(feature.Model)] = true
			}
		}
		if segment.EndEventID > fit.MaxEndEventID {
			fit.MaxEndEventID = segment.EndEventID
		}
	}
	for model := range observed {
		fit.ObservedModels = append(fit.ObservedModels, model)
	}
	sort.Strings(fit.ObservedModels)
	if len(segments) < 5 {
		return fit, nil
	}
	if opts.MaxIterations <= 0 {
		opts.MaxIterations = 80
	}
	m := newWeightModel(segments, prices, now, opts)
	if !opts.DisablePooled && !opts.PooledDiagnosticOnly && !opts.SkipPooledValidation {
		approved := make(map[string]bool)
		for model, pool := range m.pooledModels {
			if err := opts.contextError(); err != nil {
				return fit, err
			}
			if !pool.Diagnostic.Unlocked {
				continue
			}
			pool.Evidence = pooledValidation(pool, segments, prices, opts)
			approved[model] = pool.Evidence.Accepted
			m.pooledModels[model] = pool
		}
		opts.ApprovedPooledModels = approved
	}
	if len(m.names) == 0 || len(m.names) > 64 {
		return fit, errors.New("weight model has unsupported parameter count")
	}
	// Estimate shared factors with cycle scales effectively free. Cross-cycle
	// capacity drift must not turn a changing model mix into a model multiplier.
	factorModel := m
	factorModel.randomWalk = nil
	factorX, factorCov, _, _, err := optimizeWeightModel(factorModel, segments, now, opts)
	if err != nil {
		return fit, err
	}
	factorModel.priorMean = append([]float64(nil), factorModel.priorMean...)
	factorModel.priorSigma = append([]float64(nil), factorModel.priorSigma...)
	factorModel.rejectedParameters = make(map[string]weightEstimate)
	for model, pool := range factorModel.pooledModels {
		if _, exists := factorModel.index[pooledParameter(model)]; !exists {
			continue
		}
		estimate := deriveFactorEstimate(factorModel, factorX, factorCov, []string{pooledParameter(model)}, 1)
		if supportedWeight(estimate) {
			estimate.Source = pool.source()
		}
		pool.Estimate = estimate
		pool.Applied = supportedWeight(estimate) && opts.ApprovedPooledModels[model] && !opts.PooledDiagnosticOnly
		if !supportedWeight(estimate) && pool.Evidence.Accepted {
			pool.Evidence.Accepted, pool.Evidence.Reason = false, "posterior_not_supported"
		}
		if supportedWeight(estimate) && pool.Evidence.Reason == "insufficient_identifiability" {
			pool.Evidence.Reason = "needs_validation"
		}
		factorModel.pooledModels[model] = pool
		if !pool.Applied {
			factorModel.rejectedParameters[pooledParameter(model)] = estimate
			factorModel.priorSigma[factorModel.index[pooledParameter(model)]] = 1e-4
		}
	}
	if len(factorModel.rejectedParameters) > 0 {
		factorX, factorCov, _, _, err = optimizeWeightModel(factorModel, segments, now, opts)
		if err != nil {
			return fit, err
		}
	}
	for pass := 0; pass <= len(factorModel.names); pass++ {
		changed := false
		for i, name := range factorModel.names {
			if strings.HasPrefix(name, "scale:") {
				continue
			}
			if _, already := factorModel.rejectedParameters[name]; already {
				continue
			}
			estimate := deriveFactorEstimate(factorModel, factorX, factorCov, []string{name}, 1)
			if !appliedWeight(estimate) {
				factorModel.rejectedParameters[name] = estimate
				factorModel.priorSigma[i] = 1e-4
				changed = true
			}
		}
		if !changed {
			break
		}
		factorX, factorCov, _, _, err = optimizeWeightModel(factorModel, segments, now, opts)
		if err != nil {
			return fit, err
		}
		for name := range factorModel.rejectedParameters {
			factorX[factorModel.index[name]] = factorModel.priorMean[factorModel.index[name]]
		}
	}
	for model, pool := range factorModel.pooledModels {
		if !pool.Applied {
			continue
		}
		estimate := deriveFactorEstimate(factorModel, factorX, factorCov, []string{pooledParameter(model)}, 1)
		pool.Applied = supportedWeight(estimate)
		if pool.Applied {
			estimate.Source = pool.source()
		} else {
			pool.Evidence.Accepted, pool.Evidence.Reason = false, "posterior_not_supported"
		}
		pool.Estimate = estimate
		factorModel.pooledModels[model] = pool
	}
	// With shared factors held at their within-cycle estimates, smooth only
	// the cycle scales using the configured random-walk prior.
	scaleModel := m
	scaleModel.priorMean = append([]float64(nil), m.priorMean...)
	scaleModel.priorSigma = append([]float64(nil), m.priorSigma...)
	for i, name := range m.names {
		if !strings.HasPrefix(name, "scale:") {
			scaleModel.priorMean[i] = factorX[i]
			scaleModel.priorSigma[i] = 1e-4
		}
	}
	x, scaleCov, effective, objective, err := optimizeWeightModel(scaleModel, segments, now, opts)
	if err != nil {
		return fit, err
	}
	for i, name := range m.names {
		if !strings.HasPrefix(name, "scale:") {
			x[i] = factorX[i]
		}
	}
	fit.Available = true
	fit.EffectiveCount = effective
	fit.Objective = objective
	fit.ParameterNames = m.names
	fit.LogParameters = x
	fit.Covariance = factorCov
	fit.Lag = segments[0].Lag
	fit.RandomWalkSigma = opts.RandomWalkSigma
	fit.TypeDiagnostics = m.typeDiagnostics
	fit.ModelDiagnostics = m.modelDiagnostics
	fit.ComponentDiagnostics = m.componentDiagnostics
	fit.ModifierDiagnostics = m.modifierDiagnostics
	fit.PooledModels = sortedPooledModels(factorModel.pooledModels)
	var absoluteError float64
	for _, segment := range segments {
		prediction, _ := m.predict(segment, x)
		absoluteError += math.Abs(segment.DP - prediction)
	}
	fit.MeanAbsError = absoluteError / float64(len(segments))
	fit.Models = deriveModelWeights(factorModel, x, factorCov)
	fit.Fast = deriveFactorEstimate(factorModel, x, factorCov, []string{"fast"}, 1)
	fit.FastIncluded = make(map[string]float64)
	for model, catalog := range prices {
		if included := catalog.Codex.FastIncluded; included > 0 {
			fit.FastIncluded[model] = included
		}
	}
	fit.Ultrafast = make(map[string]weightEstimate)
	for _, row := range fit.Models {
		prior := ultrafastReferencePrice(row.Model, prices).includedUltrafastMultiplier()
		if prior > 0 {
			fit.Ultrafast[row.Model] = deriveFactorEstimate(factorModel, x, factorCov, []string{ultrafastParameter(row.Model)}, prior)
		}
	}
	fit.LongContext = deriveFactorEstimate(factorModel, x, factorCov, []string{"long"}, 1)
	if _, exists := factorModel.index["fast_long"]; exists {
		combined := deriveFactorEstimate(factorModel, x, factorCov, []string{"fast_long"}, 1)
		fit.FastLong = &combined
	}
	if opts.IncludeInterrupted && opts.FitInterruptedCoefficient {
		fit.Interrupted = deriveFactorEstimate(factorModel, x, factorCov, []string{"interrupt"}, 1)
	}
	fit.CycleScales = deriveCycleScales(scaleModel, x, scaleCov)
	fit.Guidance = guidanceFromFit(fit)
	return fit, nil
}

func (opts weightLearnerOptions) contextError() error {
	if opts.ctx != nil {
		return opts.ctx.Err()
	}
	return nil
}

func deriveFactorEstimate(m weightModel, x []float64, covariance [][]float64, names []string, base float64) weightEstimate {
	var logValue, variance, priorVariance float64
	var present bool
	correlated := false
	for _, name := range names {
		if rejected, ok := m.rejectedParameters[name]; ok {
			value := base * math.Exp(m.priorMean[m.index[name]])
			prior := priorWeightEstimate(value, .5)
			candidate := rejected
			if rejected.Candidate != nil {
				candidate = *rejected.Candidate
			}
			candidate.Value, candidate.Low, candidate.High = candidate.Value*base, candidate.Low*base, candidate.High*base
			candidate.Source, candidate.Candidate = "rejected", nil
			prior.Candidate = &candidate
			return prior
		}
		if i, ok := m.index[name]; ok {
			present = true
			logValue += x[i]
			priorVariance += m.priorSigma[i] * m.priorSigma[i]
			for _, other := range names {
				if j, exists := m.index[other]; exists {
					variance += covariance[i][j]
				}
			}
			for j := range covariance {
				if j == i || covariance[i][i] <= 0 || covariance[j][j] <= 0 {
					continue
				}
				// Component information already projects out independent cycle
				// capacities. Correlation with that nuisance scale does not by
				// itself mean two token rates cannot be distinguished.
				if (strings.HasPrefix(name, "component:") || strings.HasPrefix(name, "pooled:")) && strings.HasPrefix(m.names[j], "scale:") {
					continue
				}
				correlation := covariance[i][j] / math.Sqrt(covariance[i][i]*covariance[j][j])
				if math.Abs(correlation) >= .9 {
					correlated = true
				}
			}
		}
	}
	if !present {
		if len(names) == 1 && names[0] == "fast" {
			return priorWeightEstimate(fastFitBaseline, .5)
		}
		return priorWeightEstimate(base, .5)
	}
	variance = math.Max(0, variance)
	std := math.Sqrt(variance)
	share := 1.0
	if priorVariance > 0 {
		share = math.Max(0, math.Min(1, 1-variance/priorVariance))
	}
	result := weightEstimate{
		Value: base * math.Exp(logValue), Low: base * math.Exp(logValue-1.96*std),
		High: base * math.Exp(logValue+1.96*std), Identified: share >= .5 && !correlated, DataShare: share, Correlated: correlated,
	}
	for _, name := range names {
		if name != "fast" && name != "long" && name != "fast_long" && !strings.HasPrefix(name, "ultrafast:") {
			continue
		}
		for _, diagnostic := range m.modifierDiagnostics {
			if diagnostic.Name != name || diagnostic.ConditionalFisher <= 1e-10 || diagnostic.WithinCycleShareSD <= 1e-10 {
				continue
			}
			if !diagnostic.Unlocked || !result.Identified {
				// A positive conditional contrast can support a deliberately
				// prior-regularized prediction without independent certification.
				result.Source, result.Identified, result.Applied = "provisional", false, true
				return result
			}
		}
	}
	if result.Identified {
		result.Source = "independent"
		result.Applied = true
	} else {
		scaleOnly := len(names) > 0
		for _, name := range names {
			scaleOnly = scaleOnly && strings.HasPrefix(name, "scale:")
		}
		if scaleOnly {
			// A nuisance capacity posterior stays active even when correlated
			// with adjacent cycles; it is not a claimed token-price calibration.
			result.Source = "estimated"
			return result
		}
		result.Source = "rejected"
		priorValue := base
		for _, name := range names {
			if i, ok := m.index[name]; ok {
				priorValue *= math.Exp(m.priorMean[i])
			}
		}
		prior := priorWeightEstimate(priorValue, math.Sqrt(priorVariance))
		prior.Candidate = &result
		return prior
	}
	return result
}

func priorWeightEstimate(base, sigma float64) weightEstimate {
	return weightEstimate{Value: base, Low: base * math.Exp(-1.96*sigma), High: base * math.Exp(1.96*sigma),
		PriorLocked: true, Source: "prior"}
}

func supportedWeight(estimate weightEstimate) bool {
	return estimate.Identified && !estimate.PriorLocked && !estimate.Correlated && isFinitePositive(estimate.Value)
}

func appliedWeight(estimate weightEstimate) bool {
	if supportedWeight(estimate) {
		return true
	}
	return estimate.Source == "provisional" && estimate.Applied && !estimate.PriorLocked &&
		isFinitePositive(estimate.Value) && isFinitePositive(estimate.Low) && isFinitePositive(estimate.High) && estimate.High >= estimate.Low
}

func deriveModelWeights(m weightModel, x []float64, covariance [][]float64) []learnedModelWeights {
	models := map[string]bool{m.referenceModel: true}
	componentUnlocked := make(map[string]bool)
	for _, diagnostic := range m.modelDiagnostics {
		models[strings.TrimPrefix(diagnostic.Name, "model:")] = true
	}
	for _, diagnostic := range m.componentDiagnostics {
		componentUnlocked[diagnostic.Name] = diagnostic.Unlocked
	}
	var names []string
	for name := range models {
		names = append(names, name)
	}
	sort.Strings(names)
	denominator := referenceInputRate(pricingModeCredits, m.prices, m.referenceModel)
	result := make([]learnedModelWeights, 0, len(names))
	for _, model := range names {
		row := learnedModelWeights{Model: model}
		for _, typ := range []string{"input", "cache", "output"} {
			base := referenceFeatureRate(segmentFeature{Model: model, Type: typ}, pricingModeCredits, m.prices) / denominator
			if base <= 0 {
				continue
			}
			parameter := componentParameter(model, typ)
			estimate := deriveFactorEstimate(m, x, covariance, []string{parameter}, base)
			if model == m.referenceModel && typ == "input" {
				estimate = weightEstimate{Value: base, Low: base, High: base, Source: "anchor", PriorLocked: true}
			} else if !componentUnlocked[parameter] {
				estimate = priorWeightEstimate(base, .5)
			}
			if pool, exists := m.pooledModels[model]; exists && pool.Applied && pool.appliesToTokenType(typ) {
				// This is an explicitly pooled shape allocation, never an
				// independently identified token price. Keep component width.
				estimate.Value = base * pool.Estimate.Value
				estimate.Low = base * pool.Estimate.Low * math.Exp(-1.96*.5)
				estimate.High = base * pool.Estimate.High * math.Exp(1.96*.5)
				estimate.Source = pool.source()
			}
			if fixed := m.fixedModels[model]; fixed > 0 {
				estimate.Value *= fixed
				estimate.Low *= fixed
				estimate.High *= fixed
				estimate.PriorLocked = true
				estimate.Identified = false
				estimate.DataShare = 0
				estimate.Source = "fixed"
			}
			if model != m.referenceModel && !componentUnlocked[parameter] {
				estimate.PriorLocked = true
				estimate.Identified = false
				estimate.DataShare = 0
			}
			switch typ {
			case "input":
				row.Input = estimate
			case "cache":
				row.Cache = estimate
			case "output":
				row.Output = estimate
			}
		}
		result = append(result, row)
	}
	return result
}

func deriveCycleScales(m weightModel, x []float64, covariance [][]float64) []learnedCycleScale {
	result := make([]learnedCycleScale, 0, len(m.cycles))
	for _, cycle := range m.cycles {
		estimate := deriveFactorEstimate(m, x, covariance, []string{"scale:" + cycle.Key}, 1)
		credits := referenceInputRate(pricingModeCredits, m.prices, m.referenceModel)
		inverse := weightEstimate{Value: credits / estimate.Value, Low: credits / estimate.High, High: credits / estimate.Low,
			Identified: estimate.Identified, DataShare: estimate.DataShare, Correlated: estimate.Correlated}
		result = append(result, learnedCycleScale{Account: cycle.Account, Window: cycle.Window, CycleID: cycle.CycleID,
			RegimeResetAt: cycle.RegimeResetAt, StartedAt: cycle.StartedAt, Scale: estimate, CreditsPerPercent: inverse})
	}
	return result
}

func (fit weightFit) predict(segment quotaSegment, prices map[string]price) float64 {
	if !fit.Available {
		return 0
	}
	m := weightModel{referenceModel: fitReferenceModel(&fit), index: make(map[string]int), names: fit.ParameterNames, prices: prices}
	m.pooledModels = make(map[string]pooledModelEstimate)
	for _, pool := range fit.PooledModels {
		m.pooledModels[pool.Model] = pool
	}
	for i, name := range fit.ParameterNames {
		m.index[name] = i
	}
	prediction, _ := m.predict(segment, fit.LogParameters)
	return prediction
}
