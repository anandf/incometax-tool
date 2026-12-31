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

const vdaTaxRate = 0.30

type vdaSection struct{}

func init() {
	Register(&vdaSection{})
}

func (s *vdaSection) ID() string       { return "vda" }
func (s *vdaSection) Name() string     { return "Virtual Digital Assets (VDA - 115BBH)" }
func (s *vdaSection) Order() int       { return 65 }
func (s *vdaSection) RequiresFX() bool { return false }
func (s *vdaSection) InputSheet(cfg config.Config) string {
	return cfg.VDASheet
}

func (s *vdaSection) HasData(ctx *Context) bool {
	return SheetHasDataRows(ctx.File, ctx.Config.VDASheet)
}

type vdaAgg struct {
	count          int
	cost           float64
	sale           float64
	rawGain        float64
	disallowedLoss float64
	taxable        float64
	tax30          float64
	tds194S        float64
}

func (s *vdaSection) Process(ctx *Context) (int, []SummaryItem, error) {
	sheet := FindSheetName(ctx.File, ctx.Config.VDASheet)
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
	cols := ctx.Config.VDACols

	assetCol := FindCol(idxMap, cols.AssetName)
	descCol := FindCol(idxMap, cols.AssetDescription)
	exchCol := FindCol(idxMap, cols.ExchangeOrWallet)
	qtyCol := FindCol(idxMap, cols.Quantity)
	acqDateCol := FindCol(idxMap, cols.AcquisitionDate)
	trfDateCol := FindCol(idxMap, cols.TransferDate)
	headCol := FindCol(idxMap, cols.HeadOfIncome)
	costCol := FindCol(idxMap, cols.CostOfAcquisitionINR)
	saleCol := FindCol(idxMap, cols.SaleConsiderationINR)
	tdsCol := FindCol(idxMap, cols.TDSDeducted194SINR)
	notesCol := FindCol(idxMap, cols.Notes)

	baseCols := len(rows[0])
	outHeaders := []string{
		"Holding Days",
		"Raw Gain/Loss (INR)",
		"Taxable VDA Income (INR)",
		"Tax @ 30% u/s 115BBH (INR)",
	}
	for i, h := range outHeaders {
		_ = f.SetCellValue(sheet, CellName(baseCols+i+1, 1), h)
	}
	_ = f.SetCellStyle(sheet, CellName(baseCols+1, 1), CellName(baseCols+len(outHeaders), 1), st.Header)
	_ = f.SetRowHeight(sheet, 1, 28)

	byAsset := make(map[string]*vdaAgg)
	var enriched []EnrichedVDA

	count := 0
	lastDataRow := 1
	var sumCost, sumSale, sumRaw, sumDisallowed, sumTaxable, sumTax30, sumTDS float64

	for rIdx := 1; rIdx < len(rows); rIdx++ {
		row := rows[rIdx]
		if IsEmptyRow(row) || strings.EqualFold(strings.TrimSpace(GetCell(row, 0)), "Total") {
			continue
		}
		excelRow := rIdx + 1

		asset := strings.TrimSpace(GetCell(row, assetCol))
		costVal, hasCost, _ := ParseAmount(GetCell(row, costCol))
		saleVal, hasSale, _ := ParseAmount(GetCell(row, saleCol))
		tdsVal, _, _ := ParseAmount(GetCell(row, tdsCol))
		qtyVal, _, _ := ParseAmount(GetCell(row, qtyCol))

		if asset == "" && !hasCost && !hasSale {
			continue
		}

		var acqDate, trfDate time.Time
		var hasAcqDate, hasTrfDate bool
		if acqDateCol != -1 {
			if raw := strings.TrimSpace(GetCell(row, acqDateCol)); raw != "" {
				if dt, err := ParseExcelDate(f, sheet, CellName(acqDateCol+1, excelRow), raw); err == nil {
					acqDate = dt
					hasAcqDate = true
				}
			}
		}
		if trfDateCol != -1 {
			if raw := strings.TrimSpace(GetCell(row, trfDateCol)); raw != "" {
				if dt, err := ParseExcelDate(f, sheet, CellName(trfDateCol+1, excelRow), raw); err == nil {
					trfDate = dt
					hasTrfDate = true
				}
			}
		}

		holdingDays := 0
		if hasAcqDate && hasTrfDate && !trfDate.Before(acqDate) {
			holdingDays = int(trfDate.Sub(acqDate).Hours() / 24)
		}

		rawGain := Round2(saleVal - costVal)
		taxable := Round2(math.Max(0, rawGain))
		disallowed := 0.0
		if rawGain < 0 {
			disallowed = Round2(-rawGain)
		}
		tax30 := Round2(taxable * vdaTaxRate)

		daysCell := CellName(baseCols+1, excelRow)
		rawCell := CellName(baseCols+2, excelRow)
		taxIncCell := CellName(baseCols+3, excelRow)
		tax30Cell := CellName(baseCols+4, excelRow)

		_ = f.SetCellValue(sheet, daysCell, holdingDays)
		if ctx.ValuesOnly || saleCol == -1 || costCol == -1 {
			_ = f.SetCellValue(sheet, rawCell, rawGain)
			_ = f.SetCellValue(sheet, taxIncCell, taxable)
			_ = f.SetCellValue(sheet, tax30Cell, tax30)
		} else {
			saleRef := CellName(saleCol+1, excelRow)
			costRef := CellName(costCol+1, excelRow)
			_ = f.SetCellFormula(sheet, rawCell, fmt.Sprintf("ROUND(%s-%s,2)", saleRef, costRef))
			_ = f.SetCellFormula(sheet, taxIncCell, fmt.Sprintf("MAX(0,%s)", rawCell))
			_ = f.SetCellFormula(sheet, tax30Cell, fmt.Sprintf("ROUND(%s*0.3,2)", taxIncCell))
		}
		_ = f.SetCellStyle(sheet, daysCell, daysCell, st.IntCenter)
		_ = f.SetCellStyle(sheet, rawCell, tax30Cell, st.Currency)

		assetKey := strings.ToUpper(DefaultStr(asset, "VDA"))
		aa := byAsset[assetKey]
		if aa == nil {
			aa = &vdaAgg{}
			byAsset[assetKey] = aa
		}
		aa.count++
		aa.cost += costVal
		aa.sale += saleVal
		aa.rawGain += rawGain
		aa.disallowedLoss += disallowed
		aa.taxable += taxable
		aa.tax30 += tax30
		aa.tds194S += tdsVal

		sumCost += costVal
		sumSale += saleVal
		sumRaw += rawGain
		sumDisallowed += disallowed
		sumTaxable += taxable
		sumTax30 += tax30
		sumTDS += tdsVal

		enriched = append(enriched, EnrichedVDA{
			AssetName:            assetKey,
			AssetDescription:     strings.TrimSpace(GetCell(row, descCol)),
			ExchangeOrWallet:     strings.TrimSpace(GetCell(row, exchCol)),
			Quantity:             qtyVal,
			AcqDate:              acqDate,
			HasAcqDate:           hasAcqDate,
			TransferDate:         trfDate,
			HasTransferDate:      hasTrfDate,
			HeadOfIncome:         DefaultStr(strings.TrimSpace(GetCell(row, headCol)), "Capital Gains"),
			CostOfAcquisitionINR: costVal,
			SaleConsiderationINR: saleVal,
			RawGainINR:           rawGain,
			TaxableIncomeINR:     taxable,
			DisallowedLossINR:    disallowed,
			TaxAt30PctINR:        tax30,
			TDSDeducted194SINR:   tdsVal,
			HoldingDays:          holdingDays,
			Notes:                strings.TrimSpace(GetCell(row, notesCol)),
		})
		count++
		lastDataRow = excelRow
	}

	if count > 0 {
		totalRow := lastDataRow + 1
		_ = f.SetCellValue(sheet, CellName(1, totalRow), "Total")
		_ = f.SetCellStyle(sheet, CellName(1, totalRow), CellName(baseCols+len(outHeaders), totalRow), st.TotalLabel)
		WriteTotalCell(f, sheet, costCol+1, 2, lastDataRow, totalRow, Round2(sumCost), costCol != -1, ctx.ValuesOnly, st.TotalCurr)
		WriteTotalCell(f, sheet, saleCol+1, 2, lastDataRow, totalRow, Round2(sumSale), saleCol != -1, ctx.ValuesOnly, st.TotalCurr)
		WriteTotalCell(f, sheet, tdsCol+1, 2, lastDataRow, totalRow, Round2(sumTDS), tdsCol != -1, ctx.ValuesOnly, st.TotalCurr)
		WriteTotalCell(f, sheet, baseCols+2, 2, lastDataRow, totalRow, Round2(sumRaw), true, ctx.ValuesOnly, st.TotalCurr)
		WriteTotalCell(f, sheet, baseCols+3, 2, lastDataRow, totalRow, Round2(sumTaxable), true, ctx.ValuesOnly, st.TotalCurr)
		WriteTotalCell(f, sheet, baseCols+4, 2, lastDataRow, totalRow, Round2(sumTax30), true, ctx.ValuesOnly, st.TotalCurr)

		if err := buildVDASummarySheet(f, byAsset, ctx.ValuesOnly, st); err != nil {
			return count, nil, err
		}
	}

	ApplyColWidths(f, sheet, baseCols+1, []float64{14, 20, 24, 26})
	_ = FreezeHeader(f, sheet)

	ctx.VDAs = enriched

	var summaries []SummaryItem
	if count > 0 {
		note := fmt.Sprintf("Flat 30%% tax u/s 115BBH = INR %.2f (excl. cess); 194S TDS = INR %.2f", Round2(sumTax30), Round2(sumTDS))
		if sumDisallowed > 0 {
			note += fmt.Sprintf("; INR %.2f loss disallowed u/s 115BBH(2)(b)", Round2(sumDisallowed))
		}
		summaries = append(summaries, SummaryItem{
			Section:  s.Name(),
			Schedule: "Schedule VDA (115BBH)",
			Metric:   "Taxable VDA Income u/s 115BBH (INR)",
			Amount:   Round2(sumTaxable),
			Notes:    note,
		})
	}
	return count, summaries, nil
}

