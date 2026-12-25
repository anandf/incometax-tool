package sections

import (
	"fmt"
	"strings"

	"github.com/anandf/incometax-tool/internal/config"
	"github.com/xuri/excelize/v2"
)

type presumptiveBusinessSection struct{}

func init() {
	Register(&presumptiveBusinessSection{})
}

func (s *presumptiveBusinessSection) ID() string       { return "presumptive-business" }
func (s *presumptiveBusinessSection) Name() string     { return "Presumptive Business (ITR-4)" }
func (s *presumptiveBusinessSection) Order() int       { return 70 }
func (s *presumptiveBusinessSection) RequiresFX() bool { return false }
func (s *presumptiveBusinessSection) InputSheet(cfg config.Config) string {
	return cfg.PresumptiveSheet
}

func (s *presumptiveBusinessSection) HasData(ctx *Context) bool {
	return FindSheetName(ctx.File, ctx.Config.PresumptiveSheet) != ""
}

func (s *presumptiveBusinessSection) Process(ctx *Context) (int, []SummaryItem, error) {
	sheet := FindSheetName(ctx.File, ctx.Config.PresumptiveSheet)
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
	cols := ctx.Config.PresumptiveCols

	secCol := FindCol(idxMap, cols.Section)
	nameCol := FindCol(idxMap, cols.BusinessName)
	natureCol := FindCol(idxMap, cols.NatureOfBusiness)
	digCol := FindCol(idxMap, cols.DigitalReceipts)
	cashCol := FindCol(idxMap, cols.CashReceipts)
	declCol := FindCol(idxMap, cols.DeclaredIncomeINR)
	tdsCol := FindCol(idxMap, cols.TDSDeductedINR)
	notesCol := FindCol(idxMap, cols.Notes)

	baseCols := len(rows[0])
	outHeaders := []string{
		"Total Turnover / Receipts (INR)",
		"Min Statutory Income (INR)",
		"Taxable Presumptive Income (INR)",
	}
	for i, h := range outHeaders {
		_ = f.SetCellValue(sheet, CellName(baseCols+i+1, 1), h)
	}
	_ = f.SetCellStyle(sheet, CellName(baseCols+1, 1), CellName(baseCols+len(outHeaders), 1), st.Header)
	_ = f.SetRowHeight(sheet, 1, 28)

	var enriched []EnrichedPresumptive
	count := 0
	lastDataRow := 1
	var sumTurn, sumMin, sumTaxable, sumTDS float64

	for rIdx := 1; rIdx < len(rows); rIdx++ {
		row := rows[rIdx]
		if IsEmptyRow(row) || strings.EqualFold(strings.TrimSpace(GetCell(row, 0)), "Total") {
			continue
		}
		excelRow := rIdx + 1

		secCode := strings.ToUpper(DefaultStr(strings.TrimSpace(GetCell(row, secCol)), "44ADA"))
		digVal, _, _ := ParseAmount(GetCell(row, digCol))
		cashVal, _, _ := ParseAmount(GetCell(row, cashCol))
		declVal, hasDecl, _ := ParseAmount(GetCell(row, declCol))
		tdsVal, _, _ := ParseAmount(GetCell(row, tdsCol))
		name := strings.TrimSpace(GetCell(row, nameCol))
		if name == "" && digVal == 0 && cashVal == 0 && declVal == 0 {
			continue
		}

		totalTurn := Round2(digVal + cashVal)
		var minStat float64
		switch secCode {
		case "44AD":
			minStat = Round2(digVal*0.06 + cashVal*0.08)
		case "44ADA":
			minStat = Round2(totalTurn * 0.50)
		case "44AE":
			minStat = declVal
		default:
			minStat = Round2(digVal*0.06 + cashVal*0.08)
		}

		taxable := minStat
		if hasDecl && declVal > 0 {
			taxable = Round2(declVal)
		} else if declCol != -1 && taxable > 0 {
			c := CellName(declCol+1, excelRow)
			_ = f.SetCellValue(sheet, c, taxable)
			_ = f.SetCellStyle(sheet, c, c, st.Currency)
		}

		turnCell := CellName(baseCols+1, excelRow)
		minCell := CellName(baseCols+2, excelRow)
		taxCell := CellName(baseCols+3, excelRow)

		if ctx.ValuesOnly {
			_ = f.SetCellValue(sheet, turnCell, totalTurn)
		} else {
			_ = f.SetCellFormula(sheet, turnCell, sumColsFormula(excelRow, digCol, cashCol))
		}
		_ = f.SetCellValue(sheet, minCell, minStat)
		_ = f.SetCellValue(sheet, taxCell, taxable)
		_ = f.SetCellStyle(sheet, turnCell, taxCell, st.Currency)

		enriched = append(enriched, EnrichedPresumptive{
			Section:          secCode,
			BusinessName:     name,
			NatureOfBusiness: strings.TrimSpace(GetCell(row, natureCol)),
			DigitalReceipts:  digVal,
			CashReceipts:     cashVal,
			TotalTurnover:    totalTurn,
			MinStatutory:     minStat,
			DeclaredIncome:   taxable,
			TDSDeducted:      tdsVal,
			Notes:            strings.TrimSpace(GetCell(row, notesCol)),
		})
		sumTurn += totalTurn
		sumMin += minStat
		sumTaxable += taxable
		sumTDS += tdsVal
		count++
		lastDataRow = excelRow
	}

	if count > 0 {
		totalRow := lastDataRow + 1
		_ = f.SetCellValue(sheet, CellName(1, totalRow), "Total")
		_ = f.SetCellStyle(sheet, CellName(1, totalRow), CellName(baseCols+len(outHeaders), totalRow), st.TotalLabel)
		WriteTotalCell(f, sheet, tdsCol+1, 2, lastDataRow, totalRow, Round2(sumTDS), tdsCol != -1, ctx.ValuesOnly, st.TotalCurr)
		WriteTotalCell(f, sheet, baseCols+1, 2, lastDataRow, totalRow, Round2(sumTurn), true, ctx.ValuesOnly, st.TotalCurr)
		WriteTotalCell(f, sheet, baseCols+2, 2, lastDataRow, totalRow, Round2(sumMin), true, ctx.ValuesOnly, st.TotalCurr)
		WriteTotalCell(f, sheet, baseCols+3, 2, lastDataRow, totalRow, Round2(sumTaxable), true, ctx.ValuesOnly, st.TotalCurr)
	}

	ApplyColWidths(f, sheet, baseCols+1, []float64{26, 24, 28})
	_ = FreezeHeader(f, sheet)

	ctx.PresumptiveBusinesses = enriched

	var summaries []SummaryItem
	if count > 0 {
		summaries = append(summaries, SummaryItem{
			Section:  s.Name(),
			Schedule: "Schedule BP (Presumptive)",
			Metric:   "Presumptive Business Income (INR)",
			Amount:   Round2(sumTaxable),
			Notes:    fmt.Sprintf("Turnover INR %.2f across %d entry(s) (44AD: 6%%/8%%, 44ADA: 50%%)", sumTurn, count),
		})
	}
	return count, summaries, nil
}

