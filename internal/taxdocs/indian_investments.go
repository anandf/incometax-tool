package taxdocs

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/anandf/incometax-tool/internal/config"
	"github.com/anandf/incometax-tool/internal/model"
	"github.com/xuri/excelize/v2"
)

// DetectIndianInvestmentsXLSX returns true when an .xlsx/.xlsm workbook contains Indian equity
// or mutual fund capital-gains report headers (e.g. Zerodha Console Tax P&L, Groww, Kuvera, CAMS,
// KFintech, MFCentral). It returns false for our canonical Foreign template or foreign broker exports.
func DetectIndianInvestmentsXLSX(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	if ext != ".xlsx" && ext != ".xlsm" {
		return false
	}
	f, err := excelize.OpenFile(path)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()

	cfg := config.DefaultConfig()
	for _, name := range f.GetSheetList() {
		norm := config.NormalizeHeader(name)
		// Don't treat our canonical template sheets as an external broker tax report.
		if norm == config.NormalizeHeader(cfg.TransactionsSheet) ||
			norm == config.NormalizeHeader(cfg.DividendsSheet) ||
			norm == config.NormalizeHeader("Dividends") ||
			norm == config.NormalizeHeader(cfg.HoldingsSheet) ||
			norm == config.NormalizeHeader("Holdings") ||
			norm == config.NormalizeHeader(cfg.HousePropertySheet) ||
			norm == config.NormalizeHeader(cfg.IndianCGSheet) ||
			norm == config.NormalizeHeader(cfg.OtherAssetsCGSheet) ||
			norm == config.NormalizeHeader(cfg.VDASheet) ||
			norm == config.NormalizeHeader(cfg.DeductionsVIASheet) ||
			norm == config.NormalizeHeader(cfg.ExemptIncomeSheet) ||
			norm == config.NormalizeHeader(cfg.AssetsLiabilitiesSheet) ||
			norm == config.NormalizeHeader(cfg.CarryForwardLossSheet) ||
			norm == config.NormalizeHeader(cfg.TaxPaymentsSheet) {
			return false
		}
	}

	for _, sheet := range f.GetSheetList() {
		rows, err := f.GetRows(sheet)
		if err != nil || len(rows) == 0 {
			continue
		}
		if _, _, ok := findCGHeader(rows); ok {
			return true
		}
	}
	return false
}

