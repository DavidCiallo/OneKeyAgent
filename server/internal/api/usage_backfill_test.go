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

func TestUsageBackfillQueuesOneDeltaForReplicaSync(t *testing.T) {
	db, err := store.Open(filepath.ToSlash(filepath.Join(t.TempDir(), "backfill-replica.sqlite")))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close(); store.SetOutboxEnabled(false) })
	cryptox.Init()
	if _, err := store.GenericInsert(db, "account", map[string]any{
		"id": "admin", "email": "admin@example.test", "is_admin": 1,
	}); err != nil {
		t.Fatal(err)
	}
	store.SetOutboxEnabled(true)
	app := &App{DB: db}
	cutoff := time.Now().UnixMilli()
	payload := fmt.Sprintf(`{"before":%d,"dry_run":false,"usage_buckets":[{
		"account_id":"archive:old","model_alias":"legacy","provider_id":"old-provider",
		"bucket_time":%d,"granularity":"1d","input_tokens":60,"cached_input_tokens":20,
		"output_tokens":40,"cost":0.25,"request_count":5,"duration_ms":100,"ttft_ms":10,"ttft_count":2
	}]}`, cutoff, cutoff-86_400_000)
	call := func() map[string]any {
		request := httptest.NewRequest(http.MethodPost, "/api/usage/backfill", strings.NewReader(payload))
		request.Header.Set("Token", service.GenLoginToken("admin@example.test"))
		request.Header.Set("Content-Type", "application/json")
		recorder := httptest.NewRecorder()
		app.Routes().ServeHTTP(recorder, request)
		if recorder.Code != http.StatusOK {
			t.Fatalf("backfill failed: %d %s", recorder.Code, recorder.Body.String())
		}
		var reply struct {
			Success bool                `json:"success"`
			Data    usageBackfillResult `json:"data"`
		}
		if err := json.Unmarshal(recorder.Body.Bytes(), &reply); err != nil || !reply.Success {
			t.Fatalf("decode backfill: %v", err)
		}
		return map[string]any{
			"committed": reply.Data.Committed, "insertable": reply.Data.Insertable,
			"existing": reply.Data.Existing,
		}
	}
	first := call()
	if first["committed"] != true || first["insertable"].(int) != 1 || first["existing"].(int) != 0 {
		t.Fatalf("unexpected first result: %v", first)
	}
	rows, _, err := store.OutboxStats(db)
	if err != nil || rows != 1 {
		t.Fatalf("unexpected outbox rows: %d (%v)", rows, err)
	}
	batch, err := store.OutboxBatch(db, 10, 0)
	if err != nil || len(batch) != 1 || batch[0].Table != "usage_bucket" || batch[0].Op != "delta" {
		t.Fatalf("unexpected outbox batch: %+v (%v)", batch, err)
	}
	requests, requestsErr := batch[0].Payload["request_count"].(json.Number).Int64()
	cached, cachedErr := batch[0].Payload["cached_input_tokens"].(json.Number).Int64()
	if requestsErr != nil || cachedErr != nil || requests != 5 || cached != 20 {
		t.Fatalf("unexpected delta payload: %v", batch[0].Payload)
	}
	replay := call()
	if replay["insertable"].(int) != 0 || replay["existing"].(int) != 1 {
		t.Fatalf("unexpected replay result: %v", replay)
	}
	rows, _, err = store.OutboxStats(db)
	if err != nil || rows != 1 {
		t.Fatalf("replay changed the outbox: %d (%v)", rows, err)
	}
}
