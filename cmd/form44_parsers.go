package cmd

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/xuri/excelize/v2"
)

const (
	HeadOtherSources   = "Income from Other Sources"
	HeadCapitalGainsST = "Capital Gains - Short Term"
	HeadCapitalGainsLT = "Capital Gains - Long Term"
	HeadSalaries       = "Salaries"
	HeadHouseProperty  = "Income from House Property"
	HeadBusiness       = "Profits and Gains of Business or Profession"
)

// ForeignIncomeEvent is a normalized Part B foreign income/tax event.
type ForeignIncomeEvent struct {
	Date          time.Time `json:"date"`
	Country       string    `json:"country"`
	CountryCode   string    `json:"country_code"`
	Currency      string    `json:"currency"`
	HeadOfIncome  string    `json:"head_of_income"`
	IncomeNature  string    `json:"income_nature"`
	Symbol        string    `json:"symbol,omitempty"`
	GrossIncomeFC float64   `json:"gross_income_fc"`
	TaxWithheldFC float64   `json:"tax_withheld_fc"`
	DTAAArticle   string    `json:"dtaa_article,omitempty"`
	DTAARate      float64   `json:"dtaa_rate,omitempty"`
	ReliefSection string    `json:"relief_section"`
	SourceRef     string    `json:"source_ref,omitempty"`
}

// ForeignTaxRefundEvent is a normalized Part C (Rule 76(14)) foreign tax refund disclosure.
type ForeignTaxRefundEvent struct {
	RefundDate            time.Time `json:"refund_date"`
	Country               string    `json:"country"`
	CountryCode           string    `json:"country_code"`
	Currency              string    `json:"currency"`
	OriginalTaxYear       string    `json:"original_tax_year"`
	Reason                string    `json:"reason"`
	RefundAmountFC        float64   `json:"refund_amount_fc"`
	FTCPortionFC          float64   `json:"ftc_portion_fc"`
	OriginalFTCClaimedINR float64   `json:"original_ftc_claimed_inr,omitempty"`
	SourceRef             string    `json:"source_ref,omitempty"`
}

// ParseResult holds parsed income events, optional refund events, and non-fatal warnings.
type ParseResult struct {
	Income   []ForeignIncomeEvent
	Refunds  []ForeignTaxRefundEvent
	Warnings []string
}

// parseForeignAmount parses monetary strings with common FX symbols ($, US$, USD, EUR, GBP, €, £, ₹),
// commas, whitespace, leading +/- signs, and accounting parentheses like ($25.00) -> -25.00.
func parseForeignAmount(raw string) (float64, bool) {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "'")
	s = strings.TrimSpace(s)
	if s == "" || s == "-" || s == "--" || strings.EqualFold(s, "N/A") {
		return 0, false
	}

	negative := false
	if strings.HasPrefix(s, "(") && strings.HasSuffix(s, ")") {
		negative = true
		s = strings.TrimSpace(s[1 : len(s)-1])
	}

	// Strip leading sign before currency prefix.
	if strings.HasPrefix(s, "-") {
		negative = !negative
		s = strings.TrimSpace(s[1:])
	} else if strings.HasPrefix(s, "+") {
		s = strings.TrimSpace(s[1:])
	}

	// Strip common currency prefixes.
	upper := strings.ToUpper(s)
	for _, prefix := range []string{"US$", "CA$", "AU$", "SG$", "HK$", "NZ$", "USD", "EUR", "GBP", "CAD", "AUD", "SGD", "JPY", "CHF", "INR", "$", "€", "£", "¥", "₹"} {
		if strings.HasPrefix(upper, prefix) {
			s = strings.TrimSpace(s[len(prefix):])
			break
		}
	}

	// Strip trailing currency code if present.
	upper = strings.ToUpper(s)
	for _, suffix := range []string{"USD", "EUR", "GBP", "CAD", "AUD", "SGD", "JPY", "CHF", "INR"} {
		if strings.HasSuffix(upper, " "+suffix) {
			s = strings.TrimSpace(s[:len(s)-len(suffix)-1])
			break
		}
	}

	// Strip sign after currency symbol (e.g., "$-25.00").
	if strings.HasPrefix(s, "-") {
		negative = !negative
		s = strings.TrimSpace(s[1:])
	} else if strings.HasPrefix(s, "+") {
		s = strings.TrimSpace(s[1:])
	}

	s = strings.ReplaceAll(s, ",", "")
	s = strings.TrimSuffix(s, "%")
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false
	}
	val, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(val) || math.IsInf(val, 0) {
		return 0, false
	}
	if negative {
		val = -val
	}
	return val, true
}

var (
	form44ISODateLayouts = []string{
		"2006-01-02 15:04:05",
		"2006-01-02 15:04",
		"2006-01-02",
		"2006/01/02",
	}
	form44NamedDateLayouts = []string{
		"02-Jan-2006",
		"2-Jan-2006",
		"02-January-2006",
		"2-January-2006",
		"2 Jan 2006",
		"2 January 2006",
		"Jan 2, 2006",
		"Jan 02, 2006",
		"January 2, 2006",
		"Jan 2 2006",
		"Jan 02 2006",
		"2-Jan-06",
		"Jan 2, 06",
		"02-Jan-06",
	}
	form44USNumericLayouts = []string{
		"1/2/2006",
		"1-2-2006",
		"1/2/06",
		"1-2-06",
	}
	form44DMYNumericLayouts = []string{
		"2/1/2006",
		"2-1-2006",
		"2/1/06",
		"2-1-06",
	}
)

// parseForm44Date parses ISO, named-month, or numeric dates into UTC midnight.
// When usMonthFirst is true, ambiguous slash/dash dates prefer MM/DD/YYYY over DD/MM/YYYY.
func parseForm44Date(raw string, usMonthFirst bool) (time.Time, bool) {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "'")
	// Strip trailing " as of ..." notes seen in Schwab exports (e.g. "06/15/2026 as of 06/14/2026").
	if idx := strings.Index(strings.ToLower(s), " as of "); idx > 0 {
		s = strings.TrimSpace(s[:idx])
	}
	s = strings.Join(strings.Fields(s), " ")
	if s == "" {
		return time.Time{}, false
	}

	tryLayouts := func(layouts []string) (time.Time, bool) {
		for _, layout := range layouts {
			if t, err := time.Parse(layout, s); err == nil {
				return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC), true
			}
		}
		return time.Time{}, false
	}

	if t, ok := tryLayouts(form44ISODateLayouts); ok {
		return t, true
	}
	if t, ok := tryLayouts(form44NamedDateLayouts); ok {
		return t, true
	}
	if usMonthFirst {
		if t, ok := tryLayouts(form44USNumericLayouts); ok {
			return t, true
		}
		return tryLayouts(form44DMYNumericLayouts)
	}
	if t, ok := tryLayouts(form44DMYNumericLayouts); ok {
		return t, true
	}
	return tryLayouts(form44USNumericLayouts)
}

