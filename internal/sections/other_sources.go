package sections

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/anandf/incometax-tool/internal/config"
	"github.com/xuri/excelize/v2"
)

type otherSourcesSection struct{}

func init() {
	Register(&otherSourcesSection{})
}

func (s *otherSourcesSection) ID() string       { return "other-sources" }
func (s *otherSourcesSection) Name() string     { return "Income from Other Sources" }
func (s *otherSourcesSection) Order() int       { return 50 }
func (s *otherSourcesSection) RequiresFX() bool { return false }
func (s *otherSourcesSection) InputSheet(cfg config.Config) string {
	return cfg.OtherSourcesSheet
}

func (s *otherSourcesSection) HasData(ctx *Context) bool {
	return FindSheetName(ctx.File, ctx.Config.OtherSourcesSheet) != ""
}

func (s *otherSourcesSection) Process(ctx *Context) (int, []SummaryItem, error) {
	sheet := FindSheetName(ctx.File, ctx.Config.OtherSourcesSheet)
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
	cols := ctx.Config.OtherSourcesCols

	srcCol := FindCol(idxMap, cols.Source)
	catCol := FindCol(idxMap, cols.Category)
	payerCol := FindCol(idxMap, cols.PayerName)
	tanCol := FindCol(idxMap, cols.PayerTAN)
	secCol := FindCol(idxMap, cols.SectionCode)
	dateCol := FindCol(idxMap, cols.Date)
	grossCol := FindCol(idxMap, cols.GrossAmountINR)
	if grossCol == -1 {
		return 0, nil, fmt.Errorf("sheet %q: missing required gross amount column %q", sheet, cols.GrossAmountINR)
	}
	tdsDedCol := FindCol(idxMap, cols.TDSDeductedINR)
	tdsDepCol := FindCol(idxMap, cols.TDSDepositedINR)

	type agg struct {
		count  int
		gross  float64
		tdsDed float64
		tdsDep float64
	}
	byCat := make(map[string]*agg)
	var enriched []EnrichedOtherSource
	count := 0
	lastDataRow := 1
	var sumGross, sumTDSDed, sumTDSDep float64
	var savingsInt, fdInt, otherTotal float64

	for rIdx := 1; rIdx < len(rows); rIdx++ {
		row := rows[rIdx]
		if IsEmptyRow(row) {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(GetCell(row, 0)), "Total") {
			continue
		}
		excelRow := rIdx + 1
		gross, hasGross, err := ParseAmount(GetCell(row, grossCol))
		if err != nil {
			return 0, nil, fmt.Errorf("sheet %q row %d gross amount: %w", sheet, excelRow, err)
		}
		tdsDed, _, err := ParseAmount(GetCell(row, tdsDedCol))
		if err != nil {
			return 0, nil, fmt.Errorf("sheet %q row %d TDS deducted: %w", sheet, excelRow, err)
		}
		tdsDep, _, err := ParseAmount(GetCell(row, tdsDepCol))
		if err != nil {
			return 0, nil, fmt.Errorf("sheet %q row %d TDS deposited: %w", sheet, excelRow, err)
		}
		if !hasGross && tdsDed == 0 && tdsDep == 0 {
			continue
		}

		cat := DefaultStr(strings.TrimSpace(GetCell(row, catCol)), "Other")
		a := byCat[cat]
		if a == nil {
			a = &agg{}
			byCat[cat] = a
		}
		a.count++
		a.gross += gross
		a.tdsDed += tdsDed
		a.tdsDep += tdsDep

		catLower := strings.ToLower(cat)
		switch {
		case strings.Contains(catLower, "saving"):
			savingsInt += gross
		case strings.Contains(catLower, "term deposit") || strings.Contains(catLower, "fd"):
			fdInt += gross
		default:
			otherTotal += gross
		}

		sumGross += gross
		sumTDSDed += tdsDed
		sumTDSDep += tdsDep
		var dt time.Time
		var hasDate bool
		if dateCol != -1 {
			if raw := strings.TrimSpace(GetCell(row, dateCol)); raw != "" {
				if parsed, err := ParseExcelDate(f, sheet, CellName(dateCol+1, excelRow), raw); err == nil {
					dt = parsed
					hasDate = true
				}
			}
		}
		enriched = append(enriched, EnrichedOtherSource{
			Source:          strings.TrimSpace(GetCell(row, srcCol)),
			Category:        cat,
			PayerName:       strings.TrimSpace(GetCell(row, payerCol)),
			PayerTAN:        strings.ToUpper(strings.TrimSpace(GetCell(row, tanCol))),
			SectionCode:     strings.ToUpper(strings.TrimSpace(GetCell(row, secCol))),
			Date:            dt,
			HasDate:         hasDate,
			GrossINR:        gross,
			TDSDeductedINR:  tdsDed,
			TDSDepositedINR: tdsDep,
		})
		count++
		lastDataRow = excelRow
	}

	if count > 0 {
		totalRow := lastDataRow + 1
		_ = f.SetCellValue(sheet, CellName(1, totalRow), "Total")
		_ = f.SetCellStyle(sheet, CellName(1, totalRow), CellName(len(rows[0]), totalRow), st.TotalLabel)
		WriteTotalCell(f, sheet, grossCol+1, 2, lastDataRow, totalRow, Round2(sumGross), true, ctx.ValuesOnly, st.TotalCurr)
		WriteTotalCell(f, sheet, tdsDedCol+1, 2, lastDataRow, totalRow, Round2(sumTDSDed), tdsDedCol != -1, ctx.ValuesOnly, st.TotalCurr)
		WriteTotalCell(f, sheet, tdsDepCol+1, 2, lastDataRow, totalRow, Round2(sumTDSDep), tdsDepCol != -1, ctx.ValuesOnly, st.TotalCurr)

		// Build summary sheet.
		const sumSheet = "Other Sources Summary"
		if err := RecreateSheet(f, sumSheet); err != nil {
			return count, nil, err
		}
		_ = f.SetCellValue(sumSheet, "A1", "ITR Schedule OS — Income from Other Sources (INR)")
		_ = f.SetCellStyle(sumSheet, "A1", "E1", st.Section)
		_ = f.SetRowHeight(sumSheet, 1, 24)

		headers := []string{"Category", "Count", "Gross Income (INR)", "TDS Deducted (INR)", "TDS Deposited (INR)"}
		for i, h := range headers {
			_ = f.SetCellValue(sumSheet, CellName(i+1, 2), h)
		}
		_ = f.SetCellStyle(sumSheet, "A2", CellName(len(headers), 2), st.Header)
		_ = f.SetRowHeight(sumSheet, 2, 24)

		cats := make([]string, 0, len(byCat))
		for c := range byCat {
			cats = append(cats, c)
		}
		sort.Strings(cats)

		r := 3
		for _, c := range cats {
			a := byCat[c]
			_ = f.SetCellValue(sumSheet, CellName(1, r), c)
			_ = f.SetCellValue(sumSheet, CellName(2, r), a.count)
			_ = f.SetCellValue(sumSheet, CellName(3, r), Round2(a.gross))
			_ = f.SetCellValue(sumSheet, CellName(4, r), Round2(a.tdsDed))
			_ = f.SetCellValue(sumSheet, CellName(5, r), Round2(a.tdsDep))
			_ = f.SetCellStyle(sumSheet, CellName(2, r), CellName(2, r), st.IntCenter)
			_ = f.SetCellStyle(sumSheet, CellName(3, r), CellName(5, r), st.Currency)
			r++
		}
		endRow := r - 1
		_ = f.SetCellValue(sumSheet, CellName(1, r), "Grand Total")
		_ = f.SetCellStyle(sumSheet, CellName(1, r), CellName(5, r), st.TotalLabel)
		_ = f.SetCellValue(sumSheet, CellName(2, r), count)
		WriteTotalCell(f, sumSheet, 3, 3, endRow, r, Round2(sumGross), true, ctx.ValuesOnly, st.TotalCurr)
		WriteTotalCell(f, sumSheet, 4, 3, endRow, r, Round2(sumTDSDed), true, ctx.ValuesOnly, st.TotalCurr)
		WriteTotalCell(f, sumSheet, 5, 3, endRow, r, Round2(sumTDSDep), true, ctx.ValuesOnly, st.TotalCurr)

		// Section 80TTA savings interest reference (Old Regime, non-senior citizens).
		tta := savingsInt
		if tta > 10000 {
			tta = 10000
		}
		r += 2
		_ = f.SetCellValue(sumSheet, CellName(1, r), "Sec 80TTA Deduction Reference (Old Regime, Savings Int capped at ₹10,000)")
		_ = f.SetCellStyle(sumSheet, CellName(1, r), CellName(1, r), st.MetaKey)
		_ = f.SetCellValue(sumSheet, CellName(3, r), Round2(tta))
		_ = f.SetCellStyle(sumSheet, CellName(3, r), CellName(3, r), st.Currency)

		ApplyColWidths(f, sumSheet, 1, []float64{30, 10, 22, 20, 20})
	}
	_ = FreezeHeader(f, sheet)

	ctx.OtherSources = enriched

	var summaries []SummaryItem
	if count > 0 {
		if savingsInt > 0 {
			summaries = append(summaries, SummaryItem{
				Section: s.Name(), Schedule: "Schedule OS",
				Metric: "Savings Bank Interest (INR)", Amount: Round2(savingsInt),
				Notes: "Eligible for Sec 80TTA up to ₹10,000 (Old Regime)",
			})
		}
		if fdInt > 0 {
			summaries = append(summaries, SummaryItem{
				Section: s.Name(), Schedule: "Schedule OS",
				Metric: "Term Deposit / FD Interest (INR)", Amount: Round2(fdInt),
				Notes: "From Form 26AS (Sec 194A) / bank statements",
			})
		}
		if otherTotal > 0 {
			summaries = append(summaries, SummaryItem{
				Section: s.Name(), Schedule: "Schedule OS",
				Metric: "Indian Dividends & Other Sources (INR)", Amount: Round2(otherTotal),
				Notes: "Includes Sec 194 / 194K / 193 etc.",
			})
		}
		summaries = append(summaries, SummaryItem{
			Section: s.Name(), Schedule: "Schedule TDS2",
			Metric: "Total Non-Salary TDS Deposited (INR)", Amount: Round2(sumTDSDep),
			Notes: "From Form 26AS Part A (non-192)",
		})
	}
	return count, summaries, nil
}

