package sections

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/anandf/incometax-tool/internal/config"
	"github.com/xuri/excelize/v2"
)

type capitalGains112Section struct{}

func init() {
	Register(&capitalGains112Section{})
}

func (s *capitalGains112Section) ID() string { return "capital-gains-112" }
func (s *capitalGains112Section) Name() string {
	return "Capital Gains u/s 112 (Property & Other Assets)"
}
func (s *capitalGains112Section) Order() int       { return 62 }
func (s *capitalGains112Section) RequiresFX() bool { return false }
func (s *capitalGains112Section) InputSheet(cfg config.Config) string {
	return cfg.OtherAssetsCGSheet
}

func (s *capitalGains112Section) HasData(ctx *Context) bool {
	return SheetHasDataRows(ctx.File, ctx.Config.OtherAssetsCGSheet)
}

// cbdtCII maps the Indian Financial Year start year (e.g. 2001 for FY 2001-02) to the
// official CBDT Cost Inflation Index (Base Year FY 2001-02 = 100).
var cbdtCII = map[int]int{
	2001: 100,
	2002: 105,
	2003: 109,
	2004: 113,
	2005: 117,
	2006: 122,
	2007: 129,
	2008: 137,
	2009: 148,
	2010: 167,
	2011: 184,
	2012: 200,
	2013: 220,
	2014: 240,
	2015: 254,
	2016: 264,
	2017: 272,
	2018: 280,
	2019: 289,
	2020: 301,
	2021: 317,
	2022: 331,
	2023: 348,
	2024: 363,
	2025: 376,
	2026: 384,
}

// CostInflationIndex returns the CBDT Cost Inflation Index for the Indian FY starting in fyStartYear.
// Acquisitions before FY 2001-02 clamp to base year FY 2001-02 (100).
func CostInflationIndex(fyStartYear int) (int, bool) {
	if fyStartYear < 2001 {
		return 100, true
	}
	v, ok := cbdtCII[fyStartYear]
	return v, ok
}

// IndianFYStartYear returns the starting calendar year of the Indian FY (Apr 1 - Mar 31) containing d.
func IndianFYStartYear(d time.Time) int {
	if d.Month() < time.April {
		return d.Year() - 1
	}
	return d.Year()
}

// IsImmovableProperty reports whether assetType represents land, building, or real estate.
func IsImmovableProperty(assetType string) bool {
	l := strings.ToLower(strings.TrimSpace(assetType))
	for _, kw := range []string{"land", "building", "property", "real estate", "flat", "house", "apartment", "plot", "immovable"} {
		if strings.Contains(l, kw) {
			return true
		}
	}
	return false
}

// OtherAssetCGClassification holds computed Section 112 / 50C / Budget 2024 figures.
type OtherAssetCGClassification struct {
	IsImmovable          bool
	HoldingDays          int
	EffectiveFVC         float64
	ComputedIndexedCost  float64
	GainWithoutIndex     float64
	GainWithIndex        float64
	HasIndexedGain       bool
	TaxableGain          float64
	TaxCategory          string
	BudgetPeriod         string
	RecommendedTaxOption string
}

