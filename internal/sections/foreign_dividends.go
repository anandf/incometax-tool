package sections

import (
	"fmt"
	"sort"
	"strings"

	"github.com/anandf/incometax-tool/internal/config"
	"github.com/xuri/excelize/v2"
)

// DefaultForeignDividendTaxRate is the default US/foreign dividend withholding tax rate (25%).
const DefaultForeignDividendTaxRate = 0.25

type foreignDividendsSection struct{}

func init() {
	Register(&foreignDividendsSection{})
}

func (s *foreignDividendsSection) ID() string       { return "foreign-dividends" }
func (s *foreignDividendsSection) Name() string     { return "Foreign source of Income (FSI)" }
func (s *foreignDividendsSection) Order() int       { return 20 }
func (s *foreignDividendsSection) RequiresFX() bool { return true }
func (s *foreignDividendsSection) InputSheet(cfg config.Config) string {
	return cfg.DividendsSheet
}

func (s *foreignDividendsSection) HasData(ctx *Context) bool {
	sheet := FindDividendsSheet(ctx.File, ctx.Config)
	return sheet != "" && SheetHasDataRows(ctx.File, sheet)
}

func (s *foreignDividendsSection) Process(ctx *Context) (int, []SummaryItem, error) {
	sheet := FindDividendsSheet(ctx.File, ctx.Config)
	if sheet == "" {
		return 0, nil, nil
	}
	f := ctx.File
	st := ctx.Styles

	rows, err := f.GetRows(sheet)
	if err != nil {
		return 0, nil, fmt.Errorf("sheet %q: %w", sheet, err)
	}
	if len(rows) == 0 {
		return 0, nil, nil
	}

	idxMap := BuildHeaderIndex(rows[0])
	cols := ctx.Config.DividendsCols

	dateCol := FindCol(idxMap, cols.Date)
	if dateCol == -1 {
		return 0, nil, fmt.Errorf("sheet %q: missing required date column %q", sheet, cols.Date)
	}
	symCol := FindCol(idxMap, cols.Symbol)
	entityCol := FindCol(idxMap, cols.EntityName)
	countryCol := FindCol(idxMap, cols.Country)
	countryCodeCol := FindCol(idxMap, cols.CountryCode)
	tinCol := FindCol(idxMap, cols.TaxpayerID)
	headCol := FindCol(idxMap, cols.IncomeHead)
	dtaaCol := FindCol(idxMap, cols.ArticleDTAA)
	relSecCol := FindCol(idxMap, cols.ReliefSection)
	grossCol := FindCol(idxMap, cols.GrossDividendUSD)
	if grossCol == -1 {
		return 0, nil, fmt.Errorf("sheet %q: missing required gross dividend column %q", sheet, cols.GrossDividendUSD)
	}
	taxCol := FindCol(idxMap, cols.TaxWithheldUSD)
	netCol := FindCol(idxMap, cols.NetDividendUSD)
	taxIndCol := FindCol(idxMap, cols.TaxPayableIndiaINR)

	baseCols := len(rows[0])
	outHeaders := []string{
		"Rate Target Date", "SBI Rate Date", "SBI TT Buy Rate",
		"Gross Dividend (INR)", "Tax Withheld (INR)", "Net Dividend (INR)",
	}
	for i, h := range outHeaders {
		_ = f.SetCellValue(sheet, CellName(baseCols+i+1, 1), h)
	}
	_ = f.SetCellStyle(sheet, CellName(baseCols+1, 1), CellName(baseCols+len(outHeaders), 1), st.Header)
	_ = f.SetRowHeight(sheet, 1, 26)

	var entries []EnrichedDividend
	lastDataRow := 1

	var sumGrossUSD, sumTaxUSD, sumNetUSD float64
	var sumGrossINR, sumTaxINR, sumNetINR float64

	for rIdx := 1; rIdx < len(rows); rIdx++ {
		row := rows[rIdx]
		if IsEmptyRow(row) {
			continue
		}
		excelRow := rIdx + 1
		rawDate := GetCell(row, dateCol)
		if strings.TrimSpace(rawDate) == "" {
			continue
		}
		divDate, err := ParseExcelDate(f, sheet, CellName(dateCol+1, excelRow), rawDate)
		if err != nil {
			return 0, nil, fmt.Errorf("sheet %q row %d: %w", sheet, excelRow, err)
		}

		res, err := ctx.Store.Lookup(divDate, ctx.Mode)
		if err != nil {
			return 0, nil, fmt.Errorf("sheet %q row %d: %w", sheet, excelRow, err)
		}
		if res.FallbackDays > 0 {
			ctx.Fallbacks = append(ctx.Fallbacks, FallbackRecord{
				Sheet: sheet, Row: excelRow, RequestedDate: res.RequestedDate,
				TargetDate: res.TargetDate, EffectiveDate: res.EffectiveDate,
				FallbackDays: res.FallbackDays, Rate: res.Rate,
			})
		}

		grossUSD, _, err := ParseAmount(GetCell(row, grossCol))
		if err != nil {
			return 0, nil, fmt.Errorf("sheet %q row %d gross dividend: %w", sheet, excelRow, err)
		}
		taxUSD, hasTax, err := ParseAmount(GetCell(row, taxCol))
		if err != nil {
			return 0, nil, fmt.Errorf("sheet %q row %d tax withheld: %w", sheet, excelRow, err)
		}
		if !hasTax && grossUSD > 0 {
			taxUSD = Round2(grossUSD * DefaultForeignDividendTaxRate)
			if taxCol != -1 {
				c := CellName(taxCol+1, excelRow)
				if ctx.ValuesOnly {
					_ = f.SetCellValue(sheet, c, taxUSD)
				} else {
					grossCell := CellName(grossCol+1, excelRow)
					_ = f.SetCellFormula(sheet, c, fmt.Sprintf("ROUND(%s*0.25,2)", grossCell))
				}
				_ = f.SetCellStyle(sheet, c, c, st.Currency)
			}
		}
		netUSD, hasNet, err := ParseAmount(GetCell(row, netCol))
		if err != nil {
			return 0, nil, fmt.Errorf("sheet %q row %d net dividend: %w", sheet, excelRow, err)
		}
		if !hasNet && grossUSD > 0 {
			netUSD = Round2(grossUSD - taxUSD)
			if netCol != -1 {
				c := CellName(netCol+1, excelRow)
				if ctx.ValuesOnly {
					_ = f.SetCellValue(sheet, c, netUSD)
				} else {
					grossCell := CellName(grossCol+1, excelRow)
					if taxCol != -1 {
						taxCell := CellName(taxCol+1, excelRow)
						_ = f.SetCellFormula(sheet, c, fmt.Sprintf("ROUND(%s-%s,2)", grossCell, taxCell))
					} else {
						_ = f.SetCellFormula(sheet, c, fmt.Sprintf("ROUND(%s*0.75,2)", grossCell))
					}
				}
				_ = f.SetCellStyle(sheet, c, c, st.Currency)
			}
		}

		targetCell := CellName(baseCols+1, excelRow)
		effCell := CellName(baseCols+2, excelRow)
		rateCell := CellName(baseCols+3, excelRow)
		grossINRCell := CellName(baseCols+4, excelRow)
		taxINRCell := CellName(baseCols+5, excelRow)
		netINRCell := CellName(baseCols+6, excelRow)

		_ = f.SetCellValue(sheet, targetCell, res.TargetDate)
		_ = f.SetCellValue(sheet, effCell, res.EffectiveDate)
		_ = f.SetCellValue(sheet, rateCell, res.Rate)
		_ = f.SetCellStyle(sheet, targetCell, effCell, st.Date)
		_ = f.SetCellStyle(sheet, rateCell, rateCell, st.Rate)

		grossINR := Round2(grossUSD * res.Rate)
		taxINR := Round2(taxUSD * res.Rate)
		netINR := Round2(netUSD * res.Rate)

		WriteINRCell(f, sheet, grossINRCell, grossCol, excelRow, rateCell, grossINR, ctx.ValuesOnly)
		WriteINRCell(f, sheet, taxINRCell, taxCol, excelRow, rateCell, taxINR, ctx.ValuesOnly)
		WriteINRCell(f, sheet, netINRCell, netCol, excelRow, rateCell, netINR, ctx.ValuesOnly)
		_ = f.SetCellStyle(sheet, grossINRCell, netINRCell, st.Currency)

		sumGrossUSD += grossUSD
		sumTaxUSD += taxUSD
		sumNetUSD += netUSD
		sumGrossINR += grossINR
		sumTaxINR += taxINR
		sumNetINR += netINR

		taxPayInd, _, _ := ParseAmount(GetCell(row, taxIndCol))
		order, label := AdvanceTaxPeriod(divDate)
		entries = append(entries, EnrichedDividend{
			Date:               divDate,
			FY:                 IndianFinancialYear(divDate),
			BucketOrder:        order,
			BucketLabel:        label,
			Country:            DefaultStr(strings.TrimSpace(GetCell(row, countryCol)), "Unknown"),
			CountryCode:        strings.TrimSpace(GetCell(row, countryCodeCol)),
			TaxpayerID:         strings.TrimSpace(GetCell(row, tinCol)),
			IncomeHead:         DefaultStr(strings.TrimSpace(GetCell(row, headCol)), "OS"),
			ArticleDTAA:        DefaultStr(strings.TrimSpace(GetCell(row, dtaaCol)), "Article 10(2)"),
			ReliefSection:      DefaultStr(strings.TrimSpace(GetCell(row, relSecCol)), "90"),
			Symbol:             strings.TrimSpace(GetCell(row, symCol)),
			EntityName:         strings.TrimSpace(GetCell(row, entityCol)),
			GrossUSD:           grossUSD,
			TaxWithheldUSD:     taxUSD,
			GrossINR:           grossINR,
			TaxWithheldINR:     taxINR,
			NetINR:             netINR,
			TaxPayableIndiaINR: Round2(taxPayInd),
		})
		lastDataRow = excelRow
	}

	if len(entries) > 0 {
		totalRow := lastDataRow + 1
		_ = f.SetCellValue(sheet, CellName(1, totalRow), "Total")
		_ = f.SetCellStyle(sheet, CellName(1, totalRow), CellName(baseCols+len(outHeaders), totalRow), st.TotalLabel)

		WriteTotalCell(f, sheet, grossCol+1, 2, lastDataRow, totalRow, Round2(sumGrossUSD), true, ctx.ValuesOnly, st.TotalCurr)
		WriteTotalCell(f, sheet, taxCol+1, 2, lastDataRow, totalRow, Round2(sumTaxUSD), taxCol != -1, ctx.ValuesOnly, st.TotalCurr)
		WriteTotalCell(f, sheet, netCol+1, 2, lastDataRow, totalRow, Round2(sumNetUSD), netCol != -1, ctx.ValuesOnly, st.TotalCurr)
		WriteTotalCell(f, sheet, baseCols+4, 2, lastDataRow, totalRow, Round2(sumGrossINR), true, ctx.ValuesOnly, st.TotalCurr)
		WriteTotalCell(f, sheet, baseCols+5, 2, lastDataRow, totalRow, Round2(sumTaxINR), true, ctx.ValuesOnly, st.TotalCurr)
		WriteTotalCell(f, sheet, baseCols+6, 2, lastDataRow, totalRow, Round2(sumNetINR), true, ctx.ValuesOnly, st.TotalCurr)
	}

	ApplyColWidths(f, sheet, baseCols+1, []float64{16, 14, 15, 20, 18, 18})
	_ = FreezeHeader(f, sheet)

	ctx.Dividends = entries

	var summaries []SummaryItem
	if len(entries) > 0 {
		if err := buildDividendSummarySheet(f, entries, ctx.ValuesOnly, st); err != nil {
			return len(entries), nil, fmt.Errorf("build Dividend Summary: %w", err)
		}
		summaries = append(summaries,
			SummaryItem{
				Section:  s.Name(),
				Schedule: "Schedule OS / FSI",
				Metric:   "Total Gross Foreign Dividends (INR)",
				Amount:   Round2(sumGrossINR),
				Notes:    fmt.Sprintf("Across %d dividend entry(s); see 'Dividend Summary' tab", len(entries)),
			},
			SummaryItem{
				Section:  s.Name(),
				Schedule: "Schedule TR / Form 67",
				Metric:   "Total Foreign Tax Withheld (INR)",
				Amount:   Round2(sumTaxINR),
				Notes:    "Eligible for DTAA foreign tax credit review",
			},
		)
	}
	return len(entries), summaries, nil
}

