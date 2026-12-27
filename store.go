package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	_ "modernc.org/sqlite"
)

type store struct {
	db                    *sql.DB
	path                  string
	attributionBatchMaxNS atomic.Int64
	segmentBatchMaxNS     atomic.Int64
	walCheckpointing      atomic.Bool
	// walCheckpointRuns counts completed checkpoint attempts. Diagnostics and
	// tests use it to prove the checkpoint cadence keeps running while other
	// maintenance work holds the store busy.
	walCheckpointRuns atomic.Int64
	// dbDrainFailures counts handles whose close drain timed out, and
	// lastDBDrainError keeps the most recent one. They are surfaced through the
	// management overview so a reader that could not release its handle is not
	// silently reported as a clean quiesce.
	dbDrainFailures  atomic.Int64
	lastDBDrainError atomic.Value // string
	// attributionPinned reports the upper bound a rewrite pinned before it read
	// anything. Tests use it to inject concurrent traffic at a deterministic
	// point instead of racing on sleeps.
	attributionPinned func(upperID int64)
	// attributionCommitted reports how many rows of the current rewrite are
	// already durable. Tests use it to cancel or switch the pricing basis right
	// after a batch has landed.
	attributionCommitted func(written int64)
	// bg tracks detached goroutines that still hold this store so close can
	// wait for them before releasing the SQLite connection.
	bg sync.WaitGroup
}

func openStore(path string) (*store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("create data directory: %w", err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	for _, pragma := range []string{
		"PRAGMA journal_mode=WAL", "PRAGMA synchronous=NORMAL", "PRAGMA busy_timeout=5000", "PRAGMA foreign_keys=ON", "PRAGMA wal_autocheckpoint=0",
	} {
		if _, err = db.Exec(pragma); err != nil {
			db.Close()
			return nil, fmt.Errorf("set SQLite %s: %w", pragma, err)
		}
	}
	s := &store{db: db, path: path}
	if err = s.migrate(); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate SQLite store: %w", err)
	}
	return s, nil
}