func buildVDASummarySheet(f *excelize.File, byAsset map[string]*vdaAgg, valuesOnly bool, st *Styles) error {
	const sheet = "VDA Summary"
	if err := RecreateSheet(f, sheet); err != nil {
		return err
	}

	row := 1
	_ = f.SetCellValue(sheet, CellName(1, row), "ITR Schedule VDA — Virtual Digital Assets (Section 115BBH & TDS 194S)")
	_ = f.SetCellStyle(sheet, CellName(1, row), CellName(9, row), st.Section)
	_ = f.SetRowHeight(sheet, row, 24)
	row++

	headers := []string{
		"Asset / Token", "Transfers", "Cost of Acquisition (INR)", "Sale Consideration (INR)",
		"Raw Net Gain/Loss (INR)", "Disallowed Loss 115BBH(2)(b) (INR)",
		"Taxable VDA Income (INR)", "Tax @ 30% u/s 115BBH (INR)", "TDS Deducted 194S (INR)",
	}
	for i, h := range headers {
		_ = f.SetCellValue(sheet, CellName(i+1, row), h)
	}
	_ = f.SetCellStyle(sheet, CellName(1, row), CellName(len(headers), row), st.Header)
	_ = f.SetRowHeight(sheet, row, 26)
	row++

	assets := make([]string, 0, len(byAsset))
	for a := range byAsset {
		assets = append(assets, a)
	}
	sort.Strings(assets)

	start := row
	var tCount int
	var tCost, tSale, tRaw, tDis, tTaxable, tTax30, tTDS float64
	for _, asset := range assets {
		a := byAsset[asset]
		_ = f.SetCellValue(sheet, CellName(1, row), asset)
		_ = f.SetCellValue(sheet, CellName(2, row), a.count)
		_ = f.SetCellValue(sheet, CellName(3, row), Round2(a.cost))
		_ = f.SetCellValue(sheet, CellName(4, row), Round2(a.sale))
		_ = f.SetCellValue(sheet, CellName(5, row), Round2(a.rawGain))
		_ = f.SetCellValue(sheet, CellName(6, row), Round2(a.disallowedLoss))
		_ = f.SetCellValue(sheet, CellName(7, row), Round2(a.taxable))
		_ = f.SetCellValue(sheet, CellName(8, row), Round2(a.tax30))
		_ = f.SetCellValue(sheet, CellName(9, row), Round2(a.tds194S))
		_ = f.SetCellStyle(sheet, CellName(2, row), CellName(2, row), st.IntCenter)
		_ = f.SetCellStyle(sheet, CellName(3, row), CellName(9, row), st.Currency)
		tCount += a.count
		tCost += a.cost
		tSale += a.sale
		tRaw += a.rawGain
		tDis += a.disallowedLoss
		tTaxable += a.taxable
		tTax30 += a.tax30
		tTDS += a.tds194S
		row++
	}
	end := row - 1
	_ = f.SetCellValue(sheet, CellName(1, row), "Grand Total")
	_ = f.SetCellStyle(sheet, CellName(1, row), CellName(9, row), st.TotalLabel)
	_ = f.SetCellValue(sheet, CellName(2, row), tCount)
	WriteTotalCell(f, sheet, 3, start, end, row, Round2(tCost), true, valuesOnly, st.TotalCurr)
	WriteTotalCell(f, sheet, 4, start, end, row, Round2(tSale), true, valuesOnly, st.TotalCurr)
	WriteTotalCell(f, sheet, 5, start, end, row, Round2(tRaw), true, valuesOnly, st.TotalCurr)
	WriteTotalCell(f, sheet, 6, start, end, row, Round2(tDis), true, valuesOnly, st.TotalCurr)
	WriteTotalCell(f, sheet, 7, start, end, row, Round2(tTaxable), true, valuesOnly, st.TotalCurr)
	WriteTotalCell(f, sheet, 8, start, end, row, Round2(tTax30), true, valuesOnly, st.TotalCurr)
	WriteTotalCell(f, sheet, 9, start, end, row, Round2(tTDS), true, valuesOnly, st.TotalCurr)

	row += 2
	_ = f.SetCellValue(sheet, CellName(1, row), "Note (Sec 115BBH): Only Cost of Acquisition is deductible (no brokerage/fees). Losses from any VDA transfer cannot be set off against other VDA gains or any other head of income, nor carried forward.")
	_ = f.SetCellStyle(sheet, CellName(1, row), CellName(1, row), st.NoteText)

	ApplyColWidths(f, sheet, 1, []float64{16, 11, 24, 24, 22, 30, 24, 26, 22})
	return nil
}

