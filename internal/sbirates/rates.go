package sbirates

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	// DefaultRatesURL points to the daily archived SBI USD reference rates CSV.
	DefaultRatesURL = "https://raw.githubusercontent.com/sahilgupta/sbi-fx-ratekeeper/main/csv_files/SBI_REFERENCE_RATES_USD.csv"
	// MaxFallbackDays limits how far back we search when a target date falls on a weekend/holiday.
	MaxFallbackDays = 15
	// DefaultCacheMaxAge controls how long a cached CSV file is reused before refetching.
	DefaultCacheMaxAge = 24 * time.Hour

	ratesURLTemplate = "https://raw.githubusercontent.com/sahilgupta/sbi-fx-ratekeeper/main/csv_files/SBI_REFERENCE_RATES_%s.csv"
	cacheFileName    = "SBI_REFERENCE_RATES_USD.csv"
	dateKeyLayout    = "2006-01-02"
)

// LookupMode controls which reference date is used for a transaction date.
type LookupMode int

const (
	// ModeExactDate uses the transaction date itself (falling back to the prior business day).
	ModeExactDate LookupMode = iota
	// ModeRule115 uses the last day of the month immediately preceding the transaction month.
	ModeRule115
)

func (m LookupMode) String() string {
	switch m {
	case ModeRule115:
		return "Rule 115 (last day of preceding month)"
	default:
		return "Exact transaction date (prior business day fallback)"
	}
}

// RateResult holds the outcome of looking up an SBI TT Buying rate.
type RateResult struct {
	RequestedDate time.Time
	TargetDate    time.Time
	EffectiveDate time.Time
	Rate          float64
	FallbackDays  int
}

// Store holds historical SBI TT Buying rates indexed by UTC calendar date.
type Store struct {
	rates   map[string]float64
	dates   []time.Time
	Source  string
	MinDate time.Time
	MaxDate time.Time
}

// Count returns the number of valid daily rates loaded.
func (s *Store) Count() int {
	return len(s.rates)
}

// Latest returns the most recent rate entry in the store.
func (s *Store) Latest() (time.Time, float64, bool) {
	if len(s.dates) == 0 {
		return time.Time{}, 0, false
	}
	last := s.dates[len(s.dates)-1]
	return last, s.rates[last.Format(dateKeyLayout)], true
}

// FetchOptions configures loading or fetching SBI TT Buying rates.
type FetchOptions struct {
	RatesFile  string
	RatesURL   string
	CacheDir   string
	Refresh    bool
	HTTPClient *http.Client
	WarnFunc   func(msg string)
}

// DefaultCacheDir returns the default OS cache directory for incometax-tool.
func DefaultCacheDir() (string, error) {
	dir, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("determine user cache dir: %w", err)
	}
	return filepath.Join(dir, "incometax-tool"), nil
}

// RatesURLForCurrency returns the normalized ISO 4217 3-letter currency code and
// its default sbi-fx-ratekeeper CSV URL. Empty/whitespace defaults to USD.
func RatesURLForCurrency(currency string) (string, string, error) {
	ccy := strings.ToUpper(strings.TrimSpace(currency))
	if ccy == "" {
		ccy = "USD"
	}
	if len(ccy) != 3 {
		return "", "", fmt.Errorf("invalid currency code %q (expected 3-letter ISO code such as USD, EUR, GBP)", currency)
	}
	for i := 0; i < len(ccy); i++ {
		if ccy[i] < 'A' || ccy[i] > 'Z' {
			return "", "", fmt.Errorf("invalid currency code %q (expected 3-letter ISO code such as USD, EUR, GBP)", currency)
		}
	}
	return ccy, fmt.Sprintf(ratesURLTemplate, ccy), nil
}

