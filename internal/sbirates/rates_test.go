package sbirates

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func date(s string) time.Time {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		panic(err)
	}
	return t.UTC()
}

func TestLoadFromReader_RatekeeperFormatAndZeroSkipping(t *testing.T) {
	csvData := `DATE,PDF FILE,TT BUY,TT SELL,BILL BUY,BILL SELL
2024-03-28 09:00,https://example.com/1.pdf,82.55,84.25,82.48,84.32
2024-03-29 09:00,https://example.com/2.pdf,0,0,0,0
2024-03-30,https://example.com/3.pdf,,84.30,,
2024-04-01 10:15,https://example.com/4.pdf,82.65,84.35,82.58,84.42
`
	store, err := LoadFromReader(strings.NewReader(csvData), "test")
	if err != nil {
		t.Fatalf("LoadFromReader failed: %v", err)
	}
	if store.Count() != 2 {
		t.Fatalf("expected 2 valid rates (zero/empty skipped), got %d", store.Count())
	}
	if !store.MinDate.Equal(date("2024-03-28")) || !store.MaxDate.Equal(date("2024-04-01")) {
		t.Fatalf("unexpected date range: %s to %s", store.MinDate, store.MaxDate)
	}

	// Lookup on zero-rate row (2024-03-29) must fall back to 2024-03-28.
	res, err := store.Lookup(date("2024-03-29"), ModeExactDate)
	if err != nil {
		t.Fatalf("Lookup failed: %v", err)
	}
	if !res.EffectiveDate.Equal(date("2024-03-28")) || res.FallbackDays != 1 || res.Rate != 82.55 {
		t.Fatalf("unexpected fallback result: %+v", res)
	}
}

func TestLoadFromReader_SimpleFormatWithBOM(t *testing.T) {
	csvData := "\ufeffDate,Rate\n15-01-2025,85.20\n16/01/2025,85.30\n17-Jan-2025,85.40\n"
	store, err := LoadFromReader(strings.NewReader(csvData), "simple.csv")
	if err != nil {
		t.Fatalf("LoadFromReader failed: %v", err)
	}
	if store.Count() != 3 {
		t.Fatalf("expected 3 rates, got %d", store.Count())
	}
	res, err := store.Lookup(date("2025-01-17"), ModeExactDate)
	if err != nil || res.Rate != 85.40 || res.FallbackDays != 0 {
		t.Fatalf("unexpected result: %+v err=%v", res, err)
	}
}

func TestLookup_ExactAndRule115(t *testing.T) {
	csvData := `DATE,TT BUY
2024-02-29,82.05
2024-12-31,84.78
2025-04-30,84.42
2025-05-30,84.80
`
	store, err := LoadFromReader(strings.NewReader(csvData), "rule115.csv")
	if err != nil {
		t.Fatalf("LoadFromReader failed: %v", err)
	}

	cases := []struct {
		name     string
		txDate   string
		mode     LookupMode
		target   string
		eff      string
		fallback int
		rate     float64
	}{
		{"normal month rule115", "2025-05-15", ModeRule115, "2025-04-30", "2025-04-30", 0, 84.42},
		{"year boundary rule115", "2025-01-10", ModeRule115, "2024-12-31", "2024-12-31", 0, 84.78},
		{"leap year rule115", "2024-03-10", ModeRule115, "2024-02-29", "2024-02-29", 0, 82.05},
		{"month-end weekend fallback rule115", "2025-06-12", ModeRule115, "2025-05-31", "2025-05-30", 1, 84.80},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res, err := store.Lookup(date(tc.txDate), tc.mode)
			if err != nil {
				t.Fatalf("Lookup error: %v", err)
			}
			if !res.TargetDate.Equal(date(tc.target)) {
				t.Errorf("target = %s, want %s", res.TargetDate, tc.target)
			}
			if !res.EffectiveDate.Equal(date(tc.eff)) {
				t.Errorf("effective = %s, want %s", res.EffectiveDate, tc.eff)
			}
			if res.FallbackDays != tc.fallback {
				t.Errorf("fallback = %d, want %d", res.FallbackDays, tc.fallback)
			}
			if res.Rate != tc.rate {
				t.Errorf("rate = %v, want %v", res.Rate, tc.rate)
			}
		})
	}
}

func TestLookup_Errors(t *testing.T) {
	csvData := `DATE,TT BUY
2024-01-10,82.50
2024-02-15,82.90
`
	store, err := LoadFromReader(strings.NewReader(csvData), "gaps.csv")
	if err != nil {
		t.Fatalf("LoadFromReader failed: %v", err)
	}

	// Before MinDate
	if _, err := store.Lookup(date("2024-01-05"), ModeExactDate); err == nil {
		t.Fatal("expected error for date earlier than dataset MinDate")
	}

	// Gap larger than MaxFallbackDays (15 days)
	if _, err := store.Lookup(date("2024-02-10"), ModeExactDate); err == nil {
		t.Fatal("expected error when no rate found within MaxFallbackDays")
	}
}

func TestLoadOrFetch_CacheRefreshAndStaleFallback(t *testing.T) {
	var hits atomic.Int32
	var shouldFail atomic.Bool

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if shouldFail.Load() {
			http.Error(w, "boom", http.StatusInternalServerError)
			return
		}
		_, _ = w.Write([]byte("DATE,TT BUY\n2025-01-02,85.10\n"))
	}))
	defer srv.Close()

	cacheDir := t.TempDir()

	// 1. Initial fetch populates cache.
	s1, err := LoadOrFetch(FetchOptions{RatesURL: srv.URL, CacheDir: cacheDir})
	if err != nil {
		t.Fatalf("initial fetch failed: %v", err)
	}
	if s1.Count() != 1 || hits.Load() != 1 {
		t.Fatalf("unexpected initial fetch: count=%d hits=%d", s1.Count(), hits.Load())
	}

	// 2. Fresh cache hit does not hit server.
	s2, err := LoadOrFetch(FetchOptions{RatesURL: srv.URL, CacheDir: cacheDir})
	if err != nil {
		t.Fatalf("cache hit failed: %v", err)
	}
	if s2.Count() != 1 || hits.Load() != 1 {
		t.Fatalf("expected cache hit with 1 server call total, got hits=%d", hits.Load())
	}

	// 3. Explicit refresh hits server again.
	if _, err := LoadOrFetch(FetchOptions{RatesURL: srv.URL, CacheDir: cacheDir, Refresh: true}); err != nil {
		t.Fatalf("refresh failed: %v", err)
	}
	if hits.Load() != 2 {
		t.Fatalf("expected 2 server hits after refresh, got %d", hits.Load())
	}

	// 4. Make cache stale and simulate server failure -> falls back to stale cache with warning.
	cacheFile := filepath.Join(cacheDir, cacheFileName)
	oldTime := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(cacheFile, oldTime, oldTime); err != nil {
		t.Fatalf("chtimes failed: %v", err)
	}
	shouldFail.Store(true)
	var warned bool
	s4, err := LoadOrFetch(FetchOptions{
		RatesURL: srv.URL,
		CacheDir: cacheDir,
		WarnFunc: func(msg string) { warned = true },
	})
	if err != nil {
		t.Fatalf("expected stale cache fallback, got error: %v", err)
	}
	if !warned {
		t.Fatal("expected warning callback during stale cache fallback")
	}
	if s4.Count() != 1 {
		t.Fatalf("expected 1 rate from stale cache, got %d", s4.Count())
	}
}
