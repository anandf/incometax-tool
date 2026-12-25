package sections

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/anandf/incometax-tool/internal/config"
	"github.com/anandf/incometax-tool/internal/sbirates"
	"github.com/xuri/excelize/v2"
)

type foreignHoldingsSection struct{}

func init() {
	Register(&foreignHoldingsSection{})
}

func (s *foreignHoldingsSection) ID() string   { return "foreign-holdings" }
func (s *foreignHoldingsSection) Name() string { return "Foreign Holdings (Schedule FA)" }
func (s *foreignHoldingsSection) Order() int       { return 30 }
func (s *foreignHoldingsSection) RequiresFX() bool { return true }
func (s *foreignHoldingsSection) InputSheet(cfg config.Config) string {
	return cfg.HoldingsSheet
}

func (s *foreignHoldingsSection) HasData(ctx *Context) bool {
	return FindSheetName(ctx.File, ctx.Config.HoldingsSheet) != "" ||
		len(ctx.Transactions) > 0 ||
		len(ctx.Dividends) > 0
}

func (s *foreignHoldingsSection) Process(ctx *Context) (int, []SummaryItem, error) {
	sheet := FindSheetName(ctx.File, ctx.Config.HoldingsSheet)
	var holds []EnrichedHolding

	if sheet != "" {
		entries, err := processHoldingsSheet(ctx, sheet)
		if err != nil {
			return 0, nil, err
		}
		holds = entries
		ctx.Holdings = holds
	}

	if len(holds) > 0 || len(ctx.Transactions) > 0 || len(ctx.Dividends) > 0 {
		if err := buildScheduleFASummarySheet(ctx.File, holds, ctx.Transactions, ctx.Dividends, ctx.CalendarYear, ctx.Styles); err != nil {
			return len(holds), nil, fmt.Errorf("build Schedule FA Summary: %w", err)
		}
	}

	var summaries []SummaryItem
	if len(holds) > 0 {
		var closingINR float64
		for _, h := range holds {
			closingINR += h.ClosingINR
		}
		summaries = append(summaries, SummaryItem{
			Section:  s.Name(),
			Schedule: "Schedule FA (Table A3)",
			Metric:   "Total Foreign Assets Closing Value (INR)",
			Amount:   Round2(closingINR),
			Notes:    fmt.Sprintf("Across %d holding(s); exact-date SBI TT Buying rates applied", len(holds)),
		})
	}
	return len(holds), summaries, nil
}

