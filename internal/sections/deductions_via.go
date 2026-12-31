package sections

import (
	"fmt"
	"math"
	"strings"

	"github.com/anandf/incometax-tool/internal/config"
	"github.com/xuri/excelize/v2"
)

type deductionsVIASection struct{}

func init() {
	Register(&deductionsVIASection{})
}

func (s *deductionsVIASection) ID() string       { return "deductions-via" }
func (s *deductionsVIASection) Name() string     { return "Chapter VI-A Deductions (Schedule VI-A)" }
func (s *deductionsVIASection) Order() int       { return 66 }
func (s *deductionsVIASection) RequiresFX() bool { return false }
func (s *deductionsVIASection) InputSheet(cfg config.Config) string {
	return cfg.DeductionsVIASheet
}

func (s *deductionsVIASection) HasData(ctx *Context) bool {
	return SheetHasDataRows(ctx.File, ctx.Config.DeductionsVIASheet)
}

// DefaultChapVIACap returns the statutory INR cap for common Chapter VI-A sections (0 means uncapped / salary-based).
func DefaultChapVIACap(section, subCat string) float64 {
	sec := NormalizeChapVIASection(section)
	sub := strings.ToLower(subCat)
	switch sec {
	case "80C", "80CCC", "80CCD(1)":
		return 150000
	case "80CCD(1B)":
		return 50000
	case "80D":
		if strings.Contains(sub, "senior") {
			return 50000
		}
		if strings.Contains(sub, "both") {
			return 100000
		}
		return 25000
	case "80DD", "80U":
		return 125000
	case "80DDB":
		return 100000
	case "80EE":
		return 50000
	case "80EEA", "80EEB":
		return 150000
	case "80GG":
		return 60000
	case "80TTA":
		return 10000
	case "80TTB":
		return 50000
	case "80RRB", "80QQB":
		return 300000
	case "80CCH":
		return 288000
	default:
		return 0
	}
}

// NormalizeChapVIASection normalizes section codes like "section80CCDEmployer", "80ccd(2)", "80tta" into canonical form.
func NormalizeChapVIASection(raw string) string {
	s := strings.ToUpper(strings.TrimSpace(raw))
	s = strings.TrimPrefix(s, "SECTION")
	s = strings.TrimPrefix(s, "SEC")
	s = strings.TrimSpace(s)
	switch s {
	case "80CCDEMPLOYER", "80CCD2", "80CCD(2)":
		return "80CCD(2)"
	case "80CCDEMPLOYEEORSE", "80CCD1", "80CCD(1)":
		return "80CCD(1)"
	case "80CCD1B", "80CCD(1B)":
		return "80CCD(1B)"
	default:
		return s
	}
}

