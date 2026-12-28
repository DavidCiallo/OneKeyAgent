package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"onekey/server/internal/cryptox"
	"onekey/server/internal/service"
	"onekey/server/internal/store"
)

func TestUsageYearlyWindowAndAccountScope(t *testing.T) {
	db, err := store.Open(filepath.ToSlash(filepath.Join(t.TempDir(), "usage.sqlite")))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	cryptox.Init()
	loc := store.SetStatsLocation(service.DefaultRoutingTimezone)
	t.Cleanup(func() { store.SetStatsLocation("") })
	year := time.Now().In(loc).Year() - 1
	start := time.Date(year, time.January, 1, 0, 0, 0, 0, loc)
	end := start.AddDate(1, 0, 0)
	for id, admin := range map[string]int{"member": 0, "admin": 1} {
		if _, err := store.GenericInsert(db, "account", map[string]any{
			"id": id, "email": id + "@example.test", "is_admin": admin,
		}); err != nil {
			t.Fatal(err)
		}
	}
	for index, row := range []struct {
		account, model, granularity string
		when                        time.Time
		deleted                     bool
	}{
		{"member", "alpha", "60m", start.Add(-time.Hour), false},
		{"member", "alpha", "60m", start, false},
		{"member", "alpha", "1m", start, false},
		{"member", "alpha", "60m", start.AddDate(0, 0, 1), false},
		{"member", "alpha", "60m", start.AddDate(0, 0, 2), true},
		{"admin", "beta", "60m", end.Add(-time.Hour), false},
		{"admin", "beta", "60m", end, false},
	} {
		data := map[string]any{
			"id": fmt.Sprint(index), "account_id": row.account, "model_alias": row.model,
			"granularity": row.granularity, "bucket_time": row.when.UnixMilli(),
			"request_count": 1, "input_tokens": 10, "cached_input_tokens": 8, "output_tokens": 2,
		}
		if row.deleted {
			data["delete_time"] = store.Now()
		}
		if _, err := store.GenericInsert(db, "usage_bucket", data); err != nil {
			t.Fatal(err)
		}
	}

	app := &App{DB: db, deployedAt: time.Now()}
	if err := app.warmYearlyUsage(end.Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	// Requests for the warmed year must still return the stored snapshots
	// when there is no longer any bucket data to aggregate.
	if _, err := db.Exec("DELETE FROM usage_bucket"); err != nil {
		t.Fatal(err)
	}
	handler := app.Routes()
	for _, test := range []struct {
		id, scope              string
		year, requests, models int
	}{
		{"member", "account", year, 2, 1},
		{"admin", "account", year, 1, 1},
		{"admin", "account", year - 2, 0, 0},
	} {
		req := httptest.NewRequest(http.MethodPost, "/api/usage/yearly", strings.NewReader(fmt.Sprintf(`{"year":%d,"account_ids":["admin"]}`, test.year)))
		req.Header.Set("Token", service.GenLoginToken(test.id+"@example.test"))
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, req)
		var reply struct {
			Success bool
			Data    yearlyUsageReport
		}
		if err := json.Unmarshal(recorder.Body.Bytes(), &reply); err != nil || !reply.Success {
			t.Fatalf("report request failed: %v, %s", err, recorder.Body.String())
		}
		report := reply.Data
		if report.Scope != test.scope || report.Requests != int64(test.requests) || report.ModelCount != test.models ||
			report.CurrentYear != year+1 || report.DeployedAt != app.deployedAt.In(loc).Format(time.RFC3339) ||
			report.Tokens != int64(12*test.requests) || report.CachedTokens != int64(8*test.requests) {
			t.Fatalf("unexpected report for %s / %d: %+v", test.id, test.year, report)
		}
		if test.requests == 0 {
			if report.Days == nil || report.TopModels == nil {
				t.Fatal("empty day and model lists must be JSON arrays")
			}
			continue
		}
		if test.id == "admin" {
			if report.Days[0].Date != end.Add(-time.Hour).Format(time.DateOnly) || report.LongestStreak != 1 ||
				report.Months[11].Requests != 1 || report.TopModels[0].Alias != "beta" {
				t.Fatalf("admin report included another account: %+v", report)
			}
			continue
		}
		if report.Days[0].Date != start.Format(time.DateOnly) || report.LongestStreak != 2 ||
			report.Days[0].InputTokens != 10 || report.Days[0].CachedTokens != 8 || report.Days[0].OutputTokens != 2 ||
			report.Months[0].Requests != 2 || report.Months[11].Requests != 0 ||
			report.TopModels[0].Alias != "alpha" {
			t.Fatalf("incorrect local calendar or model ranking: %+v", report)
		}
	}
	req := httptest.NewRequest(http.MethodPost, "/api/usage/yearly", strings.NewReader("{}"))
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, req)
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("unauthenticated report returned status %d", recorder.Code)
	}
}

func TestUsageYearlyPrefersArchivedDailyOverOverlappingHourly(t *testing.T) {
	db, err := store.Open(filepath.ToSlash(filepath.Join(t.TempDir(), "usage-daily.sqlite")))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	cryptox.Init()
	loc := store.SetStatsLocation(service.DefaultRoutingTimezone)
	t.Cleanup(func() { store.SetStatsLocation("") })
	year := time.Now().In(loc).Year() - 1
	day := time.Date(year, time.January, 1, 0, 0, 0, 0, loc)
	if _, err := store.GenericInsert(db, "account", map[string]any{
		"id": "member", "email": "member@example.test", "is_admin": 0,
	}); err != nil {
		t.Fatal(err)
	}
	for index, row := range []map[string]any{
		{"id": "hourly", "account_id": "member", "model_alias": "hourly", "granularity": "60m",
			"bucket_time": day.Add(2 * time.Hour).UnixMilli(), "request_count": 4, "input_tokens": 80, "output_tokens": 20},
		{"id": "daily", "account_id": "member", "model_alias": "daily", "granularity": "1d",
			"bucket_time": day.UnixMilli(), "request_count": 7, "input_tokens": 50,
			"cached_input_tokens": 10, "output_tokens": 10},
	} {
		if _, err := store.GenericInsert(db, "usage_bucket", row); err != nil {
			t.Fatalf("insert row %d: %v", index, err)
		}
	}
	app := &App{DB: db, deployedAt: time.Now()}
	if err := app.warmYearlyUsage(day.Add(48 * time.Hour)); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/usage/yearly", strings.NewReader(fmt.Sprintf(`{"year":%d}`, year)))
	request.Header.Set("Token", service.GenLoginToken("member@example.test"))
	recorder := httptest.NewRecorder()
	app.Routes().ServeHTTP(recorder, request)
	var reply struct {
		Success bool              `json:"success"`
		Data    yearlyUsageReport `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &reply); err != nil || !reply.Success {
		t.Fatalf("report request failed: %v, %s", err, recorder.Body.String())
	}
	report := reply.Data
	if report.Requests != 7 || report.Tokens != 60 || report.CachedTokens != 10 ||
		report.Months[0].Requests != 7 || report.ModelCount != 1 || report.TopModels[0].Alias != "daily" {
		t.Fatalf("daily archive did not supersede overlapping hourly rows: %+v", report)
	}
}