func processHoldingsSheet(ctx *Context, sheet string) ([]EnrichedHolding, error) {
	f := ctx.File
	st := ctx.Styles
	rows, err := f.GetRows(sheet)
	if err != nil {
		return nil, fmt.Errorf("sheet %q: %w", sheet, err)
	}
	if len(rows) == 0 {
		return nil, nil
	}

	idxMap := BuildHeaderIndex(rows[0])
	cols := ctx.Config.HoldingsCols

	symCol := FindCol(idxMap, cols.Symbol)
	entityCol := FindCol(idxMap, cols.EntityName)
	addrCol := FindCol(idxMap, cols.EntityAddress)
	countryCol := FindCol(idxMap, cols.Country)
	natureCol := FindCol(idxMap, cols.NatureOfInterest)
	acqDateCol := FindCol(idxMap, cols.AcquisitionDate)
	initUSDCol := FindCol(idxMap, cols.InitialValueUSD)
	peakDateCol := FindCol(idxMap, cols.PeakDate)
	peakUSDCol := FindCol(idxMap, cols.PeakValueUSD)
	closeDateCol := FindCol(idxMap, cols.ClosingDate)
	closeUSDCol := FindCol(idxMap, cols.ClosingValueUSD)
	grossDivCol := FindCol(idxMap, cols.GrossDividendsUSD)
	grossSaleCol := FindCol(idxMap, cols.GrossSaleProceedsUSD)

	baseCols := len(rows[0])
	outHeaders := []string{
		"Acq. Rate Date", "Acq. TT Rate", "Initial Value (INR)",
		"Peak Rate Date", "Peak TT Rate", "Peak Value (INR)",
		"Closing Rate Date", "Closing TT Rate", "Closing Value (INR)",
	}
	for i, h := range outHeaders {
		_ = f.SetCellValue(sheet, CellName(baseCols+i+1, 1), h)
	}
	_ = f.SetCellStyle(sheet, CellName(baseCols+1, 1), CellName(baseCols+len(outHeaders), 1), st.Header)
	_ = f.SetRowHeight(sheet, 1, 26)

	var entries []EnrichedHolding

	for rIdx := 1; rIdx < len(rows); rIdx++ {
		row := rows[rIdx]
		if IsEmptyRow(row) {
			continue
		}
		excelRow := rIdx + 1
		h := EnrichedHolding{
			Symbol:           strings.TrimSpace(GetCell(row, symCol)),
			EntityName:       strings.TrimSpace(GetCell(row, entityCol)),
			EntityAddress:    strings.TrimSpace(GetCell(row, addrCol)),
			Country:          DefaultStr(strings.TrimSpace(GetCell(row, countryCol)), "Unknown"),
			NatureOfInterest: strings.TrimSpace(GetCell(row, natureCol)),
		}
		if h.Symbol == "" && h.EntityName == "" {
			continue
		}

		// Asset valuation dates in Schedule FA always use exact date (with prior business day fallback).
		convertVal := func(dateColIdx, usdColIdx, outStartCol int, fieldName string) (time.Time, bool, float64, float64, float64, error) {
			rawDate := strings.TrimSpace(GetCell(row, dateColIdx))
			usdVal, _, err := ParseAmount(GetCell(row, usdColIdx))
			if err != nil {
				return time.Time{}, false, 0, 0, 0, fmt.Errorf("sheet %q row %d %s USD: %w", sheet, excelRow, fieldName, err)
			}
			if rawDate == "" {
				return time.Time{}, false, usdVal, 0, 0, nil
			}
			dt, err := ParseExcelDate(f, sheet, CellName(dateColIdx+1, excelRow), rawDate)
			if err != nil {
				return time.Time{}, false, 0, 0, 0, fmt.Errorf("sheet %q row %d %s date: %w", sheet, excelRow, fieldName, err)
			}
			res, err := ctx.Store.Lookup(dt, sbirates.ModeExactDate)
			if err != nil {
				return time.Time{}, false, 0, 0, 0, fmt.Errorf("sheet %q row %d %s: %w", sheet, excelRow, fieldName, err)
			}
			if res.FallbackDays > 0 {
				ctx.Fallbacks = append(ctx.Fallbacks, FallbackRecord{
					Sheet: sheet, Row: excelRow, RequestedDate: res.RequestedDate,
					TargetDate: res.TargetDate, EffectiveDate: res.EffectiveDate,
					FallbackDays: res.FallbackDays, Rate: res.Rate,
				})
			}

			dCell := CellName(outStartCol, excelRow)
			rCell := CellName(outStartCol+1, excelRow)
			inrCell := CellName(outStartCol+2, excelRow)
			inrVal := Round2(usdVal * res.Rate)

			_ = f.SetCellValue(sheet, dCell, res.EffectiveDate)
			_ = f.SetCellValue(sheet, rCell, res.Rate)
			WriteINRCell(f, sheet, inrCell, usdColIdx, excelRow, rCell, inrVal, ctx.ValuesOnly)

			_ = f.SetCellStyle(sheet, dCell, dCell, st.Date)
			_ = f.SetCellStyle(sheet, rCell, rCell, st.Rate)
			_ = f.SetCellStyle(sheet, inrCell, inrCell, st.Currency)

			return dt, true, usdVal, inrVal, res.Rate, nil
		}

		h.AcqDate, h.HasAcqDate, h.InitialUSD, h.InitialINR, _, err = convertVal(acqDateCol, initUSDCol, baseCols+1, "acquisition")
		if err != nil {
			return nil, err
		}
		h.PeakDate, h.HasPeakDate, h.PeakUSD, h.PeakINR, _, err = convertVal(peakDateCol, peakUSDCol, baseCols+4, "peak")
		if err != nil {
			return nil, err
		}
		h.ClosingDate, h.HasClosingDate, h.ClosingUSD, h.ClosingINR, h.DivRate, err = convertVal(closeDateCol, closeUSDCol, baseCols+7, "closing")
		if err != nil {
			return nil, err
		}
		h.SaleRate = h.DivRate

		if divUSD, ok, err := ParseAmount(GetCell(row, grossDivCol)); err != nil {
			return nil, fmt.Errorf("sheet %q row %d gross dividends: %w", sheet, excelRow, err)
		} else if ok {
			h.GrossDividendsUSD = divUSD
			h.HasGrossDividends = true
		}
		if saleUSD, ok, err := ParseAmount(GetCell(row, grossSaleCol)); err != nil {
			return nil, fmt.Errorf("sheet %q row %d gross sale proceeds: %w", sheet, excelRow, err)
		} else if ok {
			h.GrossSaleProceedsUSD = saleUSD
			h.HasGrossSales = true
		}

		entries = append(entries, h)
	}

	ApplyColWidths(f, sheet, baseCols+1, []float64{15, 13, 18, 15, 13, 18, 16, 14, 18})
	_ = FreezeHeader(f, sheet)
	return entries, nil
}