func (s *deductionsVIASection) Process(ctx *Context) (int, []SummaryItem, error) {
	sheet := FindSheetName(ctx.File, ctx.Config.DeductionsVIASheet)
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
	cols := ctx.Config.DeductionsVIACols

	secCol := FindCol(idxMap, cols.Section)
	subCol := FindCol(idxMap, cols.SubCategory)
	descCol := FindCol(idxMap, cols.Description)
	idCol := FindCol(idxMap, cols.Identifier)
	claimedCol := FindCol(idxMap, cols.ClaimedINR)
	capCol := FindCol(idxMap, cols.EligibleCapINR)
	notesCol := FindCol(idxMap, cols.Notes)

	baseCols := len(rows[0])
	outHeaders := []string{"Eligible Deduction (INR)"}
	_ = f.SetCellValue(sheet, CellName(baseCols+1, 1), outHeaders[0])
	_ = f.SetCellStyle(sheet, CellName(baseCols+1, 1), CellName(baseCols+1, 1), st.Header)
	_ = f.SetRowHeight(sheet, 1, 26)

	var enriched []EnrichedDeductionVIA
	var sumClaimed, sumEligible float64
	count := 0
	lastDataRow := 1

	for rIdx := 1; rIdx < len(rows); rIdx++ {
		row := rows[rIdx]
		if IsEmptyRow(row) || strings.EqualFold(strings.TrimSpace(GetCell(row, 0)), "Total") {
			continue
		}
		excelRow := rIdx + 1
		sec := NormalizeChapVIASection(GetCell(row, secCol))
		sub := strings.TrimSpace(GetCell(row, subCol))
		claimed, hasClaimed, _ := ParseAmount(GetCell(row, claimedCol))
		if sec == "" && !hasClaimed {
			continue
		}
		capVal, hasCap, _ := ParseAmount(GetCell(row, capCol))
		if !hasCap || capVal == 0 {
			capVal = DefaultChapVIACap(sec, sub)
		}
		eligible := claimed
		if capVal > 0 {
			eligible = math.Min(claimed, capVal)
		}
		eligible = Round2(math.Max(0, eligible))

		eligCell := CellName(baseCols+1, excelRow)
		_ = f.SetCellValue(sheet, eligCell, eligible)
		_ = f.SetCellStyle(sheet, eligCell, eligCell, st.Currency)

		sumClaimed += claimed
		sumEligible += eligible
		enriched = append(enriched, EnrichedDeductionVIA{
			Section:        sec,
			SubCategory:    sub,
			Description:    strings.TrimSpace(GetCell(row, descCol)),
			Identifier:     strings.TrimSpace(GetCell(row, idCol)),
			ClaimedINR:     Round2(claimed),
			EligibleCapINR: Round2(capVal),
			EligibleINR:    eligible,
			Notes:          strings.TrimSpace(GetCell(row, notesCol)),
		})
		count++
		lastDataRow = excelRow
	}

	if count > 0 {
		totalRow := lastDataRow + 1
		_ = f.SetCellValue(sheet, CellName(1, totalRow), "Total")
		_ = f.SetCellStyle(sheet, CellName(1, totalRow), CellName(baseCols+1, totalRow), st.TotalLabel)
		WriteTotalCell(f, sheet, claimedCol+1, 2, lastDataRow, totalRow, Round2(sumClaimed), claimedCol != -1, ctx.ValuesOnly, st.TotalCurr)
		WriteTotalCell(f, sheet, baseCols+1, 2, lastDataRow, totalRow, Round2(sumEligible), true, ctx.ValuesOnly, st.TotalCurr)
	}

	ApplyColWidths(f, sheet, baseCols+1, []float64{24})
	_ = FreezeHeader(f, sheet)
	ctx.DeductionsVIA = enriched

	var summaries []SummaryItem
	if count > 0 {
		summaries = append(summaries, SummaryItem{
			Section:  s.Name(),
			Schedule: "Schedule VI-A",
			Metric:   "Total Eligible Chapter VI-A Deductions (INR)",
			Amount:   Round2(sumEligible),
			Notes:    fmt.Sprintf("Across %d deduction item(s) (Claimed: INR %.2f)", count, Round2(sumClaimed)),
		})
	}
	return count, summaries, nil
}

func (s *deductionsVIASection) WriteTemplate(f *excelize.File, cfg config.Config, st *Styles) error {
	sheet := cfg.DeductionsVIASheet
	if err := ensureSheet(f, sheet); err != nil {
		return err
	}
	c := cfg.DeductionsVIACols
	headers := []string{
		c.Section, c.SubCategory, c.Description, c.Identifier, c.ClaimedINR, c.EligibleCapINR, c.Notes,
	}
	if err := WriteHeaderRow(f, sheet, headers, st.Header); err != nil {
		return err
	}

	rows := [][]any{
		{"80CCD(2)", "Employer NPS", "Employer contribution to NPS (allowed in New & Old Regime)", "", 120000.00, 0.00, "Up to 14% of Basic+DA under New Regime"},
		{"80TTA", "Savings Interest", "Deduction on savings bank interest (Old Regime only)", "", 10000.00, 10000.00, "Capped at ₹10,000 for non-senior citizens"},
	}
	for i, row := range rows {
		r := i + 2
		for j, v := range row {
			cell := CellName(j+1, r)
			if err := f.SetCellValue(sheet, cell, v); err != nil {
				return err
			}
			if j == 4 || j == 5 {
				_ = f.SetCellStyle(sheet, cell, cell, st.Currency)
			}
		}
	}

	ApplyColWidths(f, sheet, 1, []float64{14, 22, 38, 22, 20, 18, 40})
	return FreezeHeader(f, sheet)
}
