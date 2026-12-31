package sections

import (
	"fmt"
	"strings"
	"time"

	"github.com/anandf/incometax-tool/internal/config"
	"github.com/xuri/excelize/v2"
)

type carryForwardLossesSection struct{}

func init() {
	Register(&carryForwardLossesSection{})
}

func (s *carryForwardLossesSection) ID() string       { return "carry-forward-losses" }
func (s *carryForwardLossesSection) Name() string     { return "Carry Forward Losses (Schedule CFL)" }
func (s *carryForwardLossesSection) Order() int       { return 69 }
func (s *carryForwardLossesSection) RequiresFX() bool { return false }
func (s *carryForwardLossesSection) InputSheet(cfg config.Config) string {
	return cfg.CarryForwardLossSheet
}

func (s *carryForwardLossesSection) HasData(ctx *Context) bool {
	return SheetHasDataRows(ctx.File, ctx.Config.CarryForwardLossSheet)
}

func (s *carryForwardLossesSection) Process(ctx *Context) (int, []SummaryItem, error) {
	sheet := FindSheetName(ctx.File, ctx.Config.CarryForwardLossSheet)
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
	cols := ctx.Config.CarryForwardLossCols

	ayCol := FindCol(idxMap, cols.AssessmentYear)
	dateCol := FindCol(idxMap, cols.DateOfFiling)
	hpCol := FindCol(idxMap, cols.HousePropertyLoss)
	stcgCol := FindCol(idxMap, cols.STCGLoss)
	ltcgCol := FindCol(idxMap, cols.LTCGLoss)
	raceCol := FindCol(idxMap, cols.RaceHorseLoss)
	notesCol := FindCol(idxMap, cols.Notes)

	var enriched []EnrichedCarryForwardLoss
	var sumHP, sumSTCG, sumLTCG, sumRace float64
	count := 0
	lastDataRow := 1

	for rIdx := 1; rIdx < len(rows); rIdx++ {
		row := rows[rIdx]
		if IsEmptyRow(row) || strings.EqualFold(strings.TrimSpace(GetCell(row, 0)), "Total") {
			continue
		}
		excelRow := rIdx + 1
		ay := strings.TrimSpace(GetCell(row, ayCol))
		hp, _, _ := ParseAmount(GetCell(row, hpCol))
		stcg, _, _ := ParseAmount(GetCell(row, stcgCol))
		ltcg, _, _ := ParseAmount(GetCell(row, ltcgCol))
		race, _, _ := ParseAmount(GetCell(row, raceCol))
		if ay == "" && hp == 0 && stcg == 0 && ltcg == 0 && race == 0 {
			continue
		}

		var dt time.Time
		var hasDt bool
		if dateCol != -1 {
			if raw := strings.TrimSpace(GetCell(row, dateCol)); raw != "" {
				if parsed, err := ParseExcelDate(f, sheet, CellName(dateCol+1, excelRow), raw); err == nil {
					dt = parsed
					hasDt = true
				}
			}
		}

		sumHP += hp
		sumSTCG += stcg
		sumLTCG += ltcg
		sumRace += race
		enriched = append(enriched, EnrichedCarryForwardLoss{
			AssessmentYear:    ay,
			DateOfFiling:      dt,
			HasFilingDate:     hasDt,
			HousePropertyLoss: Round2(hp),
			STCGLoss:          Round2(stcg),
			LTCGLoss:          Round2(ltcg),
			RaceHorseLoss:     Round2(race),
			Notes:             strings.TrimSpace(GetCell(row, notesCol)),
		})
		count++
		lastDataRow = excelRow
	}

	if count > 0 {
		totalRow := lastDataRow + 1
		_ = f.SetCellValue(sheet, CellName(1, totalRow), "Total")
		_ = f.SetCellStyle(sheet, CellName(1, totalRow), CellName(len(rows[0]), totalRow), st.TotalLabel)
		WriteTotalCell(f, sheet, hpCol+1, 2, lastDataRow, totalRow, Round2(sumHP), hpCol != -1, ctx.ValuesOnly, st.TotalCurr)
		WriteTotalCell(f, sheet, stcgCol+1, 2, lastDataRow, totalRow, Round2(sumSTCG), stcgCol != -1, ctx.ValuesOnly, st.TotalCurr)
		WriteTotalCell(f, sheet, ltcgCol+1, 2, lastDataRow, totalRow, Round2(sumLTCG), ltcgCol != -1, ctx.ValuesOnly, st.TotalCurr)
		WriteTotalCell(f, sheet, raceCol+1, 2, lastDataRow, totalRow, Round2(sumRace), raceCol != -1, ctx.ValuesOnly, st.TotalCurr)
	}

	_ = FreezeHeader(f, sheet)
	ctx.CarryForwardLosses = enriched

	var summaries []SummaryItem
	if count > 0 && (sumHP+sumSTCG+sumLTCG+sumRace) > 0 {
		summaries = append(summaries, SummaryItem{
			Section:  s.Name(),
			Schedule: "Schedule CFL",
			Metric:   "Total Brought Forward Losses (INR)",
			Amount:   Round2(sumHP + sumSTCG + sumLTCG + sumRace),
			Notes:    fmt.Sprintf("HP: %.0f | STCL: %.0f | LTCL: %.0f across %d AY(s)", sumHP, sumSTCG, sumLTCG, count),
		})
	}
	return count, summaries, nil
}

func (s *carryForwardLossesSection) WriteTemplate(f *excelize.File, cfg config.Config, st *Styles) error {
	sheet := cfg.CarryForwardLossSheet
	if err := ensureSheet(f, sheet); err != nil {
		return err
	}
	c := cfg.CarryForwardLossCols
	headers := []string{
		c.AssessmentYear, c.DateOfFiling, c.HousePropertyLoss, c.STCGLoss, c.LTCGLoss, c.RaceHorseLoss, c.Notes,
	}
	if err := WriteHeaderRow(f, sheet, headers, st.Header); err != nil {
		return err
	}
	ApplyColWidths(f, sheet, 1, []float64{18, 16, 22, 18, 18, 20, 40})
	return FreezeHeader(f, sheet)
}
