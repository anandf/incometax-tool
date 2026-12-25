package sections

import (
	"fmt"
	"strings"

	"github.com/anandf/incometax-tool/internal/config"
	"github.com/xuri/excelize/v2"
)

type foreignTransactionsSection struct{}

func init() {
	Register(&foreignTransactionsSection{})
}

func (s *foreignTransactionsSection) ID() string   { return "foreign-transactions" }
func (s *foreignTransactionsSection) Name() string { return "Foreign Equity Transactions" }
func (s *foreignTransactionsSection) Order() int       { return 10 }
func (s *foreignTransactionsSection) RequiresFX() bool { return true }
func (s *foreignTransactionsSection) InputSheet(cfg config.Config) string {
	return cfg.TransactionsSheet
}

func (s *foreignTransactionsSection) HasData(ctx *Context) bool {
	return FindSheetName(ctx.File, ctx.Config.TransactionsSheet) != ""
}

func (s *foreignTransactionsSection) Process(ctx *Context) (int, []SummaryItem, error) {
	sheet := FindSheetName(ctx.File, ctx.Config.TransactionsSheet)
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
	cols := ctx.Config.TransactionsCols

	dateCol := FindCol(idxMap, cols.Date)
	if dateCol == -1 {
		return 0, nil, fmt.Errorf("sheet %q: missing required date column %q", sheet, cols.Date)
	}
	typeCol := FindCol(idxMap, cols.Type)
	symCol := FindCol(idxMap, cols.Symbol)
	entityCol := FindCol(idxMap, cols.EntityName)
	countryCol := FindCol(idxMap, cols.Country)
	qtyCol := FindCol(idxMap, cols.Quantity)
	priceCol := FindCol(idxMap, cols.PriceUSD)
	grossCol := FindCol(idxMap, cols.GrossAmountUSD)
	feesCol := FindCol(idxMap, cols.FeesUSD)
	netCol := FindCol(idxMap, cols.NetAmountUSD)

	baseCols := len(rows[0])
	outHeaders := []string{
		"Rate Target Date", "SBI Rate Date", "SBI TT Buy Rate",
		"Gross Amount (INR)", "Fees (INR)", "Net Amount (INR)",
	}
	for i, h := range outHeaders {
		_ = f.SetCellValue(sheet, CellName(baseCols+i+1, 1), h)
	}
	_ = f.SetCellStyle(sheet, CellName(baseCols+1, 1), CellName(baseCols+len(outHeaders), 1), st.Header)
	_ = f.SetRowHeight(sheet, 1, 26)

	var entries []EnrichedTx
	lastDataRow := 1

	var sumGrossUSD, sumFeesUSD, sumNetUSD float64
	var sumGrossINR, sumFeesINR, sumNetINR float64
	var totalBuyINR, totalSaleINR float64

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
		txDate, err := ParseExcelDate(f, sheet, CellName(dateCol+1, excelRow), rawDate)
		if err != nil {
			return 0, nil, fmt.Errorf("sheet %q row %d: %w", sheet, excelRow, err)
		}

		res, err := ctx.Store.Lookup(txDate, ctx.Mode)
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

		txType := strings.ToUpper(strings.TrimSpace(GetCell(row, typeCol)))
		symbol := strings.TrimSpace(GetCell(row, symCol))
		entity := strings.TrimSpace(GetCell(row, entityCol))
		country := strings.TrimSpace(GetCell(row, countryCol))
		qty, _, err := ParseAmount(GetCell(row, qtyCol))
		if err != nil {
			return 0, nil, fmt.Errorf("sheet %q row %d quantity: %w", sheet, excelRow, err)
		}
		price, hasPrice, err := ParseAmount(GetCell(row, priceCol))
		if err != nil {
			return 0, nil, fmt.Errorf("sheet %q row %d price: %w", sheet, excelRow, err)
		}
		grossUSD, hasGross, err := ParseAmount(GetCell(row, grossCol))
		if err != nil {
			return 0, nil, fmt.Errorf("sheet %q row %d gross amount: %w", sheet, excelRow, err)
		}
		if !hasGross && hasPrice && qty != 0 {
			grossUSD = Round2(qty * price)
			hasGross = true
			if grossCol != -1 {
				c := CellName(grossCol+1, excelRow)
				_ = f.SetCellValue(sheet, c, grossUSD)
				_ = f.SetCellStyle(sheet, c, c, st.Currency)
			}
		}
		feesUSD, _, err := ParseAmount(GetCell(row, feesCol))
		if err != nil {
			return 0, nil, fmt.Errorf("sheet %q row %d fees: %w", sheet, excelRow, err)
		}
		netUSD, hasNet, err := ParseAmount(GetCell(row, netCol))
		if err != nil {
			return 0, nil, fmt.Errorf("sheet %q row %d net amount: %w", sheet, excelRow, err)
		}
		if !hasNet && hasGross {
			if strings.Contains(txType, "BUY") || strings.Contains(txType, "VEST") || strings.Contains(txType, "RSU") || strings.Contains(txType, "ESPP") {
				netUSD = Round2(grossUSD + feesUSD)
			} else {
				netUSD = Round2(grossUSD - feesUSD)
			}
			hasNet = true
			if netCol != -1 {
				c := CellName(netCol+1, excelRow)
				_ = f.SetCellValue(sheet, c, netUSD)
				_ = f.SetCellStyle(sheet, c, c, st.Currency)
			}
		}

		targetCell := CellName(baseCols+1, excelRow)
		effCell := CellName(baseCols+2, excelRow)
		rateCell := CellName(baseCols+3, excelRow)
		grossINRCell := CellName(baseCols+4, excelRow)
		feesINRCell := CellName(baseCols+5, excelRow)
		netINRCell := CellName(baseCols+6, excelRow)

		_ = f.SetCellValue(sheet, targetCell, res.TargetDate)
		_ = f.SetCellValue(sheet, effCell, res.EffectiveDate)
		_ = f.SetCellValue(sheet, rateCell, res.Rate)
		_ = f.SetCellStyle(sheet, targetCell, effCell, st.Date)
		_ = f.SetCellStyle(sheet, rateCell, rateCell, st.Rate)

		grossINR := Round2(grossUSD * res.Rate)
		feesINR := Round2(feesUSD * res.Rate)
		netINR := Round2(netUSD * res.Rate)

		WriteINRCell(f, sheet, grossINRCell, grossCol, excelRow, rateCell, grossINR, ctx.ValuesOnly)
		WriteINRCell(f, sheet, feesINRCell, feesCol, excelRow, rateCell, feesINR, ctx.ValuesOnly)
		WriteINRCell(f, sheet, netINRCell, netCol, excelRow, rateCell, netINR, ctx.ValuesOnly)
		_ = f.SetCellStyle(sheet, grossINRCell, netINRCell, st.Currency)

		sumGrossUSD += grossUSD
		sumFeesUSD += feesUSD
		sumNetUSD += netUSD
		sumGrossINR += grossINR
		sumFeesINR += feesINR
		sumNetINR += netINR

		if strings.Contains(txType, "SELL") {
			totalSaleINR += grossINR
		} else {
			totalBuyINR += grossINR
		}

		entries = append(entries, EnrichedTx{
			Date: txDate, Type: txType, Country: country, Symbol: symbol,
			EntityName: entity, Quantity: qty, GrossUSD: grossUSD,
			GrossINR: grossINR, NetINR: netINR,
		})
		lastDataRow = excelRow
	}

	if len(entries) > 0 {
		totalRow := lastDataRow + 1
		_ = f.SetCellValue(sheet, CellName(1, totalRow), "Total")
		_ = f.SetCellStyle(sheet, CellName(1, totalRow), CellName(baseCols+len(outHeaders), totalRow), st.TotalLabel)

		WriteTotalCell(f, sheet, grossCol+1, 2, lastDataRow, totalRow, Round2(sumGrossUSD), grossCol != -1, ctx.ValuesOnly, st.TotalCurr)
		WriteTotalCell(f, sheet, feesCol+1, 2, lastDataRow, totalRow, Round2(sumFeesUSD), feesCol != -1, ctx.ValuesOnly, st.TotalCurr)
		WriteTotalCell(f, sheet, netCol+1, 2, lastDataRow, totalRow, Round2(sumNetUSD), netCol != -1, ctx.ValuesOnly, st.TotalCurr)
		WriteTotalCell(f, sheet, baseCols+4, 2, lastDataRow, totalRow, Round2(sumGrossINR), true, ctx.ValuesOnly, st.TotalCurr)
		WriteTotalCell(f, sheet, baseCols+5, 2, lastDataRow, totalRow, Round2(sumFeesINR), true, ctx.ValuesOnly, st.TotalCurr)
		WriteTotalCell(f, sheet, baseCols+6, 2, lastDataRow, totalRow, Round2(sumNetINR), true, ctx.ValuesOnly, st.TotalCurr)
	}

	ApplyColWidths(f, sheet, baseCols+1, []float64{16, 14, 15, 18, 14, 18})
	_ = FreezeHeader(f, sheet)

	ctx.Transactions = entries

	var summaries []SummaryItem
	if len(entries) > 0 {
		summaries = append(summaries,
			SummaryItem{
				Section:  s.Name(),
				Schedule: "Schedule CG / FA",
				Metric:   "Total Acquisitions / Buys (INR)",
				Amount:   Round2(totalBuyINR),
				Notes:    fmt.Sprintf("Gross value across %d transaction(s)", len(entries)),
			},
			SummaryItem{
				Section:  s.Name(),
				Schedule: "Schedule CG / FA",
				Metric:   "Total Sale Proceeds (INR)",
				Amount:   Round2(totalSaleINR),
				Notes:    "Gross proceeds from SELL transactions",
			},
		)
	}
	return len(entries), summaries, nil
}

