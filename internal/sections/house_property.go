package sections

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/anandf/incometax-tool/internal/config"
	"github.com/xuri/excelize/v2"
)

type housePropertySection struct{}

func init() {
	Register(&housePropertySection{})
}

func (s *housePropertySection) ID() string       { return "house-property" }
func (s *housePropertySection) Name() string     { return "House Property (Schedule HP)" }
func (s *housePropertySection) Order() int       { return 45 }
func (s *housePropertySection) RequiresFX() bool { return false }
func (s *housePropertySection) InputSheet(cfg config.Config) string {
	return cfg.HousePropertySheet
}

func (s *housePropertySection) HasData(ctx *Context) bool {
	return SheetHasDataRows(ctx.File, ctx.Config.HousePropertySheet)
}

// ComputeHouseProperty calculates Annual Value, 30% standard deduction u/s 24(a),
// Sec 24(b) interest (capped at ₹2,00,000 for Self-Occupied), and net Income from House Property.
func ComputeHouseProperty(hp *EnrichedHouseProperty) {
	pType := strings.ToUpper(strings.TrimSpace(hp.PropertyType))
	if pType == "" {
		pType = "S"
	}
	hp.PropertyType = pType
	if hp.OwnerSharePct <= 0 || hp.OwnerSharePct > 100 {
		hp.OwnerSharePct = 100
	}
	hp.TotalUnrealTaxINR = Round2(hp.UnrealizedRentINR + hp.MunicipalTaxINR)

	if pType == "S" {
		hp.BalanceALVINR = 0
		hp.AnnualPropOwnedINR = 0
		hp.StdDed30PctINR = 0
		cappedInt := hp.Interest24bINR
		if cappedInt > 200000 {
			cappedInt = 200000
		}
		hp.TotalDeductionsINR = Round2(cappedInt)
		hp.IncomeOfHPINR = Round2(-cappedInt + hp.ArrearsRentINR)
		return
	}

	bal := math.Max(0, hp.GrossRentINR-hp.TotalUnrealTaxINR)
	hp.BalanceALVINR = Round2(bal)
	ownBal := Round2(bal * hp.OwnerSharePct / 100.0)
	hp.AnnualPropOwnedINR = ownBal
	hp.StdDed30PctINR = Round2(ownBal * 0.30)
	hp.TotalDeductionsINR = Round2(hp.StdDed30PctINR + hp.Interest24bINR)
	hp.IncomeOfHPINR = Round2(ownBal - hp.TotalDeductionsINR + hp.ArrearsRentINR)
}

