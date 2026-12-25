package brokers

import (
	"encoding/csv"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/anandf/incometax-tool/internal/model"
	"github.com/xuri/excelize/v2"
)

// Table represents raw rows extracted from a CSV file or a single worksheet in an Excel workbook.
type Table struct {
	FileName  string
	SheetName string
	RawRows   [][]string
}

// Broker defines the pluggable contract for importing a broker's CSV/XLSX export.
type Broker interface {
	// Name returns the canonical CLI identifier (e.g. "morgan-stanley", "fidelity").
	Name() string
	// DisplayName returns a human-readable description shown in `incometax-tool brokers`.
	DisplayName() string
	// Aliases returns alternate accepted CLI names (e.g. "ms", "shareworks").
	Aliases() []string
	// Detect returns a confidence score (0 = no match; higher = stronger match) for the given tables.
	Detect(tables []Table) int
	// Parse extracts canonical Transactions, Dividends, and Holdings from the broker's tables.
	Parse(tables []Table) (*model.ImportResult, error)
}

var (
	regMu    sync.RWMutex
	registry = make(map[string]Broker)
)

// Register adds a broker adapter to the global registry. Intended to be called from init().
func Register(b Broker) {
	regMu.Lock()
	defer regMu.Unlock()
	registry[strings.ToLower(b.Name())] = b
}

// List returns all registered brokers sorted by canonical Name.
func List() []Broker {
	regMu.RLock()
	defer regMu.RUnlock()
	out := make([]Broker, 0, len(registry))
	for _, b := range registry {
		out = append(out, b)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Name() < out[j].Name()
	})
	return out
}

// Get looks up a broker adapter by canonical name or alias (case-insensitive).
func Get(name string) (Broker, error) {
	want := strings.ToLower(strings.TrimSpace(name))
	regMu.RLock()
	defer regMu.RUnlock()
	if b, ok := registry[want]; ok {
		return b, nil
	}
	for _, b := range registry {
		for _, alias := range b.Aliases() {
			if strings.ToLower(alias) == want {
				return b, nil
			}
		}
	}
	var names []string
	for k := range registry {
		names = append(names, k)
	}
	sort.Strings(names)
	return nil, fmt.Errorf("unknown broker %q (available: %s)", name, strings.Join(names, ", "))
}

// Detect picks the highest-scoring broker adapter for the provided tables.
func Detect(tables []Table) (Broker, error) {
	regMu.RLock()
	defer regMu.RUnlock()
	var best Broker
	bestScore := 0
	for _, b := range registry {
		score := b.Detect(tables)
		if score > bestScore {
			bestScore = score
			best = b
		}
	}
	if best == nil {
		return nil, fmt.Errorf("could not auto-detect broker format; specify --broker")
	}
	return best, nil
}

// LoadTables loads raw rows from a CSV or Excel (.xlsx/.xlsm) file.
func LoadTables(path string) ([]Table, error) {
	ext := strings.ToLower(filepath.Ext(path))
	base := filepath.Base(path)

	switch ext {
	case ".csv":
		f, err := os.Open(path)
		if err != nil {
			return nil, fmt.Errorf("open CSV %q: %w", path, err)
		}
		defer f.Close()

		cr := csv.NewReader(f)
		cr.FieldsPerRecord = -1
		cr.LazyQuotes = true
		cr.TrimLeadingSpace = true

		rows, err := cr.ReadAll()
		if err != nil {
			return nil, fmt.Errorf("read CSV %q: %w", path, err)
		}
		if len(rows) > 0 && len(rows[0]) > 0 {
			rows[0][0] = strings.TrimPrefix(rows[0][0], "\ufeff")
		}
		return []Table{{FileName: base, SheetName: base, RawRows: rows}}, nil

	case ".xlsx", ".xlsm":
		f, err := excelize.OpenFile(path)
		if err != nil {
			return nil, fmt.Errorf("open Excel %q: %w", path, err)
		}
		defer func() { _ = f.Close() }()

		var tables []Table
		for _, sheet := range f.GetSheetList() {
			rows, err := f.GetRows(sheet)
			if err != nil {
				return nil, fmt.Errorf("read sheet %q in %q: %w", sheet, path, err)
			}
			if len(rows) == 0 {
				continue
			}
			tables = append(tables, Table{FileName: base, SheetName: sheet, RawRows: rows})
		}
		if len(tables) == 0 {
			return nil, fmt.Errorf("workbook %q has no non-empty sheets", path)
		}
		return tables, nil

	case ".xls":
		return nil, fmt.Errorf("legacy .xls file %q is not supported directly; open it in Excel/LibreOffice and save as .xlsx or .csv", path)

	default:
		return nil, fmt.Errorf("unsupported broker export file extension %q (expected .csv, .xlsx, or .xlsm)", ext)
	}
}