func buildDividendSummarySheet(f *excelize.File, divs []EnrichedDividend, valuesOnly bool, s *Styles) error {
	const sheet = "Dividend Summary"
	if err := RecreateSheet(f, sheet); err != nil {
		return err
	}

	row := 1
	_ = f.SetCellValue(sheet, CellName(1, row), "ITR Schedule OS — Dividend Income by Financial Year & Advance Tax Period")
	_ = f.SetCellStyle(sheet, CellName(1, row), CellName(8, row), s.Section)
	_ = f.SetRowHeight(sheet, row, 24)
	row++

	osHeaders := []string{
		"Financial Year", "Advance Tax Period", "Count",
		"Gross Dividend (USD)", "Tax Withheld (USD)",
		"Gross Dividend (INR)", "Tax Withheld (INR)", "Net Dividend (INR)",
	}
	for i, h := range osHeaders {
		_ = f.SetCellValue(sheet, CellName(i+1, row), h)
	}
	_ = f.SetCellStyle(sheet, CellName(1, row), CellName(len(osHeaders), row), s.Header)
	_ = f.SetRowHeight(sheet, row, 24)
	row++

	type osKey struct {
		fy    string
		order int
		label string
	}
	type agg struct {
		count    int
		grossUSD float64
		taxUSD   float64
		grossINR float64
		taxINR   float64
		netINR   float64
	}
	osMap := make(map[osKey]*agg)
	for _, d := range divs {
		k := osKey{fy: d.FY, order: d.BucketOrder, label: d.BucketLabel}
		a := osMap[k]
		if a == nil {
			a = &agg{}
			osMap[k] = a
		}
		a.count++
		a.grossUSD += d.GrossUSD
		a.taxUSD += d.TaxWithheldUSD
		a.grossINR += d.GrossINR
		a.taxINR += d.TaxWithheldINR
		a.netINR += d.NetINR
	}

	osKeys := make([]osKey, 0, len(osMap))
	for k := range osMap {
		osKeys = append(osKeys, k)
	}
	sort.Slice(osKeys, func(i, j int) bool {
		if osKeys[i].fy != osKeys[j].fy {
			return osKeys[i].fy < osKeys[j].fy
		}
		return osKeys[i].order < osKeys[j].order
	})

	osStart := row
	var tCount int
	var tGUSD, tTUSD, tGINR, tTINR, tNINR float64
	for _, k := range osKeys {
		a := osMap[k]
		_ = f.SetCellValue(sheet, CellName(1, row), k.fy)
		_ = f.SetCellValue(sheet, CellName(2, row), k.label)
		_ = f.SetCellValue(sheet, CellName(3, row), a.count)
		_ = f.SetCellValue(sheet, CellName(4, row), Round2(a.grossUSD))
		_ = f.SetCellValue(sheet, CellName(5, row), Round2(a.taxUSD))
		_ = f.SetCellValue(sheet, CellName(6, row), Round2(a.grossINR))
		_ = f.SetCellValue(sheet, CellName(7, row), Round2(a.taxINR))
		_ = f.SetCellValue(sheet, CellName(8, row), Round2(a.netINR))
		_ = f.SetCellStyle(sheet, CellName(3, row), CellName(3, row), s.IntCenter)
		_ = f.SetCellStyle(sheet, CellName(4, row), CellName(8, row), s.Currency)
		tCount += a.count
		tGUSD += a.grossUSD
		tTUSD += a.taxUSD
		tGINR += a.grossINR
		tTINR += a.taxINR
		tNINR += a.netINR
		row++
	}
	osEnd := row - 1
	_ = f.SetCellValue(sheet, CellName(1, row), "Grand Total")
	_ = f.SetCellStyle(sheet, CellName(1, row), CellName(8, row), s.TotalLabel)
	_ = f.SetCellValue(sheet, CellName(3, row), tCount)
	WriteTotalCell(f, sheet, 4, osStart, osEnd, row, Round2(tGUSD), true, valuesOnly, s.TotalCurr)
	WriteTotalCell(f, sheet, 5, osStart, osEnd, row, Round2(tTUSD), true, valuesOnly, s.TotalCurr)
	WriteTotalCell(f, sheet, 6, osStart, osEnd, row, Round2(tGINR), true, valuesOnly, s.TotalCurr)
	WriteTotalCell(f, sheet, 7, osStart, osEnd, row, Round2(tTINR), true, valuesOnly, s.TotalCurr)
	WriteTotalCell(f, sheet, 8, osStart, osEnd, row, Round2(tNINR), true, valuesOnly, s.TotalCurr)

	row += 3
	_ = f.SetCellValue(sheet, CellName(1, row), "ITR Schedule FSI / Form 67 — Dividends by FY, Country & Entity")
	_ = f.SetCellStyle(sheet, CellName(1, row), CellName(9, row), s.Section)
	_ = f.SetRowHeight(sheet, row, 24)
	row++

	fsiHeaders := []string{
		"Financial Year", "Country", "Symbol", "Entity Name",
		"Gross Dividend (USD)", "Tax Withheld (USD)",
		"Gross Dividend (INR)", "Tax Withheld (INR)", "Net Dividend (INR)",
	}
	for i, h := range fsiHeaders {
		_ = f.SetCellValue(sheet, CellName(i+1, row), h)
	}
	_ = f.SetCellStyle(sheet, CellName(1, row), CellName(len(fsiHeaders), row), s.Header)
	_ = f.SetRowHeight(sheet, row, 24)
	row++

	type fsiKey struct {
		fy      string
		country string
		symbol  string
		entity  string
	}
	fsiMap := make(map[fsiKey]*agg)
	for _, d := range divs {
		k := fsiKey{fy: d.FY, country: d.Country, symbol: d.Symbol, entity: d.EntityName}
		a := fsiMap[k]
		if a == nil {
			a = &agg{}
			fsiMap[k] = a
		}
		a.grossUSD += d.GrossUSD
		a.taxUSD += d.TaxWithheldUSD
		a.grossINR += d.GrossINR
		a.taxINR += d.TaxWithheldINR
		a.netINR += d.NetINR
	}

	fsiKeys := make([]fsiKey, 0, len(fsiMap))
	for k := range fsiMap {
		fsiKeys = append(fsiKeys, k)
	}
	sort.Slice(fsiKeys, func(i, j int) bool {
		if fsiKeys[i].fy != fsiKeys[j].fy {
			return fsiKeys[i].fy < fsiKeys[j].fy
		}
		if fsiKeys[i].country != fsiKeys[j].country {
			return fsiKeys[i].country < fsiKeys[j].country
		}
		return fsiKeys[i].symbol < fsiKeys[j].symbol
	})

	fsiStart := row
	for _, k := range fsiKeys {
		a := fsiMap[k]
		_ = f.SetCellValue(sheet, CellName(1, row), k.fy)
		_ = f.SetCellValue(sheet, CellName(2, row), k.country)
		_ = f.SetCellValue(sheet, CellName(3, row), k.symbol)
		_ = f.SetCellValue(sheet, CellName(4, row), k.entity)
		_ = f.SetCellValue(sheet, CellName(5, row), Round2(a.grossUSD))
		_ = f.SetCellValue(sheet, CellName(6, row), Round2(a.taxUSD))
		_ = f.SetCellValue(sheet, CellName(7, row), Round2(a.grossINR))
		_ = f.SetCellValue(sheet, CellName(8, row), Round2(a.taxINR))
		_ = f.SetCellValue(sheet, CellName(9, row), Round2(a.netINR))
		_ = f.SetCellStyle(sheet, CellName(5, row), CellName(9, row), s.Currency)
		row++
	}
	fsiEnd := row - 1
	_ = f.SetCellValue(sheet, CellName(1, row), "Grand Total")
	_ = f.SetCellStyle(sheet, CellName(1, row), CellName(9, row), s.TotalLabel)
	WriteTotalCell(f, sheet, 5, fsiStart, fsiEnd, row, Round2(tGUSD), true, valuesOnly, s.TotalCurr)
	WriteTotalCell(f, sheet, 6, fsiStart, fsiEnd, row, Round2(tTUSD), true, valuesOnly, s.TotalCurr)
	WriteTotalCell(f, sheet, 7, fsiStart, fsiEnd, row, Round2(tGINR), true, valuesOnly, s.TotalCurr)
	WriteTotalCell(f, sheet, 8, fsiStart, fsiEnd, row, Round2(tTINR), true, valuesOnly, s.TotalCurr)
	WriteTotalCell(f, sheet, 9, fsiStart, fsiEnd, row, Round2(tNINR), true, valuesOnly, s.TotalCurr)

	ApplyColWidths(f, sheet, 1, []float64{15, 19, 10, 24, 20, 18, 20, 18, 18})
	return nil
}

