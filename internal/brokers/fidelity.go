package brokers

import (
	"math"
	"strings"

	"github.com/anandf/incometax-tool/internal/model"
)

type fidelityBroker struct{}

func init() {
	Register(&fidelityBroker{})
}

func (f *fidelityBroker) Name() string {
	return "fidelity"
}

func (f *fidelityBroker) DisplayName() string {
	return "Fidelity (Brokerage & NetBenefits)"
}

func (f *fidelityBroker) Aliases() []string {
	return []string{"fid", "netbenefits"}
}

var coreMoneyMarketTickers = map[string]bool{
	"SPAXX": true,
	"FDRXX": true,
	"FCASH": true,
	"FZFXX": true,
	"CORE":  true,
}

func (f *fidelityBroker) Detect(tables []Table) int {
	score := 0
	for _, tbl := range tables {
		hasFidBranding := preambleContains(tbl.RawRows, 10, "fidelity", "national financial services") ||
			footerContains(tbl.RawRows, 12, "fidelity", "national financial services")
		if hasFidBranding {
			score += 50
		}

		_, _, isHistory := FindHeaderRow(tbl.RawRows, func(cm map[string]int) bool {
			return FirstCol(cm, "run date") != -1 &&
				FirstCol(cm, "action") != -1 &&
				(FirstCol(cm, "amount ($)", "amount", "symbol", "security description", "description") != -1)
		})
		if isHistory {
			score += 50
			continue
		}

		if hasFidBranding {
			_, _, isNB := FindHeaderRow(tbl.RawRows, func(cm map[string]int) bool {
				return FirstCol(cm, "date") != -1 &&
					FirstCol(cm, "transaction type") != -1 &&
					FirstCol(cm, "shares") != -1 &&
					FirstCol(cm, "amount") != -1
			})
			if isNB {
				score += 35
			}
		}
	}
	return score
}

