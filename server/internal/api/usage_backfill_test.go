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

func TestUsageBackfillIsIdempotentAndRefreshesYearlyReport(t *testing.T) {
	db, err := store.Open(filepath.ToSlash(filepath.Join(t.TempDir(), "backfill.sqlite")))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	cryptox.Init()
	loc := store.SetStatsLocation(service.DefaultRoutingTimezone)
	t.Cleanup(func() { store.SetStatsLocation("") })

	if _, err := store.GenericInsert(db, "account", map[string]any{
		"id": "admin", "email": "admin@example.test", "is_admin": 1,
	}); err != nil {
		t.Fatal(err)
	}
	app := &App{DB: db, deployedAt: time.Now()}
	handler := app.Routes()
	token := service.GenLoginToken("admin@example.test")
	call := func(path, payload string) (*httptest.ResponseRecorder, map[string]any) {
		request := httptest.NewRequest(http.MethodPost, path, strings.NewReader(payload))
		request.Header.Set("Token", token)
		request.Header.Set("Content-Type", "application/json")
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)
		var reply map[string]any
		if err := json.Unmarshal(recorder.Body.Bytes(), &reply); err != nil {
			t.Fatalf("decode %s: %v", recorder.Body.String(), err)
		}
		return recorder, reply
	}

	// Warm the cache with no usage, then prove a committed backfill invalidates it.
	_, before := call("/api/usage/yearly", "{}")
	if before["success"] != true || before["data"].(map[string]any)["requests"].(float64) != 0 {
		t.Fatalf("unexpected warm report: %v", before)
	}
	now := time.Now()
	bucketTime := time.Date(now.In(loc).Year(), time.January, 1, 0, 0, 0, 0, loc).UnixMilli()
	payload := fmt.Sprintf(`{"before":%d,"dry_run":true,"usage_buckets":[{
		"account_id":"admin","model_alias":"legacy","provider_id":"old-provider",
		"bucket_time":%d,"granularity":"1d","input_tokens":60,"cached_input_tokens":20,
		"output_tokens":40,"cost":0.25,"request_count":5,"duration_ms":100,"ttft_ms":10,"ttft_count":2
	}]}`, now.UnixMilli(), bucketTime)
	status, dry := call("/api/usage/backfill", payload)
	if status.Code != http.StatusOK || dry["success"] != true {
		t.Fatalf("dry run failed: %d %v", status.Code, dry)
	}
	data := dry["data"].(map[string]any)
	if data["committed"] != false || data["insertable"].(float64) != 1 || data["existing"].(float64) != 0 {
		t.Fatalf("unexpected dry run result: %v", data)
	}

	appliedPayload := strings.Replace(payload, `"dry_run":true`, `"dry_run":false`, 1)
	status, applied := call("/api/usage/backfill", appliedPayload)
	if status.Code != http.StatusOK || applied["success"] != true {
		t.Fatalf("apply failed: %d %v", status.Code, applied)
	}
	data = applied["data"].(map[string]any)
	if data["committed"] != true || data["insertable"].(float64) != 1 || data["existing"].(float64) != 0 {
		t.Fatalf("unexpected apply result: %v", data)
	}

	status, after := call("/api/usage/yearly", "{}")
	report := after["data"].(map[string]any)
	if status.Code != http.StatusOK || report["requests"].(float64) != 5 || report["tokens"].(float64) != 100 ||
		report["cachedTokens"].(float64) != 20 {
		t.Fatalf("backfilled usage did not refresh the report: %v", report)
	}

	_, replay := call("/api/usage/backfill", appliedPayload)
	data = replay["data"].(map[string]any)
	if data["committed"] != true || data["insertable"].(float64) != 0 || data["existing"].(float64) != 1 {
		t.Fatalf("replayed backfill was not idempotent: %v", data)
	}
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM usage_bucket WHERE granularity = '1d'").Scan(&count); err != nil || count != 1 {
		t.Fatalf("unexpected stored row count: %d (%v)", count, err)
	}
}

func TestUsageBackfillRejectsCurrentRows(t *testing.T) {
	db, err := store.Open(filepath.ToSlash(filepath.Join(t.TempDir(), "backfill-cutoff.sqlite")))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	cryptox.Init()
	if _, err := store.GenericInsert(db, "account", map[string]any{
		"id": "admin", "email": "admin@example.test", "is_admin": 1,
	}); err != nil {
		t.Fatal(err)
	}
	app := &App{DB: db}
	cutoff := time.Now().UnixMilli()
	payload := fmt.Sprintf(`{"before":%d,"dry_run":true,"usage_buckets":[{
		"account_id":"admin","model_alias":"current","provider_id":"p","bucket_time":%d,
		"granularity":"60m","request_count":1
	}]}`, cutoff, cutoff)
	request := httptest.NewRequest(http.MethodPost, "/api/usage/backfill", strings.NewReader(payload))
	request.Header.Set("Token", service.GenLoginToken("admin@example.test"))
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	app.Routes().ServeHTTP(recorder, request)
	if recorder.Code != http.StatusBadRequest || !strings.Contains(recorder.Body.String(), "bucket_time") {
		t.Fatalf("current row was not rejected: %d %s", recorder.Code, recorder.Body.String())
	}
}
