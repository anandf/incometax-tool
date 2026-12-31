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

type indianCapitalGainsSection struct{}

func init() {
	Register(&indianCapitalGainsSection{})
}

func (s *indianCapitalGainsSection) ID() string       { return "indian-capital-gains" }
func (s *indianCapitalGainsSection) Name() string     { return "Indian Capital Gains (Equity & MF - 111A/112A)" }
func (s *indianCapitalGainsSection) Order() int       { return 60 }
func (s *indianCapitalGainsSection) RequiresFX() bool { return false }
func (s *indianCapitalGainsSection) InputSheet(cfg config.Config) string {
	return cfg.IndianCGSheet
}

func (s *indianCapitalGainsSection) HasData(ctx *Context) bool {
	return SheetHasDataRows(ctx.File, ctx.Config.IndianCGSheet)
}

// CGClassification holds computed Indian capital-gain values and tax bucket.
type CGClassification struct {
	HoldingDays   int
	EffectiveCost float64
	Gain          float64
	TaxCategory   string
	BudgetPeriod  string
}

type cgBucketKey struct {
	taxCat string
	period string
}

type cgAgg struct {
	count   int
	buyVal  float64
	sellVal float64
	gain    float64
}

var (
	grandfatherCutoff = time.Date(2018, time.February, 1, 0, 0, 0, 0, time.UTC)
	debt50AACutoff    = time.Date(2023, time.April, 1, 0, 0, 0, 0, time.UTC)
	budget2024Cutoff  = time.Date(2024, time.July, 23, 0, 0, 0, 0, time.UTC)
)

// ClassifyIndianCG applies Section 112A grandfathering (for pre-Feb-2018 Indian Equity / Equity MF),
// holding-period classification, and Budget 2024 pre/post 23-Jul-2024 bucketing.
func ClassifyIndianCG(
	assetType string,
	buyDate, sellDate time.Time,
	hasBuy, hasSell bool,
	buyVal, sellVal, expenses, fmv2018 float64,
	explicitGain float64,
	hasExplicitGain bool,
	explicitType string,
) CGClassification {
	assetLower := strings.ToLower(assetType)
	isEquityOrEqMF := strings.Contains(assetLower, "equity") || (!strings.Contains(assetLower, "debt") && !strings.Contains(assetLower, "other"))
	isDebtMF := strings.Contains(assetLower, "debt")

	effectiveCost := buyVal
	if isEquityOrEqMF && hasBuy && buyDate.Before(grandfatherCutoff) && fmv2018 > 0 {
		// Section 112A grandfathering: Cost = max(Actual Cost, min(FMV on 31-Jan-2018, Sale Consideration)).
		effectiveCost = math.Max(buyVal, math.Min(fmv2018, sellVal))
	}

	gain := Round2(sellVal - effectiveCost - expenses)
	if hasExplicitGain && sellVal == 0 && buyVal == 0 {
		gain = Round2(explicitGain)
	}

	holdingDays := 0
	if hasBuy && hasSell && !sellDate.Before(buyDate) {
		holdingDays = int(sellDate.Sub(buyDate).Hours() / 24)
	}

	budgetPeriod := "On/After 23-Jul-2024"
	if hasSell && sellDate.Before(budget2024Cutoff) {
		budgetPeriod = "Before 23-Jul-2024"
	}

	var taxCat string
	expLower := strings.ToLower(strings.TrimSpace(explicitType))
	switch {
	case hasBuy && hasSell:
		if isEquityOrEqMF {
			if holdingDays > 365 {
				taxCat = "LTCG 112A"
			} else {
				taxCat = "STCG 111A"
			}
		} else if isDebtMF {
			if !buyDate.Before(debt50AACutoff) {
				// Section 50AA: debt MFs purchased on/after 1-Apr-2023 are taxed at slab as STCG.
				taxCat = "STCG Slab"
			} else if (hasSell && sellDate.Before(budget2024Cutoff) && holdingDays > 1095) ||
				(hasSell && !sellDate.Before(budget2024Cutoff) && holdingDays > 730) {
				taxCat = "LTCG Other"
			} else {
				taxCat = "STCG Slab"
			}
		} else {
			if holdingDays > 730 {
				taxCat = "LTCG Other"
			} else {
				taxCat = "STCG Slab"
			}
		}
	case strings.Contains(expLower, "112a") || (strings.Contains(expLower, "ltcg") && isEquityOrEqMF):
		taxCat = "LTCG 112A"
	case strings.Contains(expLower, "111a") || (strings.Contains(expLower, "stcg") && isEquityOrEqMF):
		taxCat = "STCG 111A"
	case strings.Contains(expLower, "ltcg"):
		taxCat = "LTCG Other"
	default:
		taxCat = "STCG Slab"
	}

	return CGClassification{
		HoldingDays:   holdingDays,
		EffectiveCost: Round2(effectiveCost),
		Gain:          gain,
		TaxCategory:   taxCat,
		BudgetPeriod:  budgetPeriod,
	}
}