func normalizeCountry(raw string) (name, code string) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "United States of America (US)", "US"
	}
	switch strings.ToUpper(trimmed) {
	case "US", "USA", "UNITED STATES", "UNITED STATES OF AMERICA", "UNITED STATES OF AMERICA (US)":
		return "United States of America (US)", "US"
	case "UK", "GB", "GBR", "UNITED KINGDOM", "GREAT BRITAIN", "UNITED KINGDOM (GB)":
		return "United Kingdom (GB)", "GB"
	case "SG", "SGP", "SINGAPORE", "SINGAPORE (SG)":
		return "Singapore (SG)", "SG"
	case "DE", "DEU", "GERMANY", "GERMANY (DE)":
		return "Germany (DE)", "DE"
	case "IE", "IRL", "IRELAND", "IRELAND (IE)":
		return "Ireland (IE)", "IE"
	case "CA", "CAN", "CANADA", "CANADA (CA)":
		return "Canada (CA)", "CA"
	case "AU", "AUS", "AUSTRALIA", "AUSTRALIA (AU)":
		return "Australia (AU)", "AU"
	case "JP", "JPN", "JAPAN", "JAPAN (JP)":
		return "Japan (JP)", "JP"
	case "CH", "CHE", "SWITZERLAND", "SWITZERLAND (CH)":
		return "Switzerland (CH)", "CH"
	case "NL", "NLD", "NETHERLANDS", "NETHERLANDS (NL)":
		return "Netherlands (NL)", "NL"
	case "FR", "FRA", "FRANCE", "FRANCE (FR)":
		return "France (FR)", "FR"
	case "IN", "IND", "INDIA", "INDIA (IN)":
		return "India (IN)", "IN"
	}
	return trimmed, ""
}

func normalizeHeadOfIncome(raw string) string {
	l := strings.ToLower(strings.TrimSpace(raw))
	switch {
	case l == "":
		return HeadOtherSources
	case strings.Contains(l, "ltcg") || (strings.Contains(l, "long") && strings.Contains(l, "gain")):
		return HeadCapitalGainsLT
	case strings.Contains(l, "stcg") || (strings.Contains(l, "short") && strings.Contains(l, "gain")):
		return HeadCapitalGainsST
	case strings.Contains(l, "capital gain"):
		return HeadCapitalGainsST
	case strings.Contains(l, "salar") || strings.Contains(l, "rsu vest") || strings.Contains(l, "perquisite"):
		return HeadSalaries
	case strings.Contains(l, "house property") || strings.Contains(l, "rent"):
		return HeadHouseProperty
	case strings.Contains(l, "business") || strings.Contains(l, "profession"):
		return HeadBusiness
	case strings.Contains(l, "other") || strings.Contains(l, "dividend") || strings.Contains(l, "interest"):
		return HeadOtherSources
	default:
		return strings.TrimSpace(raw)
	}
}

func applyDefaultDTAA(ev *ForeignIncomeEvent) {
	if strings.TrimSpace(ev.DTAAArticle) == "" && ev.CountryCode == "US" {
		natureLower := strings.ToLower(ev.IncomeNature)
		switch {
		case strings.Contains(natureLower, "dividend"):
			ev.DTAAArticle = "Article 10(2)(b)"
			if ev.DTAARate == 0 {
				ev.DTAARate = 25.0
			}
		case strings.Contains(natureLower, "interest"):
			ev.DTAAArticle = "Article 11(2)(b)"
			if ev.DTAARate == 0 {
				ev.DTAARate = 15.0
			}
		case ev.HeadOfIncome == HeadSalaries:
			ev.DTAAArticle = "Article 16"
		case ev.HeadOfIncome == HeadCapitalGainsST || ev.HeadOfIncome == HeadCapitalGainsLT:
			ev.DTAAArticle = "Article 13"
		}
	}
	if strings.TrimSpace(ev.DTAAArticle) != "" {
		ev.ReliefSection = "DTAA (Rule 76 / Treaty)"
	} else if strings.TrimSpace(ev.ReliefSection) == "" {
		ev.ReliefSection = "Unilateral (No DTAA)"
	}
}

func readTabularFile(path string) ([][]string, error) {
	ext := strings.ToLower(filepath.Ext(path))
	if ext == ".csv" {
		return readCSVRows(path)
	}
	if ext == ".xlsx" || ext == ".xlsm" {
		f, err := excelize.OpenFile(path)
		if err != nil {
			return nil, fmt.Errorf("open workbook '%s': %w", path, err)
		}
		defer f.Close()
		sheets := f.GetSheetList()
		if len(sheets) == 0 {
			return nil, fmt.Errorf("workbook '%s' has no sheets", path)
		}
		return f.GetRows(sheets[0])
	}
	return nil, fmt.Errorf("unsupported file extension %q (supported: .csv, .xlsx)", ext)
}

func readCSVRows(path string) ([][]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read CSV '%s': %w", path, err)
	}
	data = bytes.TrimPrefix(data, []byte("\xEF\xBB\xBF"))
	cr := csv.NewReader(bytes.NewReader(data))
	cr.FieldsPerRecord = -1
	cr.LazyQuotes = true
	rows, err := cr.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("parse CSV '%s': %w", path, err)
	}
	return rows, nil
}

func findForm44HeaderRow(rows [][]string) int {
	limit := len(rows)
	if limit > 25 {
		limit = 25
	}
	keywords := []string{
		"date", "action", "transaction", "activity", "symbol", "ticker",
		"amount", "gross", "income", "tax", "withheld", "dividend",
		"country", "currency", "head", "dtaa", "income code", "refund",
		"gain", "proceeds", "basis", "fees",
	}
	bestIdx := 0
	bestScore := 0
	for r := 0; r < limit; r++ {
		score := 0
		nonEmpty := 0
		for _, cell := range rows[r] {
			l := strings.ToLower(strings.TrimSpace(cell))
			if l == "" {
				continue
			}
			nonEmpty++
			for _, kw := range keywords {
				if strings.Contains(l, kw) {
					score++
					break
				}
			}
		}
		if nonEmpty >= 2 && score > bestScore {
			bestScore = score
			bestIdx = r
		}
	}
	return bestIdx
}

func headerContains(headers []string, substr string) bool {
	s := strings.ToLower(substr)
	for _, h := range headers {
		if strings.Contains(strings.ToLower(strings.TrimSpace(h)), s) {
			return true
		}
	}
	return false
}

func findHeaderIdx(headers []string, candidates ...string) int {
	for _, cand := range candidates {
		cl := strings.ToLower(cand)
		for i, h := range headers {
			if strings.ToLower(strings.TrimSpace(h)) == cl {
				return i
			}
		}
	}
	for _, cand := range candidates {
		cl := strings.ToLower(cand)
		for i, h := range headers {
			if strings.Contains(strings.ToLower(strings.TrimSpace(h)), cl) {
				return i
			}
		}
	}
	return -1
}

