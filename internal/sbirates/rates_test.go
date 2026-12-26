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

func TestCurrentFYAndParseFY(t *testing.T) {
	if got := CurrentFY(date("2026-04-01")); got.Display() != "FY 2026-27" || got.Slug() != "FY2026-27" {
		t.Fatalf("2026-04-01: got %+v", got)
	}
	if got := CurrentFY(date("2026-12-25")); got.Display() != "FY 2026-27" {
		t.Fatalf("2026-12-25: got %+v", got)
	}
	if got := CurrentFY(date("2026-03-31")); got.Display() != "FY 2025-26" {
		t.Fatalf("2026-03-31: got %+v", got)
	}
	if got := CurrentFY(date("2027-01-15")); got.Display() != "FY 2026-27" {
		t.Fatalf("2027-01-15: got %+v", got)
	}

	now := date("2026-12-25")
	valid := []struct {
		raw   string
		start int
		end   int
	}{
		{"", 2026, 2027},
		{"   ", 2026, 2027},
		{"FY2025-26", 2025, 2026},
		{"FY 2025-26", 2025, 2026},
		{"FY2025-2026", 2025, 2026},
		{"2024-25", 2024, 2025},
		{"2024-2025", 2024, 2025},
		{"2024", 2024, 2025},
		{"2025–26", 2025, 2026},
	}
	for _, tc := range valid {
		fy, err := ParseFY(tc.raw, now)
		if err != nil {
			t.Errorf("ParseFY(%q) unexpected error: %v", tc.raw, err)
			continue
		}
		if fy.StartYear != tc.start || fy.EndYear != tc.end {
			t.Errorf("ParseFY(%q) = %+v, want %d-%d", tc.raw, fy, tc.start, tc.end)
		}
		if !fy.StartDate().Equal(date(strconv4(tc.start) + "-04-01")) || !fy.EndDate().Equal(date(strconv4(tc.end) + "-03-31")) {
			t.Errorf("ParseFY(%q) unexpected boundaries: %s..%s", tc.raw, fy.StartDate(), fy.EndDate())
		}
	}

	for _, bad := range []string{"abc", "2024-26", "1999-00", "2024-25-26", "2025-xx"} {
		if _, err := ParseFY(bad, now); err == nil {
			t.Errorf("ParseFY(%q) expected error, got nil", bad)
		}
	}
}

func strconv4(y int) string {
	return time.Date(y, 1, 1, 0, 0, 0, 0, time.UTC).Format("2006")
}

func TestRatesURLForCurrency(t *testing.T) {
	ccy, url, err := RatesURLForCurrency("")
	if err != nil || ccy != "USD" || url != DefaultRatesURL {
		t.Fatalf("default currency: ccy=%q url=%q err=%v", ccy, url, err)
	}
	ccy, url, err = RatesURLForCurrency(" eur ")
	if err != nil || ccy != "EUR" || !strings.HasSuffix(url, "/SBI_REFERENCE_RATES_EUR.csv") {
		t.Fatalf("eur currency: ccy=%q url=%q err=%v", ccy, url, err)
	}
	for _, bad := range []string{"US", "USDD", "12A", "U$D"} {
		if _, _, err := RatesURLForCurrency(bad); err == nil {
			t.Errorf("RatesURLForCurrency(%q) expected error, got nil", bad)
		}
	}
}

