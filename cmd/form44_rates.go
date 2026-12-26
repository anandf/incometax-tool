package cmd

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	defaultSBITTBRURLTemplate = "https://raw.githubusercontent.com/sahilgupta/sbi-fx-ratekeeper/main/csv_files/SBI_REFERENCE_RATES_%s.csv"
	maxTTBRFetchBytes         = 50 << 20 // 50 MB
	maxTTBRFallbackDays       = 15
)

// TTBREntry represents a single published SBI Telegraphic Transfer Buying Rate.
type TTBREntry struct {
	Date      time.Time
	Rate      float64
	SourcePDF string
}

// TTBRLookup captures the resolved SBI TTBR for a specific transaction date and currency.
type TTBRLookup struct {
	Currency      string
	TargetDate    time.Time
	EffectiveDate time.Time
	Rate          float64
	SourcePDF     string
}

// TTBRStore holds sorted, date-deduplicated SBI TTBR entries keyed by uppercase ISO currency code.
type TTBRStore struct {
	rates map[string][]TTBREntry
}

// NewTTBRStore creates an empty TTBR rate store.
func NewTTBRStore() *TTBRStore {
	return &TTBRStore{
		rates: make(map[string][]TTBREntry),
	}
}

var ttbrDateLayouts = []string{
	"2006-01-02 15:04:05",
	"2006-01-02 15:04",
	"2006-01-02",
	"02-01-2006",
	"2-1-2006",
	"02/01/2006",
	"2/1/2006",
	"02-Jan-2006",
	"2-Jan-2006",
	"02 Jan 2006",
	"2 Jan 2006",
}

var ttbrFilenameCurrencyRe = regexp.MustCompile(`(?i)(?:^|[_-])([a-z]{3})(?:\.csv$|$)`)

func parseTTBRDate(raw string) (time.Time, bool) {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "'")
	s = strings.Join(strings.Fields(s), " ")
	if s == "" {
		return time.Time{}, false
	}
	for _, layout := range ttbrDateLayouts {
		if t, err := time.Parse(layout, s); err == nil {
			return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC), true
		}
	}
	return time.Time{}, false
}

func inferCurrencyFromFilename(path string) string {
	base := filepath.Base(path)
	upper := strings.ToUpper(base)
	// Handle SBI_REFERENCE_RATES_USD.csv directly.
	if strings.Contains(upper, "SBI_REFERENCE_RATES_") {
		rest := strings.TrimPrefix(upper[strings.Index(upper, "SBI_REFERENCE_RATES_"):], "SBI_REFERENCE_RATES_")
		rest = strings.TrimSuffix(rest, filepath.Ext(rest))
		if len(rest) == 3 {
			return rest
		}
	}
	matches := ttbrFilenameCurrencyRe.FindStringSubmatch(base)
	if len(matches) == 2 {
		candidate := strings.ToUpper(matches[1])
		switch candidate {
		case "USD", "EUR", "GBP", "CAD", "AUD", "SGD", "JPY", "CHF", "HKD", "NZD", "AED", "SEK", "NOK", "DKK":
			return candidate
		}
	}
	return ""
}

// LoadCSV reads SBI TTBR data from a CSV file into the store.
// Supports both sahilgupta/sbi-fx-ratekeeper format (DATE, PDF FILE, TT BUY, ...)
// and simple formats (date[, currency], tt_buy / tt buy / ttbr / rate).
func (s *TTBRStore) LoadCSV(path, defaultCurrency string) (int, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, fmt.Errorf("read TTBR CSV '%s': %w", path, err)
	}
	ccy := strings.ToUpper(strings.TrimSpace(defaultCurrency))
	if ccy == "" {
		ccy = inferCurrencyFromFilename(path)
	}
	if ccy == "" {
		ccy = "USD"
	}
	count, err := s.loadReader(bytes.NewReader(data), ccy)
	if err != nil {
		return 0, fmt.Errorf("parse TTBR CSV '%s': %w", path, err)
	}
	return count, nil
}