func (s *otherSourcesSection) WriteTemplate(f *excelize.File, cfg config.Config, st *Styles) error {
	sheet := cfg.OtherSourcesSheet
	if err := ensureSheet(f, sheet); err != nil {
		return err
	}
	c := cfg.OtherSourcesCols
	headers := []string{
		c.Source, c.Category, c.PayerName, c.PayerTAN, c.SectionCode,
		c.Date, c.GrossAmountINR, c.TDSDeductedINR, c.TDSDepositedINR, c.Notes,
	}
	if err := WriteHeaderRow(f, sheet, headers, st.Header); err != nil {
		return err
	}

	rows := [][]any{
		{"Manual", "Savings Interest", "HDFC Bank", "", "", MustDate("2025-03-31"), 12500.00, 0.00, 0.00, "No TDS deducted below threshold"},
		{"Form 26AS", "Term Deposit / FD Interest", "State Bank of India", "MUMS12345A", "194A", MustDate("2025-03-31"), 48000.00, 4800.00, 4800.00, "Imported from Form 26AS"},
	}
	for i, row := range rows {
		r := i + 2
		for j, v := range row {
			cell := CellName(j+1, r)
			if err := f.SetCellValue(sheet, cell, v); err != nil {
				return err
			}
			switch j {
			case 5:
				_ = f.SetCellStyle(sheet, cell, cell, st.Date)
			case 6, 7, 8:
				_ = f.SetCellStyle(sheet, cell, cell, st.Currency)
			}
		}
	}

	ApplyColWidths(f, sheet, 1, []float64{12, 26, 26, 14, 10, 14, 20, 18, 18, 34})
	return FreezeHeader(f, sheet)
}