// ClassifyOtherAssetCG applies Section 50C (10% safe harbour for immovable property),
// Section 112 holding periods (24m for property/unlisted shares; 36m pre-23-Jul-2024 or 24m
// on/after 23-Jul-2024 for gold/other assets), CBDT CII indexation, and Finance (No. 2) Act, 2024
// grandfathering comparison (12.5% without indexation vs 20% with indexation for property acquired before 23-Jul-2024).
func ClassifyOtherAssetCG(
	assetType string,
	acqDate, saleDate time.Time,
	hasAcq, hasSale bool,
	saleConsideration, stampDutyValue, costAcq, costImp, expenses, explicitIndexedCost, exemption float64,
) OtherAssetCGClassification {
	isImmovable := IsImmovableProperty(assetType)
	isUnlisted := strings.Contains(strings.ToLower(assetType), "unlisted")

	// Section 50C safe harbour: for immovable property, adopt Stamp Duty Value if > 110% of Sale Consideration.
	effectiveFVC := saleConsideration
	if isImmovable && stampDutyValue > 0 && stampDutyValue > saleConsideration*1.10 {
		effectiveFVC = stampDutyValue
	}

	holdingDays := 0
	if hasAcq && hasSale && !saleDate.Before(acqDate) {
		holdingDays = int(saleDate.Sub(acqDate).Hours() / 24)
	}

	preBudget2024 := hasSale && saleDate.Before(budget2024Cutoff)
	budgetPeriod := "On/After 23-Jul-2024"
	if preBudget2024 {
		budgetPeriod = "Before 23-Jul-2024"
	}

	// Determine LTCG vs STCG holding-period threshold.
	isLongTerm := false
	if hasAcq && hasSale {
		if isImmovable || isUnlisted || !preBudget2024 {
			// > 24 months (2 years)
			isLongTerm = saleDate.After(acqDate.AddDate(2, 0, 0))
		} else {
			// Other assets (e.g. gold/jewellery) sold before 23-Jul-2024: > 36 months (3 years)
			isLongTerm = saleDate.After(acqDate.AddDate(3, 0, 0))
		}
	}

	rawCost := Round2(costAcq + costImp)
	computedIndexed := rawCost
	if explicitIndexedCost > 0 {
		computedIndexed = Round2(explicitIndexedCost)
	} else if isLongTerm && hasAcq && hasSale && costAcq > 0 {
		acqCII, ok1 := CostInflationIndex(IndianFYStartYear(acqDate))
		saleCII, ok2 := CostInflationIndex(IndianFYStartYear(saleDate))
		if ok1 && ok2 && acqCII > 0 {
			computedIndexed = Round2(costAcq*float64(saleCII)/float64(acqCII) + costImp)
		}
	}

	applyExemption := func(rawGain float64) float64 {
		if !isLongTerm || exemption <= 0 || rawGain <= 0 {
			return Round2(rawGain)
		}
		if exemption >= rawGain {
			return 0
		}
		return Round2(rawGain - exemption)
	}

	gainNoIdx := applyExemption(effectiveFVC - rawCost - expenses)
	var gainIdx float64
	hasIndexedGain := false
	var taxableGain float64
	var taxCat string
	var taxOption string

	if !isLongTerm {
		taxCat = "STCG Slab"
		taxableGain = Round2(effectiveFVC - rawCost - expenses)
		gainNoIdx = taxableGain
		taxOption = "Taxed at applicable slab rate (STCG)"
	} else {
		taxCat = "LTCG 112"
		if preBudget2024 {
			hasIndexedGain = true
			gainIdx = applyExemption(effectiveFVC - computedIndexed - expenses)
			taxableGain = gainIdx
			taxOption = "20% u/s 112 with indexation (pre-23-Jul-2024)"
		} else {
			// Finance (No. 2) Act, 2024: general rate is 12.5% without indexation.
			taxableGain = gainNoIdx
			if isImmovable && hasAcq && acqDate.Before(budget2024Cutoff) {
				// Sec 112 second proviso grandfathering for resident individuals/HUFs on land/building acquired before 23-Jul-2024.
				hasIndexedGain = true
				gainIdx = applyExemption(effectiveFVC - computedIndexed - expenses)
				tax125 := Round2(math.Max(0, gainNoIdx) * 0.125)
				tax20 := Round2(math.Max(0, gainIdx) * 0.20)
				if tax20 < tax125 {
					taxOption = fmt.Sprintf("20%% indexed u/s 112 proviso (saves INR %.0f vs 12.5%%)", tax125-tax20)
				} else {
					taxOption = fmt.Sprintf("12.5%% without indexation (saves INR %.0f vs 20%% indexed)", tax20-tax125)
				}
			} else {
				taxOption = "12.5% u/s 112 without indexation (Budget 2024)"
			}
		}
	}

	return OtherAssetCGClassification{
		IsImmovable:          isImmovable,
		HoldingDays:          holdingDays,
		EffectiveFVC:         Round2(effectiveFVC),
		ComputedIndexedCost:  computedIndexed,
		GainWithoutIndex:     gainNoIdx,
		GainWithIndex:        gainIdx,
		HasIndexedGain:       hasIndexedGain,
		TaxableGain:          taxableGain,
		TaxCategory:          taxCat,
		BudgetPeriod:         budgetPeriod,
		RecommendedTaxOption: taxOption,
	}
}