func (s *TTBRStore) loadReader(r io.Reader, defaultCurrency string) (int, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return 0, err
	}
	data = bytes.TrimPrefix(data, []byte("\xEF\xBB\xBF"))

	cr := csv.NewReader(bytes.NewReader(data))
	cr.FieldsPerRecord = -1
	cr.LazyQuotes = true

	records, err := cr.ReadAll()
	if err != nil {
		return 0, err
	}
	if len(records) < 2 {
		return 0, fmt.Errorf("TTBR CSV has no data rows")
	}

	header := records[0]
	dateCol := -1
	rateCol := -1
	ccyCol := -1
	pdfCol := -1

	for i, h := range header {
		norm := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(h, "\uFEFF")))
		switch norm {
		case "date", "rate date", "as of date":
			if dateCol == -1 {
				dateCol = i
			}
		case "tt buy", "tt_buy", "ttbuy", "ttbr", "tt buying rate", "rate":
			if rateCol == -1 {
				rateCol = i
			}
		case "currency", "ccy":
			if ccyCol == -1 {
				ccyCol = i
			}
		case "pdf file", "pdf_file", "pdf", "source", "source pdf":
			if pdfCol == -1 {
				pdfCol = i
			}
		}
	}
	if dateCol == -1 || rateCol == -1 {
		return 0, fmt.Errorf("could not detect required Date and TT BUY columns in header %v", header)
	}

	defCCY := strings.ToUpper(strings.TrimSpace(defaultCurrency))
	if defCCY == "" {
		defCCY = "USD"
	}

	loaded := 0
	touched := make(map[string]bool)

	for i := 1; i < len(records); i++ {
		row := records[i]
		dt, ok := parseTTBRDate(getCell(row, dateCol))
		if !ok {
			continue
		}
		rateStr := strings.TrimSpace(getCell(row, rateCol))
		rateStr = strings.ReplaceAll(rateStr, ",", "")
		rate, err := strconv.ParseFloat(rateStr, 64)
		if err != nil || rate <= 0 {
			continue
		}
		ccy := defCCY
		if ccyCol >= 0 {
			if c := strings.ToUpper(strings.TrimSpace(getCell(row, ccyCol))); c != "" {
				ccy = c
			}
		}
		pdfRef := ""
		if pdfCol >= 0 {
			pdfRef = getCell(row, pdfCol)
		}
		s.rates[ccy] = append(s.rates[ccy], TTBREntry{
			Date:      dt,
			Rate:      rate,
			SourcePDF: pdfRef,
		})
		touched[ccy] = true
		loaded++
	}

	// Sort ascending and deduplicate by YYYY-MM-DD (keeping the latest entry for that day).
	for ccy := range touched {
		entries := s.rates[ccy]
		sort.SliceStable(entries, func(i, j int) bool {
			return entries[i].Date.Before(entries[j].Date)
		})
		deduped := make([]TTBREntry, 0, len(entries))
		for _, e := range entries {
			if len(deduped) > 0 && deduped[len(deduped)-1].Date.Equal(e.Date) {
				deduped[len(deduped)-1] = e
			} else {
				deduped = append(deduped, e)
			}
		}
		s.rates[ccy] = deduped
	}

	return loaded, nil
}

// PrecedingMonthEnd returns the last calendar day of the month immediately preceding txnDate (UTC midnight).
// Under Rule 76(7)(b), foreign tax paid/deducted in a month is converted using the SBI TTBR
// published on the last day of the immediately preceding month.
func PrecedingMonthEnd(txnDate time.Time) time.Time {
	return time.Date(txnDate.Year(), txnDate.Month(), 0, 0, 0, 0, 0, time.UTC)
}