// ParseIndianInvestmentsXLSX parses Indian equity and mutual fund capital-gains sheets from an Excel workbook.
func ParseIndianInvestmentsXLSX(path string) ([]model.IndianCapitalGain, int, []string, error) {
	if strings.EqualFold(filepath.Ext(path), ".xls") {
		return nil, 0, nil, fmt.Errorf("legacy .xls file %q is not supported directly; open it in Excel/LibreOffice and save as .xlsx or .csv", path)
	}
	f, err := excelize.OpenFile(path)
	if err != nil {
		return nil, 0, nil, fmt.Errorf("open Excel %q: %w", path, err)
	}
	defer func() { _ = f.Close() }()

	base := filepath.Base(path)
	brokerHint := detectIndianBrokerName(base, f)

	var out []model.IndianCapitalGain
	var warnings []string
	skipped := 0

	for _, sheet := range f.GetSheetList() {
		rows, err := f.GetRows(sheet)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("could not read sheet %q in %s: %v", sheet, base, err))
			continue
		}
		hdrIdx, cm, ok := findCGHeader(rows)
		if !ok {
			continue
		}

		assetCol := firstHeader(cm, "asset type", "category", "instrument type", "scheme type")
		symCol := firstHeader(cm, "symbol / scheme name", "symbol", "scheme name", "scrip name", "stock name", "fund name", "security name", "scheme")
		isinCol := firstHeader(cm, "isin", "isin code")
		qtyCol := firstHeader(cm, "quantity", "units", "qty", "sold units")
		buyDateCol := firstHeader(cm, "entry date", "buy date", "purchase date", "date of purchase", "acquisition date")
		sellDateCol := firstHeader(cm, "exit date", "sell date", "sale date", "redemption date", "date of sale")
		buyValCol := firstHeader(cm, "buy value", "buy value (inr)", "purchase value", "purchase amount", "cost of acquisition", "buy amount", "indexed cost")
		sellValCol := firstHeader(cm, "sell value", "sell value (inr)", "sale value", "redemption value", "sale consideration", "sell amount", "redemption amount")
		expCol := firstHeader(cm, "expenses", "expenses (inr)", "brokerage", "charges", "transfer expenses", "stt")
		fmvCol := firstHeader(cm, "fmv", "fmv 31-jan-2018", "fmv 31-jan-2018 (inr)", "fair market value", "fmv on 31-jan-2018", "grandfathered fmv")
		gainCol := firstHeader(cm, "profit", "realized p&l", "realized gain", "realized gain/loss (inr)", "capital gain", "gain/loss", "net gain")
		typeCol := firstHeader(cm, "gain type", "tax category", "period type", "term", "ltcg/stcg")
		brokerCol := firstHeader(cm, "broker", "platform", "amc")

		for rIdx := hdrIdx + 1; rIdx < len(rows); rIdx++ {
			row := rows[rIdx]
			if isRowBlank(row) {
				continue
			}
			sym := cellAt(row, symCol)
			symUpper := strings.ToUpper(sym)
			if sym == "" || symUpper == "TOTAL" || strings.HasPrefix(symUpper, "TOTAL ") || strings.HasPrefix(symUpper, "SUBTOTAL") {
				skipped++
				continue
			}

			buyVal, hasBuyVal, _ := ParseINR(cellAt(row, buyValCol))
			sellVal, hasSellVal, _ := ParseINR(cellAt(row, sellValCol))
			if !hasBuyVal && !hasSellVal {
				skipped++
				continue
			}

			qty, _, _ := ParseINR(cellAt(row, qtyCol))
			expVal, _, _ := ParseINR(cellAt(row, expCol))
			fmvVal, _, _ := ParseINR(cellAt(row, fmvCol))
			gainVal, hasGain, _ := ParseINR(cellAt(row, gainCol))

			excelRow := rIdx + 1
			var buyDate, sellDate time.Time
			var hasBuyDate, hasSellDate bool
			if buyDateCol != -1 {
				if dt, ok := parseXLSXDate(f, sheet, buyDateCol+1, excelRow, cellAt(row, buyDateCol)); ok {
					buyDate = dt
					hasBuyDate = true
				}
			}
			if sellDateCol != -1 {
				if dt, ok := parseXLSXDate(f, sheet, sellDateCol+1, excelRow, cellAt(row, sellDateCol)); ok {
					sellDate = dt
					hasSellDate = true
				}
			}

			assetType := inferIndianAssetType(cellAt(row, assetCol), sheet, sym)
			broker := cellAt(row, brokerCol)
			if broker == "" {
				broker = brokerHint
			}

			out = append(out, model.IndianCapitalGain{
				AssetType:       assetType,
				SymbolOrScheme:  sym,
				ISIN:            cellAt(row, isinCol),
				Quantity:        qty,
				BuyDate:         buyDate,
				HasBuyDate:      hasBuyDate,
				SellDate:        sellDate,
				HasSellDate:     hasSellDate,
				BuyValueINR:     buyVal,
				SellValueINR:    sellVal,
				ExpensesINR:     expVal,
				FMV31Jan2018INR: fmvVal,
				RealizedGainINR: gainVal,
				HasRealizedGain: hasGain,
				GainType:        cellAt(row, typeCol),
				Broker:          broker,
				Notes:           fmt.Sprintf("Imported from %s (%s)", base, sheet),
			})
		}
	}

	if len(out) == 0 {
		warnings = append(warnings, fmt.Sprintf("Indian investments file %s: no equity/MF capital-gains rows matched", base))
	}
	return out, skipped, warnings, nil
}