func (s *indianCapitalGainsSection) Process(ctx *Context) (int, []SummaryItem, error) {
	sheet := FindSheetName(ctx.File, ctx.Config.IndianCGSheet)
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
	cols := ctx.Config.IndianCGCols

	assetCol := FindCol(idxMap, cols.AssetType)
	symCol := FindCol(idxMap, cols.SymbolOrScheme)
	isinCol := FindCol(idxMap, cols.ISIN)
	qtyCol := FindCol(idxMap, cols.Quantity)
	buyDateCol := FindCol(idxMap, cols.BuyDate)
	sellDateCol := FindCol(idxMap, cols.SellDate)
	buyValCol := FindCol(idxMap, cols.BuyValueINR)
	sellValCol := FindCol(idxMap, cols.SellValueINR)
	expCol := FindCol(idxMap, cols.ExpensesINR)
	fmvCol := FindCol(idxMap, cols.FMV31Jan2018INR)
	gainCol := FindCol(idxMap, cols.RealizedGainINR)
	typeCol := FindCol(idxMap, cols.GainType)

	baseCols := len(rows[0])
	outHeaders := []string{
		"Holding Days", "Effective Cost (INR)", "Computed Gain/Loss (INR)", "Tax Category", "Budget 2024 Period",
	}
	for i, h := range outHeaders {
		_ = f.SetCellValue(sheet, CellName(baseCols+i+1, 1), h)
	}
	_ = f.SetCellStyle(sheet, CellName(baseCols+1, 1), CellName(baseCols+len(outHeaders), 1), st.Header)
	_ = f.SetRowHeight(sheet, 1, 26)

	byBucket := make(map[cgBucketKey]*cgAgg)
	byAsset := make(map[string]*cgAgg)
	var enriched []EnrichedIndianCG

	count := 0
	lastDataRow := 1
	var sumRawBuy, sumEffCost, sumSell, sumGain float64
	var stcg111A, ltcg112A, otherCG float64

	for rIdx := 1; rIdx < len(rows); rIdx++ {
		row := rows[rIdx]
		if IsEmptyRow(row) {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(GetCell(row, 0)), "Total") {
			continue
		}
		excelRow := rIdx + 1

		sym := strings.TrimSpace(GetCell(row, symCol))
		buyVal, hasBuyVal, _ := ParseAmount(GetCell(row, buyValCol))
		sellVal, hasSellVal, _ := ParseAmount(GetCell(row, sellValCol))
		expVal, _, _ := ParseAmount(GetCell(row, expCol))
		fmvVal, _, _ := ParseAmount(GetCell(row, fmvCol))
		expGain, hasExpGain, _ := ParseAmount(GetCell(row, gainCol))
		if sym == "" && !hasBuyVal && !hasSellVal && !hasExpGain {
			continue
		}

		var buyDate, sellDate time.Time
		var hasBuyDate, hasSellDate bool
		if buyDateCol != -1 {
			if raw := strings.TrimSpace(GetCell(row, buyDateCol)); raw != "" {
				if dt, err := ParseExcelDate(f, sheet, CellName(buyDateCol+1, excelRow), raw); err == nil {
					buyDate = dt
					hasBuyDate = true
				}
			}
		}
		if sellDateCol != -1 {
			if raw := strings.TrimSpace(GetCell(row, sellDateCol)); raw != "" {
				if dt, err := ParseExcelDate(f, sheet, CellName(sellDateCol+1, excelRow), raw); err == nil {
					sellDate = dt
					hasSellDate = true
				}
			}
		}

		assetType := DefaultStr(strings.TrimSpace(GetCell(row, assetCol)), "Indian Equity")
		cls := ClassifyIndianCG(
			assetType, buyDate, sellDate, hasBuyDate, hasSellDate,
			buyVal, sellVal, expVal, fmvVal, expGain, hasExpGain, GetCell(row, typeCol),
		)

		daysCell := CellName(baseCols+1, excelRow)
		costCell := CellName(baseCols+2, excelRow)
		gainCell := CellName(baseCols+3, excelRow)
		catCell := CellName(baseCols+4, excelRow)
		periodCell := CellName(baseCols+5, excelRow)

		_ = f.SetCellValue(sheet, daysCell, cls.HoldingDays)
		_ = f.SetCellValue(sheet, costCell, cls.EffectiveCost)
		_ = f.SetCellValue(sheet, gainCell, cls.Gain)
		_ = f.SetCellValue(sheet, catCell, cls.TaxCategory)
		_ = f.SetCellValue(sheet, periodCell, cls.BudgetPeriod)
		_ = f.SetCellStyle(sheet, daysCell, daysCell, st.IntCenter)
		_ = f.SetCellStyle(sheet, costCell, gainCell, st.Currency)

		bk := cgBucketKey{taxCat: cls.TaxCategory, period: cls.BudgetPeriod}
		ba := byBucket[bk]
		if ba == nil {
			ba = &cgAgg{}
			byBucket[bk] = ba
		}
		ba.count++
		ba.buyVal += cls.EffectiveCost
		ba.sellVal += sellVal
		ba.gain += cls.Gain

		aa := byAsset[assetType]
		if aa == nil {
			aa = &cgAgg{}
			byAsset[assetType] = aa
		}
		aa.count++
		aa.buyVal += cls.EffectiveCost
		aa.sellVal += sellVal
		aa.gain += cls.Gain

		switch cls.TaxCategory {
		case "STCG 111A":
			stcg111A += cls.Gain
		case "LTCG 112A":
			ltcg112A += cls.Gain
		default:
			otherCG += cls.Gain
		}

		qtyVal, _, _ := ParseAmount(GetCell(row, qtyCol))
		sumRawBuy += buyVal
		sumEffCost += cls.EffectiveCost
		sumSell += sellVal
		sumGain += cls.Gain
		enriched = append(enriched, EnrichedIndianCG{
			AssetType:        assetType,
			SymbolOrScheme:   sym,
			ISIN:             strings.ToUpper(strings.TrimSpace(GetCell(row, isinCol))),
			Quantity:         qtyVal,
			BuyDate:          buyDate,
			HasBuyDate:       hasBuyDate,
			SellDate:         sellDate,
			HasSellDate:      hasSellDate,
			BuyValueINR:      buyVal,
			EffectiveCostINR: cls.EffectiveCost,
			SellValueINR:     sellVal,
			ExpensesINR:      expVal,
			FMV31Jan2018INR:  fmvVal,
			GainINR:          cls.Gain,
			TaxCategory:      cls.TaxCategory,
			BudgetPeriod:     cls.BudgetPeriod,
			HoldingDays:      cls.HoldingDays,
		})
		count++
		lastDataRow = excelRow
	}

	if count > 0 {
		totalRow := lastDataRow + 1
		_ = f.SetCellValue(sheet, CellName(1, totalRow), "Total")
		_ = f.SetCellStyle(sheet, CellName(1, totalRow), CellName(baseCols+len(outHeaders), totalRow), st.TotalLabel)
		WriteTotalCell(f, sheet, buyValCol+1, 2, lastDataRow, totalRow, Round2(sumRawBuy), buyValCol != -1, ctx.ValuesOnly, st.TotalCurr)
		WriteTotalCell(f, sheet, sellValCol+1, 2, lastDataRow, totalRow, Round2(sumSell), sellValCol != -1, ctx.ValuesOnly, st.TotalCurr)
		WriteTotalCell(f, sheet, baseCols+2, 2, lastDataRow, totalRow, Round2(sumEffCost), true, ctx.ValuesOnly, st.TotalCurr)
		WriteTotalCell(f, sheet, baseCols+3, 2, lastDataRow, totalRow, Round2(sumGain), true, ctx.ValuesOnly, st.TotalCurr)

		if err := buildCapitalGainsSummarySheet(f, byBucket, byAsset, ctx.ValuesOnly, st); err != nil {
			return count, nil, err
		}
	}

	ApplyColWidths(f, sheet, baseCols+1, []float64{14, 20, 22, 16, 22})
	_ = FreezeHeader(f, sheet)

	ctx.IndianCGs = enriched

	var summaries []SummaryItem
	if count > 0 {
		summaries = append(summaries,
			SummaryItem{
				Section: s.Name(), Schedule: "Schedule CG (111A)",
				Metric: "STCG u/s 111A (INR)", Amount: Round2(stcg111A),
				Notes: "15% before 23-Jul-2024; 20% on/after 23-Jul-2024",
			},
			SummaryItem{
				Section: s.Name(), Schedule: "Schedule CG (112A)",
				Metric: "LTCG u/s 112A (INR)", Amount: Round2(ltcg112A),
				Notes: "10% before 23-Jul-2024; 12.5% on/after 23-Jul-2024 (₹1.25L exempt)",
			},
		)
		if otherCG != 0 {
			summaries = append(summaries, SummaryItem{
				Section: s.Name(), Schedule: "Schedule CG (Other)",
				Metric: "Other STCG/LTCG (Debt/Slab) (INR)", Amount: Round2(otherCG),
				Notes: "See 'Capital Gains Summary' tab for breakdown",
			})
		}
	}
	return count, summaries, nil
}

