package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"math"
	"strings"
	"time"
)

func (s *store) latestWeightFit(ctx context.Context) (weightBacktest, bool, error) {
	return s.latestWeightFitForReference(ctx, "")
}

func (s *store) latestWeightFitForReference(ctx context.Context, reference string) (weightBacktest, bool, error) {
	var raw string
	query := `SELECT backtest_json FROM weight_fits`
	var args []any
	if reference != "" {
		query += ` WHERE COALESCE(NULLIF(json_extract(fit_json,'$.reference_model'),''),?)=?`
		args = []any{legacyWeightReferenceModel, normalizeModel(reference)}
	}
	err := s.db.QueryRowContext(ctx, query+` ORDER BY id DESC LIMIT 1`, args...).Scan(&raw)
	if err == sql.ErrNoRows {
		return weightBacktest{}, false, nil
	}
	if err != nil {
		return weightBacktest{}, false, err
	}
	var result weightBacktest
	if err = json.Unmarshal([]byte(raw), &result); err != nil {
		return weightBacktest{}, false, err
	}
	return result, true, nil
}

func (s *store) refreshWeightFit(ctx context.Context, opts weightLearnerOptions) (weightBacktest, error) {
	return s.refreshWeightFitProgress(ctx, opts, nil)
}

func (s *store) refreshWeightFitProgress(ctx context.Context, opts weightLearnerOptions, progress func(done, total int)) (weightBacktest, error) {
	opts.ctx = ctx
	byLag := make(map[int][]quotaSegment)
	var err error
	for lag := 0; lag <= 2; lag++ {
		byLag[lag], err = s.quotaSegments(ctx, lag)
		if err != nil {
			return weightBacktest{}, err
		}
	}
	priceRows, err := s.listPrices(ctx)
	if err != nil {
		return weightBacktest{}, err
	}
	prices := make(map[string]price, len(priceRows))
	for _, p := range priceRows {
		prices[normalizeModel(p.Model)] = p
	}
	now := time.Now().Unix()
	result, err := rollingBacktestProgress(byLag, prices, now, opts, progress)
	if err != nil {
		return result, err
	}
	return s.saveWeightFit(ctx, result, now)
}

// The hourly path reuses the latest selected lag and scores. A full rolling
// backtest is still run daily and whenever calibration explicitly requests it.
func (s *store) refreshWeightFitScheduled(ctx context.Context, opts weightLearnerOptions, previous weightBacktest, hasPrevious bool) (weightBacktest, error) {
	opts.ctx = ctx
	opts = weightOptionsWithDefaults(opts)
	now := time.Now().Unix()
	if !hasPrevious || previous.GeneratedAt <= 0 || now-previous.GeneratedAt >= 24*3600 ||
		previous.FittedWeights.EligibilityVersion != weightEligibilityVersion ||
		fitReferenceModel(&previous.FittedWeights) != opts.ReferenceModel ||
		previous.FittedWeights.RandomWalkSigma != opts.RandomWalkSigma || previous.FittedWeights.HalfLifeDays != opts.HalfLifeDays {
		return s.refreshWeightFit(ctx, opts)
	}
	segments, err := s.quotaSegments(ctx, previous.SelectedLag)
	if err != nil {
		return weightBacktest{}, err
	}
	priceRows, err := s.listPrices(ctx)
	if err != nil {
		return weightBacktest{}, err
	}
	prices := make(map[string]price, len(priceRows))
	for _, p := range priceRows {
		prices[normalizeModel(p.Model)] = p
	}
	rate := referenceInputRate(pricingModeCredits, prices, opts.ReferenceModel)
	if rate <= 0 || math.Abs(previous.FittedWeights.referenceCredits()/rate-1) > 1e-9 {
		return s.refreshWeightFit(ctx, opts)
	}
	fit, err := fitQuotaWeights(segments, prices, now, opts)
	if err != nil {
		return weightBacktest{}, err
	}
	fit.Lag = previous.SelectedLag
	previous.FittedWeights = fit
	return s.saveWeightFit(ctx, previous, now)
}