func findCGHeader(rows [][]string) (int, map[string]int, bool) {
	limit := len(rows)
	if limit > 30 {
		limit = 30
	}
	for i := 0; i < limit; i++ {
		cm := make(map[string]int, len(rows[i]))
		for j, cell := range rows[i] {
			norm := config.NormalizeHeader(cell)
			if norm != "" {
				if _, exists := cm[norm]; !exists {
					cm[norm] = j
				}
			}
		}
		if len(cm) == 0 {
			continue
		}
		hasName := firstHeader(cm, "symbol / scheme name", "symbol", "scheme name", "scrip name", "stock name", "fund name", "security name", "scheme") != -1
		hasBuy := firstHeader(cm, "buy value", "buy value (inr)", "purchase value", "purchase amount", "cost of acquisition", "buy amount", "indexed cost") != -1
		hasSell := firstHeader(cm, "sell value", "sell value (inr)", "sale value", "redemption value", "sale consideration", "sell amount", "redemption amount") != -1
		hasExtra := firstHeader(cm, "isin", "isin code", "entry date", "buy date", "purchase date", "exit date", "sell date", "sale date", "redemption date", "profit", "realized p&l", "realized gain", "capital gain") != -1
		if hasName && hasBuy && hasSell && hasExtra {
			return i, cm, true
		}
	}
	return -1, nil, false
}

func firstHeader(cm map[string]int, aliases ...string) int {
	for _, a := range aliases {
		if idx, ok := cm[config.NormalizeHeader(a)]; ok {
			return idx
		}
	}
	return -1
}

func inferIndianAssetType(colVal, sheetName, sym string) string {
	combined := strings.ToLower(colVal + " " + sheetName + " " + sym)
	isMF := strings.Contains(combined, "mutual fund") || strings.Contains(combined, "mf") ||
		strings.Contains(combined, "fund") || strings.Contains(combined, "direct plan") ||
		strings.Contains(combined, "regular plan") || strings.Contains(combined, "growth")
	isDebt := strings.Contains(combined, "debt") || strings.Contains(combined, "liquid") ||
		strings.Contains(combined, "gilt") || strings.Contains(combined, "bond") ||
		strings.Contains(combined, "money market") || strings.Contains(combined, "overnight") ||
		strings.Contains(combined, "short duration") || strings.Contains(combined, "corporate bond")
	switch {
	case strings.Contains(strings.ToLower(colVal), "debt"):
		return "Debt Mutual Fund"
	case strings.Contains(strings.ToLower(colVal), "equity mutual"):
		return "Equity Mutual Fund"
	case strings.Contains(strings.ToLower(colVal), "indian equity"):
		return "Indian Equity"
	case isMF && isDebt:
		return "Debt Mutual Fund"
	case isMF:
		return "Equity Mutual Fund"
	default:
		return "Indian Equity"
	}
}

func detectIndianBrokerName(fileName string, f *excelize.File) string {
	lower := strings.ToLower(fileName)
	for _, name := range f.GetSheetList() {
		lower += " " + strings.ToLower(name)
	}
	switch {
	case strings.Contains(lower, "zerodha") || strings.Contains(lower, "taxpnl") || strings.Contains(lower, "console"):
		return "Zerodha"
	case strings.Contains(lower, "groww"):
		return "Groww"
	case strings.Contains(lower, "kuvera"):
		return "Kuvera"
	case strings.Contains(lower, "cams"):
		return "CAMS"
	case strings.Contains(lower, "kfintech") || strings.Contains(lower, "karvy"):
		return "KFintech"
	case strings.Contains(lower, "mfcentral"):
		return "MFCentral"
	default:
		return "Indian Broker"
	}
}

func parseXLSXDate(f *excelize.File, sheet string, col1, row1 int, formatted string) (time.Time, bool) {
	if dt, err := ParseIndianDate(formatted); err == nil {
		return dt, true
	}
	cellRef, err := excelize.CoordinatesToCellName(col1, row1)
	if err != nil {
		return time.Time{}, false
	}
	raw, err := f.GetCellValue(sheet, cellRef, excelize.Options{RawCellValue: true})
	if err != nil {
		return time.Time{}, false
	}
	serial, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	if err != nil || serial < 1 || serial > 100000 {
		return time.Time{}, false
	}
	dt, err := excelize.ExcelDateToTime(serial, false)
	if err != nil {
		return time.Time{}, false
	}
	return time.Date(dt.Year(), dt.Month(), dt.Day(), 0, 0, 0, 0, time.UTC), true
}

func cellAt(row []string, idx int) string {
	if idx < 0 || idx >= len(row) {
		return ""
	}
	return strings.TrimSpace(row[idx])
}

func isRowBlank(row []string) bool {
	for _, c := range row {
		if strings.TrimSpace(c) != "" {
			return false
		}
	}
	return true
}
