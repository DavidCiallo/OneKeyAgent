package api

import (
	"fmt"
	"log"
	"sort"
	"sync"
	"time"

	"onekey/server/internal/httpx"
	"onekey/server/internal/service"
	"onekey/server/internal/store"
)

type yearlyUsageAmount struct {
	Tokens   int64 `json:"tokens"`
	Requests int64 `json:"requests"`
}

type yearlyUsageTokens struct {
	InputTokens  int64 `json:"inputTokens"`
	CachedTokens int64 `json:"cachedTokens"`
	OutputTokens int64 `json:"outputTokens"`
}

type yearlyUsageDay struct {
	Date string `json:"date"`
	yearlyUsageAmount
	yearlyUsageTokens
}

type yearlyUsageModel struct {
	Alias string `json:"alias"`
	yearlyUsageAmount
}

type yearlyUsageReport struct {
	Year        int    `json:"year"`
	CurrentYear int    `json:"currentYear"`
	Scope       string `json:"scope"`
	Timezone    string `json:"timezone"`
	DeployedAt  string `json:"deployedAt,omitempty"`
	yearlyUsageAmount
	yearlyUsageTokens
	Months        [12]yearlyUsageAmount `json:"months"`
	Days          []yearlyUsageDay      `json:"days"`
	TopModels     []yearlyUsageModel    `json:"topModels"`
	ModelCount    int                   `json:"modelCount"`
	LongestStreak int                   `json:"longestStreak"`
}

const yearlyUsageWarmupDelay = time.Minute

type yearlyUsageKey struct {
	year      int
	timezone  string
	accountID string // empty for the station-wide report
}

type yearlyUsageEntry struct {
	once   sync.Once
	report *yearlyUsageReport
	err    error
}

type yearlyUsageCache struct {
	entries sync.Map // yearlyUsageKey → *yearlyUsageEntry
}

// ScheduleYearlyUsageWarmup prepares the deployment year's snapshots on the
// main node, once the node has been serving for a minute.
func (a *App) ScheduleYearlyUsageWarmup() {
	if a.yearlyUsageFromMain() {
		return
	}
	time.AfterFunc(time.Until(a.deployedAt.Add(yearlyUsageWarmupDelay)), a.runYearlyUsageWarmup)
}

func (a *App) yearlyUsageFromMain() bool {
	return a.Syncer != nil && a.Syncer.MainURL() != ""
}

func (a *App) runYearlyUsageWarmup() {
	if err := a.warmYearlyUsage(time.Now()); err != nil {
		log.Printf("[Usage] yearly report warmup failed, retrying in %s: %v", yearlyUsageWarmupDelay, err)
		time.AfterFunc(yearlyUsageWarmupDelay, a.runYearlyUsageWarmup)
	}
}

func (a *App) warmYearlyUsage(now time.Time) error {
	ids, err := store.AccountActiveIDs(a.DB)
	if err != nil {
		return err
	}
	loc := store.StatsLocation()
	year := now.In(loc).Year()
	var warmErr error
	// Each account query uses the account/time index. Run them sequentially
	// so warming a large station leaves capacity for normal traffic.
	for _, id := range ids {
		if _, err := a.cachedYearlyUsage(year, id, now, loc); err != nil {
			warmErr = err
		}
	}
	if _, err := a.cachedYearlyUsage(year, "", now, loc); err != nil {
		warmErr = err
	}
	if warmErr == nil {
		log.Printf("[Usage] warmed %d account reports and the station report for %d", len(ids), year)
	}
	return warmErr
}

func (a *App) usageYearly(c *httpx.Ctx) (any, error) {
	if c.Auth == "" {
		return nil, fmt.Errorf("Authorization failed")
	}
	account, err := service.AccountByAuth(a.DB, c.Auth)
	if err != nil {
		return nil, err
	}
	if a.yearlyUsageFromMain() {
		return a.forwardUsage(c)
	}

	loc := store.StatsLocation()
	now := time.Now()
	currentYear := now.In(loc).Year()
	year := currentYear
	if _, hasYear := c.M["year"]; hasYear {
		value := c.Float("year")
		if !(value >= 1970 && value <= float64(currentYear)) || float64(int(value)) != value {
			return nil, fmt.Errorf("invalid report year")
		}
		year = int(value)
	}
	accountID := ""
	if account.IsAdmin == 0 {
		accountID = account.ID
	}
	report, err := a.cachedYearlyUsage(year, accountID, now, loc)
	if err != nil {
		return nil, err
	}
	// Keep the cached aggregates immutable. The selector still follows the
	// current year when a process stays online across New Year's Day.
	response := *report
	response.CurrentYear = currentYear
	if !a.deployedAt.IsZero() {
		response.DeployedAt = a.deployedAt.In(loc).Format(time.RFC3339)
	}
	return &response, nil
}