func detectForm44Format(headers []string) string {
	// 1042-S format
	if headerContains(headers, "income code") &&
		(headerContains(headers, "federal tax withheld") || (headerContains(headers, "gross income") && headerContains(headers, "tax rate"))) {
		return "1042s"
	}
	// E*TRADE format
	if headerContains(headers, "transactiondate") ||
		(headerContains(headers, "transactiontype") && headerContains(headers, "securitytype")) ||
		(headerContains(headers, "activity date") && headerContains(headers, "transaction type")) {
		return "etrade"
	}
	// Fidelity format
	if (headerContains(headers, "run date") && headerContains(headers, "action")) ||
		(headerContains(headers, "action") && headerContains(headers, "symbol") && headerContains(headers, "amount ($)")) {
		return "fidelity"
	}
	// Morgan Stanley / Shareworks format
	if (headerContains(headers, "activity date") || headerContains(headers, "execution date")) &&
		(headerContains(headers, "activity type") || headerContains(headers, "event type")) &&
		(headerContains(headers, "gross amount") || headerContains(headers, "tax withheld") || headerContains(headers, "taxes") || headerContains(headers, "net amount")) {
		return "morganstanley"
	}
	// Charles Schwab format
	if (headerContains(headers, "date") && headerContains(headers, "action") && headerContains(headers, "symbol") && headerContains(headers, "amount") && !headerContains(headers, "run date")) ||
		headerContains(headers, "fees & comm") {
		return "schwab"
	}
	return "generic"
}

// ParseForm44Input reads a CSV or XLSX file and parses Part B foreign income events
// (and Part C refunds too when an XLSX contains a PartC_Refunds sheet).
func ParseForm44Input(path, formatHint, defaultCurrency string) (ParseResult, error) {
	defCCY := strings.ToUpper(strings.TrimSpace(defaultCurrency))
	if defCCY == "" {
		defCCY = "USD"
	}
	hint := strings.ToLower(strings.TrimSpace(formatHint))
	if hint == "" {
		hint = "auto"
	}

	ext := strings.ToLower(filepath.Ext(path))
	var res ParseResult
	baseName := filepath.Base(path)

	if ext == ".xlsx" || ext == ".xlsm" {
		f, err := excelize.OpenFile(path)
		if err != nil {
			return res, fmt.Errorf("open workbook '%s': %w", path, err)
		}
		defer f.Close()
		sheets := f.GetSheetList()
		if len(sheets) == 0 {
			return res, fmt.Errorf("workbook '%s' has no sheets", path)
		}

		hasPartB := false
		if idx, err := f.GetSheetIndex("PartB_Income"); err == nil && idx != -1 {
			hasPartB = true
			rows, err := f.GetRows("PartB_Income")
			if err != nil {
				return res, err
			}
			partB, warns := parseGenericIncomeRows(rows, defCCY, baseName+":PartB_Income")
			res.Income = append(res.Income, partB...)
			res.Warnings = append(res.Warnings, warns...)
		}
		if idx, err := f.GetSheetIndex("PartC_Refunds"); err == nil && idx != -1 {
			rows, err := f.GetRows("PartC_Refunds")
			if err != nil {
				return res, err
			}
			refunds, warns := parseRefundRows(rows, defCCY, baseName+":PartC_Refunds")
			res.Refunds = append(res.Refunds, refunds...)
			res.Warnings = append(res.Warnings, warns...)
		}
		if hasPartB {
			return res, nil
		}
		// Check for incometax-tool workbook tabs (Foreign source of Income (FSI) / legacy Dividends / Transactions).
		var foundITRTab bool
		for _, sheet := range sheets {
			trimmed := strings.TrimSpace(sheet)
			if strings.EqualFold(trimmed, "Foreign source of Income (FSI)") || strings.EqualFold(trimmed, "Dividends") {
				foundITRTab = true
				evs, warns := parseIncomeTaxToolDividends(f, sheet, defCCY, baseName+":"+sheet)
				res.Income = append(res.Income, evs...)
				res.Warnings = append(res.Warnings, warns...)
			} else if strings.EqualFold(trimmed, "Transactions") {
				foundITRTab = true
				evs, warns := parseIncomeTaxToolTransactions(f, sheet, defCCY, baseName+":"+sheet)
				res.Income = append(res.Income, evs...)
				res.Warnings = append(res.Warnings, warns...)
			}
		}
		if foundITRTab {
			return res, nil
		}
		// Fall back to sheet 0 for brokerage/generic XLSX exports.
		rows, err := f.GetRows(sheets[0])
		if err != nil {
			return res, err
		}
		partB, warns, err := parseRowsWithFormat(rows, hint, defCCY, baseName)
		if err != nil {
			return res, err
		}
		res.Income = append(res.Income, partB...)
		res.Warnings = append(res.Warnings, warns...)
		return res, nil
	}

	rows, err := readTabularFile(path)
	if err != nil {
		return res, err
	}
	partB, warns, err := parseRowsWithFormat(rows, hint, defCCY, baseName)
	if err != nil {
		return res, err
	}
	res.Income = append(res.Income, partB...)
	res.Warnings = append(res.Warnings, warns...)
	return res, nil
}

func parseRowsWithFormat(rows [][]string, hint, defCCY, sourceName string) ([]ForeignIncomeEvent, []string, error) {
	if len(rows) == 0 {
		return nil, nil, nil
	}
	hdrIdx := findForm44HeaderRow(rows)
	if hdrIdx >= len(rows) {
		return nil, nil, fmt.Errorf("could not locate header row in '%s'", sourceName)
	}
	headers := rows[hdrIdx]
	dataRows := rows[hdrIdx+1:]

	format := hint
	if format == "auto" {
		format = detectForm44Format(headers)
	}

	switch format {
	case "generic":
		ev, w := parseGenericIncomeRows(rows, defCCY, sourceName)
		return ev, w, nil
	case "1042s":
		return parse1042SRows(headers, dataRows, defCCY, sourceName)
	case "etrade":
		return parseBrokeragePairedRows(headers, dataRows, defCCY, sourceName, brokerageCols{
			name:        "E*TRADE",
			dateCols:    []string{"transactiondate", "activity date", "date"},
			actionCols:  []string{"transactiontype", "transaction type", "action"},
			symbolCols:  []string{"symbol", "ticker"},
			descCols:    []string{"description", "security"},
			amountCols:  []string{"amount", "net amount", "gross amount"},
			gainCols:    []string{"realized gain", "gain/loss", "gain"},
			proceedCols: []string{"proceeds"},
			basisCols:   []string{"cost basis", "basis"},
			termCols:    []string{"term", "holding period"},
			taxCols:     []string{"tax withheld", "taxes"},
		})
	case "fidelity":
		return parseBrokeragePairedRows(headers, dataRows, defCCY, sourceName, brokerageCols{
			name:        "Fidelity",
			dateCols:    []string{"run date", "date"},
			actionCols:  []string{"action", "transaction type"},
			symbolCols:  []string{"symbol", "ticker"},
			descCols:    []string{"security description", "description"},
			amountCols:  []string{"amount ($)", "amount"},
			gainCols:    []string{"realized gain", "gain/loss", "gain"},
			proceedCols: []string{"proceeds"},
			basisCols:   []string{"cost basis", "basis"},
			termCols:    []string{"term", "holding period"},
			taxCols:     []string{"tax withheld", "foreign tax"},
		})
	case "schwab":
		return parseBrokeragePairedRows(headers, dataRows, defCCY, sourceName, brokerageCols{
			name:        "Schwab",
			dateCols:    []string{"date", "activity date"},
			actionCols:  []string{"action", "activity type"},
			symbolCols:  []string{"symbol", "ticker"},
			descCols:    []string{"description"},
			amountCols:  []string{"amount"},
			gainCols:    []string{"realized gain", "gain/loss", "gain"},
			proceedCols: []string{"proceeds"},
			basisCols:   []string{"cost basis", "basis"},
			termCols:    []string{"term", "holding period"},
			taxCols:     []string{"tax withheld", "taxes"},
		})
	case "morganstanley":
		return parseBrokeragePairedRows(headers, dataRows, defCCY, sourceName, brokerageCols{
			name:        "Morgan Stanley",
			dateCols:    []string{"activity date", "execution date", "date"},
			actionCols:  []string{"activity type", "event type", "action", "type"},
			symbolCols:  []string{"symbol", "ticker", "plan name"},
			descCols:    []string{"description", "security description"},
			amountCols:  []string{"gross amount", "amount", "net amount"},
			gainCols:    []string{"realized gain", "gain/loss", "gain"},
			proceedCols: []string{"proceeds"},
			basisCols:   []string{"cost basis", "basis"},
			termCols:    []string{"term", "holding period"},
			taxCols:     []string{"tax withheld", "taxes", "withholding"},
		})
	default:
		return nil, nil, fmt.Errorf("unsupported --format %q (use: auto, generic, etrade, fidelity, schwab, morganstanley, 1042s)", hint)
	}
}