func (s *presumptiveBusinessSection) WriteTemplate(f *excelize.File, cfg config.Config, st *Styles) error {
	sheet := cfg.PresumptiveSheet
	if err := ensureSheet(f, sheet); err != nil {
		return err
	}
	c := cfg.PresumptiveCols
	headers := []string{
		c.Section, c.BusinessName, c.NatureOfBusiness, c.DigitalReceipts,
		c.CashReceipts, c.DeclaredIncomeINR, c.TDSDeductedINR, c.Notes,
	}
	if err := WriteHeaderRow(f, sheet, headers, st.Header); err != nil {
		return err
	}

	rows := [][]any{
		{"44ADA", "Tech Consulting", "Software Engineering Consultancy", 1200000.00, 0.00, "", 120000.00, "Leave Declared blank to auto-apply 50% floor (Sec 44ADA)"},
		{"44AD", "Online Store", "Retail E-Commerce", 500000.00, 50000.00, "", 5000.00, "Leave Declared blank to auto-apply 6% digital / 8% cash (Sec 44AD)"},
	}
	for i, row := range rows {
		r := i + 2
		for j, v := range row {
			cell := CellName(j+1, r)
			if err := f.SetCellValue(sheet, cell, v); err != nil {
				return err
			}
			if j >= 3 && j <= 6 {
				_ = f.SetCellStyle(sheet, cell, cell, st.Currency)
			}
		}
	}

	ApplyColWidths(f, sheet, 1, []float64{10, 26, 30, 22, 26, 28, 18, 44})
	return FreezeHeader(f, sheet)
}
