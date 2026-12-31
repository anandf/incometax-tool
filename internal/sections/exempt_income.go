package sections

import (
	"fmt"
	"math"
	"strings"

	"github.com/anandf/incometax-tool/internal/config"
	"github.com/xuri/excelize/v2"
)

type exemptIncomeSection struct{}

func init() {
	Register(&exemptIncomeSection{})
}

func (s *exemptIncomeSection) ID() string       { return "exempt-income" }
func (s *exemptIncomeSection) Name() string     { return "Exempt Income (Schedule EI)" }
func (s *exemptIncomeSection) Order() int       { return 67 }
func (s *exemptIncomeSection) RequiresFX() bool { return false }
func (s *exemptIncomeSection) InputSheet(cfg config.Config) string {
	return cfg.ExemptIncomeSheet
}

func (s *exemptIncomeSection) HasData(ctx *Context) bool {
	return SheetHasDataRows(ctx.File, ctx.Config.ExemptIncomeSheet)
}

func (s *exemptIncomeSection) Process(ctx *Context) (int, []SummaryItem, error) {
	sheet := FindSheetName(ctx.File, ctx.Config.ExemptIncomeSheet)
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
	cols := ctx.Config.ExemptIncomeCols

	catCol := FindCol(idxMap, cols.Category)
	descCol := FindCol(idxMap, cols.Description)
	grossCol := FindCol(idxMap, cols.GrossAmountINR)
	expCol := FindCol(idxMap, cols.ExpenditureINR)
	ccCol := FindCol(idxMap, cols.CountryCode)
	dtaaCol := FindCol(idxMap, cols.ArticleDTAA)
	notesCol := FindCol(idxMap, cols.Notes)

	baseCols := len(rows[0])
	_ = f.SetCellValue(sheet, CellName(baseCols+1, 1), "Net Exempt Income (INR)")
	_ = f.SetCellStyle(sheet, CellName(baseCols+1, 1), CellName(baseCols+1, 1), st.Header)
	_ = f.SetRowHeight(sheet, 1, 26)

	var enriched []EnrichedExemptIncome
	var sumNet float64
	count := 0
	lastDataRow := 1

	for rIdx := 1; rIdx < len(rows); rIdx++ {
		row := rows[rIdx]
		if IsEmptyRow(row) || strings.EqualFold(strings.TrimSpace(GetCell(row, 0)), "Total") {
			continue
		}
		excelRow := rIdx + 1
		cat := strings.TrimSpace(GetCell(row, catCol))
		desc := strings.TrimSpace(GetCell(row, descCol))
		gross, hasGross, _ := ParseAmount(GetCell(row, grossCol))
		exp, _, _ := ParseAmount(GetCell(row, expCol))
		if cat == "" && desc == "" && !hasGross {
			continue
		}
		net := Round2(math.Max(0, gross-exp))
		netCell := CellName(baseCols+1, excelRow)
		_ = f.SetCellValue(sheet, netCell, net)
		_ = f.SetCellStyle(sheet, netCell, netCell, st.Currency)

		sumNet += net
		enriched = append(enriched, EnrichedExemptIncome{
			Category:       DefaultStr(cat, "Other Exempt"),
			Description:    desc,
			GrossAmountINR: Round2(gross),
			ExpenditureINR: Round2(exp),
			NetAmountINR:   net,
			CountryCode:    strings.TrimSpace(GetCell(row, ccCol)),
			ArticleDTAA:    strings.TrimSpace(GetCell(row, dtaaCol)),
			Notes:          strings.TrimSpace(GetCell(row, notesCol)),
		})
		count++
		lastDataRow = excelRow
	}

	if count > 0 {
		totalRow := lastDataRow + 1
		_ = f.SetCellValue(sheet, CellName(1, totalRow), "Total")
		_ = f.SetCellStyle(sheet, CellName(1, totalRow), CellName(baseCols+1, totalRow), st.TotalLabel)
		WriteTotalCell(f, sheet, baseCols+1, 2, lastDataRow, totalRow, Round2(sumNet), true, ctx.ValuesOnly, st.TotalCurr)
	}

	ApplyColWidths(f, sheet, baseCols+1, []float64{24})
	_ = FreezeHeader(f, sheet)
	ctx.ExemptIncomes = enriched

	var summaries []SummaryItem
	if count > 0 {
		summaries = append(summaries, SummaryItem{
			Section:  s.Name(),
			Schedule: "Schedule EI",
			Metric:   "Total Exempt Income (INR)",
			Amount:   Round2(sumNet),
			Notes:    fmt.Sprintf("Across %d exempt income entry(s)", count),
		})
	}
	return count, summaries, nil
}

func (s *exemptIncomeSection) WriteTemplate(f *excelize.File, cfg config.Config, st *Styles) error {
	sheet := cfg.ExemptIncomeSheet
	if err := ensureSheet(f, sheet); err != nil {
		return err
	}
	c := cfg.ExemptIncomeCols
	headers := []string{
		c.Category, c.Description, c.GrossAmountINR, c.ExpenditureINR, c.CountryCode, c.ArticleDTAA, c.Notes,
	}
	if err := WriteHeaderRow(f, sheet, headers, st.Header); err != nil {
		return err
	}

	rows := [][]any{
		{"Interest", "PPF Interest (Sec 10(11))", 45000.00, 0.00, "", "", "Tax-free interest — reported in Schedule EI"},
	}
	for i, row := range rows {
		r := i + 2
		for j, v := range row {
			cell := CellName(j+1, r)
			if err := f.SetCellValue(sheet, cell, v); err != nil {
				return err
			}
			if j == 2 || j == 3 {
				_ = f.SetCellStyle(sheet, cell, cell, st.Currency)
			}
		}
	}

	ApplyColWidths(f, sheet, 1, []float64{18, 34, 20, 18, 14, 16, 40})
	return FreezeHeader(f, sheet)
}
