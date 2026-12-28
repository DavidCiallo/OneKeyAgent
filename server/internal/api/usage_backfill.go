package api

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"onekey/server/internal/httpx"
	"onekey/server/internal/service"
	"onekey/server/internal/store"
)

const maxUsageBackfillRows = 100_000

type usageBackfillRow struct {
	AccountID         string  `json:"account_id"`
	ModelAlias        string  `json:"model_alias"`
	ProviderID        string  `json:"provider_id"`
	BucketTime        int64   `json:"bucket_time"`
	Granularity       string  `json:"granularity"`
	InputTokens       int64   `json:"input_tokens"`
	CachedInputTokens int64   `json:"cached_input_tokens"`
	OutputTokens      int64   `json:"output_tokens"`
	Cost              float64 `json:"cost"`
	RequestCount      int64   `json:"request_count"`
	DurationMs        int64   `json:"duration_ms"`
	TtftMs            int64   `json:"ttft_ms"`
	TtftCount         int64   `json:"ttft_count"`
}

type usageBackfillRequest struct {
	Before int64              `json:"before"`
	DryRun bool               `json:"dry_run"`
	Rows   []usageBackfillRow `json:"usage_buckets"`
}

type usageBackfillResult struct {
	DryRun     bool `json:"dry_run"`
	Committed  bool `json:"committed"`
	Rows       int  `json:"rows"`
	Insertable int  `json:"insertable"`
	Existing   int  `json:"existing"`
}

// usageBackfill imports historical aggregate rows without touching accounts,
// balances, providers, or current usage. Rows at or after Before are rejected
// so an old archive cannot overwrite the period already served by this node.
func (a *App) usageBackfill(c *httpx.Ctx) (any, error) {
	if _, err := service.RequireAdmin(a.DB, c.Auth); err != nil {
		return nil, err
	}
	if a.yearlyUsageFromMain() {
		return nil, fmt.Errorf("usage backfill must run on the main database")
	}
	var request usageBackfillRequest
	if err := json.Unmarshal(c.RawBody, &request); err != nil {
		return nil, fmt.Errorf("invalid usage backfill payload")
	}
	if request.Before <= 0 {
		return nil, fmt.Errorf("before must be an epoch timestamp")
	}
	if len(request.Rows) == 0 || len(request.Rows) > maxUsageBackfillRows {
		return nil, fmt.Errorf("usage_buckets must contain between 1 and %d rows", maxUsageBackfillRows)
	}
	for index, row := range request.Rows {
		if err := validateUsageBackfillRow(row, request.Before); err != nil {
			return nil, fmt.Errorf("usage_buckets[%d]: %w", index, err)
		}
	}

	tx, err := a.DB.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	statement, err := tx.Prepare(`INSERT INTO usage_bucket
		(id, account_id, model_alias, provider_id, bucket_time, granularity,
		 input_tokens, cached_input_tokens, output_tokens, cost, request_count,
		 duration_ms, ttft_ms, ttft_count, create_time, update_time, delete_time)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULL)
		ON CONFLICT DO NOTHING`)
	if err != nil {
		return nil, err
	}
	defer statement.Close()

	result := usageBackfillResult{DryRun: request.DryRun, Rows: len(request.Rows)}
	now := store.Now()
	for _, row := range request.Rows {
		execResult, err := statement.Exec(
			usageBackfillID(row), row.AccountID, row.ModelAlias, row.ProviderID,
			row.BucketTime, row.Granularity, row.InputTokens, row.CachedInputTokens,
			row.OutputTokens, store.Round6(row.Cost), row.RequestCount,
			row.DurationMs, row.TtftMs, row.TtftCount, now, now,
		)
		if err != nil {
			return nil, err
		}
		affected, err := execResult.RowsAffected()
		if err != nil {
			return nil, err
		}
		if affected > 0 {
			result.Insertable++
		} else {
			result.Existing++
		}
	}
	if request.DryRun {
		return result, nil
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	result.Committed = true
	if result.Insertable > 0 {
		a.clearYearlyUsageCache()
	}
	return result, nil
}

func validateUsageBackfillRow(row usageBackfillRow, before int64) error {
	if row.AccountID == "" || len(row.AccountID) > 256 {
		return fmt.Errorf("invalid account_id")
	}
	if row.ModelAlias == "" || len(row.ModelAlias) > 256 {
		return fmt.Errorf("invalid model_alias")
	}
	if len(row.ProviderID) > 256 {
		return fmt.Errorf("invalid provider_id")
	}
	if row.Granularity != "60m" && row.Granularity != "1d" {
		return fmt.Errorf("granularity must be 60m or 1d")
	}
	if row.BucketTime <= 0 || row.BucketTime >= before {
		return fmt.Errorf("bucket_time must be positive and before before")
	}
	if row.RequestCount <= 0 || row.InputTokens < 0 || row.CachedInputTokens < 0 ||
		row.OutputTokens < 0 || row.DurationMs < 0 || row.TtftMs < 0 || row.TtftCount < 0 {
		return fmt.Errorf("usage counters must be non-negative and request_count must be positive")
	}
	if math.IsNaN(row.Cost) || math.IsInf(row.Cost, 0) || row.Cost < 0 {
		return fmt.Errorf("cost must be a finite non-negative number")
	}
	return nil
}

func usageBackfillID(row usageBackfillRow) string {
	key := strings.Join([]string{
		row.AccountID, row.ModelAlias, row.ProviderID, row.Granularity,
		fmt.Sprint(row.BucketTime),
	}, "\x00")
	sum := sha256.Sum256([]byte(key))
	return fmt.Sprintf("bf%x", sum[:16])
}

func (a *App) clearYearlyUsageCache() {
	a.yearlyReports.entries.Range(func(key, _ any) bool {
		a.yearlyReports.entries.Delete(key)
		return true
	})
}