func (s *vdaSection) WriteTemplate(f *excelize.File, cfg config.Config, st *Styles) error {
	sheet := cfg.VDASheet
	if err := ensureSheet(f, sheet); err != nil {
		return err
	}
	c := cfg.VDACols
	headers := []string{
		c.AssetName, c.AssetDescription, c.ExchangeOrWallet, c.Quantity,
		c.AcquisitionDate, c.TransferDate, c.HeadOfIncome,
		c.CostOfAcquisitionINR, c.SaleConsiderationINR, c.TDSDeducted194SINR, c.Notes,
	}
	if err := WriteHeaderRow(f, sheet, headers, st.Header); err != nil {
		return err
	}

	rows := [][]any{
		{
			"BTC", "Bitcoin", "CoinDCX", 0.05,
			MustDate("2023-06-15"), MustDate("2024-11-10"), "Capital Gains",
			120000.00, 325000.00, 3250.00, "Profitable BTC sale (taxed at flat 30% u/s 115BBH; 1% TDS u/s 194S)",
		},
		{
			"ETH", "Ethereum", "CoinDCX", 0.50,
			MustDate("2024-03-10"), MustDate("2024-08-25"), "Capital Gains",
			145000.00, 115000.00, 1150.00, "Loss example (disallowed u/s 115BBH(2)(b) — cannot set off against BTC gain)",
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
			case 3:
				_ = f.SetCellStyle(sheet, cell, cell, st.Quantity)
			case 4, 5:
				_ = f.SetCellStyle(sheet, cell, cell, st.Date)
			case 7, 8, 9:
				_ = f.SetCellStyle(sheet, cell, cell, st.Currency)
			}
		}
	}

	ApplyColWidths(f, sheet, 1, []float64{14, 20, 18, 12, 18, 16, 16, 24, 24, 22, 46})
	return FreezeHeader(f, sheet)
}