func parseGenericIncomeRows(rows [][]string, defCCY, sourceName string) ([]ForeignIncomeEvent, []string) {
	if len(rows) == 0 {
		return nil, nil
	}
	hdrIdx := findForm44HeaderRow(rows)
	headers := rows[hdrIdx]

	dateCol := findHeaderIdx(headers, "date", "vest date", "txn date", "event date", "payment date")
	countryCol := findHeaderIdx(headers, "country", "country code", "territory")
	ccyCol := findHeaderIdx(headers, "currency", "ccy")
	headCol := findHeaderIdx(headers, "head of income", "head", "income head")
	natureCol := findHeaderIdx(headers, "income nature", "nature", "type", "income type")
	symbolCol := findHeaderIdx(headers, "symbol", "ticker")
	grossCol := findHeaderIdx(headers, "gross income (fc)", "gross income", "gross dividend (usd)", "gross dividend", "gross value", "gross amount", "income (fc)", "income", "amount")
	taxCol := findHeaderIdx(headers, "tax withheld (fc)", "tax withheld", "foreign tax paid (fc)", "foreign tax paid", "foreign tax", "tax paid", "tax")
	articleCol := findHeaderIdx(headers, "dtaa article", "treaty article", "article")
	dtaaRateCol := findHeaderIdx(headers, "dtaa rate (%)", "dtaa rate", "treaty rate")
	sourceCol := findHeaderIdx(headers, "source ref", "source", "reference", "description")
	isReleasesSheet := headerContains(headers, "vest date") || headerContains(headers, "shares released")

	var events []ForeignIncomeEvent
	var warnings []string

	for i := hdrIdx + 1; i < len(rows); i++ {
		row := rows[i]
		if isRowEmpty(row) || strings.EqualFold(getCell(row, 0), "Total") {
			continue
		}
		dt, ok := parseForm44Date(getCell(row, dateCol), false)
		if !ok {
			if rawDate := getCell(row, dateCol); rawDate != "" {
				warnings = append(warnings, fmt.Sprintf("%s row %d: skipped unparseable date %q", sourceName, i+1, rawDate))
			}
			continue
		}
		gross, hasGross := parseForeignAmount(getCell(row, grossCol))
		tax, hasTax := parseForeignAmount(getCell(row, taxCol))
		if !hasGross && !hasTax {
			continue
		}
		if tax < 0 {
			tax = math.Abs(tax)
		}

		countryName, countryCode := normalizeCountry(getCell(row, countryCol))
		ccy := strings.ToUpper(getCell(row, ccyCol))
		if ccy == "" {
			ccy = defCCY
		}
		nature := getCell(row, natureCol)
		if nature == "" {
			if isReleasesSheet {
				nature = "RSU Vest"
			} else {
				nature = "Foreign Income"
			}
		}
		headRaw := getCell(row, headCol)
		head := normalizeHeadOfIncome(headRaw)
		if headRaw == "" {
			nl := strings.ToLower(nature)
			switch {
			case isReleasesSheet:
				head = HeadSalaries
			case strings.Contains(nl, "ltcg") || strings.Contains(nl, "long term") || strings.Contains(nl, "long-term"):
				head = HeadCapitalGainsLT
			case strings.Contains(nl, "stcg") || strings.Contains(nl, "short term") || strings.Contains(nl, "short-term") || strings.Contains(nl, "capital gain"):
				head = HeadCapitalGainsST
			case strings.Contains(nl, "vest") || strings.Contains(nl, "salary") || strings.Contains(nl, "rsu"):
				head = HeadSalaries
			default:
				head = HeadOtherSources
			}
		}

		dtaaRate, _ := parseForeignAmount(getCell(row, dtaaRateCol))
		src := getCell(row, sourceCol)
		if src == "" {
			src = fmt.Sprintf("%s#row%d", sourceName, i+1)
		}

		ev := ForeignIncomeEvent{
			Date:          dt,
			Country:       countryName,
			CountryCode:   countryCode,
			Currency:      ccy,
			HeadOfIncome:  head,
			IncomeNature:  nature,
			Symbol:        strings.ToUpper(getCell(row, symbolCol)),
			GrossIncomeFC: gross,
			TaxWithheldFC: tax,
			DTAAArticle:   getCell(row, articleCol),
			DTAARate:      dtaaRate,
			SourceRef:     src,
		}
		applyDefaultDTAA(&ev)
		events = append(events, ev)
	}
	return events, warnings
}