func buildCapitalGainsSummarySheet(f *excelize.File, byBucket map[cgBucketKey]*cgAgg, byAsset map[string]*cgAgg, valuesOnly bool, st *Styles) error {
	const sheet = "Capital Gains Summary"
	if err := RecreateSheet(f, sheet); err != nil {
		return err
	}

	row := 1
	_ = f.SetCellValue(sheet, CellName(1, row), "ITR Schedule CG — Indian Equity & Mutual Funds by Tax Category & Budget 2024 Period")
	_ = f.SetCellStyle(sheet, CellName(1, row), CellName(7, row), st.Section)
	_ = f.SetRowHeight(sheet, row, 24)
	row++

	headers1 := []string{"Tax Category", "Budget 2024 Period", "Trades", "Effective Cost (INR)", "Sale Value (INR)", "Net Gain/Loss (INR)", "Applicable Rate Reference"}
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
	var tBuy, tSell, tGain float64
	for _, k := range keys {
		a := byBucket[k]
		_ = f.SetCellValue(sheet, CellName(1, row), k.taxCat)
		_ = f.SetCellValue(sheet, CellName(2, row), k.period)
		_ = f.SetCellValue(sheet, CellName(3, row), a.count)
		_ = f.SetCellValue(sheet, CellName(4, row), Round2(a.buyVal))
		_ = f.SetCellValue(sheet, CellName(5, row), Round2(a.sellVal))
		_ = f.SetCellValue(sheet, CellName(6, row), Round2(a.gain))
		_ = f.SetCellValue(sheet, CellName(7, row), cgRateNote(k.taxCat, k.period))
		_ = f.SetCellStyle(sheet, CellName(3, row), CellName(3, row), st.IntCenter)
		_ = f.SetCellStyle(sheet, CellName(4, row), CellName(6, row), st.Currency)
		_ = f.SetCellStyle(sheet, CellName(7, row), CellName(7, row), st.NoteText)
		tCount += a.count
		tBuy += a.buyVal
		tSell += a.sellVal
		tGain += a.gain
		row++
	}
	end1 := row - 1
	_ = f.SetCellValue(sheet, CellName(1, row), "Grand Total")
	_ = f.SetCellStyle(sheet, CellName(1, row), CellName(7, row), st.TotalLabel)
	_ = f.SetCellValue(sheet, CellName(3, row), tCount)
	WriteTotalCell(f, sheet, 4, start1, end1, row, Round2(tBuy), true, valuesOnly, st.TotalCurr)
	WriteTotalCell(f, sheet, 5, start1, end1, row, Round2(tSell), true, valuesOnly, st.TotalCurr)
	WriteTotalCell(f, sheet, 6, start1, end1, row, Round2(tGain), true, valuesOnly, st.TotalCurr)

	row += 3
	_ = f.SetCellValue(sheet, CellName(1, row), "Summary by Asset Type")
	_ = f.SetCellStyle(sheet, CellName(1, row), CellName(5, row), st.Section)
	_ = f.SetRowHeight(sheet, row, 24)
	row++

	headers2 := []string{"Asset Type", "Trades", "Effective Cost (INR)", "Sale Value (INR)", "Net Gain/Loss (INR)"}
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
		_ = f.SetCellValue(sheet, CellName(3, row), Round2(a.buyVal))
		_ = f.SetCellValue(sheet, CellName(4, row), Round2(a.sellVal))
		_ = f.SetCellValue(sheet, CellName(5, row), Round2(a.gain))
		_ = f.SetCellStyle(sheet, CellName(2, row), CellName(2, row), st.IntCenter)
		_ = f.SetCellStyle(sheet, CellName(3, row), CellName(5, row), st.Currency)
		row++
	}
	end2 := row - 1
	_ = f.SetCellValue(sheet, CellName(1, row), "Grand Total")
	_ = f.SetCellStyle(sheet, CellName(1, row), CellName(5, row), st.TotalLabel)
	_ = f.SetCellValue(sheet, CellName(2, row), tCount)
	WriteTotalCell(f, sheet, 3, start2, end2, row, Round2(tBuy), true, valuesOnly, st.TotalCurr)
	WriteTotalCell(f, sheet, 4, start2, end2, row, Round2(tSell), true, valuesOnly, st.TotalCurr)
	WriteTotalCell(f, sheet, 5, start2, end2, row, Round2(tGain), true, valuesOnly, st.TotalCurr)

	ApplyColWidths(f, sheet, 1, []float64{22, 22, 10, 20, 20, 20, 44})
	return nil
}