func (s *foreignTransactionsSection) WriteTemplate(f *excelize.File, cfg config.Config, st *Styles) error {
	sheet := cfg.TransactionsSheet
	if err := ensureSheet(f, sheet); err != nil {
		return err
	}
	c := cfg.TransactionsCols
	headers := []string{
		c.Date, c.Type, c.Symbol, c.EntityName, c.Country,
		c.Quantity, c.PriceUSD, c.GrossAmountUSD, c.FeesUSD, c.NetAmountUSD, c.Notes,
	}
	if err := WriteHeaderRow(f, sheet, headers, st.Header); err != nil {
		return err
	}

	rows := [][]any{
		{MustDate("2024-05-15"), "RSU VEST", "AAPL", "Apple Inc.", "United States", 10.0, 189.72, 1897.20, 0.0, 1897.20, "Q2 RSU vest"},
		{MustDate("2024-06-15"), "BUY", "MSFT", "Microsoft Corporation", "United States", 5.0, 442.57, 2212.85, 1.50, 2214.35, "Weekend date (tests prior business day fallback)"},
		{MustDate("2024-11-15"), "SELL", "AAPL", "Apple Inc.", "United States", 4.0, 225.00, 900.00, 2.25, 897.75, "Partial sale"},
		{MustDate("2025-01-10"), "BUY", "MSFT", "Microsoft Corporation", "United States", 3.0, 418.95, 1256.85, 1.00, 1257.85, "FY 2024-25 addition"},
	}

	for i, row := range rows {
		r := i + 2
		for j, val := range row {
			cell := CellName(j+1, r)
			if err := f.SetCellValue(sheet, cell, val); err != nil {
				return err
			}
			switch j {
			case 0:
				_ = f.SetCellStyle(sheet, cell, cell, st.Date)
			case 5:
				_ = f.SetCellStyle(sheet, cell, cell, st.Quantity)
			case 6, 7, 8, 9:
				_ = f.SetCellStyle(sheet, cell, cell, st.Currency)
			}
		}
	}

	ApplyColWidths(f, sheet, 1, []float64{14, 12, 10, 24, 16, 12, 14, 18, 12, 18, 36})
	return FreezeHeader(f, sheet)
}

func ensureSheet(f *excelize.File, name string) error {
	if idx, err := f.GetSheetIndex(name); err == nil && idx != -1 {
		return nil
	}
	_, err := f.NewSheet(name)
	return err
}