func parse1042SRows(headers []string, dataRows [][]string, defCCY, sourceName string) ([]ForeignIncomeEvent, []string, error) {
	dateCol := findHeaderIdx(headers, "date", "payment date", "issue date")
	yearCol := findHeaderIdx(headers, "tax year", "calendar year", "year")
	codeCol := findHeaderIdx(headers, "income code")
	grossCol := findHeaderIdx(headers, "gross income", "gross amount")
	taxCol := findHeaderIdx(headers, "federal tax withheld", "tax withheld", "total tax withheld")
	rateCol := findHeaderIdx(headers, "tax rate", "ch. 3 tax rate", "ch3 tax rate")
	payerCol := findHeaderIdx(headers, "withholding agent", "payer", "payer name", "agent name")
	ccyCol := findHeaderIdx(headers, "currency", "ccy")

	var events []ForeignIncomeEvent
	var warnings []string

	for i, row := range dataRows {
		if isRowEmpty(row) {
			continue
		}
		var dt time.Time
		var ok bool
		if dateCol >= 0 {
			dt, ok = parseForm44Date(getCell(row, dateCol), true)
		}
		if !ok && yearCol >= 0 {
			if y, err := strconv.Atoi(getCell(row, yearCol)); err == nil && y >= 2000 && y <= 2100 {
				dt = time.Date(y, time.December, 31, 0, 0, 0, 0, time.UTC)
				ok = true
			}
		}
		if !ok {
			warnings = append(warnings, fmt.Sprintf("%s row %d: skipped 1042-S row with no valid date/year", sourceName, i+1))
			continue
		}
		gross, hasGross := parseForeignAmount(getCell(row, grossCol))
		tax, hasTax := parseForeignAmount(getCell(row, taxCol))
		if !hasGross && !hasTax {
			continue
		}
		if tax < 0 {
			tax = math.Abs(tax)
		}

		incCode := strings.TrimSpace(getCell(row, codeCol))
		nature := "Foreign Income (1042-S)"
		head := HeadOtherSources
		switch incCode {
		case "06", "6", "34", "36":
			nature = "Dividend"
		case "01", "1", "29", "30":
			nature = "Interest"
		case "16", "17", "19", "20":
			nature = "Compensation / Salary"
			head = HeadSalaries
		case "09", "9":
			nature = "Capital Gain"
			head = HeadCapitalGainsLT
		}

		ccy := strings.ToUpper(getCell(row, ccyCol))
		if ccy == "" {
			ccy = defCCY
		}
		src := fmt.Sprintf("Form 1042-S (%s)", sourceName)
		if payer := getCell(row, payerCol); payer != "" {
			src = fmt.Sprintf("Form 1042-S - %s", payer)
		}
		if incCode != "" {
			src = fmt.Sprintf("%s [Code %s]", src, incCode)
		}
		ev := ForeignIncomeEvent{
			Date:          dt,
			Country:       "United States of America (US)",
			CountryCode:   "US",
			Currency:      ccy,
			HeadOfIncome:  head,
			IncomeNature:  nature,
			GrossIncomeFC: gross,
			TaxWithheldFC: tax,
			SourceRef:     src,
		}
		applyDefaultDTAA(&ev)
		// If 1042-S shows an explicit tax rate higher than US DTAA rate (e.g. 30%), keep DTAA cap at treaty rate (25% for dividends).
		if rateVal, ok := parseForeignAmount(getCell(row, rateCol)); ok && rateVal > 0 && ev.DTAARate == 0 {
			ev.DTAARate = 0
		}
		events = append(events, ev)
	}
	return events, warnings, nil
}

type brokerageCols struct {
	name        string
	dateCols    []string
	actionCols  []string
	symbolCols  []string
	descCols    []string
	amountCols  []string
	gainCols    []string
	proceedCols []string
	basisCols   []string
	termCols    []string
	taxCols     []string
}

type withholdingRow struct {
	date   time.Time
	symbol string
	amount float64
	source string
}

func isWithholdingAction(action, desc string) bool {
	combined := strings.ToLower(action + " " + desc)
	return strings.Contains(combined, "nra tax") ||
		strings.Contains(combined, "non-resident tax") ||
		strings.Contains(combined, "non-resident alien tax") ||
		strings.Contains(combined, "nonresident alien") ||
		strings.Contains(combined, "foreign tax paid") ||
		strings.Contains(combined, "tax withholding") ||
		strings.Contains(combined, "tax withheld") ||
		strings.Contains(combined, "withholding tax") ||
		strings.Contains(combined, "backup withholding") ||
		strings.Contains(combined, "dividend tax") ||
		(strings.Contains(strings.ToLower(action), "tax") && !strings.Contains(strings.ToLower(action), "dividend"))
}

func isDividendAction(action, desc string) bool {
	a := strings.ToLower(action)
	d := strings.ToLower(desc)
	if isWithholdingAction(action, desc) {
		return false
	}
	return strings.Contains(a, "dividend") ||
		strings.Contains(a, "div ") ||
		strings.HasPrefix(a, "div") ||
		strings.Contains(a, "qualified div") ||
		strings.Contains(a, "cash div") ||
		(strings.Contains(d, "dividend") && !strings.Contains(a, "reinvest") && !strings.Contains(a, "buy"))
}

func isInterestAction(action, desc string) bool {
	if isWithholdingAction(action, desc) {
		return false
	}
	a := strings.ToLower(action)
	return strings.Contains(a, "interest")
}

func isVestAction(action, desc string) bool {
	if isWithholdingAction(action, desc) {
		return false
	}
	combined := strings.ToLower(action + " " + desc)
	return strings.Contains(combined, "vest") ||
		strings.Contains(combined, "release") ||
		strings.Contains(combined, "rsu") && strings.Contains(combined, "grant")
}

func isSaleAction(action, desc string) bool {
	if isWithholdingAction(action, desc) {
		return false
	}
	a := strings.ToLower(action)
	return strings.Contains(a, "sell") ||
		strings.Contains(a, "sold") ||
		strings.Contains(a, "sale") ||
		strings.Contains(a, "capital gain")
}

