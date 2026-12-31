package sections

import (
	"fmt"
	"strings"
	"time"

	"github.com/anandf/incometax-tool/internal/config"
	"github.com/xuri/excelize/v2"
)

type taxPaymentsSection struct{}

func init() {
	Register(&taxPaymentsSection{})
}

func (s *taxPaymentsSection) ID() string       { return "tax-payments" }
func (s *taxPaymentsSection) Name() string     { return "Tax Payments (Schedule IT)" }
func (s *taxPaymentsSection) Order() int       { return 72 }
func (s *taxPaymentsSection) RequiresFX() bool { return false }
func (s *taxPaymentsSection) InputSheet(cfg config.Config) string {
	return cfg.TaxPaymentsSheet
}

func (s *taxPaymentsSection) HasData(ctx *Context) bool {
	return SheetHasDataRows(ctx.File, ctx.Config.TaxPaymentsSheet)
}

func (s *taxPaymentsSection) Process(ctx *Context) (int, []SummaryItem, error) {
	sheet := FindSheetName(ctx.File, ctx.Config.TaxPaymentsSheet)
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
	cols := ctx.Config.TaxPaymentsCols

	typeCol := FindCol(idxMap, cols.PaymentType)
	bsrCol := FindCol(idxMap, cols.BSRCode)
	dateCol := FindCol(idxMap, cols.DateOfDeposit)
	srlCol := FindCol(idxMap, cols.ChallanSerial)
	amtCol := FindCol(idxMap, cols.AmountINR)
	bankCol := FindCol(idxMap, cols.BankName)
	notesCol := FindCol(idxMap, cols.Notes)

	var enriched []EnrichedTaxPayment
	var sumAmt float64
	count := 0
	lastDataRow := 1

	for rIdx := 1; rIdx < len(rows); rIdx++ {
		row := rows[rIdx]
		if IsEmptyRow(row) || strings.EqualFold(strings.TrimSpace(GetCell(row, 0)), "Total") {
			continue
		}
		excelRow := rIdx + 1
		bsr := strings.TrimSpace(GetCell(row, bsrCol))
		srl := strings.TrimSpace(GetCell(row, srlCol))
		amt, hasAmt, _ := ParseAmount(GetCell(row, amtCol))
		if bsr == "" && srl == "" && !hasAmt {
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

		pType := strings.TrimSpace(GetCell(row, typeCol))
		if pType == "" {
			if hasDt && dt.Month() >= time.April && dt.Day() >= 1 && dt.Year() >= 2026 {
				pType = "Self-Assessment Tax"
			} else {
				pType = "Advance Tax"
			}
		}

		sumAmt += amt
		enriched = append(enriched, EnrichedTaxPayment{
			PaymentType:   pType,
			BSRCode:       bsr,
			DateOfDeposit: dt,
			HasDate:       hasDt,
			ChallanSerial: srl,
			AmountINR:     Round2(amt),
			BankName:      strings.TrimSpace(GetCell(row, bankCol)),
			Notes:         strings.TrimSpace(GetCell(row, notesCol)),
		})
		count++
		lastDataRow = excelRow
	}

	if count > 0 {
		totalRow := lastDataRow + 1
		_ = f.SetCellValue(sheet, CellName(1, totalRow), "Total")
		_ = f.SetCellStyle(sheet, CellName(1, totalRow), CellName(len(rows[0]), totalRow), st.TotalLabel)
		WriteTotalCell(f, sheet, amtCol+1, 2, lastDataRow, totalRow, Round2(sumAmt), amtCol != -1, ctx.ValuesOnly, st.TotalCurr)
	}

	_ = FreezeHeader(f, sheet)
	ctx.TaxPayments = enriched

	var summaries []SummaryItem
	if count > 0 {
		summaries = append(summaries, SummaryItem{
			Section:  s.Name(),
			Schedule: "Schedule IT",
			Metric:   "Total Advance & Self-Assessment Tax Paid (INR)",
			Amount:   Round2(sumAmt),
			Notes:    fmt.Sprintf("Across %d challan(s)", count),
		})
	}
	return count, summaries, nil
}

func (s *taxPaymentsSection) WriteTemplate(f *excelize.File, cfg config.Config, st *Styles) error {
	sheet := cfg.TaxPaymentsSheet
	if err := ensureSheet(f, sheet); err != nil {
		return err
	}
	c := cfg.TaxPaymentsCols
	headers := []string{
		c.PaymentType, c.BSRCode, c.DateOfDeposit, c.ChallanSerial, c.AmountINR, c.BankName, c.Notes,
	}
	if err := WriteHeaderRow(f, sheet, headers, st.Header); err != nil {
		return err
	}
	ApplyColWidths(f, sheet, 1, []float64{22, 14, 16, 18, 18, 26, 36})
	return FreezeHeader(f, sheet)
}
