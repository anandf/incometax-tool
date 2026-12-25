package sections

import (
	"fmt"
	"strings"

	"github.com/anandf/incometax-tool/internal/config"
	"github.com/xuri/excelize/v2"
)

type businessProfessionSection struct{}

func init() {
	Register(&businessProfessionSection{})
}

func (s *businessProfessionSection) ID() string       { return "business-profession" }
func (s *businessProfessionSection) Name() string     { return "Business & Profession (ITR-3)" }
func (s *businessProfessionSection) Order() int       { return 80 }
func (s *businessProfessionSection) RequiresFX() bool { return false }
func (s *businessProfessionSection) InputSheet(cfg config.Config) string {
	return cfg.BusinessSheet
}

func (s *businessProfessionSection) HasData(ctx *Context) bool {
	return FindSheetName(ctx.File, ctx.Config.BusinessSheet) != ""
}

func (s *businessProfessionSection) Process(ctx *Context) (int, []SummaryItem, error) {
	sheet := FindSheetName(ctx.File, ctx.Config.BusinessSheet)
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
	cols := ctx.Config.BusinessCols

	nameCol := FindCol(idxMap, cols.BusinessName)
	natureCol := FindCol(idxMap, cols.NatureOfBusiness)
	grossCol := FindCol(idxMap, cols.GrossReceiptsINR)
	dirCol := FindCol(idxMap, cols.DirectExpensesINR)
	opCol := FindCol(idxMap, cols.OperatingExpINR)
	depCol := FindCol(idxMap, cols.DepreciationINR)
	tdsCol := FindCol(idxMap, cols.TDSDeductedINR)
	notesCol := FindCol(idxMap, cols.Notes)

	baseCols := len(rows[0])
	outHeaders := []string{
		"Total Expenses (INR)",
		"Net Profit / Loss (INR)",
	}
	for i, h := range outHeaders {
		_ = f.SetCellValue(sheet, CellName(baseCols+i+1, 1), h)
	}
	_ = f.SetCellStyle(sheet, CellName(baseCols+1, 1), CellName(baseCols+len(outHeaders), 1), st.Header)
	_ = f.SetRowHeight(sheet, 1, 28)

	var enriched []EnrichedBusiness
	count := 0
	lastDataRow := 1
	var sumGross, sumExp, sumProfit, sumTDS float64

	for rIdx := 1; rIdx < len(rows); rIdx++ {
		row := rows[rIdx]
		if IsEmptyRow(row) || strings.EqualFold(strings.TrimSpace(GetCell(row, 0)), "Total") {
			continue
		}
		excelRow := rIdx + 1

		name := strings.TrimSpace(GetCell(row, nameCol))
		gross, _, _ := ParseAmount(GetCell(row, grossCol))
		dirExp, _, _ := ParseAmount(GetCell(row, dirCol))
		opExp, _, _ := ParseAmount(GetCell(row, opCol))
		dep, _, _ := ParseAmount(GetCell(row, depCol))
		tds, _, _ := ParseAmount(GetCell(row, tdsCol))
		if name == "" && gross == 0 && dirExp == 0 && opExp == 0 && dep == 0 {
			continue
		}

		totExp := Round2(dirExp + opExp + dep)
		netProfit := Round2(gross - totExp)

		expCell := CellName(baseCols+1, excelRow)
		profCell := CellName(baseCols+2, excelRow)
		if ctx.ValuesOnly {
			_ = f.SetCellValue(sheet, expCell, totExp)
			_ = f.SetCellValue(sheet, profCell, netProfit)
		} else {
			_ = f.SetCellFormula(sheet, expCell, sumColsFormula(excelRow, dirCol, opCol, depCol))
			if grossCol != -1 {
				_ = f.SetCellFormula(sheet, profCell, fmt.Sprintf("%s-%s", CellName(grossCol+1, excelRow), expCell))
			} else {
				_ = f.SetCellFormula(sheet, profCell, fmt.Sprintf("-%s", expCell))
			}
		}
		_ = f.SetCellStyle(sheet, expCell, profCell, st.Currency)

		enriched = append(enriched, EnrichedBusiness{
			BusinessName:     name,
			NatureOfBusiness: strings.TrimSpace(GetCell(row, natureCol)),
			GrossReceipts:    gross,
			DirectExpenses:   dirExp,
			OperatingExp:     opExp,
			Depreciation:     dep,
			TotalExpenses:    totExp,
			NetProfit:        netProfit,
			TDSDeducted:      tds,
			Notes:            strings.TrimSpace(GetCell(row, notesCol)),
		})
		sumGross += gross
		sumExp += totExp
		sumProfit += netProfit
		sumTDS += tds
		count++
		lastDataRow = excelRow
	}

	if count > 0 {
		totalRow := lastDataRow + 1
		_ = f.SetCellValue(sheet, CellName(1, totalRow), "Total")
		_ = f.SetCellStyle(sheet, CellName(1, totalRow), CellName(baseCols+len(outHeaders), totalRow), st.TotalLabel)
		WriteTotalCell(f, sheet, grossCol+1, 2, lastDataRow, totalRow, Round2(sumGross), grossCol != -1, ctx.ValuesOnly, st.TotalCurr)
		WriteTotalCell(f, sheet, tdsCol+1, 2, lastDataRow, totalRow, Round2(sumTDS), tdsCol != -1, ctx.ValuesOnly, st.TotalCurr)
		WriteTotalCell(f, sheet, baseCols+1, 2, lastDataRow, totalRow, Round2(sumExp), true, ctx.ValuesOnly, st.TotalCurr)
		WriteTotalCell(f, sheet, baseCols+2, 2, lastDataRow, totalRow, Round2(sumProfit), true, ctx.ValuesOnly, st.TotalCurr)
	}

	ApplyColWidths(f, sheet, baseCols+1, []float64{22, 24})
	_ = FreezeHeader(f, sheet)

	ctx.Businesses = enriched

	var summaries []SummaryItem
	if count > 0 {
		summaries = append(summaries, SummaryItem{
			Section:  s.Name(),
			Schedule: "Schedule BP / P&L",
			Metric:   "Business & Profession Net Profit (INR)",
			Amount:   Round2(sumProfit),
			Notes:    fmt.Sprintf("Turnover INR %.2f - Expenses INR %.2f across %d business(es)", sumGross, sumExp, count),
		})
	}
	return count, summaries, nil
}

func (s *businessProfessionSection) WriteTemplate(f *excelize.File, cfg config.Config, st *Styles) error {
	sheet := cfg.BusinessSheet
	if err := ensureSheet(f, sheet); err != nil {
		return err
	}
	c := cfg.BusinessCols
	headers := []string{
		c.BusinessName, c.NatureOfBusiness, c.GrossReceiptsINR, c.DirectExpensesINR,
		c.OperatingExpINR, c.DepreciationINR, c.TDSDeductedINR, c.Notes,
	}
	if err := WriteHeaderRow(f, sheet, headers, st.Header); err != nil {
		return err
	}

	sample := []any{
		"Proprietary Consulting", "IT Services (Regular Books)", 3500000.00, 400000.00, 350000.00, 120000.00, 350000.00, "Sample ITR-3 P&L row",
	}
	for j, v := range sample {
		cell := CellName(j+1, 2)
		if err := f.SetCellValue(sheet, cell, v); err != nil {
			return err
		}
		if j >= 2 && j <= 6 {
			_ = f.SetCellStyle(sheet, cell, cell, st.Currency)
		}
	}

	ApplyColWidths(f, sheet, 1, []float64{26, 28, 26, 22, 22, 20, 20, 32})
	return FreezeHeader(f, sheet)
}