type cg112Agg struct {
	count   int
	fvc     float64
	cost    float64
	exempt  float64
	taxable float64
}

func (s *capitalGains112Section) Process(ctx *Context) (int, []SummaryItem, error) {
	sheet := FindSheetName(ctx.File, ctx.Config.OtherAssetsCGSheet)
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
	cols := ctx.Config.OtherAssetsCGCols

	assetCol := FindCol(idxMap, cols.AssetType)
	descCol := FindCol(idxMap, cols.AssetDescription)
	acqDateCol := FindCol(idxMap, cols.AcquisitionDate)
	saleDateCol := FindCol(idxMap, cols.SaleDate)
	saleValCol := FindCol(idxMap, cols.SaleConsiderationINR)
	stampCol := FindCol(idxMap, cols.StampDutyValueINR)
	costAcqCol := FindCol(idxMap, cols.CostOfAcquisitionINR)
	costImpCol := FindCol(idxMap, cols.CostOfImprovementINR)
	expCol := FindCol(idxMap, cols.TransferExpensesINR)
	idxCostCol := FindCol(idxMap, cols.IndexedCostINR)
	exSecCol := FindCol(idxMap, cols.ExemptionSection)
	exAmtCol := FindCol(idxMap, cols.ExemptionClaimedINR)
	buyerNameCol := FindCol(idxMap, cols.BuyerName)
	buyerPANCol := FindCol(idxMap, cols.BuyerPAN)
	addrCol := FindCol(idxMap, cols.PropertyAddress)
	notesCol := FindCol(idxMap, cols.Notes)

	baseCols := len(rows[0])
	outHeaders := []string{
		"Holding Days",
		"Effective FVC 50C (INR)",
		"Computed Indexed Cost (INR)",
		"Net Gain Without Indexation (INR)",
		"Net Gain With Indexation (INR)",
		"Taxable Gain (INR)",
		"Tax Category",
		"Budget 2024 Period",
		"Recommended Tax Option",
	}
	for i, h := range outHeaders {
		_ = f.SetCellValue(sheet, CellName(baseCols+i+1, 1), h)
	}
	_ = f.SetCellStyle(sheet, CellName(baseCols+1, 1), CellName(baseCols+len(outHeaders), 1), st.Header)
	_ = f.SetRowHeight(sheet, 1, 28)

	byBucket := make(map[cgBucketKey]*cg112Agg)
	byAsset := make(map[string]*cg112Agg)
	var enriched []EnrichedOtherAssetCG

	count := 0
	lastDataRow := 1
	var sumFVC, sumIdxCost, sumGainNoIdx, sumGainIdx, sumTaxable float64
	var ltcg112Total, stcgSlabTotal float64

	for rIdx := 1; rIdx < len(rows); rIdx++ {
		row := rows[rIdx]
		if IsEmptyRow(row) || strings.EqualFold(strings.TrimSpace(GetCell(row, 0)), "Total") {
			continue
		}
		excelRow := rIdx + 1

		desc := strings.TrimSpace(GetCell(row, descCol))
		saleVal, hasSaleVal, _ := ParseAmount(GetCell(row, saleValCol))
		stampVal, _, _ := ParseAmount(GetCell(row, stampCol))
		costAcq, hasCostAcq, _ := ParseAmount(GetCell(row, costAcqCol))
		costImp, _, _ := ParseAmount(GetCell(row, costImpCol))
		expVal, _, _ := ParseAmount(GetCell(row, expCol))
		idxCostVal, _, _ := ParseAmount(GetCell(row, idxCostCol))
		exAmtVal, _, _ := ParseAmount(GetCell(row, exAmtCol))

		if desc == "" && !hasSaleVal && !hasCostAcq {
			continue
		}

		var acqDate, saleDate time.Time
		var hasAcqDate, hasSaleDate bool
		if acqDateCol != -1 {
			if raw := strings.TrimSpace(GetCell(row, acqDateCol)); raw != "" {
				if dt, err := ParseExcelDate(f, sheet, CellName(acqDateCol+1, excelRow), raw); err == nil {
					acqDate = dt
					hasAcqDate = true
				}
			}
		}
		if saleDateCol != -1 {
			if raw := strings.TrimSpace(GetCell(row, saleDateCol)); raw != "" {
				if dt, err := ParseExcelDate(f, sheet, CellName(saleDateCol+1, excelRow), raw); err == nil {
					saleDate = dt
					hasSaleDate = true
				}
			}
		}

		assetType := DefaultStr(strings.TrimSpace(GetCell(row, assetCol)), "Land / Building")
		cls := ClassifyOtherAssetCG(
			assetType, acqDate, saleDate, hasAcqDate, hasSaleDate,
			saleVal, stampVal, costAcq, costImp, expVal, idxCostVal, exAmtVal,
		)

		daysCell := CellName(baseCols+1, excelRow)
		fvcCell := CellName(baseCols+2, excelRow)
		idxCell := CellName(baseCols+3, excelRow)
		gNoIdxCell := CellName(baseCols+4, excelRow)
		gIdxCell := CellName(baseCols+5, excelRow)
		taxGainCell := CellName(baseCols+6, excelRow)
		catCell := CellName(baseCols+7, excelRow)
		periodCell := CellName(baseCols+8, excelRow)
		optCell := CellName(baseCols+9, excelRow)

		_ = f.SetCellValue(sheet, daysCell, cls.HoldingDays)
		_ = f.SetCellValue(sheet, fvcCell, cls.EffectiveFVC)
		_ = f.SetCellValue(sheet, idxCell, cls.ComputedIndexedCost)
		_ = f.SetCellValue(sheet, gNoIdxCell, cls.GainWithoutIndex)
		if cls.HasIndexedGain {
			_ = f.SetCellValue(sheet, gIdxCell, cls.GainWithIndex)
		} else {
			_ = f.SetCellValue(sheet, gIdxCell, 0.0)
		}
		_ = f.SetCellValue(sheet, taxGainCell, cls.TaxableGain)
		_ = f.SetCellValue(sheet, catCell, cls.TaxCategory)
		_ = f.SetCellValue(sheet, periodCell, cls.BudgetPeriod)
		_ = f.SetCellValue(sheet, optCell, cls.RecommendedTaxOption)

		_ = f.SetCellStyle(sheet, daysCell, daysCell, st.IntCenter)
		_ = f.SetCellStyle(sheet, fvcCell, taxGainCell, st.Currency)
		_ = f.SetCellStyle(sheet, optCell, optCell, st.NoteText)

		bk := cgBucketKey{taxCat: cls.TaxCategory, period: cls.BudgetPeriod}
		ba := byBucket[bk]
		if ba == nil {
			ba = &cg112Agg{}
			byBucket[bk] = ba
		}
		ba.count++
		ba.fvc += cls.EffectiveFVC
		ba.cost += costAcq + costImp
		ba.exempt += exAmtVal
		ba.taxable += cls.TaxableGain

		aa := byAsset[assetType]
		if aa == nil {
			aa = &cg112Agg{}
			byAsset[assetType] = aa
		}
		aa.count++
		aa.fvc += cls.EffectiveFVC
		aa.cost += costAcq + costImp
		aa.exempt += exAmtVal
		aa.taxable += cls.TaxableGain

		if cls.TaxCategory == "LTCG 112" {
			ltcg112Total += cls.TaxableGain
		} else {
			stcgSlabTotal += cls.TaxableGain
		}

		sumFVC += cls.EffectiveFVC
		sumIdxCost += cls.ComputedIndexedCost
		sumGainNoIdx += cls.GainWithoutIndex
		if cls.HasIndexedGain {
			sumGainIdx += cls.GainWithIndex
		}
		sumTaxable += cls.TaxableGain

		enriched = append(enriched, EnrichedOtherAssetCG{
			AssetType:            assetType,
			AssetDescription:     desc,
			IsImmovableProperty:  cls.IsImmovable,
			AcqDate:              acqDate,
			HasAcqDate:           hasAcqDate,
			SaleDate:             saleDate,
			HasSaleDate:          hasSaleDate,
			SaleConsiderationINR: saleVal,
			StampDutyValueINR:    stampVal,
			EffectiveFVCINR:      cls.EffectiveFVC,
			CostOfAcquisitionINR: costAcq,
			CostOfImprovementINR: costImp,
			TransferExpensesINR:  expVal,
			IndexedCostINR:       cls.ComputedIndexedCost,
			ExemptionSection:     strings.ToUpper(strings.TrimSpace(GetCell(row, exSecCol))),
			ExemptionClaimedINR:  exAmtVal,
			GainWithoutIndexINR:  cls.GainWithoutIndex,
			GainWithIndexINR:     cls.GainWithIndex,
			HasIndexedGain:       cls.HasIndexedGain,
			TaxableGainINR:       cls.TaxableGain,
			TaxCategory:          cls.TaxCategory,
			BudgetPeriod:         cls.BudgetPeriod,
			RecommendedTaxOption: cls.RecommendedTaxOption,
			HoldingDays:          cls.HoldingDays,
			BuyerName:            strings.TrimSpace(GetCell(row, buyerNameCol)),
			BuyerPAN:             strings.ToUpper(strings.TrimSpace(GetCell(row, buyerPANCol))),
			PropertyAddress:      strings.TrimSpace(GetCell(row, addrCol)),
			Notes:                strings.TrimSpace(GetCell(row, notesCol)),
		})
		count++
		lastDataRow = excelRow
	}

	if count > 0 {
		totalRow := lastDataRow + 1
		_ = f.SetCellValue(sheet, CellName(1, totalRow), "Total")
		_ = f.SetCellStyle(sheet, CellName(1, totalRow), CellName(baseCols+len(outHeaders), totalRow), st.TotalLabel)
		WriteTotalCell(f, sheet, baseCols+2, 2, lastDataRow, totalRow, Round2(sumFVC), true, ctx.ValuesOnly, st.TotalCurr)
		WriteTotalCell(f, sheet, baseCols+3, 2, lastDataRow, totalRow, Round2(sumIdxCost), true, ctx.ValuesOnly, st.TotalCurr)
		WriteTotalCell(f, sheet, baseCols+4, 2, lastDataRow, totalRow, Round2(sumGainNoIdx), true, ctx.ValuesOnly, st.TotalCurr)
		WriteTotalCell(f, sheet, baseCols+5, 2, lastDataRow, totalRow, Round2(sumGainIdx), true, ctx.ValuesOnly, st.TotalCurr)
		WriteTotalCell(f, sheet, baseCols+6, 2, lastDataRow, totalRow, Round2(sumTaxable), true, ctx.ValuesOnly, st.TotalCurr)

		if err := buildSec112SummarySheet(f, byBucket, byAsset, ctx.ValuesOnly, st); err != nil {
			return count, nil, err
		}
	}

	ApplyColWidths(f, sheet, baseCols+1, []float64{14, 22, 24, 26, 24, 20, 14, 22, 46})
	_ = FreezeHeader(f, sheet)

	ctx.OtherAssetCGs = enriched

	var summaries []SummaryItem
	if count > 0 {
		summaries = append(summaries, SummaryItem{
			Section:  s.Name(),
			Schedule: "Schedule CG (112)",
			Metric:   "LTCG u/s 112 (Property & Other Assets) (INR)",
			Amount:   Round2(ltcg112Total),
			Notes:    "20% w/ indexation before 23-Jul-2024; 12.5% on/after (Sec 112 proviso compares 20% indexed for pre-23-Jul-2024 property)",
		})
		if stcgSlabTotal != 0 {
			summaries = append(summaries, SummaryItem{
				Section:  s.Name(),
				Schedule: "Schedule CG (STCG Slab)",
				Metric:   "STCG on Property & Other Assets (INR)",
				Amount:   Round2(stcgSlabTotal),
				Notes:    "Held <= 24 months (or <= 36m for non-property pre-23-Jul-2024); taxed at slab rate",
			})
		}
	}
	return count, summaries, nil
}