func cacheFileNameForURL(ratesURL string) string {
	u, err := url.Parse(ratesURL)
	if err != nil {
		return cacheFileName
	}
	base := path.Base(u.Path)
	if base == "" || base == "." || base == "/" || strings.Contains(base, "..") || strings.ContainsAny(base, `/\`) {
		return cacheFileName
	}
	if strings.HasSuffix(strings.ToLower(base), ".csv") {
		return base
	}
	return cacheFileName
}

// RateEntry represents a single daily SBI TT Buying rate.
type RateEntry struct {
	Date time.Time
	Rate float64
}

// EntriesInRange returns chronologically sorted rate entries where start <= date <= end (inclusive).
func (s *Store) EntriesInRange(start, end time.Time) []RateEntry {
	if s == nil || len(s.dates) == 0 {
		return nil
	}
	lo := normalizeDate(start)
	hi := normalizeDate(end)
	var out []RateEntry
	for _, d := range s.dates {
		if d.Before(lo) {
			continue
		}
		if d.After(hi) {
			break
		}
		out = append(out, RateEntry{
			Date: d,
			Rate: s.rates[d.Format(dateKeyLayout)],
		})
	}
	return out
}

// ExportCSV writes rates within [start, end] (inclusive) to w as "Date,TT Buying Rate".
func (s *Store) ExportCSV(w io.Writer, start, end time.Time) (int, error) {
	entries := s.EntriesInRange(start, end)
	if len(entries) == 0 {
		if s == nil || s.Count() == 0 {
			return 0, fmt.Errorf("no SBI TT Buying rates available for %s to %s",
				normalizeDate(start).Format(dateKeyLayout), normalizeDate(end).Format(dateKeyLayout))
		}
		return 0, fmt.Errorf("no SBI TT Buying rates found between %s and %s (available data: %s to %s)",
			normalizeDate(start).Format(dateKeyLayout),
			normalizeDate(end).Format(dateKeyLayout),
			s.MinDate.Format(dateKeyLayout),
			s.MaxDate.Format(dateKeyLayout))
	}

	cw := csv.NewWriter(w)
	if err := cw.Write([]string{"Date", "TT Buying Rate"}); err != nil {
		return 0, fmt.Errorf("write CSV header: %w", err)
	}
	for _, e := range entries {
		row := []string{
			e.Date.Format(dateKeyLayout),
			strconv.FormatFloat(e.Rate, 'f', 4, 64),
		}
		if err := cw.Write(row); err != nil {
			return 0, fmt.Errorf("write CSV row for %s: %w", row[0], err)
		}
	}
	cw.Flush()
	if err := cw.Error(); err != nil {
		return 0, fmt.Errorf("flush CSV: %w", err)
	}
	return len(entries), nil
}

// ExportCSVFile atomically writes rates within [start, end] (inclusive) to path.
// No file is created or overwritten if no entries match the range.
func (s *Store) ExportCSVFile(path string, start, end time.Time) (int, error) {
	var buf bytes.Buffer
	count, err := s.ExportCSV(&buf, start, end)
	if err != nil {
		return 0, err
	}
	if err := writeCacheAtomic(path, buf.Bytes()); err != nil {
		return 0, fmt.Errorf("write rates CSV %q: %w", path, err)
	}
	return count, nil
}

// LoadOrFetch loads rates from an explicit file, a fresh local cache, or downloads from RatesURL.
func LoadOrFetch(opts FetchOptions) (*Store, error) {
	if strings.TrimSpace(opts.RatesFile) != "" {
		return LoadFromFile(opts.RatesFile)
	}

	ratesURL := strings.TrimSpace(opts.RatesURL)
	if ratesURL == "" {
		ratesURL = DefaultRatesURL
	}

	cacheDir := strings.TrimSpace(opts.CacheDir)
	if cacheDir == "" {
		dir, err := DefaultCacheDir()
		if err != nil {
			return nil, err
		}
		cacheDir = dir
	}
	cachePath := filepath.Join(cacheDir, cacheFileNameForURL(ratesURL))

	var cacheExists bool
	var cacheFresh bool
	if info, err := os.Stat(cachePath); err == nil && !info.IsDir() {
		cacheExists = true
		if time.Since(info.ModTime()) < DefaultCacheMaxAge {
			cacheFresh = true
		}
	}

	if cacheExists && cacheFresh && !opts.Refresh {
		return LoadFromFile(cachePath)
	}

	client := opts.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}

	body, fetchErr := fetchURL(client, ratesURL)
	if fetchErr == nil {
		store, parseErr := LoadFromReader(bytes.NewReader(body), ratesURL)
		if parseErr != nil {
			fetchErr = fmt.Errorf("downloaded CSV from %s is invalid: %w", ratesURL, parseErr)
		} else {
			if err := writeCacheAtomic(cachePath, body); err != nil && opts.WarnFunc != nil {
				opts.WarnFunc(fmt.Sprintf("warning: could not write cache file %s: %v", cachePath, err))
			}
			store.Source = fmt.Sprintf("%s (cached at %s)", ratesURL, cachePath)
			return store, nil
		}
	}

	if cacheExists {
		if opts.WarnFunc != nil {
			opts.WarnFunc(fmt.Sprintf("warning: failed to refresh rates (%v); falling back to cached file %s", fetchErr, cachePath))
		}
		return LoadFromFile(cachePath)
	}

	return nil, fmt.Errorf("failed to fetch SBI rates from %s: %w (check network access or supply --rates-file)", ratesURL, fetchErr)
}

func fetchURL(client *http.Client, url string) ([]byte, error) {
	resp, err := client.Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d %s", resp.StatusCode, resp.Status)
	}
	return io.ReadAll(resp.Body)
}

func writeCacheAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmpPath := path + ".tmp"
	if err := os.WriteFile(tmpPath, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmpPath, path)
}

// LoadFromFile loads SBI TT Buying rates from a local CSV file.
func LoadFromFile(path string) (*Store, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open rates file %q: %w", path, err)
	}
	defer f.Close()
	return LoadFromReader(f, path)
}

// LoadFromReader parses SBI TT Buying rates from a CSV reader.
func LoadFromReader(r io.Reader, source string) (*Store, error) {
	cr := csv.NewReader(r)
	cr.FieldsPerRecord = -1
	cr.TrimLeadingSpace = true

	header, err := cr.Read()
	if err != nil {
		return nil, fmt.Errorf("read CSV header from %s: %w", source, err)
	}

	dateIdx := -1
	rateIdx := -1
	ratePriorities := []string{"TT BUY", "TT_BUY", "TT BUYING", "TT BUYING RATE", "TTBR", "RATE"}
	normHeaders := make([]string, len(header))
	for i, h := range header {
		// Strip UTF-8 BOM if present on first header cell.
		clean := strings.TrimPrefix(h, "\ufeff")
		norm := strings.ToUpper(strings.Join(strings.Fields(clean), " "))
		normHeaders[i] = norm
		if dateIdx == -1 && norm == "DATE" {
			dateIdx = i
		}
	}
	for _, candidate := range ratePriorities {
		for i, norm := range normHeaders {
			if norm == candidate {
				rateIdx = i
				break
			}
		}
		if rateIdx != -1 {
			break
		}
	}

	if dateIdx == -1 {
		return nil, fmt.Errorf("CSV %s missing DATE column (found headers: %v)", source, header)
	}
	if rateIdx == -1 {
		return nil, fmt.Errorf("CSV %s missing TT BUY/RATE column (found headers: %v)", source, header)
	}

	rates := make(map[string]float64)
	for {
		rec, err := cr.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("read CSV row from %s: %w", source, err)
		}
		if dateIdx >= len(rec) || rateIdx >= len(rec) {
			continue
		}
		d, err := parseRateDate(rec[dateIdx])
		if err != nil {
			continue
		}
		rawRate := strings.TrimSpace(strings.ReplaceAll(rec[rateIdx], ",", ""))
		if rawRate == "" {
			continue
		}
		val, err := strconv.ParseFloat(rawRate, 64)
		if err != nil || val <= 0 {
			continue
		}
		rates[d.Format(dateKeyLayout)] = val
	}

	if len(rates) == 0 {
		return nil, fmt.Errorf("no valid positive TT BUY rates found in %s", source)
	}

	dates := make([]time.Time, 0, len(rates))
	for k := range rates {
		d, _ := time.Parse(dateKeyLayout, k)
		dates = append(dates, d.UTC())
	}
	sort.Slice(dates, func(i, j int) bool {
		return dates[i].Before(dates[j])
	})

	return &Store{
		rates:   rates,
		dates:   dates,
		Source:  source,
		MinDate: dates[0],
		MaxDate: dates[len(dates)-1],
	}, nil
}

var rateDateLayouts = []string{
	"2006-01-02 15:04",
	"2006-01-02 15:04:05",
	"2006-01-02",
	"02-01-2006",
	"02/01/2006",
	"02-Jan-2006",
}

func parseRateDate(raw string) (time.Time, error) {
	s := strings.TrimSpace(raw)
	for _, layout := range rateDateLayouts {
		if t, err := time.Parse(layout, s); err == nil {
			return normalizeDate(t), nil
		}
	}
	return time.Time{}, fmt.Errorf("unrecognized date %q", raw)
}

func normalizeDate(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

// Lookup finds the SBI TT Buying rate for txDate using the requested lookup mode.
// If no rate exists on the target date (weekend/holiday), it walks backward up to MaxFallbackDays.
func (s *Store) Lookup(txDate time.Time, mode LookupMode) (RateResult, error) {
	if s == nil || len(s.rates) == 0 {
		return RateResult{}, errors.New("rate store is empty")
	}

	req := normalizeDate(txDate)
	target := req
	if mode == ModeRule115 {
		// Day 0 of current month is the last day of the immediately preceding month.
		target = time.Date(req.Year(), req.Month(), 0, 0, 0, 0, 0, time.UTC)
	}

	if target.Before(s.MinDate) {
		return RateResult{}, fmt.Errorf(
			"target rate date %s (for transaction %s) is earlier than available SBI rate data (%s to %s)",
			target.Format(dateKeyLayout),
			req.Format(dateKeyLayout),
			s.MinDate.Format(dateKeyLayout),
			s.MaxDate.Format(dateKeyLayout),
		)
	}

	for back := 0; back <= MaxFallbackDays; back++ {
		candidate := target.AddDate(0, 0, -back)
		if rate, ok := s.rates[candidate.Format(dateKeyLayout)]; ok {
			return RateResult{
				RequestedDate: req,
				TargetDate:    target,
				EffectiveDate: candidate,
				Rate:          rate,
				FallbackDays:  back,
			}, nil
		}
	}

	return RateResult{}, fmt.Errorf(
		"no SBI TT Buying rate found for %s (transaction %s) within %d preceding days (available data: %s to %s)",
		target.Format(dateKeyLayout),
		req.Format(dateKeyLayout),
		MaxFallbackDays,
		s.MinDate.Format(dateKeyLayout),
		s.MaxDate.Format(dateKeyLayout),
	)
}
