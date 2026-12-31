package sections

import (
	"fmt"
	"strings"

	"github.com/anandf/incometax-tool/internal/config"
	"github.com/xuri/excelize/v2"
)

type salarySection struct{}

func init() {
	Register(&salarySection{})
}

func (s *salarySection) ID() string       { return "salary" }
func (s *salarySection) Name() string     { return "Income from Salary" }
func (s *salarySection) Order() int       { return 40 }
func (s *salarySection) RequiresFX() bool { return false }
func (s *salarySection) InputSheet(cfg config.Config) string {
	return cfg.SalarySheet
}

func (s *salarySection) HasData(ctx *Context) bool {
	return SheetHasDataRows(ctx.File, ctx.Config.SalarySheet)
}

func (s *salarySection) Process(ctx *Context) (int, []SummaryItem, error) {
	sheet := FindSheetName(ctx.File, ctx.Config.SalarySheet)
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
	cols := ctx.Config.SalaryCols

	srcCol := FindCol(idxMap, cols.Source)
	empCol := FindCol(idxMap, cols.EmployerName)
	tanCol := FindCol(idxMap, cols.EmployerTAN)
	natCol := FindCol(idxMap, cols.NatureOfEmployment)
	addrCol := FindCol(idxMap, cols.EmployerAddress)
	cityCol := FindCol(idxMap, cols.EmployerCity)
	stateCol := FindCol(idxMap, cols.EmployerStateCode)
	pinCol := FindCol(idxMap, cols.EmployerPinCode)
	fyCol := FindCol(idxMap, cols.FinancialYear)
	g171Col := FindCol(idxMap, cols.GrossSalary17_1)
	g172Col := FindCol(idxMap, cols.Perquisites17_2)
	g173Col := FindCol(idxMap, cols.ProfitsInLieu17_3)
	s10Col := FindCol(idxMap, cols.ExemptionsSec10)
	stdCol := FindCol(idxMap, cols.StandardDeduction)
	entCol := FindCol(idxMap, cols.EntertainmentAllowance)
	ptCol := FindCol(idxMap, cols.ProfessionalTax)
	viaCol := FindCol(idxMap, cols.ChapterVIADeductions)
	tdsCol := FindCol(idxMap, cols.TDSDeducted)

	baseCols := len(rows[0])
	outHeaders := []string{
		"Total Gross Salary (INR)",
		"Net Salary after Sec 10 (INR)",
		"Total Sec 16 Deductions (INR)",
		"Income Chargeable under Salary (INR)",
	}
	for i, h := range outHeaders {
		_ = f.SetCellValue(sheet, CellName(baseCols+i+1, 1), h)
	}
	_ = f.SetCellStyle(sheet, CellName(baseCols+1, 1), CellName(baseCols+len(outHeaders), 1), st.Header)
	_ = f.SetRowHeight(sheet, 1, 28)

	count := 0
	lastDataRow := 1
	var sumGross, sumNetS10, sumS16, sumChargeable, sumTDS, sumVIA float64
	var enriched []EnrichedSalary

	for rIdx := 1; rIdx < len(rows); rIdx++ {
		row := rows[rIdx]
		if IsEmptyRow(row) {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(GetCell(row, 0)), "Total") {
			continue
		}
		excelRow := rIdx + 1

		g171, _, _ := ParseAmount(GetCell(row, g171Col))
		g172, _, _ := ParseAmount(GetCell(row, g172Col))
		g173, _, _ := ParseAmount(GetCell(row, g173Col))
		s10, _, _ := ParseAmount(GetCell(row, s10Col))
		stdDed, _, _ := ParseAmount(GetCell(row, stdCol))
		entAllow, _, _ := ParseAmount(GetCell(row, entCol))
		profTax, _, _ := ParseAmount(GetCell(row, ptCol))
		via, _, _ := ParseAmount(GetCell(row, viaCol))
		tds, _, _ := ParseAmount(GetCell(row, tdsCol))

		if empCol != -1 && strings.TrimSpace(GetCell(row, empCol)) == "" && g171 == 0 && g172 == 0 && g173 == 0 && tds == 0 {
			continue
		}

		totalGross := Round2(g171 + g172 + g173)
		netS10 := Round2(totalGross - s10)
		totalS16 := Round2(stdDed + entAllow + profTax)
		chargeable := Round2(netS10 - totalS16)

		grossCell := CellName(baseCols+1, excelRow)
		netS10Cell := CellName(baseCols+2, excelRow)
		s16Cell := CellName(baseCols+3, excelRow)
		chgCell := CellName(baseCols+4, excelRow)

		if ctx.ValuesOnly {
			_ = f.SetCellValue(sheet, grossCell, totalGross)
			_ = f.SetCellValue(sheet, netS10Cell, netS10)
			_ = f.SetCellValue(sheet, s16Cell, totalS16)
			_ = f.SetCellValue(sheet, chgCell, chargeable)
		} else {
			_ = f.SetCellFormula(sheet, grossCell, sumColsFormula(excelRow, g171Col, g172Col, g173Col))
			if s10Col != -1 {
				_ = f.SetCellFormula(sheet, netS10Cell, fmt.Sprintf("%s-%s", grossCell, CellName(s10Col+1, excelRow)))
			} else {
				_ = f.SetCellFormula(sheet, netS10Cell, grossCell)
			}
			_ = f.SetCellFormula(sheet, s16Cell, sumColsFormula(excelRow, stdCol, entCol, ptCol))
			_ = f.SetCellFormula(sheet, chgCell, fmt.Sprintf("%s-%s", netS10Cell, s16Cell))
		}
		_ = f.SetCellStyle(sheet, grossCell, chgCell, st.Currency)

		sumGross += totalGross
		sumNetS10 += netS10
		sumS16 += totalS16
		sumChargeable += chargeable
		sumTDS += tds
		sumVIA += via
		enriched = append(enriched, EnrichedSalary{
			Source:             strings.TrimSpace(GetCell(row, srcCol)),
			EmployerName:       strings.TrimSpace(GetCell(row, empCol)),
			EmployerTAN:        strings.ToUpper(strings.TrimSpace(GetCell(row, tanCol))),
			NatureOfEmployment: DefaultStr(strings.ToUpper(strings.TrimSpace(GetCell(row, natCol))), "OTH"),
			EmployerAddress:    strings.TrimSpace(GetCell(row, addrCol)),
			EmployerCity:       strings.TrimSpace(GetCell(row, cityCol)),
			EmployerStateCode:  strings.TrimSpace(GetCell(row, stateCol)),
			EmployerPinCode:    strings.TrimSpace(GetCell(row, pinCol)),
			FinancialYear:      strings.TrimSpace(GetCell(row, fyCol)),
			Gross17_1:          g171,
			Perquisites17_2:  g172,
			Profits17_3:      g173,
			TotalGross:       totalGross,
			ExemptionsSec10:  s10,
			NetSalary:        netS10,
			StdDed16ia:       stdDed,
			EntAllow16ii:     entAllow,
			ProfTax16iii:     profTax,
			TotalSec16:       totalS16,
			ChargeableSalary: chargeable,
			ChapterVIA:       via,
			TDSDeducted:      tds,
		})
		count++
		lastDataRow = excelRow
	}

	if count > 0 {
		totalRow := lastDataRow + 1
		_ = f.SetCellValue(sheet, CellName(1, totalRow), "Total")
		_ = f.SetCellStyle(sheet, CellName(1, totalRow), CellName(baseCols+len(outHeaders), totalRow), st.TotalLabel)

		WriteTotalCell(f, sheet, tdsCol+1, 2, lastDataRow, totalRow, Round2(sumTDS), tdsCol != -1, ctx.ValuesOnly, st.TotalCurr)
		WriteTotalCell(f, sheet, viaCol+1, 2, lastDataRow, totalRow, Round2(sumVIA), viaCol != -1, ctx.ValuesOnly, st.TotalCurr)
		WriteTotalCell(f, sheet, baseCols+1, 2, lastDataRow, totalRow, Round2(sumGross), true, ctx.ValuesOnly, st.TotalCurr)
		WriteTotalCell(f, sheet, baseCols+2, 2, lastDataRow, totalRow, Round2(sumNetS10), true, ctx.ValuesOnly, st.TotalCurr)
		WriteTotalCell(f, sheet, baseCols+3, 2, lastDataRow, totalRow, Round2(sumS16), true, ctx.ValuesOnly, st.TotalCurr)
		WriteTotalCell(f, sheet, baseCols+4, 2, lastDataRow, totalRow, Round2(sumChargeable), true, ctx.ValuesOnly, st.TotalCurr)
	}

	ApplyColWidths(f, sheet, baseCols+1, []float64{22, 24, 24, 28})
	_ = FreezeHeader(f, sheet)

	ctx.Salaries = enriched

	var summaries []SummaryItem
	if count > 0 {
		summaries = append(summaries,
			SummaryItem{
				Section:  s.Name(),
				Schedule: "Schedule Salary",
				Metric:   "Income Chargeable under Salary (INR)",
				Amount:   Round2(sumChargeable),
				Notes:    fmt.Sprintf("Gross INR %.2f across %d employer record(s)", sumGross, count),
			},
			SummaryItem{
				Section:  s.Name(),
				Schedule: "Schedule TDS1",
				Metric:   "Total Salary TDS Deducted - Sec 192 (INR)",
				Amount:   Round2(sumTDS),
				Notes:    "Cross-check against Form 26AS Part A (Sec 192)",
			},
		)
	}
	return count, summaries, nil
}