// LookupPrecedingMonthEnd resolves the SBI TTBR for currency on the last day of the month
// immediately preceding txnDate, falling back to the nearest prior published business day
// (up to 15 days earlier) when month-end falls on a weekend or bank holiday.
func (s *TTBRStore) LookupPrecedingMonthEnd(currency string, txnDate time.Time) (TTBRLookup, error) {
	ccy := strings.ToUpper(strings.TrimSpace(currency))
	if ccy == "" {
		ccy = "USD"
	}
	target := PrecedingMonthEnd(txnDate)
	if ccy == "INR" {
		return TTBRLookup{
			Currency:      "INR",
			TargetDate:    target,
			EffectiveDate: target,
			Rate:          1.0,
		}, nil
	}

	if s == nil {
		return TTBRLookup{}, fmt.Errorf("no SBI TTBR rate table loaded for currency %s (needed for %s)", ccy, target.Format("2006-01-02"))
	}
	entries := s.rates[ccy]
	if len(entries) == 0 {
		return TTBRLookup{}, fmt.Errorf("no SBI TTBR rates available for currency %s (needed for %s)", ccy, target.Format("2006-01-02"))
	}

	// Binary search for the first entry with Date > target, then step back by 1.
	idx := sort.Search(len(entries), func(i int) bool {
		return entries[i].Date.After(target)
	}) - 1

	firstDate := entries[0].Date.Format("2006-01-02")
	lastDate := entries[len(entries)-1].Date.Format("2006-01-02")
	if idx < 0 {
		return TTBRLookup{}, fmt.Errorf("no SBI TTBR rate for %s on or before %s (available range: %s to %s)",
			ccy, target.Format("2006-01-02"), firstDate, lastDate)
	}
	entry := entries[idx]
	if target.Sub(entry.Date) > maxTTBRFallbackDays*24*time.Hour {
		return TTBRLookup{}, fmt.Errorf("nearest SBI TTBR rate for %s before %s is %s (>%d days stale; available range: %s to %s)",
			ccy, target.Format("2006-01-02"), entry.Date.Format("2006-01-02"), maxTTBRFallbackDays, firstDate, lastDate)
	}
	return TTBRLookup{
		Currency:      ccy,
		TargetDate:    target,
		EffectiveDate: entry.Date,
		Rate:          entry.Rate,
		SourcePDF:     entry.SourcePDF,
	}, nil
}

// fetchSBIHistoricalEntries downloads and validates an SBI TTBR CSV for currency, returning
// both the raw response bytes and the sorted, date-deduplicated entries.
func fetchSBIHistoricalEntries(urlTemplate, currency string, client *http.Client) ([]byte, []TTBREntry, error) {
	ccy := strings.ToUpper(strings.TrimSpace(currency))
	if ccy == "" {
		ccy = "USD"
	}
	tmpl := strings.TrimSpace(urlTemplate)
	if tmpl == "" {
		tmpl = defaultSBITTBRURLTemplate
	}
	targetURL := tmpl
	if strings.Contains(tmpl, "%s") {
		targetURL = fmt.Sprintf(tmpl, ccy)
	}

	httpClient := client
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 30 * time.Second}
	}

	resp, err := httpClient.Get(targetURL)
	if err != nil {
		return nil, nil, fmt.Errorf("fetch SBI TTBR rates from '%s': %w", targetURL, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, nil, fmt.Errorf("fetch SBI TTBR rates from '%s': unexpected HTTP %s", targetURL, resp.Status)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxTTBRFetchBytes))
	if err != nil {
		return nil, nil, fmt.Errorf("read SBI TTBR response from '%s': %w", targetURL, err)
	}

	tmpStore := NewTTBRStore()
	count, err := tmpStore.loadReader(bytes.NewReader(body), ccy)
	if err != nil {
		return nil, nil, fmt.Errorf("invalid SBI TTBR CSV from '%s': %w", targetURL, err)
	}
	if count == 0 {
		return nil, nil, fmt.Errorf("SBI TTBR CSV from '%s' contained no valid positive TT BUY entries", targetURL)
	}
	return body, tmpStore.rates[ccy], nil
}

// FetchSBIHistoricalRates downloads an SBI TTBR CSV from urlTemplate (formatting %s with uppercase currency
// when present), validates that it contains parseable positive TT BUY rates, and writes it atomically to destPath.
func FetchSBIHistoricalRates(urlTemplate, currency, destPath string, client *http.Client) (int, error) {
	body, entries, err := fetchSBIHistoricalEntries(urlTemplate, currency, client)
	if err != nil {
		return 0, err
	}

	dir := filepath.Dir(destPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return 0, fmt.Errorf("create output directory '%s': %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, ".incometax-rates-*.csv")
	if err != nil {
		return 0, fmt.Errorf("create temp rates file: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()

	if _, err := tmp.Write(body); err != nil {
		_ = tmp.Close()
		return 0, fmt.Errorf("write temp rates file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return 0, fmt.Errorf("close temp rates file: %w", err)
	}
	if err := os.Rename(tmpName, destPath); err != nil {
		return 0, fmt.Errorf("replace rates file '%s': %w", destPath, err)
	}
	cleanup = false
	return len(entries), nil
}