func cgRateNote(taxCat, period string) string {
	switch taxCat {
	case "STCG 111A":
		if period == "Before 23-Jul-2024" {
			return "15% u/s 111A (pre-Budget 2024)"
		}
		return "20% u/s 111A (Budget 2024)"
	case "LTCG 112A":
		if period == "Before 23-Jul-2024" {
			return "10% u/s 112A (₹1.25L annual exemption)"
		}
		return "12.5% u/s 112A (₹1.25L annual exemption)"
	case "LTCG Other":
		if period == "Before 23-Jul-2024" {
			return "20% with indexation"
		}
		return "12.5% without indexation"
	default:
		return "Taxed at applicable slab rate"
	}
}

func (s *indianCapitalGainsSection) WriteTemplate(f *excelize.File, cfg config.Config, st *Styles) error {
	sheet := cfg.IndianCGSheet
	if err := ensureSheet(f, sheet); err != nil {
		return err
	}
	c := cfg.IndianCGCols
	headers := []string{
		c.AssetType, c.SymbolOrScheme, c.ISIN, c.Quantity,
		c.BuyDate, c.SellDate, c.BuyValueINR, c.SellValueINR,
		c.ExpensesINR, c.FMV31Jan2018INR, c.RealizedGainINR,
		c.GainType, c.Broker, c.Notes,
	}
	if err := WriteHeaderRow(f, sheet, headers, st.Header); err != nil {
		return err
	}

	rows := [][]any{
		{"Indian Equity", "RELIANCE", "INE002A01018", 10.0, MustDate("2024-02-10"), MustDate("2024-09-15"), 28000.00, 31500.00, 45.00, 0.00, 3455.00, "", "Zerodha", "Short-term equity sale (on/after 23-Jul-2024)"},
		{"Indian Equity", "TCS", "INE467B01029", 5.0, MustDate("2017-06-01"), MustDate("2024-08-20"), 6000.00, 22000.00, 30.00, 15500.00, 6470.00, "", "Zerodha", "Pre-2018 Sec 112A grandfathered example"},
		{"Equity Mutual Fund", "Parag Parikh Flexi Cap Direct Growth", "INF879O01027", 500.0, MustDate("2022-03-10"), MustDate("2024-06-15"), 25000.00, 38000.00, 0.00, 0.00, 13000.00, "", "MFCentral", "LTCG 112A before 23-Jul-2024"},
	}
	for i, row := range rows {
		r := i + 2
		for j, v := range row {
			cell := CellName(j+1, r)
			if err := f.SetCellValue(sheet, cell, v); err != nil {
				return err
			}
			switch j {
			case 3:
				_ = f.SetCellStyle(sheet, cell, cell, st.Quantity)
			case 4, 5:
				_ = f.SetCellStyle(sheet, cell, cell, st.Date)
			case 6, 7, 8, 9, 10:
				_ = f.SetCellStyle(sheet, cell, cell, st.Currency)
			}
		}
	}

	ApplyColWidths(f, sheet, 1, []float64{20, 34, 16, 12, 14, 14, 18, 18, 14, 20, 20, 14, 14, 38})
	return FreezeHeader(f, sheet)
}
