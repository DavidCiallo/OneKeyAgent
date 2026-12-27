package ai

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"

	"onekey/server/internal/service"
	"onekey/server/internal/store"
)

func TestRelayBillsByBalanceWithoutWeeklyCap(t *testing.T) {
	var upstreamCalls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Stream bool }
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "invalid JSON", http.StatusBadRequest)
			return
		}
		upstreamCalls.Add(1)
		if body.Stream {
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":1,\"completion_tokens\":1}}\n\ndata: [DONE]\n\n")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"choices":[],"usage":{"prompt_tokens":1,"completion_tokens":1}}`)
	}))
	t.Cleanup(upstream.Close)

	db, err := store.Open(filepath.ToSlash(filepath.Join(t.TempDir(), "relay.sqlite")))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	t.Cleanup(store.InvalidateRefCache)
	for table, row := range map[string]map[string]any{
		"account":  {"id": "account", "balance": 10.0},
		"model":    {"alias": "relay", "is_public": 1, "input_price": 1_000_000, "output_price": 1_000_000},
		"provider": {"model_alias": "relay", "base_url": upstream.URL, "model": "upstream"},
	} {
		if _, err := store.GenericInsert(db, table, row); err != nil {
			t.Fatalf("seed %s: %v", table, err)
		}
	}
	if err := store.SettingsSet(db, "weekly_limit", "1"); err != nil {
		t.Fatal(err)
	}
	settings := service.NewSettings()
	if err := settings.LoadFromDb(db); err != nil {
		t.Fatal(err)
	}
	for _, entry := range settings.GetAll() {
		if entry[0] == "weekly_limit" {
			t.Fatal("retired setting is still exposed")
		}
	}
	s := NewServer(db, settings)
	if err := store.BucketLogUsage(db, store.BucketLogInput{
		AccountID: "account", ModelAlias: "relay", ProviderID: "historical", Cost: 1000,
	}); err != nil {
		t.Fatal(err)
	}
	request := map[string]any{"model": "relay"}
	checkBalance := func(want float64) {
		t.Helper()
		got, err := store.AccountGetBalance(db, "account")
		if err != nil || got != want {
			t.Fatalf("balance = %v, err = %v; want %v", got, err, want)
		}
	}

	if _, err := s.ChatCompletions(request, "account"); err != nil {
		t.Fatalf("non-streaming request rejected: %v", err)
	}
	checkBalance(8)
	stream, err := s.StartStream(request, "account")
	if err != nil {
		t.Fatalf("streaming request rejected: %v", err)
	}
	if _, err := io.Copy(io.Discard, stream.Reader); err != nil {
		t.Fatal(err)
	}
	checkBalance(6)

	if err := store.AccountSetField(db, "account", "balance", 0); err != nil {
		t.Fatal(err)
	}
	const insufficient = "429 Insufficient balance"
	if _, err := s.StartStream(request, "account"); err == nil || err.Error() != insufficient {
		t.Fatalf("stream with zero balance: got %v, want %q", err, insufficient)
	}
	if got := upstreamCalls.Load(); got != 2 {
		t.Fatalf("upstream calls = %d, want 2 (zero-balance stream must not reach upstream)", got)
	}
	if _, err := s.ChatCompletions(request, "account"); err == nil || err.Error() != insufficient {
		t.Fatalf("non-streaming request with zero balance: got %v, want %q", err, insufficient)
	}
	checkBalance(0)
}