func (s *store) saveWeightFit(ctx context.Context, result weightBacktest, fittedAt int64) (weightBacktest, error) {
	rawFit, err := json.Marshal(result.FittedWeights)
	if err != nil {
		return result, err
	}
	rawBacktest, err := json.Marshal(result)
	if err != nil {
		return result, err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO weight_fits(fitted_at,lag,segment_count,fit_json,backtest_json) VALUES(?,?,?,?,?)`,
		fittedAt, result.SelectedLag, result.FittedWeights.SegmentCount, string(rawFit), string(rawBacktest))
	if err != nil {
		return result, err
	}
	_, _ = s.db.ExecContext(ctx, `DELETE FROM weight_fits WHERE id NOT IN (SELECT id FROM weight_fits ORDER BY id DESC LIMIT 2160)`)
	return result, nil
}

func learnedEquivalentForUsage(fit *weightFit, model string, d usageDetail, serviceTier string, longThreshold int64) (float64, bool) {
	if fit == nil || !fit.Available {
		return 0, false
	}
	model = normalizeModel(model)
	var row *learnedModelWeights
	for i := range fit.Models {
		if fit.Models[i].Model == model {
			row = &fit.Models[i]
			break
		}
	}
	if row == nil {
		return 0, false
	}
	read := max(d.CacheReadTokens, d.CachedTokens)
	uncached := d.InputTokens - read - d.CacheCreationTokens
	if uncached < 0 {
		uncached = 0
	}
	input := uncached + d.CacheCreationTokens
	value := (float64(input)*row.Input.Value + float64(read)*row.Cache.Value + float64(d.OutputTokens)*row.Output.Value) / 1_000_000
	if isFastTier(serviceTier) && d.InputTokens > longThreshold {
		if combined, ok := quotaFastLongApplied(fit, model); ok {
			return value * combined.Value, true
		}
	}
	if isUltrafastTier(serviceTier) {
		multiplier := quotaUltrafastApplied(fit, model)
		if multiplier <= 0 {
			return 0, false
		}
		value *= multiplier
	} else if isFastTier(serviceTier) {
		value *= quotaFastApplied(fit, model)
	}
	if d.InputTokens > longThreshold {
		value *= quotaLongApplied(fit)
	}
	return value, true
}

func learnedScale(fit *weightFit, account, window string, cycleID, resetAt int64) (float64, bool) {
	if fit == nil || !fit.Available {
		return 0, false
	}
	var latest *learnedCycleScale
	for i := range fit.CycleScales {
		cycle := &fit.CycleScales[i]
		if cycle.Account != account || cycle.Window != window {
			continue
		}
		if cycleID > 0 && cycle.CycleID == cycleID && absSegmentTime(cycle.RegimeResetAt-resetAt) <= segmentResetSlack {
			return cycle.Scale.Value, true
		}
		if resetAt > 0 && absSegmentTime(cycle.RegimeResetAt-resetAt) <= segmentResetSlack {
			latest = cycle
			continue
		}
		if latest == nil || cycle.StartedAt > latest.StartedAt {
			latest = cycle
		}
	}
	if latest != nil {
		return latest.Scale.Value, true
	}
	// Older persisted fits did not include the derived cycle-scale list.
	wantPrefix := "scale:" + account + "|" + window + "|"
	var value float64
	for i, name := range fit.ParameterNames {
		if strings.HasPrefix(name, wantPrefix) && i < len(fit.LogParameters) {
			value = math.Exp(fit.LogParameters[i])
		}
	}
	if value > 0 {
		return value, true
	}
	return 0, false
}

func learnedQuotaAttribution(fit *weightFit, account, window, model, serviceTier string, cycleID, resetAt int64, d usageDetail, longThreshold int64) *float64 {
	if window == imageQuotaScope {
		return nil
	}
	value, ok := learnedEquivalentForUsage(fit, model, d, serviceTier, longThreshold)
	if !ok {
		return nil
	}
	scale, ok := learnedScale(fit, account, window, cycleID, resetAt)
	if !ok {
		return nil
	}
	result := value * scale
	return &result
}

type attributionEvent struct {
	ID               int64
	CycleID          int64
	ResetAt          int64
	SecondaryResetAt int64
	Account          string
	Scope            string
	Model            string
	Tier             string
	Input            int64
	Output           int64
	CacheRead        int64
	CacheWrite       int64
	HasSecondary     bool
	Failed           bool
}

type attributionUpdate struct {
	ID                 int64
	Primary, Secondary *float64
}

const (
	// attributionReadBatchSize bounds how many events one attribution read keeps
	// in memory. The pass used to materialise every event in the database before
	// writing anything, holding a large slice and a long read snapshot (which in
	// turn starves WAL checkpoints).
	attributionReadBatchSize = 5000
)

// updateWeightAttributions rewrites the learned quota attribution of the events
// that existed when the pass started. The upper bound is pinned so a pass that
// runs for minutes cannot chase traffic that keeps arriving; those events are
// attributed by the next fit. Every batch closes its rows before writing, so a
// read snapshot is never held across the writes.
func (s *store) updateWeightAttributions(ctx context.Context, fit *weightFit, longThreshold int64) (int64, error) {
	reader, err := s.openReadOnly()
	if err != nil {
		return 0, err
	}
	defer s.closeTemporary(reader, "reader")
	var upperID int64
	if err = reader.QueryRowContext(ctx, `SELECT COALESCE(MAX(id),0) FROM usage_events`).Scan(&upperID); err != nil {
		return 0, err
	}
	if s.attributionPinned != nil {
		s.attributionPinned(upperID)
	}
	var written int64
	for lastID := int64(0); lastID < upperID; {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return written, ctxErr
		}
		updates, nextID, readErr := s.readAttributionBatch(ctx, reader, fit, longThreshold, lastID, upperID)
		if readErr != nil {
			return written, readErr
		}
		if len(updates) == 0 {
			break
		}
		done, writeErr := s.writeAttributionBatch(ctx, fit, updates, written)
		written += int64(done)
		if writeErr != nil {
			return written, writeErr
		}
		lastID = nextID
	}
	s.spawnDetached(func() {
		checkpointCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_ = s.checkpointWAL(checkpointCtx)
	})
	return written, nil
}

func (s *store) readAttributionBatch(ctx context.Context, reader *sql.DB, fit *weightFit, longThreshold int64, afterID, upperID int64) ([]attributionUpdate, int64, error) {
	rows, err := reader.QueryContext(ctx, `SELECT id,cycle_id,reset_at,secondary_reset_at,account,quota_scope,model,service_tier,
  input_tokens,output_tokens,cache_read_tokens,cache_write_tokens,
  CASE WHEN secondary_used_percent IS NOT NULL THEN 1 ELSE 0 END,failed
  FROM usage_events WHERE id>? AND id<=? ORDER BY id LIMIT ?`, afterID, upperID, attributionReadBatchSize)
	if err != nil {
		return nil, afterID, err
	}
	updates := make([]attributionUpdate, 0, attributionReadBatchSize)
	nextID := afterID
	for rows.Next() {
		var e attributionEvent
		if err = rows.Scan(&e.ID, &e.CycleID, &e.ResetAt, &e.SecondaryResetAt, &e.Account, &e.Scope, &e.Model, &e.Tier, &e.Input, &e.Output, &e.CacheRead, &e.CacheWrite, &e.HasSecondary, &e.Failed); err != nil {
			rows.Close()
			return nil, afterID, err
		}
		nextID = e.ID
		detail := usageDetail{InputTokens: e.Input, OutputTokens: e.Output, CacheReadTokens: e.CacheRead, CacheCreationTokens: e.CacheWrite}
		update := attributionUpdate{ID: e.ID}
		if !e.Failed {
			update.Primary = learnedQuotaAttribution(fit, e.Account, e.Scope, e.Model, e.Tier, e.CycleID, e.ResetAt, detail, longThreshold)
		}
		if e.HasSecondary && !e.Failed && e.Scope != imageQuotaScope {
			window := weeklyQuotaScope
			if e.Scope == sparkQuotaScope {
				window = sparkWeeklyQuotaScope
			}
			update.Secondary = learnedQuotaAttribution(fit, e.Account, window, e.Model, e.Tier, e.SecondaryResetAt, e.SecondaryResetAt, detail, longThreshold)
		}
		updates = append(updates, update)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return nil, afterID, err
	}
	if err = rows.Close(); err != nil {
		return nil, afterID, err
	}
	return updates, nextID, nil
}

// writeAttributionBatch applies one read batch in small transactions so usage
// writes keep interleaving with the pass, and reports how many rows it wrote
// before failing.
func (s *store) writeAttributionBatch(ctx context.Context, fit *weightFit, updates []attributionUpdate, alreadyWritten int64) (int, error) {
	for start := 0; start < len(updates); start += pricingEventBatchSize {
		end := min(start+pricingEventBatchSize, len(updates))
		batchStarted := time.Now()
		tx, txErr := s.db.BeginTx(ctx, nil)
		if txErr != nil {
			return start, txErr
		}
		if fit != nil && fit.Available {
			var basis string
			basisErr := tx.QueryRowContext(ctx, `SELECT value FROM metadata WHERE key=?`, onlineWeightBasisKey).Scan(&basis)
			if basisErr == sql.ErrNoRows {
				basis = (weightFit{}).weightBasis()
			} else if basisErr != nil {
				tx.Rollback()
				return start, basisErr
			}
			if basis != fit.weightBasis() {
				tx.Rollback()
				return start, context.Canceled
			}
		}
		stmt, prepErr := tx.PrepareContext(ctx, `UPDATE usage_events SET learned_quota_pct=?,learned_secondary_pct=? WHERE id=?`)
		if prepErr != nil {
			tx.Rollback()
			return start, prepErr
		}
		for _, update := range updates[start:end] {
			if _, err := stmt.ExecContext(ctx, update.Primary, update.Secondary, update.ID); err != nil {
				stmt.Close()
				tx.Rollback()
				return start, err
			}
		}
		if err := stmt.Close(); err != nil {
			tx.Rollback()
			return start, err
		}
		if err := tx.Commit(); err != nil {
			return start, err
		}
		if s.attributionCommitted != nil {
			s.attributionCommitted(alreadyWritten + int64(end))
		}
		held := time.Since(batchStarted).Nanoseconds()
		for {
			old := s.attributionBatchMaxNS.Load()
			if held <= old || s.attributionBatchMaxNS.CompareAndSwap(old, held) {
				break
			}
		}
		if end < len(updates) {
			time.Sleep(pricingBatchPause)
		}
	}
	return len(updates), nil
}