func buildScheduleFASummarySheet(f *excelize.File, holds []EnrichedHolding, txs []EnrichedTx, divs []EnrichedDividend, calendarYear int, s *Styles) error {
	const sheet = "Schedule FA Summary"
	if err := RecreateSheet(f, sheet); err != nil {
		return err
	}

	title := "ITR Schedule FA (Table A3) — Foreign Equity & Debt Interests Summary"
	if calendarYear > 0 {
		title = fmt.Sprintf("%s (Calendar Year %d)", title, calendarYear)
	}
	_ = f.SetCellValue(sheet, "A1", title)
	_ = f.SetCellStyle(sheet, "A1", "P1", s.Section)
	_ = f.SetRowHeight(sheet, 1, 24)

	divBySym := make(map[string]float64)
	for _, d := range divs {
		if calendarYear > 0 && d.Date.Year() != calendarYear {
			continue
		}
		divBySym[strings.ToUpper(d.Symbol)] += d.GrossINR
	}
	saleBySym := make(map[string]float64)
	for _, t := range txs {
		if calendarYear > 0 && t.Date.Year() != calendarYear {
			continue
		}
		if strings.Contains(t.Type, "SELL") {
			saleBySym[strings.ToUpper(t.Symbol)] += t.GrossINR
		}
	}

	if len(holds) > 0 {
		headers := []string{
			"Country", "Entity Name", "Entity Address", "Symbol", "Nature of Interest",
			"Date of Acquisition", "Initial Value (USD)", "Initial Value (INR)",
			"Peak Date", "Peak Value (USD)", "Peak Value (INR)",
			"Closing Date", "Closing Value (USD)", "Closing Value (INR)",
			"Total Gross Amount Paid/Credited (INR)", "Total Gross Proceeds from Sale/Redemption (INR)",
		}
		for i, h := range headers {
			_ = f.SetCellValue(sheet, CellName(i+1, 2), h)
		}
		_ = f.SetCellStyle(sheet, "A2", CellName(len(headers), 2), s.Header)
		_ = f.SetRowHeight(sheet, 2, 30)

		row := 3
		for _, h := range holds {
			symKey := strings.ToUpper(h.Symbol)
			grossDivINR := divBySym[symKey]
			if h.HasGrossDividends && h.DivRate > 0 {
				grossDivINR = Round2(h.GrossDividendsUSD * h.DivRate)
			}
			grossSaleINR := saleBySym[symKey]
			if h.HasGrossSales && h.SaleRate > 0 {
				grossSaleINR = Round2(h.GrossSaleProceedsUSD * h.SaleRate)
			}

			_ = f.SetCellValue(sheet, CellName(1, row), h.Country)
			_ = f.SetCellValue(sheet, CellName(2, row), h.EntityName)
			_ = f.SetCellValue(sheet, CellName(3, row), h.EntityAddress)
			_ = f.SetCellValue(sheet, CellName(4, row), h.Symbol)
			_ = f.SetCellValue(sheet, CellName(5, row), h.NatureOfInterest)
			if h.HasAcqDate {
				_ = f.SetCellValue(sheet, CellName(6, row), h.AcqDate)
				_ = f.SetCellStyle(sheet, CellName(6, row), CellName(6, row), s.Date)
			}
			_ = f.SetCellValue(sheet, CellName(7, row), Round2(h.InitialUSD))
			_ = f.SetCellValue(sheet, CellName(8, row), Round2(h.InitialINR))
			if h.HasPeakDate {
				_ = f.SetCellValue(sheet, CellName(9, row), h.PeakDate)
				_ = f.SetCellStyle(sheet, CellName(9, row), CellName(9, row), s.Date)
			}
			_ = f.SetCellValue(sheet, CellName(10, row), Round2(h.PeakUSD))
			_ = f.SetCellValue(sheet, CellName(11, row), Round2(h.PeakINR))
			if h.HasClosingDate {
				_ = f.SetCellValue(sheet, CellName(12, row), h.ClosingDate)
				_ = f.SetCellStyle(sheet, CellName(12, row), CellName(12, row), s.Date)
			}
			_ = f.SetCellValue(sheet, CellName(13, row), Round2(h.ClosingUSD))
			_ = f.SetCellValue(sheet, CellName(14, row), Round2(h.ClosingINR))
			_ = f.SetCellValue(sheet, CellName(15, row), Round2(grossDivINR))
			_ = f.SetCellValue(sheet, CellName(16, row), Round2(grossSaleINR))

			_ = f.SetCellStyle(sheet, CellName(7, row), CellName(8, row), s.Currency)
			_ = f.SetCellStyle(sheet, CellName(10, row), CellName(11, row), s.Currency)
			_ = f.SetCellStyle(sheet, CellName(13, row), CellName(16, row), s.Currency)
			row++
		}
		ApplyColWidths(f, sheet, 1, []float64{15, 22, 34, 10, 20, 16, 16, 16, 14, 16, 16, 14, 16, 16, 22, 24})
		return nil
	}

	// Fallback derived summary when no Holdings sheet was provided.
	headers := []string{
		"Country", "Symbol", "Entity Name", "Earliest Acquisition Date",
		"Total Buy/Vest Qty", "Total Buy/Vest Cost (INR)",
		"Total Sell Qty", "Total Sale Proceeds (INR)", "Total Gross Dividends (INR)",
	}
	for i, h := range headers {
		_ = f.SetCellValue(sheet, CellName(i+1, 2), h)
	}
	_ = f.SetCellStyle(sheet, "A2", CellName(len(headers), 2), s.Header)
	_ = f.SetRowHeight(sheet, 2, 28)

	type derived struct {
		country string
		symbol  string
		entity  string
		minDate time.Time
		hasDate bool
		buyQty  float64
		buyINR  float64
		sellQty float64
		sellINR float64
		divINR  float64
	}
	bySym := make(map[string]*derived)
	ensure := func(sym, country, entity string) *derived {
		key := strings.ToUpper(sym)
		d := bySym[key]
		if d == nil {
			d = &derived{symbol: sym, country: DefaultStr(country, "Unknown"), entity: entity}
			bySym[key] = d
		}
		if d.country == "Unknown" && country != "" {
			d.country = country
		}
		if d.entity == "" && entity != "" {
			d.entity = entity
		}
		return d
	}

	for _, t := range txs {
		if calendarYear > 0 && t.Date.Year() != calendarYear {
			continue
		}
		d := ensure(t.Symbol, t.Country, t.EntityName)
		if strings.Contains(t.Type, "SELL") {
			d.sellQty += t.Quantity
			d.sellINR += t.GrossINR
		} else {
			d.buyQty += t.Quantity
			d.buyINR += t.GrossINR
			if !d.hasDate || t.Date.Before(d.minDate) {
				d.minDate = t.Date
				d.hasDate = true
			}
		}
	}
	for _, dv := range divs {
		if calendarYear > 0 && dv.Date.Year() != calendarYear {
			continue
		}
		d := ensure(dv.Symbol, dv.Country, dv.EntityName)
		d.divINR += dv.GrossINR
	}

	keys := make([]string, 0, len(bySym))
	for k := range bySym {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	row := 3
	for _, k := range keys {
		d := bySym[k]
		_ = f.SetCellValue(sheet, CellName(1, row), d.country)
		_ = f.SetCellValue(sheet, CellName(2, row), d.symbol)
		_ = f.SetCellValue(sheet, CellName(3, row), d.entity)
		if d.hasDate {
			_ = f.SetCellValue(sheet, CellName(4, row), d.minDate)
			_ = f.SetCellStyle(sheet, CellName(4, row), CellName(4, row), s.Date)
		}
		_ = f.SetCellValue(sheet, CellName(5, row), d.buyQty)
		_ = f.SetCellValue(sheet, CellName(6, row), Round2(d.buyINR))
		_ = f.SetCellValue(sheet, CellName(7, row), d.sellQty)
		_ = f.SetCellValue(sheet, CellName(8, row), Round2(d.sellINR))
		_ = f.SetCellValue(sheet, CellName(9, row), Round2(d.divINR))
		_ = f.SetCellStyle(sheet, CellName(5, row), CellName(5, row), s.Quantity)
		_ = f.SetCellStyle(sheet, CellName(6, row), CellName(6, row), s.Currency)
		_ = f.SetCellStyle(sheet, CellName(7, row), CellName(7, row), s.Quantity)
		_ = f.SetCellStyle(sheet, CellName(8, row), CellName(9, row), s.Currency)
		row++
	}

	row++
	_ = f.SetCellValue(sheet, CellName(1, row), "Note: Add a 'Holdings' tab with Peak Date/Value and Closing Date/Value to generate full Schedule FA Table A3 valuations.")
	_ = f.SetCellStyle(sheet, CellName(1, row), CellName(1, row), s.NoteText)
	ApplyColWidths(f, sheet, 1, []float64{15, 10, 24, 22, 16, 22, 14, 22, 22})
	return nil
}

func (s *foreignHoldingsSection) WriteTemplate(f *excelize.File, cfg config.Config, st *Styles) error {
	sheet := cfg.HoldingsSheet
	if err := ensureSheet(f, sheet); err != nil {
		return err
	}
	c := cfg.HoldingsCols
	headers := []string{
		c.Symbol, c.EntityName, c.EntityAddress, c.Country, c.NatureOfInterest,
		c.AcquisitionDate, c.InitialValueUSD, c.PeakDate, c.PeakValueUSD,
		c.ClosingDate, c.ClosingValueUSD, c.GrossDividendsUSD, c.GrossSaleProceedsUSD,
	}
	if err := WriteHeaderRow(f, sheet, headers, st.Header); err != nil {
		return err
	}

	rows := [][]any{
		{"AAPL", "Apple Inc.", "One Apple Park Way, Cupertino, CA 95014", "United States", "Direct (Equity Shares)",
			MustDate("2024-05-15"), 1897.20, MustDate("2024-12-31"), 1502.52, MustDate("2024-12-31"), 1502.52, "", ""},
		{"MSFT", "Microsoft Corporation", "One Microsoft Way, Redmond, WA 98052", "United States", "Direct (Equity Shares)",
			MustDate("2024-06-15"), 2212.85, MustDate("2024-07-31"), 2091.75, MustDate("2024-12-31"), 2107.50, "", ""},
	}

	for i, row := range rows {
		r := i + 2
		for j, val := range row {
			cell := CellName(j+1, r)
			if err := f.SetCellValue(sheet, cell, val); err != nil {
				return err
			}
			switch j {
			case 5, 7, 9:
				_ = f.SetCellStyle(sheet, cell, cell, st.Date)
			case 6, 8, 10, 11, 12:
				_ = f.SetCellStyle(sheet, cell, cell, st.Currency)
			}
		}
	}

	ApplyColWidths(f, sheet, 1, []float64{10, 24, 36, 16, 22, 18, 18, 14, 16, 14, 18, 22, 24})
	return FreezeHeader(f, sheet)
}