func (a *App) cachedYearlyUsage(year int, accountID string, now time.Time, loc *time.Location) (*yearlyUsageReport, error) {
	key := yearlyUsageKey{year: year, timezone: loc.String(), accountID: accountID}
	value, _ := a.yearlyReports.entries.LoadOrStore(key, &yearlyUsageEntry{})
	entry := value.(*yearlyUsageEntry)
	entry.once.Do(func() {
		entry.report, entry.err = a.loadYearlyUsage(year, accountID, now, loc)
	})
	if entry.err != nil {
		a.yearlyReports.entries.CompareAndDelete(key, entry)
	}
	return entry.report, entry.err
}

func (a *App) loadYearlyUsage(year int, accountID string, now time.Time, loc *time.Location) (*yearlyUsageReport, error) {
	since := time.Date(year, time.January, 1, 0, 0, 0, 0, loc)
	until := time.Date(year+1, time.January, 1, 0, 0, 0, 0, loc)
	if now.Before(until) {
		until = now
	}
	startMs, endMs := since.UnixMilli(), until.UnixMilli()
	granularity := "60m"
	filter := store.BucketFilter{Granularity: &granularity, BucketTimeGte: &startMs, BucketTimeLt: &endMs}
	scope := "station"
	if accountID != "" {
		filter.AccountID = &accountID
		scope = "account"
	}
	return aggregateYearlyUsage(a, filter, year, now.In(loc).Year(), scope, loc)
}

func aggregateYearlyUsage(a *App, filter store.BucketFilter, year, currentYear int, scope string, loc *time.Location) (*yearlyUsageReport, error) {
	report := &yearlyUsageReport{
		Year: year, CurrentYear: currentYear, Scope: scope, Timezone: loc.String(),
		Days: []yearlyUsageDay{}, TopModels: []yearlyUsageModel{},
	}
	daily := make(map[string]yearlyUsageDay)
	models := make(map[string]yearlyUsageAmount)
	dailyAccounts := make(map[string]struct{})
	addBucket := func(bucket *store.UsageBucket, date time.Time) {
		tokens := bucket.InputTokens + bucket.OutputTokens
		report.Tokens += tokens
		report.Requests += bucket.RequestCount
		report.InputTokens += bucket.InputTokens
		report.CachedTokens += bucket.CachedInputTokens
		report.OutputTokens += bucket.OutputTokens

		month := &report.Months[date.Month()-1]
		month.Tokens += tokens
		month.Requests += bucket.RequestCount
		dayKey := date.Format(time.DateOnly)
		day := daily[dayKey]
		day.Date = dayKey
		day.Tokens += tokens
		day.Requests += bucket.RequestCount
		day.InputTokens += bucket.InputTokens
		day.CachedTokens += bucket.CachedInputTokens
		day.OutputTokens += bucket.OutputTokens
		daily[dayKey] = day
		model := models[bucket.ModelAlias]
		model.Tokens += tokens
		model.Requests += bucket.RequestCount
		models[bucket.ModelAlias] = model
	}
	// Historical daily rollups are authoritative for an account-day. Newer
	// data has only hourly buckets, so those days fall through to the second
	// pass. This also avoids counting a day twice when an archive retained both
	// its old daily aggregate and the hourly rows it summarised.
	for _, granularity := range []string{"1d", "60m"} {
		sourceFilter := filter
		sourceFilter.Granularity = &granularity
		_, err := store.BucketEach(a.DB, sourceFilter, func(bucket *store.UsageBucket) bool {
			if bucket.RequestCount <= 0 {
				return true
			}
			date := time.UnixMilli(bucket.BucketTime).In(loc)
			accountDay := bucket.AccountID + "\x00" + date.Format(time.DateOnly)
			if granularity == "60m" {
				if _, covered := dailyAccounts[accountDay]; covered {
					return true
				}
			} else {
				dailyAccounts[accountDay] = struct{}{}
			}
			addBucket(bucket, date)
			return true
		})
		if err != nil {
			return nil, err
		}
	}

	if len(daily) == 0 {
		return report, nil
	}
	streak := 0
	for day := time.Date(year, time.January, 1, 0, 0, 0, 0, time.UTC); day.Year() == year; day = day.AddDate(0, 0, 1) {
		key := day.Format(time.DateOnly)
		if usage, ok := daily[key]; ok {
			report.Days = append(report.Days, usage)
			streak++
			report.LongestStreak = max(report.LongestStreak, streak)
		} else {
			streak = 0
		}
	}
	for alias, amount := range models {
		report.TopModels = append(report.TopModels, yearlyUsageModel{Alias: alias, yearlyUsageAmount: amount})
	}
	sort.Slice(report.TopModels, func(i, j int) bool {
		left, right := report.TopModels[i], report.TopModels[j]
		if left.Tokens != right.Tokens {
			return left.Tokens > right.Tokens
		}
		return left.Alias < right.Alias
	})
	report.ModelCount = len(report.TopModels)
	report.TopModels = report.TopModels[:min(5, report.ModelCount)]
	return report, nil
}