// ImportFiles loads, detects/selects the broker, parses, merges, and chronologically sorts records across files.
func ImportFiles(paths []string, brokerName string) (*model.ImportResult, error) {
	if len(paths) == 0 {
		return nil, fmt.Errorf("at least one input file is required")
	}

	merged := &model.ImportResult{}
	var usedBrokers []string
	seenBroker := make(map[string]bool)

	explicit := strings.TrimSpace(brokerName)
	useAuto := explicit == "" || strings.EqualFold(explicit, "auto")

	var fixedBroker Broker
	if !useAuto {
		var err error
		fixedBroker, err = Get(explicit)
		if err != nil {
			return nil, err
		}
	}

	for _, p := range paths {
		tables, err := LoadTables(p)
		if err != nil {
			return nil, err
		}
		b := fixedBroker
		if useAuto {
			b, err = Detect(tables)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", p, err)
			}
		}
		res, err := b.Parse(tables)
		if err != nil {
			return nil, fmt.Errorf("%s (%s): %w", p, b.Name(), err)
		}
		if !seenBroker[b.Name()] {
			seenBroker[b.Name()] = true
			usedBrokers = append(usedBrokers, b.Name())
		}
		merged.Transactions = append(merged.Transactions, res.Transactions...)
		merged.Dividends = append(merged.Dividends, res.Dividends...)
		merged.Holdings = append(merged.Holdings, res.Holdings...)
		merged.SkippedRows += res.SkippedRows
		merged.Warnings = append(merged.Warnings, res.Warnings...)
	}

	sort.Strings(usedBrokers)
	merged.Broker = strings.Join(usedBrokers, ", ")

	sort.SliceStable(merged.Transactions, func(i, j int) bool {
		return merged.Transactions[i].Date.Before(merged.Transactions[j].Date)
	})
	sort.SliceStable(merged.Dividends, func(i, j int) bool {
		return merged.Dividends[i].Date.Before(merged.Dividends[j].Date)
	})

	return merged, nil
}

// NormalizeCol lowercases, trims, and collapses internal whitespace for resilient column matching.
func NormalizeCol(s string) string {
	clean := strings.TrimPrefix(s, "\ufeff")
	return strings.ToLower(strings.Join(strings.Fields(clean), " "))
}

// FindHeaderRow scans the first maxHeaderScan rows and returns the first row matching predicate.
func FindHeaderRow(rawRows [][]string, match func(colMap map[string]int) bool) (int, map[string]int, bool) {
	limit := len(rawRows)
	if limit > 30 {
		limit = 30
	}
	for i := 0; i < limit; i++ {
		colMap := make(map[string]int, len(rawRows[i]))
		for j, cell := range rawRows[i] {
			norm := NormalizeCol(cell)
			if norm != "" {
				if _, exists := colMap[norm]; !exists {
					colMap[norm] = j
				}
			}
		}
		if len(colMap) == 0 {
			continue
		}
		if match(colMap) {
			return i, colMap, true
		}
	}
	return -1, nil, false
}

// FirstCol returns the column index of the first matching alias in colMap, or -1 if none match.
func FirstCol(colMap map[string]int, aliases ...string) int {
	for _, a := range aliases {
		if idx, ok := colMap[NormalizeCol(a)]; ok {
			return idx
		}
	}
	return -1
}

func getCell(row []string, idx int) string {
	if idx < 0 || idx >= len(row) {
		return ""
	}
	return strings.TrimSpace(row[idx])
}

func isEmptyRow(row []string) bool {
	for _, c := range row {
		if strings.TrimSpace(c) != "" {
			return false
		}
	}
	return true
}