func parseBrokeragePairedRows(headers []string, dataRows [][]string, defCCY, sourceName string, cols brokerageCols) ([]ForeignIncomeEvent, []string, error) {
	dateCol := findHeaderIdx(headers, cols.dateCols...)
	actionCol := findHeaderIdx(headers, cols.actionCols...)
	symbolCol := findHeaderIdx(headers, cols.symbolCols...)
	descCol := findHeaderIdx(headers, cols.descCols...)
	amountCol := findHeaderIdx(headers, cols.amountCols...)
	gainCol := findHeaderIdx(headers, cols.gainCols...)
	proceedCol := findHeaderIdx(headers, cols.proceedCols...)
	basisCol := findHeaderIdx(headers, cols.basisCols...)
	termCol := findHeaderIdx(headers, cols.termCols...)
	taxCol := findHeaderIdx(headers, cols.taxCols...)

	if dateCol == -1 {
		return nil, nil, fmt.Errorf("%s CSV '%s': could not find date column in headers %v", cols.name, sourceName, headers)
	}

	var events []ForeignIncomeEvent
	var withholdings []withholdingRow
	var warnings []string

	for i, row := range dataRows {
		if isRowEmpty(row) {
			continue
		}
		rawDate := getCell(row, dateCol)
		dt, ok := parseForm44Date(rawDate, true)
		if !ok {
			continue
		}
		action := getCell(row, actionCol)
		desc := getCell(row, descCol)
		symbol := strings.ToUpper(strings.TrimSpace(getCell(row, symbolCol)))
		amt, hasAmt := parseForeignAmount(getCell(row, amountCol))
		rowTax, hasRowTax := parseForeignAmount(getCell(row, taxCol))
		if rowTax < 0 {
			rowTax = math.Abs(rowTax)
		}
		src := fmt.Sprintf("%s (%s#row%d)", cols.name, sourceName, i+2)

		switch {
		case isWithholdingAction(action, desc):
			taxVal := 0.0
			if hasRowTax && rowTax > 0 {
				taxVal = rowTax
			} else if hasAmt {
				taxVal = math.Abs(amt)
			}
			if taxVal > 0 {
				withholdings = append(withholdings, withholdingRow{
					date:   dt,
					symbol: symbol,
					amount: taxVal,
					source: src,
				})
			}

		case isDividendAction(action, desc):
			if !hasAmt || amt <= 0 {
				continue
			}
			ev := ForeignIncomeEvent{
				Date:          dt,
				Country:       "United States of America (US)",
				CountryCode:   "US",
				Currency:      defCCY,
				HeadOfIncome:  HeadOtherSources,
				IncomeNature:  "Dividend",
				Symbol:        symbol,
				GrossIncomeFC: amt,
				TaxWithheldFC: rowTax,
				SourceRef:     src,
			}
			applyDefaultDTAA(&ev)
			events = append(events, ev)

		case isInterestAction(action, desc):
			if !hasAmt || amt <= 0 {
				continue
			}
			ev := ForeignIncomeEvent{
				Date:          dt,
				Country:       "United States of America (US)",
				CountryCode:   "US",
				Currency:      defCCY,
				HeadOfIncome:  HeadOtherSources,
				IncomeNature:  "Interest",
				Symbol:        symbol,
				GrossIncomeFC: amt,
				TaxWithheldFC: rowTax,
				SourceRef:     src,
			}
			applyDefaultDTAA(&ev)
			events = append(events, ev)

		case isVestAction(action, desc):
			if !hasAmt || amt <= 0 {
				continue
			}
			ev := ForeignIncomeEvent{
				Date:          dt,
				Country:       "United States of America (US)",
				CountryCode:   "US",
				Currency:      defCCY,
				HeadOfIncome:  HeadSalaries,
				IncomeNature:  "RSU Vest",
				Symbol:        symbol,
				GrossIncomeFC: amt,
				TaxWithheldFC: rowTax,
				SourceRef:     src,
			}
			applyDefaultDTAA(&ev)
			events = append(events, ev)

		case isSaleAction(action, desc):
			gain := 0.0
			hasGain := false
			if gainCol >= 0 {
				gain, hasGain = parseForeignAmount(getCell(row, gainCol))
			}
			if !hasGain && proceedCol >= 0 && basisCol >= 0 {
				proc, okP := parseForeignAmount(getCell(row, proceedCol))
				basis, okB := parseForeignAmount(getCell(row, basisCol))
				if okP && okB {
					gain = proc - basis
					hasGain = true
				}
			}
			if !hasGain {
				continue
			}
			head := HeadCapitalGainsST
			termStr := strings.ToLower(getCell(row, termCol) + " " + desc)
			if strings.Contains(termStr, "long") || strings.Contains(termStr, "ltcg") {
				head = HeadCapitalGainsLT
			}
			ev := ForeignIncomeEvent{
				Date:          dt,
				Country:       "United States of America (US)",
				CountryCode:   "US",
				Currency:      defCCY,
				HeadOfIncome:  head,
				IncomeNature:  "Capital Gain - Stock Sale",
				Symbol:        symbol,
				GrossIncomeFC: gain,
				TaxWithheldFC: rowTax,
				SourceRef:     src,
			}
			applyDefaultDTAA(&ev)
			events = append(events, ev)
		}
	}

	// Pair separate withholding rows with income events:
	// 1) exact same date & same symbol, 2) closest same-symbol event within ±3 days,
	// 3) unambiguous single event on the exact same date.
	for _, wh := range withholdings {
		dateKey := wh.date.Format("2006-01-02")
		matchedIdx := -1
		if wh.symbol != "" {
			for i := range events {
				if events[i].Date.Format("2006-01-02") == dateKey && events[i].Symbol == wh.symbol {
					matchedIdx = i
					break
				}
			}
			if matchedIdx == -1 {
				bestDiff := 4 * 24 * time.Hour
				for i := range events {
					if events[i].Symbol != wh.symbol {
						continue
					}
					diff := events[i].Date.Sub(wh.date)
					if diff < 0 {
						diff = -diff
					}
					if diff <= 3*24*time.Hour && diff < bestDiff {
						bestDiff = diff
						matchedIdx = i
					}
				}
			}
		}
		if matchedIdx == -1 {
			var dateMatches []int
			for i := range events {
				if events[i].Date.Format("2006-01-02") == dateKey {
					dateMatches = append(dateMatches, i)
				}
			}
			if len(dateMatches) == 1 {
				matchedIdx = dateMatches[0]
			}
		}
		if matchedIdx >= 0 {
			events[matchedIdx].TaxWithheldFC += wh.amount
			continue
		}
		// Keep unpaired withholding row and emit a warning so nothing is silently dropped.
		ev := ForeignIncomeEvent{
			Date:          wh.date,
			Country:       "United States of America (US)",
			CountryCode:   "US",
			Currency:      defCCY,
			HeadOfIncome:  HeadOtherSources,
			IncomeNature:  "Dividend",
			Symbol:        wh.symbol,
			GrossIncomeFC: 0,
			TaxWithheldFC: wh.amount,
			SourceRef:     wh.source,
		}
		applyDefaultDTAA(&ev)
		events = append(events, ev)
		warnings = append(warnings, fmt.Sprintf("Unpaired withholding row on %s (%s, %.2f %s) from %s — kept with 0 gross income",
			dateKey, wh.symbol, wh.amount, defCCY, wh.source))
	}

	return events, warnings, nil
}

// ParseForm44Refunds parses Part C foreign tax refund rows from a CSV or XLSX file.
func ParseForm44Refunds(path, defaultCurrency string) ([]ForeignTaxRefundEvent, []string, error) {
	defCCY := strings.ToUpper(strings.TrimSpace(defaultCurrency))
	if defCCY == "" {
		defCCY = "USD"
	}
	baseName := filepath.Base(path)
	ext := strings.ToLower(filepath.Ext(path))

	var rows [][]string
	var err error
	if ext == ".xlsx" || ext == ".xlsm" {
		f, openErr := excelize.OpenFile(path)
		if openErr != nil {
			return nil, nil, fmt.Errorf("open refunds workbook '%s': %w", path, openErr)
		}
		defer f.Close()
		sheet := ""
		if idx, idxErr := f.GetSheetIndex("PartC_Refunds"); idxErr == nil && idx != -1 {
			sheet = "PartC_Refunds"
		} else if list := f.GetSheetList(); len(list) > 0 {
			sheet = list[0]
		} else {
			return nil, nil, fmt.Errorf("refunds workbook '%s' has no sheets", path)
		}
		rows, err = f.GetRows(sheet)
	} else {
		rows, err = readTabularFile(path)
	}
	if err != nil {
		return nil, nil, err
	}
	refunds, warns := parseRefundRows(rows, defCCY, baseName)
	return refunds, warns, nil
}