func (f *fidelityBroker) Parse(tables []Table) (*model.ImportResult, error) {
	result := &model.ImportResult{Broker: f.Name()}
	var pendingTaxes []pendingTax

	for _, tbl := range tables {
		hdrIdx, cm, ok := FindHeaderRow(tbl.RawRows, func(cm map[string]int) bool {
			hasDate := FirstCol(cm, "run date", "date") != -1
			hasAction := FirstCol(cm, "action", "transaction type") != -1
			return hasDate && hasAction
		})
		if !ok {
			result.Warnings = append(result.Warnings, "skipped unrecognized sheet/file "+tbl.FileName+" ("+tbl.SheetName+")")
			continue
		}

		dateCol := FirstCol(cm, "run date", "date")
		actionCol := FirstCol(cm, "action", "transaction type")
		symCol := FirstCol(cm, "symbol", "ticker")
		descCol := FirstCol(cm, "description", "security description")
		priceCol := FirstCol(cm, "price ($)", "price")
		qtyCol := FirstCol(cm, "quantity", "shares")
		commCol := FirstCol(cm, "commission ($)", "commission")
		feesCol := FirstCol(cm, "fees ($)", "fees")
		amtCol := FirstCol(cm, "amount ($)", "amount")

		for i := hdrIdx + 1; i < len(tbl.RawRows); i++ {
			row := tbl.RawRows[i]
			if isEmptyRow(row) {
				continue
			}
			// Fidelity appends legal disclaimers at the bottom; unparseable dates are skipped.
			dt, err := ParseUSDate(getCell(row, dateCol))
			if err != nil {
				result.SkippedRows++
				continue
			}

			actionRaw := getCell(row, actionCol)
			action := strings.ToUpper(actionRaw)
			symbol := strings.ToUpper(strings.TrimSpace(getCell(row, symCol)))
			desc := getCell(row, descCol)
			descUpper := strings.ToUpper(desc)
			combined := action + " " + descUpper

			// Skip cash transfers / wires / EFTs.
			if strings.Contains(action, "ELECTRONIC FUNDS TRANSFER") ||
				strings.Contains(action, "WIRE") ||
				strings.Contains(action, "DIRECT DEPOSIT") ||
				strings.Contains(action, "JOURNALED") ||
				strings.Contains(action, "TRANSFER OF ASSETS") {
				result.SkippedRows++
				continue
			}

			// Skip core money-market sweep positions (SPAXX, FDRXX, etc.).
			if coreMoneyMarketTickers[symbol] {
				result.SkippedRows++
				continue
			}

			qty, _, _ := ParseMoney(getCell(row, qtyCol))
			qty = math.Abs(qty)
			price, _, _ := ParseMoney(getCell(row, priceCol))
			comm, _, _ := ParseMoney(getCell(row, commCol))
			fee, _, _ := ParseMoney(getCell(row, feesCol))
			totalFees := round2(math.Abs(comm) + math.Abs(fee))
			amt, _, _ := ParseMoney(getCell(row, amtCol))
			absAmt := math.Abs(amt)

			switch {
			case strings.Contains(action, "FOREIGN TAX PAID") ||
				strings.Contains(action, "TAX WITHHELD") ||
				strings.Contains(action, "NON-RESIDENT TAX") ||
				strings.Contains(action, "NRA TAX"):
				if absAmt > 0 {
					pendingTaxes = append(pendingTaxes, pendingTax{
						date:   dt,
						symbol: symbol,
						amount: absAmt,
						notes:  actionRaw,
						source: tbl.FileName,
					})
				} else {
					result.SkippedRows++
				}

			case strings.Contains(action, "DIVIDEND RECEIVED") || strings.Contains(action, "CASH DIVIDEND"):
				if absAmt == 0 {
					result.SkippedRows++
					continue
				}
				result.Dividends = append(result.Dividends, model.Dividend{
					Date:             dt,
					Symbol:           symbol,
					EntityName:       desc,
					Country:          "United States",
					GrossDividendUSD: absAmt,
					TaxWithheldUSD:   0,
					NetDividendUSD:   absAmt,
					Notes:            actionRaw,
					Broker:           f.Name(),
				})

			case strings.Contains(action, "YOU SOLD") || strings.Contains(action, "SALE") || strings.Contains(action, "SELL"):
				gross := round2(qty * price)
				if gross == 0 {
					gross = round2(absAmt + totalFees)
				}
				net := absAmt
				if net == 0 {
					net = round2(gross - totalFees)
				}
				result.Transactions = append(result.Transactions, model.Transaction{
					Date:           dt,
					Type:           "SELL",
					Symbol:         symbol,
					EntityName:     desc,
					Country:        "United States",
					Quantity:       qty,
					PriceUSD:       price,
					GrossAmountUSD: gross,
					FeesUSD:        totalFees,
					NetAmountUSD:   net,
					Notes:          actionRaw,
					Broker:         f.Name(),
				})

			case strings.Contains(action, "SHARES DEPOSITED") ||
				strings.Contains(combined, "RSU") ||
				strings.Contains(combined, "VEST") ||
				strings.Contains(combined, "STOCK PLAN"):
				gross := round2(qty * price)
				if gross == 0 {
					gross = absAmt
				}
				net := round2(gross + totalFees)
				result.Transactions = append(result.Transactions, model.Transaction{
					Date:           dt,
					Type:           "RSU VEST",
					Symbol:         symbol,
					EntityName:     desc,
					Country:        "United States",
					Quantity:       qty,
					PriceUSD:       price,
					GrossAmountUSD: gross,
					FeesUSD:        totalFees,
					NetAmountUSD:   net,
					Notes:          actionRaw,
					Broker:         f.Name(),
				})

			case strings.Contains(action, "YOU BOUGHT") || strings.Contains(action, "REINVESTMENT") || strings.Contains(action, "PURCHASE"):
				txType := "BUY"
				if strings.Contains(combined, "ESPP") {
					txType = "ESPP"
				}
				gross := round2(qty * price)
				if gross == 0 {
					gross = round2(absAmt - totalFees)
					if gross < 0 {
						gross = absAmt
					}
				}
				net := absAmt
				if net == 0 {
					net = round2(gross + totalFees)
				}
				result.Transactions = append(result.Transactions, model.Transaction{
					Date:           dt,
					Type:           txType,
					Symbol:         symbol,
					EntityName:     desc,
					Country:        "United States",
					Quantity:       qty,
					PriceUSD:       price,
					GrossAmountUSD: gross,
					FeesUSD:        totalFees,
					NetAmountUSD:   net,
					Notes:          actionRaw,
					Broker:         f.Name(),
				})

			default:
				result.SkippedRows++
			}
		}
	}

	if len(pendingTaxes) > 0 {
		result.Warnings = append(result.Warnings, pairDividendTaxes(result.Dividends, pendingTaxes)...)
	}
	return result, nil
}