func buildSec112SummarySheet(f *excelize.File, byBucket map[cgBucketKey]*cg112Agg, byAsset map[string]*cg112Agg, valuesOnly bool, st *Styles) error {
	const sheet = "Sec 112 CG Summary"
	if err := RecreateSheet(f, sheet); err != nil {
		return err
	}

	row := 1
	_ = f.SetCellValue(sheet, CellName(1, row), "ITR Schedule CG — Section 112 (Real Estate, Property & Other Capital Assets)")
	_ = f.SetCellStyle(sheet, CellName(1, row), CellName(7, row), st.Section)
	_ = f.SetRowHeight(sheet, row, 24)
	row++

	headers1 := []string{"Tax Category", "Budget 2024 Period", "Sales", "Effective FVC 50C (INR)", "Original Cost (INR)", "Exemptions 54/54EC/54F (INR)", "Taxable Gain (INR)"}
	for i, h := range headers1 {
		_ = f.SetCellValue(sheet, CellName(i+1, row), h)
	}
	_ = f.SetCellStyle(sheet, CellName(1, row), CellName(len(headers1), row), st.Header)
	_ = f.SetRowHeight(sheet, row, 24)
	row++

	keys := make([]cgBucketKey, 0, len(byBucket))
	for k := range byBucket {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].taxCat != keys[j].taxCat {
			return keys[i].taxCat < keys[j].taxCat
		}
		return keys[i].period < keys[j].period
	})

	start1 := row
	var tCount int
	var tFVC, tCost, tExempt, tTaxable float64
	for _, k := range keys {
		a := byBucket[k]
		_ = f.SetCellValue(sheet, CellName(1, row), k.taxCat)
		_ = f.SetCellValue(sheet, CellName(2, row), k.period)
		_ = f.SetCellValue(sheet, CellName(3, row), a.count)
		_ = f.SetCellValue(sheet, CellName(4, row), Round2(a.fvc))
		_ = f.SetCellValue(sheet, CellName(5, row), Round2(a.cost))
		_ = f.SetCellValue(sheet, CellName(6, row), Round2(a.exempt))
		_ = f.SetCellValue(sheet, CellName(7, row), Round2(a.taxable))
		_ = f.SetCellStyle(sheet, CellName(3, row), CellName(3, row), st.IntCenter)
		_ = f.SetCellStyle(sheet, CellName(4, row), CellName(7, row), st.Currency)
		tCount += a.count
		tFVC += a.fvc
		tCost += a.cost
		tExempt += a.exempt
		tTaxable += a.taxable
		row++
	}
	end1 := row - 1
	_ = f.SetCellValue(sheet, CellName(1, row), "Grand Total")
	_ = f.SetCellStyle(sheet, CellName(1, row), CellName(7, row), st.TotalLabel)
	_ = f.SetCellValue(sheet, CellName(3, row), tCount)
	WriteTotalCell(f, sheet, 4, start1, end1, row, Round2(tFVC), true, valuesOnly, st.TotalCurr)
	WriteTotalCell(f, sheet, 5, start1, end1, row, Round2(tCost), true, valuesOnly, st.TotalCurr)
	WriteTotalCell(f, sheet, 6, start1, end1, row, Round2(tExempt), true, valuesOnly, st.TotalCurr)
	WriteTotalCell(f, sheet, 7, start1, end1, row, Round2(tTaxable), true, valuesOnly, st.TotalCurr)

	row += 3
	_ = f.SetCellValue(sheet, CellName(1, row), "Summary by Asset Type")
	_ = f.SetCellStyle(sheet, CellName(1, row), CellName(6, row), st.Section)
	_ = f.SetRowHeight(sheet, row, 24)
	row++

	headers2 := []string{"Asset Type", "Sales", "Effective FVC 50C (INR)", "Original Cost (INR)", "Exemptions (INR)", "Taxable Gain (INR)"}
	for i, h := range headers2 {
		_ = f.SetCellValue(sheet, CellName(i+1, row), h)
	}
	_ = f.SetCellStyle(sheet, CellName(1, row), CellName(len(headers2), row), st.Header)
	row++

	assets := make([]string, 0, len(byAsset))
	for a := range byAsset {
		assets = append(assets, a)
	}
	sort.Strings(assets)

	start2 := row
	for _, asset := range assets {
		a := byAsset[asset]
		_ = f.SetCellValue(sheet, CellName(1, row), asset)
		_ = f.SetCellValue(sheet, CellName(2, row), a.count)
		_ = f.SetCellValue(sheet, CellName(3, row), Round2(a.fvc))
		_ = f.SetCellValue(sheet, CellName(4, row), Round2(a.cost))
		_ = f.SetCellValue(sheet, CellName(5, row), Round2(a.exempt))
		_ = f.SetCellValue(sheet, CellName(6, row), Round2(a.taxable))
		_ = f.SetCellStyle(sheet, CellName(2, row), CellName(2, row), st.IntCenter)
		_ = f.SetCellStyle(sheet, CellName(3, row), CellName(6, row), st.Currency)
		row++
	}
	end2 := row - 1
	_ = f.SetCellValue(sheet, CellName(1, row), "Grand Total")
	_ = f.SetCellStyle(sheet, CellName(1, row), CellName(6, row), st.TotalLabel)
	_ = f.SetCellValue(sheet, CellName(2, row), tCount)
	WriteTotalCell(f, sheet, 3, start2, end2, row, Round2(tFVC), true, valuesOnly, st.TotalCurr)
	WriteTotalCell(f, sheet, 4, start2, end2, row, Round2(tCost), true, valuesOnly, st.TotalCurr)
	WriteTotalCell(f, sheet, 5, start2, end2, row, Round2(tExempt), true, valuesOnly, st.TotalCurr)
	WriteTotalCell(f, sheet, 6, start2, end2, row, Round2(tTaxable), true, valuesOnly, st.TotalCurr)

	row += 2
	_ = f.SetCellValue(sheet, CellName(1, row), "Note: Sec 50C adopts Stamp Duty Value if it exceeds 110% of Sale Consideration. For Land/Building acquired before 23-Jul-2024 and sold on/after 23-Jul-2024, Resident Individuals/HUFs pay the lower tax of 12.5% without indexation or 20% with indexation (Sec 112 proviso).")
	_ = f.SetCellStyle(sheet, CellName(1, row), CellName(1, row), st.NoteText)

	ApplyColWidths(f, sheet, 1, []float64{22, 22, 10, 22, 20, 26, 20})
	return nil
}