func parseRefundRows(rows [][]string, defCCY, sourceName string) ([]ForeignTaxRefundEvent, []string) {
	if len(rows) == 0 {
		return nil, nil
	}
	hdrIdx := findForm44HeaderRow(rows)
	headers := rows[hdrIdx]

	dateCol := findHeaderIdx(headers, "refund date", "date")
	countryCol := findHeaderIdx(headers, "country", "country code", "territory")
	ccyCol := findHeaderIdx(headers, "currency", "ccy")
	origTYCol := findHeaderIdx(headers, "original tax year", "tax year", "assessment year")
	reasonCol := findHeaderIdx(headers, "reason", "reason for refund")
	refundCol := findHeaderIdx(headers, "refund amount (fc)", "refund amount", "refund (fc)", "amount")
	ftcPortionCol := findHeaderIdx(headers, "ftc portion (fc)", "ftc portion", "credit claimed portion")
	origFTCCol := findHeaderIdx(headers, "original ftc (inr)", "original ftc claimed (inr)", "original ftc")
	sourceCol := findHeaderIdx(headers, "source ref", "source", "reference", "description")

	var refunds []ForeignTaxRefundEvent
	var warnings []string

	for i := hdrIdx + 1; i < len(rows); i++ {
		row := rows[i]
		if isRowEmpty(row) || strings.EqualFold(getCell(row, 0), "Total") {
			continue
		}
		dt, ok := parseForm44Date(getCell(row, dateCol), false)
		if !ok {
			if rawDate := getCell(row, dateCol); rawDate != "" {
				warnings = append(warnings, fmt.Sprintf("%s row %d: skipped refund row with unparseable date %q", sourceName, i+1, rawDate))
			}
			continue
		}
		refundAmt, okAmt := parseForeignAmount(getCell(row, refundCol))
		if !okAmt || refundAmt <= 0 {
			continue
		}
		ftcPortion := refundAmt
		if ftcPortionCol >= 0 {
			if p, okP := parseForeignAmount(getCell(row, ftcPortionCol)); okP && p > 0 {
				ftcPortion = p
			}
		}
		origFTCINR, _ := parseForeignAmount(getCell(row, origFTCCol))
		countryName, countryCode := normalizeCountry(getCell(row, countryCol))
		ccy := strings.ToUpper(getCell(row, ccyCol))
		if ccy == "" {
			ccy = defCCY
		}
		reason := getCell(row, reasonCol)
		if reason == "" {
			reason = "Revision of foreign tax return"
		}
		src := getCell(row, sourceCol)
		if src == "" {
			src = fmt.Sprintf("%s#row%d", sourceName, i+1)
		}

		refunds = append(refunds, ForeignTaxRefundEvent{
			RefundDate:            dt,
			Country:               countryName,
			CountryCode:           countryCode,
			Currency:              ccy,
			OriginalTaxYear:       getCell(row, origTYCol),
			Reason:                reason,
			RefundAmountFC:        refundAmt,
			FTCPortionFC:          ftcPortion,
			OriginalFTCClaimedINR: origFTCINR,
			SourceRef:             src,
		})
	}
	return refunds, warnings
}

// LoadProfileFromXLSX reads Part A profile fields from a "Profile" sheet if present in path.
func LoadProfileFromXLSX(path string) (Form44Profile, bool, error) {
	var prof Form44Profile
	ext := strings.ToLower(filepath.Ext(path))
	if ext != ".xlsx" && ext != ".xlsm" {
		return prof, false, nil
	}
	f, err := excelize.OpenFile(path)
	if err != nil {
		return prof, false, err
	}
	defer f.Close()
	idx, err := f.GetSheetIndex("Profile")
	if err != nil || idx == -1 {
		return prof, false, nil
	}
	rows, err := f.GetRows("Profile")
	if err != nil {
		return prof, false, err
	}
	prof.HeadTaxRates = make(map[string]float64)
	for _, row := range rows {
		key := strings.ToLower(strings.TrimSpace(getCell(row, 0)))
		val := strings.TrimSpace(getCell(row, 1))
		if key == "" || val == "" || key == "field" {
			continue
		}
		switch key {
		case "name":
			prof.Name = val
		case "pan":
			prof.PAN = strings.ToUpper(val)
		case "residential status", "residential_status":
			prof.ResidentialStatus = val
		case "email":
			prof.Email = val
		case "mobile", "phone":
			prof.Mobile = val
		case "total indian tax", "total_indian_tax":
			if v, ok := parseForeignAmount(val); ok {
				prof.TotalIndianTax = v
			}
		case "total taxable income", "total_taxable_income":
			if v, ok := parseForeignAmount(val); ok {
				prof.TotalTaxableIncome = v
			}
		case "indian tax rate (%)", "indian tax rate", "indian_tax_rate":
			if v, ok := parseForeignAmount(val); ok {
				prof.IndianTaxRate = v
			}
		case "ltcg rate (%)", "ltcg rate", "ltcg_rate":
			if v, ok := parseForeignAmount(val); ok && v > 0 {
				prof.HeadTaxRates[HeadCapitalGainsLT] = v
			}
		case "stcg rate (%)", "stcg rate", "stcg_rate":
			if v, ok := parseForeignAmount(val); ok && v > 0 {
				prof.HeadTaxRates[HeadCapitalGainsST] = v
			}
		}
	}
	return prof, true, nil
}

// dedupeIncomeEvents removes duplicate income events across overlapping exports.
func dedupeIncomeEvents(events []ForeignIncomeEvent) ([]ForeignIncomeEvent, int) {
	seen := make(map[string]bool, len(events))
	out := make([]ForeignIncomeEvent, 0, len(events))
	skipped := 0
	for _, ev := range events {
		key := fmt.Sprintf("%s\x00%s\x00%s\x00%s\x00%s\x00%s\x00%.2f\x00%.2f",
			ev.Date.Format("2006-01-02"),
			ev.Country,
			ev.Currency,
			ev.HeadOfIncome,
			strings.ToLower(strings.TrimSpace(ev.IncomeNature)),
			strings.ToUpper(strings.TrimSpace(ev.Symbol)),
			ev.GrossIncomeFC,
			ev.TaxWithheldFC,
		)
		if seen[key] {
			skipped++
			continue
		}
		seen[key] = true
		out = append(out, ev)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].Date.Equal(out[j].Date) {
			return out[i].Date.Before(out[j].Date)
		}
		if out[i].Country != out[j].Country {
			return out[i].Country < out[j].Country
		}
		return out[i].Symbol < out[j].Symbol
	})
	return out, skipped
}