func (s *housePropertySection) Process(ctx *Context) (int, []SummaryItem, error) {
	sheet := FindSheetName(ctx.File, ctx.Config.HousePropertySheet)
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
	cols := ctx.Config.HousePropertyCols

	typeCol := FindCol(idxMap, cols.PropertyType)
	ownerCol := FindCol(idxMap, cols.PropertyOwner)
	addrCol := FindCol(idxMap, cols.Address)
	cityCol := FindCol(idxMap, cols.City)
	stateCol := FindCol(idxMap, cols.StateCode)
	ccCol := FindCol(idxMap, cols.CountryCode)
	pinCol := FindCol(idxMap, cols.PinCode)
	coOwnCol := FindCol(idxMap, cols.CoOwned)
	shareCol := FindCol(idxMap, cols.OwnerSharePct)
	coNameCol := FindCol(idxMap, cols.CoOwnerName)
	coPANCol := FindCol(idxMap, cols.CoOwnerPAN)
	coShareCol := FindCol(idxMap, cols.CoOwnerSharePct)
	tenNameCol := FindCol(idxMap, cols.TenantName)
	tenPANCol := FindCol(idxMap, cols.TenantPAN)
	rentCol := FindCol(idxMap, cols.GrossRentINR)
	unrealCol := FindCol(idxMap, cols.UnrealizedRentINR)
	taxCol := FindCol(idxMap, cols.MunicipalTaxINR)
	loanFromCol := FindCol(idxMap, cols.LoanTakenFrom)
	lenderCol := FindCol(idxMap, cols.LenderName)
	loanAccCol := FindCol(idxMap, cols.LoanAccountNo)
	loanDateCol := FindCol(idxMap, cols.LoanDate)
	loanTotCol := FindCol(idxMap, cols.TotalLoanINR)
	loanOutCol := FindCol(idxMap, cols.OutstandingLoanINR)
	int24bCol := FindCol(idxMap, cols.Interest24bINR)
	arrearsCol := FindCol(idxMap, cols.ArrearsRentINR)
	notesCol := FindCol(idxMap, cols.Notes)

	baseCols := len(rows[0])
	outHeaders := []string{
		"Annual Value Owned (INR)",
		"30% Std Deduction 24(a) (INR)",
		"Total Deductions (INR)",
		"Net Income from House Property (INR)",
	}
	for i, h := range outHeaders {
		_ = f.SetCellValue(sheet, CellName(baseCols+i+1, 1), h)
	}
	_ = f.SetCellStyle(sheet, CellName(baseCols+1, 1), CellName(baseCols+len(outHeaders), 1), st.Header)
	_ = f.SetRowHeight(sheet, 1, 28)

	var enriched []EnrichedHouseProperty
	var sumAnnual, sumStd30, sumDed, sumNet float64
	count := 0
	lastDataRow := 1

	for rIdx := 1; rIdx < len(rows); rIdx++ {
		row := rows[rIdx]
		if IsEmptyRow(row) || strings.EqualFold(strings.TrimSpace(GetCell(row, 0)), "Total") {
			continue
		}
		excelRow := rIdx + 1

		addr := strings.TrimSpace(GetCell(row, addrCol))
		city := strings.TrimSpace(GetCell(row, cityCol))
		rent, hasRent, _ := ParseAmount(GetCell(row, rentCol))
		int24b, hasInt, _ := ParseAmount(GetCell(row, int24bCol))
		if addr == "" && city == "" && !hasRent && !hasInt {
			continue
		}

		share, hasShare, _ := ParseAmount(GetCell(row, shareCol))
		if !hasShare || share <= 0 {
			share = 100
		}
		coShare, _, _ := ParseAmount(GetCell(row, coShareCol))
		unreal, _, _ := ParseAmount(GetCell(row, unrealCol))
		mTax, _, _ := ParseAmount(GetCell(row, taxCol))
		totLoan, _, _ := ParseAmount(GetCell(row, loanTotCol))
		outLoan, _, _ := ParseAmount(GetCell(row, loanOutCol))
		arrears, _, _ := ParseAmount(GetCell(row, arrearsCol))

		var loanDt time.Time
		var hasLoanDt bool
		if loanDateCol != -1 {
			if raw := strings.TrimSpace(GetCell(row, loanDateCol)); raw != "" {
				if dt, err := ParseExcelDate(f, sheet, CellName(loanDateCol+1, excelRow), raw); err == nil {
					loanDt = dt
					hasLoanDt = true
				}
			}
		}

		hp := EnrichedHouseProperty{
			PropertyType:       DefaultStr(strings.ToUpper(strings.TrimSpace(GetCell(row, typeCol))), "S"),
			PropertyOwner:      DefaultStr(strings.ToUpper(strings.TrimSpace(GetCell(row, ownerCol))), "SE"),
			Address:            addr,
			City:               city,
			StateCode:          DefaultStr(strings.TrimSpace(GetCell(row, stateCol)), "15"),
			CountryCode:        DefaultStr(strings.TrimSpace(GetCell(row, ccCol)), "91"),
			PinCode:            strings.TrimSpace(GetCell(row, pinCol)),
			CoOwned:            DefaultStr(strings.ToUpper(strings.TrimSpace(GetCell(row, coOwnCol))), "NO"),
			OwnerSharePct:      share,
			CoOwnerName:        strings.TrimSpace(GetCell(row, coNameCol)),
			CoOwnerPAN:         strings.ToUpper(strings.TrimSpace(GetCell(row, coPANCol))),
			CoOwnerSharePct:    coShare,
			TenantName:         strings.TrimSpace(GetCell(row, tenNameCol)),
			TenantPAN:          strings.ToUpper(strings.TrimSpace(GetCell(row, tenPANCol))),
			GrossRentINR:       rent,
			UnrealizedRentINR:  unreal,
			MunicipalTaxINR:    mTax,
			LoanTakenFrom:      strings.ToUpper(strings.TrimSpace(GetCell(row, loanFromCol))),
			LenderName:         strings.TrimSpace(GetCell(row, lenderCol)),
			LoanAccountNo:      strings.TrimSpace(GetCell(row, loanAccCol)),
			LoanDate:           loanDt,
			HasLoanDate:        hasLoanDt,
			TotalLoanINR:       totLoan,
			OutstandingLoanINR: outLoan,
			Interest24bINR:     int24b,
			ArrearsRentINR:     arrears,
			Notes:              strings.TrimSpace(GetCell(row, notesCol)),
		}
		ComputeHouseProperty(&hp)

		c1 := CellName(baseCols+1, excelRow)
		c2 := CellName(baseCols+2, excelRow)
		c3 := CellName(baseCols+3, excelRow)
		c4 := CellName(baseCols+4, excelRow)
		_ = f.SetCellValue(sheet, c1, hp.AnnualPropOwnedINR)
		_ = f.SetCellValue(sheet, c2, hp.StdDed30PctINR)
		_ = f.SetCellValue(sheet, c3, hp.TotalDeductionsINR)
		_ = f.SetCellValue(sheet, c4, hp.IncomeOfHPINR)
		_ = f.SetCellStyle(sheet, c1, c4, st.Currency)

		sumAnnual += hp.AnnualPropOwnedINR
		sumStd30 += hp.StdDed30PctINR
		sumDed += hp.TotalDeductionsINR
		sumNet += hp.IncomeOfHPINR
		enriched = append(enriched, hp)
		count++
		lastDataRow = excelRow
	}

	if count > 0 {
		totalRow := lastDataRow + 1
		_ = f.SetCellValue(sheet, CellName(1, totalRow), "Total")
		_ = f.SetCellStyle(sheet, CellName(1, totalRow), CellName(baseCols+len(outHeaders), totalRow), st.TotalLabel)
		WriteTotalCell(f, sheet, baseCols+1, 2, lastDataRow, totalRow, Round2(sumAnnual), true, ctx.ValuesOnly, st.TotalCurr)
		WriteTotalCell(f, sheet, baseCols+2, 2, lastDataRow, totalRow, Round2(sumStd30), true, ctx.ValuesOnly, st.TotalCurr)
		WriteTotalCell(f, sheet, baseCols+3, 2, lastDataRow, totalRow, Round2(sumDed), true, ctx.ValuesOnly, st.TotalCurr)
		WriteTotalCell(f, sheet, baseCols+4, 2, lastDataRow, totalRow, Round2(sumNet), true, ctx.ValuesOnly, st.TotalCurr)
	}

	ApplyColWidths(f, sheet, baseCols+1, []float64{22, 24, 20, 28})
	_ = FreezeHeader(f, sheet)
	ctx.HouseProperties = enriched

	var summaries []SummaryItem
	if count > 0 {
		summaries = append(summaries, SummaryItem{
			Section:  s.Name(),
			Schedule: "Schedule HP",
			Metric:   "Income Chargeable under House Property (INR)",
			Amount:   Round2(sumNet),
			Notes:    fmt.Sprintf("Across %d property(s); 30%% std deduction & Sec 24(b) interest applied", count),
		})
	}
	return count, summaries, nil
}

