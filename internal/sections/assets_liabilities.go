package sections

import (
	"fmt"
	"strings"

	"github.com/anandf/incometax-tool/internal/config"
	"github.com/xuri/excelize/v2"
)

type assetsLiabilitiesSection struct{}

func init() {
	Register(&assetsLiabilitiesSection{})
}

func (s *assetsLiabilitiesSection) ID() string       { return "assets-liabilities" }
func (s *assetsLiabilitiesSection) Name() string     { return "Assets & Liabilities (Schedule AL)" }
func (s *assetsLiabilitiesSection) Order() int       { return 68 }
func (s *assetsLiabilitiesSection) RequiresFX() bool { return false }
func (s *assetsLiabilitiesSection) InputSheet(cfg config.Config) string {
	return cfg.AssetsLiabilitiesSheet
}

func (s *assetsLiabilitiesSection) HasData(ctx *Context) bool {
	return SheetHasDataRows(ctx.File, ctx.Config.AssetsLiabilitiesSheet)
}

func (s *assetsLiabilitiesSection) Process(ctx *Context) (int, []SummaryItem, error) {
	sheet := FindSheetName(ctx.File, ctx.Config.AssetsLiabilitiesSheet)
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
	cols := ctx.Config.AssetsLiabilitiesCols

	catCol := FindCol(idxMap, cols.Category)
	typeCol := FindCol(idxMap, cols.AssetType)
	descCol := FindCol(idxMap, cols.Description)
	addrCol := FindCol(idxMap, cols.Address)
	cityCol := FindCol(idxMap, cols.City)
	stateCol := FindCol(idxMap, cols.StateCode)
	pinCol := FindCol(idxMap, cols.PinCode)
	amtCol := FindCol(idxMap, cols.CostOrAmountINR)
	notesCol := FindCol(idxMap, cols.Notes)

	var enriched []EnrichedAssetLiability
	var sumImmovable, sumMovable, sumLiabilities float64
	count := 0
	lastDataRow := 1

	for rIdx := 1; rIdx < len(rows); rIdx++ {
		row := rows[rIdx]
		if IsEmptyRow(row) || strings.EqualFold(strings.TrimSpace(GetCell(row, 0)), "Total") {
			continue
		}
		excelRow := rIdx + 1

		cat := strings.TrimSpace(GetCell(row, catCol))
		aType := strings.TrimSpace(GetCell(row, typeCol))
		desc := strings.TrimSpace(GetCell(row, descCol))
		amt, hasAmt, _ := ParseAmount(GetCell(row, amtCol))
		if cat == "" && aType == "" && desc == "" && !hasAmt {
			continue
		}

		catNorm := normalizeALCategory(cat, aType)
		switch catNorm {
		case "Immovable Asset":
			sumImmovable += amt
		case "Liability":
			sumLiabilities += amt
		default:
			sumMovable += amt
		}

		enriched = append(enriched, EnrichedAssetLiability{
			Category:        catNorm,
			AssetType:       aType,
			Description:     desc,
			Address:         strings.TrimSpace(GetCell(row, addrCol)),
			City:            strings.TrimSpace(GetCell(row, cityCol)),
			StateCode:       strings.TrimSpace(GetCell(row, stateCol)),
			PinCode:         strings.TrimSpace(GetCell(row, pinCol)),
			CostOrAmountINR: amt,
			Notes:           strings.TrimSpace(GetCell(row, notesCol)),
		})
		count++
		lastDataRow = excelRow
	}

	if count > 0 {
		totalRow := lastDataRow + 1
		_ = f.SetCellValue(sheet, CellName(1, totalRow), "Total")
		_ = f.SetCellStyle(sheet, CellName(1, totalRow), CellName(len(rows[0]), totalRow), st.TotalLabel)
		WriteTotalCell(f, sheet, amtCol+1, 2, lastDataRow, totalRow, Round2(sumImmovable+sumMovable+sumLiabilities), amtCol != -1, ctx.ValuesOnly, st.TotalCurr)
	}

	_ = FreezeHeader(f, sheet)
	ctx.AssetsLiabilities = enriched

	var summaries []SummaryItem
	if count > 0 {
		totAssets := Round2(sumImmovable + sumMovable)
		note := fmt.Sprintf("Immovable: INR %.2f | Movable: INR %.2f", Round2(sumImmovable), Round2(sumMovable))
		if sumLiabilities > 0 {
			note += fmt.Sprintf(" | Liabilities: INR %.2f", Round2(sumLiabilities))
		}
		summaries = append(summaries, SummaryItem{
			Section:  s.Name(),
			Schedule: "Schedule AL",
			Metric:   "Total Assets (Schedule AL) (INR)",
			Amount:   totAssets,
			Notes:    note,
		})
	}
	return count, summaries, nil
}

func normalizeALCategory(cat, assetType string) string {
	cl := strings.ToLower(strings.TrimSpace(cat))
	tl := strings.ToLower(strings.TrimSpace(assetType))
	switch {
	case strings.Contains(cl, "liab") || strings.Contains(tl, "liab"):
		return "Liability"
	case strings.Contains(cl, "immov") || (!strings.Contains(cl, "mov") && (strings.Contains(tl, "land") || strings.Contains(tl, "building") || strings.Contains(tl, "apartment") || strings.Contains(tl, "flat") || strings.Contains(tl, "house"))):
		return "Immovable Asset"
	default:
		return "Movable Asset"
	}
}

func (s *assetsLiabilitiesSection) WriteTemplate(f *excelize.File, cfg config.Config, st *Styles) error {
	sheet := cfg.AssetsLiabilitiesSheet
	if err := ensureSheet(f, sheet); err != nil {
		return err
	}
	c := cfg.AssetsLiabilitiesCols
	headers := []string{
		c.Category, c.AssetType, c.Description, c.Address,
		c.City, c.StateCode, c.PinCode, c.CostOrAmountINR, c.Notes,
	}
	if err := WriteHeaderRow(f, sheet, headers, st.Header); err != nil {
		return err
	}

	rows := [][]any{
		{"Immovable Asset", "Apartment", "Residential Flat", "A110, Sample Residency, Main Road", "Bengaluru", "15", "560062", 7500000.00, "Schedule AL immovable property cost"},
		{"Movable Asset", "Deposits in Bank", "Savings & FD balances at year-end", "", "", "", "", 1000000.00, "Schedule AL movable asset"},
		{"Movable Asset", "Shares & Securities", "Indian equity & MF cost at year-end", "", "", "", "", 1500000.00, "Schedule AL movable asset"},
	}
	for i, row := range rows {
		r := i + 2
		for j, v := range row {
			cell := CellName(j+1, r)
			if err := f.SetCellValue(sheet, cell, v); err != nil {
				return err
			}
			if j == 7 {
				_ = f.SetCellStyle(sheet, cell, cell, st.Currency)
			}
		}
	}

	ApplyColWidths(f, sheet, 1, []float64{18, 24, 30, 38, 18, 12, 12, 22, 42})
	return FreezeHeader(f, sheet)
}