func (s *store) migrate() error {
	_, err := s.db.Exec(`
CREATE TABLE IF NOT EXISTS usage_events (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
	ingest_id TEXT NOT NULL DEFAULT '',
	cycle_id INTEGER NOT NULL DEFAULT 0,
 requested_at INTEGER NOT NULL,
	observed_at INTEGER NOT NULL DEFAULT 0,
 account TEXT NOT NULL,
 provider TEXT NOT NULL DEFAULT '',
 model TEXT NOT NULL DEFAULT '',
 alias TEXT NOT NULL DEFAULT '',
 service_tier TEXT NOT NULL DEFAULT '',
 input_tokens INTEGER NOT NULL DEFAULT 0,
 output_tokens INTEGER NOT NULL DEFAULT 0,
 reasoning_tokens INTEGER NOT NULL DEFAULT 0,
 cache_read_tokens INTEGER NOT NULL DEFAULT 0,
 cache_write_tokens INTEGER NOT NULL DEFAULT 0,
 total_tokens INTEGER NOT NULL DEFAULT 0,
 cost_usd REAL NOT NULL DEFAULT 0,
 failed INTEGER NOT NULL DEFAULT 0,
 status_code INTEGER NOT NULL DEFAULT 0,
 used_percent REAL,
 reset_at INTEGER NOT NULL DEFAULT 0,
 window_minutes INTEGER NOT NULL DEFAULT 0,
 secondary_used_percent REAL,
 secondary_reset_at INTEGER NOT NULL DEFAULT 0,
 secondary_window_minutes INTEGER NOT NULL DEFAULT 0,
 plan_type TEXT NOT NULL DEFAULT '',
 quota_scope TEXT NOT NULL DEFAULT 'main',
 codex_headers_json TEXT NOT NULL DEFAULT '',
 learned_quota_pct REAL,
 learned_secondary_pct REAL
);
CREATE INDEX IF NOT EXISTS idx_usage_account_time ON usage_events(account, requested_at);
CREATE INDEX IF NOT EXISTS idx_usage_model_time ON usage_events(model, requested_at);
CREATE TABLE IF NOT EXISTS quota_samples (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
	cycle_id INTEGER NOT NULL DEFAULT 0,
 sampled_at INTEGER NOT NULL,
 account TEXT NOT NULL,
 used_percent REAL NOT NULL,
 reset_at INTEGER NOT NULL,
 window_minutes INTEGER NOT NULL,
 plan_type TEXT NOT NULL DEFAULT '',
 window_tokens INTEGER NOT NULL DEFAULT 0,
 window_cost_usd REAL NOT NULL DEFAULT 0,
 requests INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_quota_account_time ON quota_samples(account, sampled_at);
CREATE INDEX IF NOT EXISTS idx_quota_account_window ON quota_samples(account, reset_at, sampled_at);
CREATE TABLE IF NOT EXISTS quota_cycles (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 account TEXT NOT NULL,
 started_at INTEGER NOT NULL,
 ended_at INTEGER NOT NULL DEFAULT 0,
 reset_at INTEGER NOT NULL DEFAULT 0,
 window_minutes INTEGER NOT NULL DEFAULT 0,
 plan_type TEXT NOT NULL DEFAULT '',
 close_reason TEXT NOT NULL DEFAULT '',
 first_sample_at INTEGER NOT NULL DEFAULT 0,
 last_sample_at INTEGER NOT NULL DEFAULT 0,
 start_used_percent REAL NOT NULL DEFAULT 0,
 end_used_percent REAL NOT NULL DEFAULT 0,
 peak_used_percent REAL NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_cycles_account_start ON quota_cycles(account, started_at DESC);
CREATE INDEX IF NOT EXISTS idx_cycles_account_open ON quota_cycles(account, ended_at);
CREATE TABLE IF NOT EXISTS model_prices (
 model TEXT PRIMARY KEY,
 input REAL NOT NULL DEFAULT 0,
 output REAL NOT NULL DEFAULT 0,
 cache_read REAL NOT NULL DEFAULT 0,
 cache_write REAL NOT NULL DEFAULT 0,
 long_input REAL NOT NULL DEFAULT 0,
 long_output REAL NOT NULL DEFAULT 0,
 long_cache_read REAL NOT NULL DEFAULT 0,
 long_cache_write REAL NOT NULL DEFAULT 0,
 fast_input REAL NOT NULL DEFAULT 0,
 fast_output REAL NOT NULL DEFAULT 0,
 fast_cache_read REAL NOT NULL DEFAULT 0,
 fast_cache_write REAL NOT NULL DEFAULT 0,
 ultrafast REAL NOT NULL DEFAULT 0,
 source TEXT NOT NULL DEFAULT '',
 updated_at INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS metadata (key TEXT PRIMARY KEY, value TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS codex_credit_prices (
 model TEXT PRIMARY KEY,
 input REAL NOT NULL,
 cached REAL NOT NULL,
 output REAL NOT NULL,
 fast REAL NOT NULL,
 fast_included REAL NOT NULL DEFAULT 0,
 ultrafast REAL NOT NULL DEFAULT 0,
 ultrafast_included REAL NOT NULL DEFAULT 0
);
`)
	if err != nil {
		return err
	}
	for _, column := range [][2]string{{"model_prices", "ultrafast"}, {"codex_credit_prices", "fast_included"}, {"codex_credit_prices", "ultrafast"}, {"codex_credit_prices", "ultrafast_included"}} {
		if err = ensureColumn(s.db, column[0], column[1], "REAL NOT NULL DEFAULT 0"); err != nil {
			return err
		}
	}
	if err = ensureColumn(s.db, "usage_events", "cycle_id", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		return err
	}
	if err = ensureColumn(s.db, "usage_events", "ingest_id", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	if _, err = s.db.Exec(`CREATE UNIQUE INDEX IF NOT EXISTS idx_usage_ingest_id ON usage_events(ingest_id) WHERE ingest_id<>''`); err != nil {
		return err
	}
	if err = ensureColumn(s.db, "usage_events", "observed_at", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		return err
	}
	if err = ensureColumn(s.db, "usage_events", "quota_scope", "TEXT NOT NULL DEFAULT 'main'"); err != nil {
		return err
	}
	if err = ensureColumn(s.db, "usage_events", "secondary_used_percent", "REAL"); err != nil {
		return err
	}
	if err = ensureColumn(s.db, "usage_events", "secondary_reset_at", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		return err
	}
	if err = ensureColumn(s.db, "usage_events", "secondary_window_minutes", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		return err
	}
	if err = ensureColumn(s.db, "usage_events", "codex_headers_json", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	if err = ensureColumn(s.db, "usage_events", "learned_quota_pct", "REAL"); err != nil {
		return err
	}
	if err = ensureColumn(s.db, "usage_events", "learned_secondary_pct", "REAL"); err != nil {
		return err
	}
	if _, err = s.db.Exec(`UPDATE usage_events SET quota_scope='spark' WHERE quota_scope='main' AND (LOWER(model) LIKE '%codex-spark%' OR LOWER(alias) LIKE '%codex-spark%')`); err != nil {
		return err
	}
	if err = ensureColumn(s.db, "quota_samples", "cycle_id", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		return err
	}
	if _, err = s.db.Exec(`CREATE INDEX IF NOT EXISTS idx_usage_cycle_time ON usage_events(cycle_id, requested_at); CREATE INDEX IF NOT EXISTS idx_usage_account_scope_time ON usage_events(account, quota_scope, requested_at); CREATE INDEX IF NOT EXISTS idx_quota_cycle_time ON quota_samples(cycle_id, sampled_at);`); err != nil {
		return err
	}
	if err = s.ensureDashboardIndexes(); err != nil {
		return err
	}
	if err = s.repairImageQuotaScopes(context.Background()); err != nil {
		return err
	}
	if err = s.backfillCycles(); err != nil {
		return err
	}
	if err = s.reconcileOpenCycleQuotaRegimes(); err != nil {
		return err
	}
	if err = s.migrateSegments(); err != nil {
		return err
	}
	boundaries, err := s.repairMissedAdvancedEarlyResets(context.Background())
	if err != nil {
		return err
	}
	if len(boundaries) > 0 {
		return s.rebuildAllQuotaSegments(context.Background())
	}
	return nil
}

// Dashboard reads must not scan the entire account for each historical cycle.
func (s *store) ensureDashboardIndexes() error {
	_, err := s.db.Exec(`
CREATE INDEX IF NOT EXISTS idx_usage_account_scope_cycle_reset ON usage_events(account,quota_scope,cycle_id,reset_at);
CREATE INDEX IF NOT EXISTS idx_usage_cycle_totals ON usage_events(cycle_id,quota_scope,requested_at,total_tokens,cost_usd);
CREATE INDEX IF NOT EXISTS idx_usage_quota_observed ON usage_events(account,quota_scope,CASE WHEN observed_at>0 THEN observed_at ELSE requested_at END,id)
WHERE failed=0 AND used_percent IS NOT NULL AND reset_at>0 AND window_minutes>0;
`)
	return err
}

// spawnDetached runs fn asynchronously while keeping close() blocking until
// every detached goroutine finished its last database call.
func (s *store) spawnDetached(fn func()) {
	s.bg.Add(1)
	go func() {
		defer s.bg.Done()
		fn()
	}()
}

const (
	// dbDrainPollInterval is how often the drain re-reads the pool counters.
	dbDrainPollInterval = 2 * time.Millisecond
)

// dbDrainTimeout bounds how long a close waits for database/sql to finish the
// asynchronous rollback of a canceled transaction. The wait polls the pool's
// real state instead of sleeping a fixed amount. It is a variable so tests can
// shorten it.
var dbDrainTimeout = 10 * time.Second

// closeDBDrained closes a database handle and waits until the pool reports no
// open connections. database/sql completes the rollback of a canceled
// transaction asynchronously, so Close alone can return while the driver still
// owns the database file handles; on Windows that leaves the file impossible to
// delete or replace right after a quiesce. The wait is bounded and always
// closes the handle first.
func closeDBDrained(db *sql.DB) error {
	if db == nil {
		return nil
	}
	err := db.Close()
	deadline := time.Now().Add(dbDrainTimeout)
	for {
		stats := db.Stats()
		if stats.OpenConnections == 0 && stats.InUse == 0 {
			return err
		}
		if time.Now().After(deadline) {
			if err != nil {
				return err
			}
			return fmt.Errorf("database still has %d open / %d in-use connections after close", stats.OpenConnections, stats.InUse)
		}
		time.Sleep(dbDrainPollInterval)
	}
}

// closeTemporary closes a short-lived database handle and records a drain
// timeout instead of swallowing it: the caller continues, but the failure stays
// visible through drainDiagnostics so a leaked handle is never reported as a
// clean shutdown.
func (s *store) closeTemporary(db *sql.DB, label string) {
	if err := closeDBDrained(db); err != nil {
		s.dbDrainFailures.Add(1)
		s.lastDBDrainError.Store(label + ": " + err.Error())
	}
}

// drainDiagnostics reports how many temporary handles could not be released and
// the most recent failure, if any.
func (s *store) drainDiagnostics() (int64, string) {
	last, _ := s.lastDBDrainError.Load().(string)
	return s.dbDrainFailures.Load(), last
}

// close releases the store. A temporary handle that could not be drained turns
// the close into a failure: quiesce must not report a clean shutdown while the
// driver may still own a database file, and the retained cleanup error forces a
// reconfigure that reopens the same data_path before resuming.
func (s *store) close() error {
	s.bg.Wait()
	err := closeDBDrained(s.db)
	if err != nil {
		s.dbDrainFailures.Add(1)
		s.lastDBDrainError.Store("store: " + err.Error())
	}
	if failures := s.dbDrainFailures.Load(); failures > 0 {
		last, _ := s.lastDBDrainError.Load().(string)
		err = errors.Join(err, fmt.Errorf("%d database handle(s) could not be released: %s", failures, last))
	}
	return err
}

func (s *store) checkpointWAL(ctx context.Context) error {
	if s.path == "" || !s.walCheckpointing.CompareAndSwap(false, true) {
		return nil
	}
	defer s.walCheckpointing.Store(false)
	connection, err := sql.Open("sqlite", s.path)
	if err != nil {
		return err
	}
	connection.SetMaxOpenConns(1)
	defer s.closeTemporary(connection, "checkpoint")
	var busy, logPages, checkpointed int
	err = connection.QueryRowContext(ctx, `PRAGMA wal_checkpoint(PASSIVE)`).Scan(&busy, &logPages, &checkpointed)
	s.walCheckpointRuns.Add(1)
	return err
}

func (s *store) insertEvent(ctx context.Context, e event, sampleInterval time.Duration) error {
	if e.IngestID != "" {
		var existing int64
		err := s.db.QueryRowContext(ctx, `SELECT id FROM usage_events WHERE ingest_id=?`, e.IngestID).Scan(&existing)
		if err == nil {
			return nil
		}
		if err != sql.ErrNoRows {
			return err
		}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	cycle, sampleQuota, err := s.ensureEventCycle(ctx, tx, e)
	if err != nil {
		return err
	}
	var used, secondaryUsed any
	if e.UsedPercent != nil {
		used = *e.UsedPercent
	}
	if e.SecondaryUsedPercent != nil {
		secondaryUsed = *e.SecondaryUsedPercent
	}
	inserted, err := tx.ExecContext(ctx, `INSERT INTO usage_events
	(cycle_id,requested_at,observed_at,account,provider,model,alias,service_tier,input_tokens,output_tokens,reasoning_tokens,cache_read_tokens,cache_write_tokens,total_tokens,cost_usd,failed,status_code,used_percent,reset_at,window_minutes,secondary_used_percent,secondary_reset_at,secondary_window_minutes,plan_type,quota_scope,codex_headers_json,learned_quota_pct,learned_secondary_pct,ingest_id)
VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		cycle.ID, e.RequestedAt, eventObservationTime(e), e.Account, e.Provider, e.Model, e.Alias, e.ServiceTier,
		e.InputTokens, e.OutputTokens, e.ReasoningTokens, e.CacheReadTokens, e.CacheWriteTokens,
		e.TotalTokens, e.CostUSD, e.Failed, e.StatusCode, used, e.ResetAt, e.WindowMinutes, secondaryUsed, e.SecondaryResetAt, e.SecondaryWindowMinutes, e.PlanType, eventQuotaScope(e), e.CodexHeadersJSON, e.LearnedQuotaPct, e.LearnedSecondaryPct, e.IngestID)
	if err != nil {
		return err
	}
	eventID, err := inserted.LastInsertId()
	if err != nil {
		return err
	}
	// Overlapping requests can finish after a sample that already covers
	// their request time. Include the late arrival in that cycle's totals.
	if cycle.ID > 0 && e.RequestedAt <= cycle.LastSampleAt {
		if _, err = tx.ExecContext(ctx, `UPDATE quota_samples SET window_tokens=window_tokens+?,
			window_cost_usd=window_cost_usd+?,requests=requests+1 WHERE cycle_id=? AND sampled_at>=?`,
			e.TotalTokens, e.CostUSD, cycle.ID, e.RequestedAt); err != nil {
			return err
		}
	}
	if sampleQuota && cycle.ID > 0 && e.UsedPercent != nil && e.ResetAt > 0 && e.WindowMinutes > 0 {
		var lastAt int64
		var lastPercent float64
		errLast := tx.QueryRowContext(ctx, `SELECT sampled_at,used_percent FROM quota_samples
WHERE cycle_id=? AND reset_at=? AND window_minutes=?
ORDER BY sampled_at DESC,id DESC LIMIT 1`, cycle.ID, e.ResetAt, e.WindowMinutes).Scan(&lastAt, &lastPercent)
		due := errLast == sql.ErrNoRows || (*e.UsedPercent >= lastPercent && (lastPercent != *e.UsedPercent || e.RequestedAt-lastAt >= int64(sampleInterval/time.Second)))
		if errLast != nil && errLast != sql.ErrNoRows {
			return errLast
		}
		if due {
			var tokens, requests int64
			var cost float64
			if err = tx.QueryRowContext(ctx, `SELECT COALESCE(SUM(total_tokens),0),COALESCE(SUM(cost_usd),0),COUNT(*) FROM usage_events WHERE cycle_id=? AND quota_scope=? AND requested_at<=?`, cycle.ID, mainQuotaScope, e.RequestedAt).Scan(&tokens, &cost, &requests); err != nil {
				return err
			}
			_, err = tx.ExecContext(ctx, `INSERT INTO quota_samples(cycle_id,sampled_at,account,used_percent,reset_at,window_minutes,plan_type,window_tokens,window_cost_usd,requests) VALUES(?,?,?,?,?,?,?,?,?,?)`, cycle.ID, e.RequestedAt, e.Account, *e.UsedPercent, e.ResetAt, e.WindowMinutes, e.PlanType, tokens, cost, requests)
			if err != nil {
				return err
			}
			if err = updateCycleSample(ctx, tx, cycle.ID, e.ResetAt, e.WindowMinutes, e.PlanType); err != nil {
				return err
			}
		}
	}
	if err = s.refreshSegmentsForEvent(ctx, tx, e, cycle.ID); err != nil {
		return err
	}
	if err = s.advanceCalibrationForEvent(ctx, tx, e, cycle.ID, eventID); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	if e.LearnedFit != nil {
		updateCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		_ = s.applyOnlineSegmentsForEndEvent(updateCtx, eventID, e.LearnedFit)
		cancel()
	}
	return nil
}

func (s *store) upsertPrices(ctx context.Context, prices []price) error {
	return s.writePriceCatalog(ctx, prices, nil, false, false)
}

func (s *store) writePriceCatalog(ctx context.Context, prices []price, credits map[string]codexCreditRates, seed, trackChanges bool) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stmt, err := tx.PrepareContext(ctx, `INSERT INTO model_prices(model,input,output,cache_read,cache_write,long_input,long_output,long_cache_read,long_cache_write,fast_input,fast_output,fast_cache_read,fast_cache_write,source,updated_at,ultrafast)
VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(model) DO UPDATE SET input=excluded.input,output=excluded.output,cache_read=excluded.cache_read,cache_write=excluded.cache_write,long_input=excluded.long_input,long_output=excluded.long_output,long_cache_read=excluded.long_cache_read,long_cache_write=excluded.long_cache_write,fast_input=excluded.fast_input,fast_output=excluded.fast_output,fast_cache_read=excluded.fast_cache_read,fast_cache_write=excluded.fast_cache_write,source=excluded.source,updated_at=excluded.updated_at,
 ultrafast=COALESCE(NULLIF(excluded.ultrafast,0),model_prices.ultrafast)
WHERE (NOT ? OR (model_prices.input=0 AND model_prices.output=0)) AND
 ((model_prices.input,model_prices.output,model_prices.cache_read,model_prices.cache_write,model_prices.long_input,model_prices.long_output,model_prices.long_cache_read,model_prices.long_cache_write,model_prices.fast_input,model_prices.fast_output,model_prices.fast_cache_read,model_prices.fast_cache_write,model_prices.source)
 IS NOT (excluded.input,excluded.output,excluded.cache_read,excluded.cache_write,excluded.long_input,excluded.long_output,excluded.long_cache_read,excluded.long_cache_write,excluded.fast_input,excluded.fast_output,excluded.fast_cache_read,excluded.fast_cache_write,excluded.source)
 OR (excluded.ultrafast>0 AND model_prices.ultrafast<>excluded.ultrafast))`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	var changed bool
	for _, p := range prices {
		result, err := stmt.ExecContext(ctx, p.Model, p.Input, p.Output, p.CacheRead, p.CacheWrite, p.LongInput, p.LongOutput, p.LongRead, p.LongWrite, p.FastInput, p.FastOutput, p.FastRead, p.FastWrite, p.Source, p.UpdatedAt, p.Ultrafast, seed)
		if err != nil {
			return err
		}
		count, _ := result.RowsAffected()
		changed = changed || count > 0
	}
	for model, rate := range credits {
		if _, err = tx.ExecContext(ctx, `INSERT INTO model_prices(model) VALUES(?) ON CONFLICT(model) DO NOTHING`, model); err != nil {
			return err
		}
		result, err := tx.ExecContext(ctx, `INSERT INTO codex_credit_prices(model,input,cached,output,fast,fast_included,ultrafast,ultrafast_included) VALUES(?,?,?,?,?,?,?,?)
ON CONFLICT(model) DO UPDATE SET input=excluded.input,cached=excluded.cached,output=excluded.output,
 fast=COALESCE(NULLIF(excluded.fast,0),codex_credit_prices.fast),
 fast_included=COALESCE(NULLIF(excluded.fast_included,0),codex_credit_prices.fast_included),
 ultrafast=COALESCE(NULLIF(excluded.ultrafast,0),codex_credit_prices.ultrafast),
 ultrafast_included=COALESCE(NULLIF(excluded.ultrafast_included,0),codex_credit_prices.ultrafast_included)
WHERE (codex_credit_prices.input,codex_credit_prices.cached,codex_credit_prices.output) IS NOT (excluded.input,excluded.cached,excluded.output)
 OR (excluded.fast>0 AND codex_credit_prices.fast<>excluded.fast)
 OR (excluded.fast_included>0 AND codex_credit_prices.fast_included<>excluded.fast_included)
 OR (excluded.ultrafast>0 AND codex_credit_prices.ultrafast<>excluded.ultrafast)
 OR (excluded.ultrafast_included>0 AND codex_credit_prices.ultrafast_included<>excluded.ultrafast_included)`,
			model, rate.Input, rate.Cached, rate.Output, rate.Fast, rate.FastIncluded, rate.Ultrafast, rate.UltrafastIncluded)
		if err != nil {
			return err
		}
		count, _ := result.RowsAffected()
		changed = changed || count > 0
	}
	if changed && trackChanges {
		if _, err = tx.ExecContext(ctx, `INSERT INTO metadata(key,value) VALUES('price_catalog_revision','1')
ON CONFLICT(key) DO UPDATE SET value=CAST(value AS INTEGER)+1`); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *store) pendingPriceCatalogRevision(ctx context.Context) (int64, error) {
	var revision int64
	err := s.db.QueryRowContext(ctx, `SELECT COALESCE((SELECT CAST(value AS INTEGER) FROM metadata WHERE key='price_catalog_revision'),0)
WHERE COALESCE((SELECT CAST(value AS INTEGER) FROM metadata WHERE key='price_catalog_revision'),0) >
 COALESCE((SELECT CAST(value AS INTEGER) FROM metadata WHERE key='priced_catalog_revision'),0)`).Scan(&revision)
	if err == sql.ErrNoRows {
		return 0, nil
	}
	return revision, err
}

const priceCatalogSelect = `SELECT p.model,p.input,p.output,p.cache_read,p.cache_write,p.long_input,p.long_output,p.long_cache_read,p.long_cache_write,
 p.fast_input,p.fast_output,p.fast_cache_read,p.fast_cache_write,p.source,p.updated_at,
 p.ultrafast,COALESCE(c.input,0),COALESCE(c.cached,0),COALESCE(c.output,0),COALESCE(c.fast,0),COALESCE(c.fast_included,0),COALESCE(c.ultrafast,0),COALESCE(c.ultrafast_included,0)
FROM model_prices p LEFT JOIN codex_credit_prices c ON c.model=p.model`

func scanCatalogPrice(row interface{ Scan(...any) error }) (price, error) {
	var p price
	err := row.Scan(&p.Model, &p.Input, &p.Output, &p.CacheRead, &p.CacheWrite, &p.LongInput, &p.LongOutput, &p.LongRead, &p.LongWrite,
		&p.FastInput, &p.FastOutput, &p.FastRead, &p.FastWrite, &p.Source, &p.UpdatedAt, &p.Ultrafast,
		&p.Codex.Input, &p.Codex.Cached, &p.Codex.Output, &p.Codex.Fast, &p.Codex.FastIncluded, &p.Codex.Ultrafast, &p.Codex.UltrafastIncluded)
	return p, err
}

func (s *store) getPrice(ctx context.Context, model string) (price, bool, error) {
	model = normalizeModel(model)
	p, err := scanCatalogPrice(s.db.QueryRowContext(ctx, priceCatalogSelect+` WHERE p.model=? LIMIT 1`, model))
	if err == sql.ErrNoRows {
		return p, false, nil
	}
	return p, err == nil, err
}

func (s *store) listPrices(ctx context.Context) ([]price, error) {
	rows, err := s.db.QueryContext(ctx, priceCatalogSelect+` ORDER BY p.model`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []price
	for rows.Next() {
		p, err := scanCatalogPrice(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *store) accounts(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT DISTINCT account FROM quota_samples ORDER BY account`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var x string
		if err = rows.Scan(&x); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

func (s *store) windows(ctx context.Context, account string, limit int) ([]quotaWindow, error) {
	if limit <= 0 || limit > 1000 {
		limit = 60
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT reset_at,
       MAX(window_minutes),
       MAX(plan_type),
       MIN(sampled_at),
       MAX(sampled_at),
       MIN(used_percent),
       MAX(used_percent),
       MAX(window_tokens),
       MAX(window_cost_usd),
       MAX(requests)
FROM quota_samples
WHERE account=?
GROUP BY reset_at
ORDER BY reset_at DESC
LIMIT ?`, account, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	windows := make([]quotaWindow, 0)
	for rows.Next() {
		var window quotaWindow
		if err = rows.Scan(
			&window.ResetAt,
			&window.WindowMinutes,
			&window.PlanType,
			&window.FirstSampleAt,
			&window.LastSampleAt,
			&window.StartPercent,
			&window.EndPercent,
			&window.WindowTokens,
			&window.WindowCostUSD,
			&window.Requests,
		); err != nil {
			return nil, err
		}
		window.WindowStart = window.ResetAt - window.WindowMinutes*60
		windows = append(windows, window)
	}
	return windows, rows.Err()
}

func (s *store) latestPoints(ctx context.Context, account string, limit int) ([]quotaPoint, string, error) {
	var resetAt int64
	if err := s.db.QueryRowContext(ctx, `SELECT reset_at FROM quota_samples WHERE account=? ORDER BY sampled_at DESC LIMIT 1`, account).Scan(&resetAt); err != nil {
		return nil, "", err
	}
	return s.pointsForWindow(ctx, account, resetAt, limit)
}

func (s *store) pointsForWindow(ctx context.Context, account string, resetAt int64, limit int) ([]quotaPoint, string, error) {
	if limit <= 0 || limit > 10000 {
		limit = 2000
	}
	var plan string
	err := s.db.QueryRowContext(ctx, `SELECT plan_type FROM quota_samples WHERE account=? AND reset_at=? ORDER BY sampled_at DESC LIMIT 1`, account, resetAt).Scan(&plan)
	if err != nil {
		return nil, "", err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT sampled_at,used_percent,reset_at,window_minutes,window_tokens,window_cost_usd,requests FROM quota_samples WHERE account=? AND reset_at=? ORDER BY sampled_at ASC LIMIT ?`, account, resetAt, limit)
	if err != nil {
		return nil, "", err
	}
	var points []quotaPoint
	for rows.Next() {
		var p quotaPoint
		if err = rows.Scan(&p.Time, &p.UsedPercent, &p.ResetAt, &p.WindowMinutes, &p.WindowTokens, &p.WindowCostUSD, &p.Requests); err != nil {
			return nil, "", err
		}
		points = append(points, p)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return nil, "", err
	}
	if err = rows.Close(); err != nil {
		return nil, "", err
	}
	// Quota samples are intentionally throttled. Append a final aggregate so
	// current cards do not lag and completed windows include requests that
	// arrived after their last quota sample.
	if len(points) > 0 {
		last := points[len(points)-1]
		windowStart := last.ResetAt - last.WindowMinutes*60
		windowEnd := last.ResetAt
		if now := time.Now().Unix(); windowEnd > now {
			windowEnd = now + 1
		}
		var live quotaPoint
		live.UsedPercent, live.ResetAt, live.WindowMinutes = last.UsedPercent, last.ResetAt, last.WindowMinutes
		err = s.db.QueryRowContext(ctx, `SELECT COALESCE(MAX(requested_at),0),COALESCE(SUM(total_tokens),0),COALESCE(SUM(cost_usd),0),COUNT(*) FROM usage_events WHERE account=? AND quota_scope=? AND requested_at>=? AND requested_at<?`, account, mainQuotaScope, windowStart, windowEnd).Scan(&live.Time, &live.WindowTokens, &live.WindowCostUSD, &live.Requests)
		if err != nil {
			return nil, "", err
		}
		if live.Time > last.Time {
			points = append(points, live)
		}
	}
	return points, plan, nil
}

func (s *store) cleanup(ctx context.Context, days int) error {
	if days < 7 {
		days = 7
	}
	cutoff := time.Now().Add(-time.Duration(days) * 24 * time.Hour).Unix()
	_, err := s.db.ExecContext(ctx, `DELETE FROM usage_events WHERE requested_at<?; DELETE FROM quota_samples WHERE sampled_at<?; DELETE FROM quota_cycles WHERE ended_at>0 AND ended_at<?`, cutoff, cutoff, cutoff)
	return err
}

func normalizeModel(model string) string {
	m := strings.ToLower(strings.TrimSpace(model))
	if i := strings.LastIndex(m, "/"); i >= 0 {
		m = m[i+1:]
	}
	switch m {
	case "gpt-6.3 astra", "gpt-6.3 astra xhigh", "gpt-6.3-astra xhigh", "gpt-6.3-astra(xhigh)", "gpt-6.3-astra-xhigh", "gpt-6.3-astra:xhigh":
		return "gpt-6.3-astra"
	}
	return m
}