func sumColsFormula(row int, colIdxs ...int) string {
	var parts []string
	for _, idx := range colIdxs {
		if idx >= 0 {
			parts = append(parts, CellName(idx+1, row))
		}
	}
	if len(parts) == 0 {
		return "0"
	}
	return strings.Join(parts, "+")
}

func (s *salarySection) WriteTemplate(f *excelize.File, cfg config.Config, st *Styles) error {
	sheet := cfg.SalarySheet
	if err := ensureSheet(f, sheet); err != nil {
		return err
	}
	c := cfg.SalaryCols
	headers := []string{
		c.Source, c.EmployerName, c.EmployerTAN, c.NatureOfEmployment,
		c.EmployerAddress, c.EmployerCity, c.EmployerStateCode, c.EmployerPinCode, c.FinancialYear,
		c.GrossSalary17_1, c.Perquisites17_2, c.ProfitsInLieu17_3,
		c.ExemptionsSec10, c.StandardDeduction, c.EntertainmentAllowance,
		c.ProfessionalTax, c.ChapterVIADeductions, c.TDSDeducted, c.Notes,
	}
	if err := WriteHeaderRow(f, sheet, headers, st.Header); err != nil {
		return err
	}

	sample := []any{
		"Form 16", "Acme India Pvt. Ltd.", "BLRA12345B", "OTH",
		"100 MG Road", "Bengaluru", "15", "560001", "FY 2024-25",
		2400000.00, 350000.00, 0.00, 120000.00, 75000.00, 0.00, 2400.00, 150000.00, 520000.00,
		"Sample row — replace or import Form 16 / Form 12BA / Form 12B PDF",
	}
	for j, v := range sample {
		cell := CellName(j+1, 2)
		if err := f.SetCellValue(sheet, cell, v); err != nil {
			return err
		}
		if j >= 9 && j <= 17 {
			_ = f.SetCellStyle(sheet, cell, cell, st.Currency)
		}
	}

	ApplyColWidths(f, sheet, 1, []float64{12, 24, 14, 16, 28, 16, 14, 14, 14, 22, 20, 22, 20, 26, 26, 22, 24, 22, 40})
	return FreezeHeader(f, sheet)
}