func (s *foreignDividendsSection) WriteTemplate(f *excelize.File, cfg config.Config, st *Styles) error {
	sheet := cfg.DividendsSheet
	if err := ensureSheet(f, sheet); err != nil {
		return err
	}
	c := cfg.DividendsCols
	headers := []string{
		c.Date, c.Symbol, c.EntityName, c.Country, c.CountryCode, c.TaxpayerID, c.IncomeHead, c.ArticleDTAA, c.ReliefSection,
		c.GrossDividendUSD, c.TaxWithheldUSD, c.NetDividendUSD, c.TaxPayableIndiaINR, c.Notes,
	}
	if err := WriteHeaderRow(f, sheet, headers, st.Header); err != nil {
		return err
	}

	rows := []struct {
		date        string
		symbol      string
		entity      string
		country     string
		countryCode string
		tin         string
		head        string
		dtaa        string
		relSec      string
		gross       float64
		notes       string
	}{
		{"2024-05-15", "AAPL", "Apple Inc.", "United States", "2", "", "OS", "Article 10(2)", "90", 25.00, "Q1 FY24-25 dividend (up to 15 Jun)"},
		{"2024-09-12", "MSFT", "Microsoft Corporation", "United States", "2", "", "OS", "Article 10(2)", "90", 37.50, "Q2 FY24-25 dividend (16 Jun - 15 Sep)"},
		{"2024-12-12", "MSFT", "Microsoft Corporation", "United States", "2", "", "OS", "Article 10(2)", "90", 41.50, "Q3 FY24-25 dividend (16 Sep - 15 Dec)"},
		{"2025-03-20", "AAPL", "Apple Inc.", "United States", "2", "", "OS", "Article 10(2)", "90", 15.00, "Q4 FY24-25 dividend (16 Mar - 31 Mar)"},
	}

	for i, row := range rows {
		r := i + 2
		_ = f.SetCellValue(sheet, CellName(1, r), MustDate(row.date))
		_ = f.SetCellStyle(sheet, CellName(1, r), CellName(1, r), st.Date)
		_ = f.SetCellValue(sheet, CellName(2, r), row.symbol)
		_ = f.SetCellValue(sheet, CellName(3, r), row.entity)
		_ = f.SetCellValue(sheet, CellName(4, r), row.country)
		_ = f.SetCellValue(sheet, CellName(5, r), row.countryCode)
		_ = f.SetCellValue(sheet, CellName(6, r), row.tin)
		_ = f.SetCellValue(sheet, CellName(7, r), row.head)
		_ = f.SetCellValue(sheet, CellName(8, r), row.dtaa)
		_ = f.SetCellValue(sheet, CellName(9, r), row.relSec)
		_ = f.SetCellValue(sheet, CellName(10, r), row.gross)
		_ = f.SetCellFormula(sheet, CellName(11, r), fmt.Sprintf("ROUND(J%d*0.25,2)", r))
		_ = f.SetCellFormula(sheet, CellName(12, r), fmt.Sprintf("ROUND(J%d-K%d,2)", r, r))
		_ = f.SetCellStyle(sheet, CellName(10, r), CellName(13, r), st.Currency)
		_ = f.SetCellValue(sheet, CellName(14, r), row.notes)
	}

	ApplyColWidths(f, sheet, 1, []float64{14, 10, 24, 16, 14, 18, 14, 16, 14, 20, 18, 18, 22, 36})
	return FreezeHeader(f, sheet)
}