func (s *housePropertySection) WriteTemplate(f *excelize.File, cfg config.Config, st *Styles) error {
	sheet := cfg.HousePropertySheet
	if err := ensureSheet(f, sheet); err != nil {
		return err
	}
	c := cfg.HousePropertyCols
	headers := []string{
		c.PropertyType, c.PropertyOwner, c.Address, c.City, c.StateCode, c.CountryCode, c.PinCode,
		c.CoOwned, c.OwnerSharePct, c.CoOwnerName, c.CoOwnerPAN, c.CoOwnerSharePct,
		c.TenantName, c.TenantPAN, c.GrossRentINR, c.UnrealizedRentINR, c.MunicipalTaxINR,
		c.LoanTakenFrom, c.LenderName, c.LoanAccountNo, c.LoanDate, c.TotalLoanINR, c.OutstandingLoanINR,
		c.Interest24bINR, c.ArrearsRentINR, c.Notes,
	}
	if err := WriteHeaderRow(f, sheet, headers, st.Header); err != nil {
		return err
	}

	rows := [][]any{
		{"S", "SE", "A110, Sample Residency, Main Road", "Bengaluru", "15", "91", "560062", "NO", 100.0, "", "", 0.0, "", "", 0.0, 0.0, 0.0, "", "", "", "", 0.0, 0.0, 0.0, 0.0, "Self-occupied residence (annual value nil)"},
	}
	for i, row := range rows {
		r := i + 2
		for j, v := range row {
			cell := CellName(j+1, r)
			if err := f.SetCellValue(sheet, cell, v); err != nil {
				return err
			}
			switch j {
			case 14, 15, 16, 21, 22, 23, 24:
				_ = f.SetCellStyle(sheet, cell, cell, st.Currency)
			}
		}
	}

	ApplyColWidths(f, sheet, 1, []float64{18, 16, 34, 16, 12, 12, 12, 16, 16, 20, 14, 16, 20, 14, 18, 18, 18, 14, 24, 18, 16, 18, 20, 20, 20, 36})
	return FreezeHeader(f, sheet)
}