func TestExportCSVFile_FYRangeAndRoundTrip(t *testing.T) {
	sample := `DATE,PDF FILE,TT BUY,TT SELL
2024-02-29 09:00,https://example.com/1.pdf,82.05,83.75
2024-03-28 09:00,https://example.com/2.pdf,82.55,84.25
2024-03-29 09:00,https://example.com/3.pdf,0,0
2024-04-30 09:00,https://example.com/4.pdf,82.65,84.35
2025-03-28 09:00,https://example.com/5.pdf,84.90,86.60
2025-04-15 09:00,https://example.com/6.pdf,85.15,86.85
`
	store, err := LoadFromReader(strings.NewReader(sample), "sample.csv")
	if err != nil {
		t.Fatalf("LoadFromReader failed: %v", err)
	}

	tmpDir := t.TempDir()
	fy := FinancialYear{StartYear: 2024, EndYear: 2025}
	outPath := filepath.Join(tmpDir, "fy2425.csv")

	count, err := store.ExportCSVFile(outPath, fy.StartDate(), fy.EndDate())
	if err != nil {
		t.Fatalf("ExportCSVFile failed: %v", err)
	}
	if count != 2 {
		t.Fatalf("expected 2 entries in FY 2024-25, got %d", count)
	}

	data, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("ReadFile failed: %v", err)
	}
	want := "Date,TT Buying Rate\n2024-04-30,82.6500\n2025-03-28,84.9000\n"
	if string(data) != want {
		t.Fatalf("exported CSV mismatch:\ngot:\n%s\nwant:\n%s", string(data), want)
	}

	// Round-trip through LoadFromFile + Lookup.
	loaded, err := LoadFromFile(outPath)
	if err != nil {
		t.Fatalf("LoadFromFile round-trip failed: %v", err)
	}
	res, err := loaded.Lookup(date("2025-03-28"), ModeExactDate)
	if err != nil || res.Rate != 84.90 {
		t.Fatalf("round-trip Lookup failed: res=%+v err=%v", res, err)
	}

	// Include prior month (starts 2024-03-01) adds 2024-03-28 while still skipping zero-rate 2024-03-29 and 2024-02-29.
	r115Path := filepath.Join(tmpDir, "fy2425_r115.csv")
	count, err = store.ExportCSVFile(r115Path, fy.StartDate().AddDate(0, -1, 0), fy.EndDate())
	if err != nil || count != 3 {
		t.Fatalf("prior-month export failed: count=%d err=%v", count, err)
	}

	// Empty range returns error and leaves no file.
	emptyPath := filepath.Join(tmpDir, "empty.csv")
	emptyFY := FinancialYear{StartYear: 2022, EndYear: 2023}
	if _, err := store.ExportCSVFile(emptyPath, emptyFY.StartDate(), emptyFY.EndDate()); err == nil {
		t.Fatal("expected error for empty FY range")
	}
	if _, err := os.Stat(emptyPath); !os.IsNotExist(err) {
		t.Fatalf("expected empty.csv not to be created, stat err=%v", err)
	}
}

func TestLoadOrFetch_SeparateCurrencyCache(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/SBI_REFERENCE_RATES_USD.csv":
			_, _ = w.Write([]byte("DATE,TT BUY\n2025-04-02,85.00\n"))
		case "/SBI_REFERENCE_RATES_EUR.csv":
			_, _ = w.Write([]byte("DATE,TT BUY\n2025-04-02,92.50\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cacheDir := t.TempDir()
	usd, err := LoadOrFetch(FetchOptions{RatesURL: srv.URL + "/SBI_REFERENCE_RATES_USD.csv", CacheDir: cacheDir})
	if err != nil {
		t.Fatalf("USD fetch failed: %v", err)
	}
	eur, err := LoadOrFetch(FetchOptions{RatesURL: srv.URL + "/SBI_REFERENCE_RATES_EUR.csv", CacheDir: cacheDir})
	if err != nil {
		t.Fatalf("EUR fetch failed: %v", err)
	}

	usdRes, _ := usd.Lookup(date("2025-04-02"), ModeExactDate)
	eurRes, _ := eur.Lookup(date("2025-04-02"), ModeExactDate)
	if usdRes.Rate != 85.00 || eurRes.Rate != 92.50 {
		t.Fatalf("cache collision: usd=%v eur=%v", usdRes.Rate, eurRes.Rate)
	}

	if _, err := os.Stat(filepath.Join(cacheDir, "SBI_REFERENCE_RATES_USD.csv")); err != nil {
		t.Fatalf("expected USD cache file: %v", err)
	}
	if _, err := os.Stat(filepath.Join(cacheDir, "SBI_REFERENCE_RATES_EUR.csv")); err != nil {
		t.Fatalf("expected EUR cache file: %v", err)
	}
}