func parseExcelDateCell(f *excelize.File, sheet, cellRef, formatted string) (time.Time, bool) {
	if dt, ok := parseForm44Date(formatted, false); ok {
		return dt, true
	}
	if raw, err := f.GetCellValue(sheet, cellRef, excelize.Options{RawCellValue: true}); err == nil {
		raw = strings.TrimSpace(raw)
		if serial, err := strconv.ParseFloat(raw, 64); err == nil && serial >= 1 && serial <= 100000 {
			if t, err := excelize.ExcelDateToTime(serial, false); err == nil {
				return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC), true
			}
		}
	}
	return time.Time{}, false
}

func parseIncomeTaxToolDividends(f *excelize.File, sheet, defCCY, sourceName string) ([]ForeignIncomeEvent, []string) {
	rows, err := f.GetRows(sheet)
	if err != nil || len(rows) == 0 {
		return nil, nil
	}
	hdrIdx := findForm44HeaderRow(rows)
	headers := rows[hdrIdx]

	dateCol := findHeaderIdx(headers, "date")
	symbolCol := findHeaderIdx(headers, "symbol", "ticker")
	entityCol := findHeaderIdx(headers, "entity name", "entity")
	countryCol := findHeaderIdx(headers, "country")
	countryCodeCol := findHeaderIdx(headers, "country code")
	grossCol := findHeaderIdx(headers, "gross dividend (usd)", "gross dividend", "gross amount")
	taxCol := findHeaderIdx(headers, "tax withheld (usd)", "tax withheld", "foreign tax")
	notesCol := findHeaderIdx(headers, "notes")

	var events []ForeignIncomeEvent
	var warnings []string

	for i := hdrIdx + 1; i < len(rows); i++ {
		row := rows[i]
		if isRowEmpty(row) || strings.EqualFold(getCell(row, 0), "Total") {
			continue
		}
		excelRow := i + 1
		rawDate := getCell(row, dateCol)
		if rawDate == "" {
			continue
		}
		dateRef, _ := excelize.CoordinatesToCellName(dateCol+1, excelRow)
		dt, ok := parseExcelDateCell(f, sheet, dateRef, rawDate)
		if !ok {
			warnings = append(warnings, fmt.Sprintf("%s row %d: skipped unparseable date %q", sourceName, excelRow, rawDate))
			continue
		}
		gross, hasGross := parseForeignAmount(getCell(row, grossCol))
		if !hasGross || gross <= 0 {
			continue
		}

		tax := 0.0
		if taxCol >= 0 {
			rawTax := getCell(row, taxCol)
			taxRef, _ := excelize.CoordinatesToCellName(taxCol+1, excelRow)
			if parsedTax, okTax := parseForeignAmount(rawTax); okTax {
				tax = math.Abs(parsedTax)
			} else if rawTax == "" {
				// Blank cell or unevaluated Excel formula (e.g. =ROUND(E2*0.25,2)).
				if formula, err := f.GetCellFormula(sheet, taxRef); err == nil && strings.TrimSpace(formula) != "" {
					if strings.Contains(formula, "0.25") {
						tax = math.Round(gross*0.25*100) / 100
					}
				} else {
					tax = math.Round(gross*0.25*100) / 100
				}
			}
		}

		countryName, countryCode := normalizeCountry(getCell(row, countryCol))
		if rawCode := strings.TrimSpace(getCell(row, countryCodeCol)); rawCode != "" && countryCode == "" {
			countryCode = rawCode
		}
		src := getCell(row, notesCol)
		if src == "" {
			src = getCell(row, entityCol)
		}
		if src == "" {
			src = fmt.Sprintf("%s#row%d", sourceName, excelRow)
		}

		ev := ForeignIncomeEvent{
			Date:          dt,
			Country:       countryName,
			CountryCode:   countryCode,
			Currency:      defCCY,
			HeadOfIncome:  HeadOtherSources,
			IncomeNature:  "Dividend",
			Symbol:        strings.ToUpper(getCell(row, symbolCol)),
			GrossIncomeFC: gross,
			TaxWithheldFC: tax,
			SourceRef:     src,
		}
		applyDefaultDTAA(&ev)
		events = append(events, ev)
	}
	return events, warnings
}

func parseIncomeTaxToolTransactions(f *excelize.File, sheet, defCCY, sourceName string) ([]ForeignIncomeEvent, []string) {
	rows, err := f.GetRows(sheet)
	if err != nil || len(rows) == 0 {
		return nil, nil
	}
	hdrIdx := findForm44HeaderRow(rows)
	headers := rows[hdrIdx]

	dateCol := findHeaderIdx(headers, "date")
	typeCol := findHeaderIdx(headers, "type", "activity type")
	symbolCol := findHeaderIdx(headers, "symbol", "ticker")
	countryCol := findHeaderIdx(headers, "country")
	qtyCol := findHeaderIdx(headers, "quantity", "qty")
	priceCol := findHeaderIdx(headers, "price (usd)", "price")
	grossCol := findHeaderIdx(headers, "gross amount (usd)", "gross amount")
	notesCol := findHeaderIdx(headers, "notes")

	var events []ForeignIncomeEvent
	var warnings []string

	for i := hdrIdx + 1; i < len(rows); i++ {
		row := rows[i]
		if isRowEmpty(row) || strings.EqualFold(getCell(row, 0), "Total") {
			continue
		}
		excelRow := i + 1
		rawDate := getCell(row, dateCol)
		if rawDate == "" {
			continue
		}
		txType := strings.ToUpper(getCell(row, typeCol))
		if !strings.Contains(txType, "VEST") && !strings.Contains(txType, "RELEASE") {
			continue
		}
		dateRef, _ := excelize.CoordinatesToCellName(dateCol+1, excelRow)
		dt, ok := parseExcelDateCell(f, sheet, dateRef, rawDate)
		if !ok {
			warnings = append(warnings, fmt.Sprintf("%s row %d: skipped unparseable date %q", sourceName, excelRow, rawDate))
			continue
		}
		gross, hasGross := parseForeignAmount(getCell(row, grossCol))
		if !hasGross && qtyCol >= 0 && priceCol >= 0 {
			qty, okQ := parseForeignAmount(getCell(row, qtyCol))
			price, okP := parseForeignAmount(getCell(row, priceCol))
			if okQ && okP {
				gross = math.Round(qty*price*100) / 100
				hasGross = true
			}
		}
		if !hasGross || gross <= 0 {
			continue
		}

		countryName, countryCode := normalizeCountry(getCell(row, countryCol))
		src := getCell(row, notesCol)
		if src == "" {
			src = fmt.Sprintf("%s#row%d", sourceName, excelRow)
		}

		ev := ForeignIncomeEvent{
			Date:          dt,
			Country:       countryName,
			CountryCode:   countryCode,
			Currency:      defCCY,
			HeadOfIncome:  HeadSalaries,
			IncomeNature:  "RSU Vest",
			Symbol:        strings.ToUpper(getCell(row, symbolCol)),
			GrossIncomeFC: gross,
			SourceRef:     src,
		}
		applyDefaultDTAA(&ev)
		events = append(events, ev)
	}
	return events, warnings
}