func preambleContains(rawRows [][]string, maxRows int, needles ...string) bool {
	limit := len(rawRows)
	if limit > maxRows {
		limit = maxRows
	}
	for i := 0; i < limit; i++ {
		line := strings.ToLower(strings.Join(rawRows[i], " "))
		for _, n := range needles {
			if strings.Contains(line, n) {
				return true
			}
		}
	}
	return false
}

func footerContains(rawRows [][]string, tailRows int, needles ...string) bool {
	start := len(rawRows) - tailRows
	if start < 0 {
		start = 0
	}
	for i := start; i < len(rawRows); i++ {
		line := strings.ToLower(strings.Join(rawRows[i], " "))
		for _, n := range needles {
			if strings.Contains(line, n) {
				return true
			}
		}
	}
	return false
}

var usDateLayouts = []string{
	"2006-01-02",
	"2006/01/02",
	"2006-01-02 15:04:05",
	"2006-01-02 15:04",
	"02-Jan-2006",
	"2-Jan-2006",
	"Jan-02-2006",
	"Jan-2-2006",
	"Jan 2, 2006",
	"Jan 02, 2006",
	"January 2, 2006",
	"01/02/2006",
	"1/2/2006",
	"01-02-2006",
	"1-2-2006",
	"01/02/06",
	"02/01/2006",
}

// ParseUSDate parses dates from US broker exports into UTC midnight time.Time.
func ParseUSDate(raw string) (time.Time, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Time{}, fmt.Errorf("empty date")
	}
	for _, layout := range usDateLayouts {
		if t, err := time.Parse(layout, s); err == nil {
			return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC), nil
		}
	}
	return time.Time{}, fmt.Errorf("unrecognized date %q", raw)
}

// ParseMoney parses currency/numeric strings from broker exports (handling $, commas, USD, accounting parens, --, N/A).
func ParseMoney(raw string) (float64, bool, error) {
	s := strings.TrimSpace(raw)
	if s == "" || s == "-" || s == "--" || strings.EqualFold(s, "n/a") {
		return 0, false, nil
	}
	neg := false
	if strings.HasPrefix(s, "(") && strings.HasSuffix(s, ")") {
		neg = true
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	if strings.HasSuffix(s, "-") {
		neg = true
		s = strings.TrimSpace(strings.TrimSuffix(s, "-"))
	}
	s = strings.ReplaceAll(s, ",", "")
	s = strings.ReplaceAll(s, "$", "")
	s = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(strings.ToUpper(s), "USD"), "USD"))
	if s == "" || s == "-" || s == "--" {
		return 0, false, nil
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, false, fmt.Errorf("invalid amount %q: %w", raw, err)
	}
	if neg {
		v = -v
	}
	return v, true, nil
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}

type pendingTax struct {
	date   time.Time
	symbol string
	amount float64
	notes  string
	source string
}

// pairDividendTaxes attaches standalone withholding tax entries to matching dividends
// (same uppercase symbol, exact date preferred, else closest within ±3 calendar days).
func pairDividendTaxes(divs []model.Dividend, taxes []pendingTax) []string {
	var warnings []string
	for _, tx := range taxes {
		bestIdx := -1
		bestDiff := 4 * 24 * time.Hour
		sym := strings.ToUpper(strings.TrimSpace(tx.symbol))
		for i := range divs {
			if sym != "" && !strings.EqualFold(strings.TrimSpace(divs[i].Symbol), sym) {
				continue
			}
			diff := divs[i].Date.Sub(tx.date)
			if diff < 0 {
				diff = -diff
			}
			if diff <= 3*24*time.Hour && diff < bestDiff {
				bestDiff = diff
				bestIdx = i
			}
		}
		if bestIdx == -1 {
			warnings = append(warnings, fmt.Sprintf("unmatched withholding tax of $%.2f for %s on %s (%s)", tx.amount, tx.symbol, tx.date.Format("2006-01-02"), tx.source))
			continue
		}
		divs[bestIdx].TaxWithheldUSD = round2(divs[bestIdx].TaxWithheldUSD + tx.amount)
		divs[bestIdx].NetDividendUSD = round2(divs[bestIdx].GrossDividendUSD - divs[bestIdx].TaxWithheldUSD)
		if tx.notes != "" {
			if divs[bestIdx].Notes != "" {
				divs[bestIdx].Notes += "; " + tx.notes
			} else {
				divs[bestIdx].Notes = tx.notes
			}
		}
	}
	return warnings
}