func (s *capitalGains112Section) WriteTemplate(f *excelize.File, cfg config.Config, st *Styles) error {
	sheet := cfg.OtherAssetsCGSheet
	if err := ensureSheet(f, sheet); err != nil {
		return err
	}
	c := cfg.OtherAssetsCGCols
	headers := []string{
		c.AssetType, c.AssetDescription, c.AcquisitionDate, c.SaleDate,
		c.SaleConsiderationINR, c.StampDutyValueINR, c.CostOfAcquisitionINR,
		c.CostOfImprovementINR, c.TransferExpensesINR, c.IndexedCostINR,
		c.ExemptionSection, c.ExemptionClaimedINR, c.BuyerName, c.BuyerPAN,
		c.PropertyAddress, c.Notes,
	}
	if err := WriteHeaderRow(f, sheet, headers, st.Header); err != nil {
		return err
	}

	rows := [][]any{
		{
			"Land / Building", "3BHK Flat, Whitefield, Bengaluru", MustDate("2018-05-10"), MustDate("2024-11-20"),
			12000000.00, 12200000.00, 6500000.00, 500000.00, 120000.00, "",
			"54EC", 0.00, "Rahul Verma", "ABCDE1234F", "Whitefield, Bengaluru, KA 560066",
			"Pre-23-Jul-2024 property: leave Indexed Cost blank to auto-apply CBDT CII and compare 12.5% vs 20%",
		},
		{
			"Gold / Jewellery", "Physical Gold Coins (50g)", MustDate("2021-10-15"), MustDate("2024-09-10"),
			380000.00, 0.00, 240000.00, 0.00, 2000.00, "",
			"", 0.00, "", "", "",
			"Held > 24 months, sold on/after 23-Jul-2024 -> LTCG u/s 112 @ 12.5%",
		},
	}
	for i, row := range rows {
		r := i + 2
		for j, v := range row {
			cell := CellName(j+1, r)
			if err := f.SetCellValue(sheet, cell, v); err != nil {
				return err
			}
			switch j {
			case 2, 3:
				_ = f.SetCellStyle(sheet, cell, cell, st.Date)
			case 4, 5, 6, 7, 8, 9, 11:
				_ = f.SetCellStyle(sheet, cell, cell, st.Currency)
			}
		}
	}

	ApplyColWidths(f, sheet, 1, []float64{18, 32, 18, 16, 22, 20, 22, 22, 20, 18, 16, 22, 20, 14, 34, 44})
	return FreezeHeader(f, sheet)
}
