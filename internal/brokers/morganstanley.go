package brokers

import (
	"fmt"
	"math"
	"strings"

	"github.com/anandf/incometax-tool/internal/model"
)

type morganStanleyBroker struct{}

func init() {
	Register(&morganStanleyBroker{})
}

func (m *morganStanleyBroker) Name() string {
	return "morgan-stanley"
}

func (m *morganStanleyBroker) DisplayName() string {
	return "Morgan Stanley (at Work / Shareworks / StockPlan Connect)"
}

func (m *morganStanleyBroker) Aliases() []string {
	return []string{"ms", "shareworks", "stockplan", "morganstanley"}
}

type msReportKind int

const (
	msKindUnknown msReportKind = iota
	msKindReleases
	msKindDividends
	msKindWithdrawals
	msKindUnified
)

func classifyMSTable(colMap map[string]int) msReportKind {
	// Guard against matching Fidelity's "Run Date" + "Action" header.
	if FirstCol(colMap, "run date") != -1 && FirstCol(colMap, "action") != -1 {
		return msKindUnknown
	}

	hasVestDate := FirstCol(colMap, "vest date", "release date") != -1
	hasReleaseQty := FirstCol(colMap, "shares released", "net shares", "net shares delivered", "quantity", "number of shares") != -1
	hasFMV := FirstCol(colMap, "fmv", "vest fmv", "fair market value", "fmv at vest", "price", "vest price") != -1
	if hasVestDate && hasReleaseQty && hasFMV {
		return msKindReleases
	}

	hasPayDate := FirstCol(colMap, "payable date", "payment date", "activity date", "date") != -1
	hasDivGross := FirstCol(colMap, "gross dividend", "gross amount", "dividend type") != -1
	hasTaxWithheld := FirstCol(colMap, "tax withheld", "withholding tax", "foreign tax withheld") != -1
	if hasPayDate && hasDivGross && hasTaxWithheld && FirstCol(colMap, "activity type", "transaction type") == -1 {
		return msKindDividends
	}

	hasSaleDate := FirstCol(colMap, "date", "sale date", "execution date", "trade date") != -1
	hasProceeds := FirstCol(colMap, "gross proceeds", "net proceeds", "net amount") != -1
	hasSaleHint := FirstCol(colMap, "sale price", "execution price", "shares sold", "plan") != -1
	if hasSaleDate && hasProceeds && hasSaleHint && FirstCol(colMap, "activity type", "transaction type", "order type") == -1 {
		return msKindWithdrawals
	}

	hasActDate := FirstCol(colMap, "activity date", "execution date", "trade date", "date") != -1
	hasActType := FirstCol(colMap, "activity type", "transaction type", "order type") != -1
	hasActDetail := FirstCol(colMap, "execution price", "sale price", "price", "net proceeds", "gross proceeds", "net amount", "amount", "order number", "plan") != -1
	if hasActDate && hasActType && hasActDetail {
		return msKindUnified
	}

	return msKindUnknown
}

func (m *morganStanleyBroker) Detect(tables []Table) int {
	score := 0
	for _, tbl := range tables {
		hasMSPreamble := preambleContains(tbl.RawRows, 10, "morgan stanley", "shareworks", "stockplan connect", "stockplan")
		if hasMSPreamble {
			score += 50
		}
		_, fidColMap, isFidelity := FindHeaderRow(tbl.RawRows, func(cm map[string]int) bool {
			return FirstCol(cm, "run date") != -1 && FirstCol(cm, "action") != -1
		})
		if isFidelity && len(fidColMap) > 0 && !hasMSPreamble {
			return 0
		}
		_, _, ok := FindHeaderRow(tbl.RawRows, func(cm map[string]int) bool {
			return classifyMSTable(cm) != msKindUnknown
		})
		if ok {
			// Distinguish dedicated Dividend report slightly below unified/releases/withdrawals.
			_, cm, _ := FindHeaderRow(tbl.RawRows, func(cm map[string]int) bool {
				return classifyMSTable(cm) != msKindUnknown
			})
			switch classifyMSTable(cm) {
			case msKindDividends:
				score += 35
			case msKindReleases, msKindWithdrawals, msKindUnified:
				score += 40
			}
		}
	}
	return score
}

func (m *morganStanleyBroker) Parse(tables []Table) (*model.ImportResult, error) {
	result := &model.ImportResult{Broker: m.Name()}
	var unmatchedTaxes []pendingTax

	for _, tbl := range tables {
		hdrIdx, colMap, ok := FindHeaderRow(tbl.RawRows, func(cm map[string]int) bool {
			return classifyMSTable(cm) != msKindUnknown
		})
		if !ok {
			result.Warnings = append(result.Warnings, fmt.Sprintf("skipped unrecognized sheet/file %s (%s)", tbl.FileName, tbl.SheetName))
			continue
		}
		kind := classifyMSTable(colMap)
		switch kind {
		case msKindReleases:
			m.parseReleases(tbl, hdrIdx, colMap, result)
		case msKindDividends:
			m.parseDividendReport(tbl, hdrIdx, colMap, result)
		case msKindWithdrawals:
			m.parseWithdrawals(tbl, hdrIdx, colMap, result)
		case msKindUnified:
			taxes := m.parseUnified(tbl, hdrIdx, colMap, result)
			unmatchedTaxes = append(unmatchedTaxes, taxes...)
		}
	}

	if len(unmatchedTaxes) > 0 {
		result.Warnings = append(result.Warnings, pairDividendTaxes(result.Dividends, unmatchedTaxes)...)
	}
	return result, nil
}

func (m *morganStanleyBroker) parseReleases(tbl Table, hdrIdx int, cm map[string]int, res *model.ImportResult) {
	dateCol := FirstCol(cm, "vest date", "release date")
	symCol := FirstCol(cm, "symbol", "ticker", "stock symbol")
	entityCol := FirstCol(cm, "entity name", "issuer", "company", "description", "security description", "plan")
	qtyCol := FirstCol(cm, "net shares", "net shares delivered", "shares released", "quantity", "number of shares")
	fmvCol := FirstCol(cm, "fmv", "vest fmv", "fair market value", "fmv at vest", "price", "vest price")
	grossCol := FirstCol(cm, "gross value", "gross amount", "total value", "value", "amount")
	feesCol := FirstCol(cm, "fees", "commission", "tax fees")
	notesCol := FirstCol(cm, "notes", "plan", "grant number", "order number")

	for i := hdrIdx + 1; i < len(tbl.RawRows); i++ {
		row := tbl.RawRows[i]
		if isEmptyRow(row) {
			continue
		}
		dt, err := ParseUSDate(getCell(row, dateCol))
		if err != nil {
			res.SkippedRows++
			continue
		}
		qty, _, _ := ParseMoney(getCell(row, qtyCol))
		qty = math.Abs(qty)
		fmv, _, _ := ParseMoney(getCell(row, fmvCol))
		gross, hasGross, _ := ParseMoney(getCell(row, grossCol))
		gross = math.Abs(gross)
		if !hasGross || gross == 0 {
			gross = round2(qty * fmv)
		}
		fees, _, _ := ParseMoney(getCell(row, feesCol))
		fees = math.Abs(fees)
		if qty == 0 && gross == 0 {
			res.SkippedRows++
			continue
		}

		res.Transactions = append(res.Transactions, model.Transaction{
			Date:           dt,
			Type:           "RSU VEST",
			Symbol:         getCell(row, symCol),
			EntityName:     getCell(row, entityCol),
			Country:        "United States",
			Quantity:       qty,
			PriceUSD:       fmv,
			GrossAmountUSD: gross,
			FeesUSD:        fees,
			NetAmountUSD:   round2(gross + fees),
			Notes:          getCell(row, notesCol),
			Broker:         m.Name(),
		})
	}
}

func (m *morganStanleyBroker) parseDividendReport(tbl Table, hdrIdx int, cm map[string]int, res *model.ImportResult) {
	dateCol := FirstCol(cm, "payable date", "payment date", "activity date", "date")
	symCol := FirstCol(cm, "symbol", "ticker", "stock symbol")
	entityCol := FirstCol(cm, "entity name", "issuer", "company", "description", "security description")
	grossCol := FirstCol(cm, "gross dividend", "gross amount", "total paid", "amount")
	taxCol := FirstCol(cm, "tax withheld", "withholding tax", "foreign tax withheld")
	netCol := FirstCol(cm, "net dividend", "net amount", "net paid")
	notesCol := FirstCol(cm, "dividend type", "notes", "description")

	for i := hdrIdx + 1; i < len(tbl.RawRows); i++ {
		row := tbl.RawRows[i]
		if isEmptyRow(row) {
			continue
		}
		dt, err := ParseUSDate(getCell(row, dateCol))
		if err != nil {
			res.SkippedRows++
			continue
		}
		gross, _, _ := ParseMoney(getCell(row, grossCol))
		gross = math.Abs(gross)
		tax, _, _ := ParseMoney(getCell(row, taxCol))
		tax = math.Abs(tax)
		net, hasNet, _ := ParseMoney(getCell(row, netCol))
		net = math.Abs(net)
		if !hasNet || net == 0 {
			net = round2(gross - tax)
		}
		if gross == 0 {
			res.SkippedRows++
			continue
		}

		res.Dividends = append(res.Dividends, model.Dividend{
			Date:             dt,
			Symbol:           getCell(row, symCol),
			EntityName:       getCell(row, entityCol),
			Country:          "United States",
			GrossDividendUSD: gross,
			TaxWithheldUSD:   tax,
			NetDividendUSD:   net,
			Notes:            getCell(row, notesCol),
			Broker:           m.Name(),
		})
	}
}

func (m *morganStanleyBroker) parseWithdrawals(tbl Table, hdrIdx int, cm map[string]int, res *model.ImportResult) {
	dateCol := FirstCol(cm, "execution date", "sale date", "trade date", "date")
	symCol := FirstCol(cm, "symbol", "ticker", "stock symbol")
	entityCol := FirstCol(cm, "entity name", "issuer", "company", "description", "security description", "plan")
	qtyCol := FirstCol(cm, "shares sold", "quantity", "number of shares", "net shares")
	priceCol := FirstCol(cm, "execution price", "sale price", "price")
	grossCol := FirstCol(cm, "gross proceeds", "gross amount", "total proceeds")
	feesCol := FirstCol(cm, "fees", "commission", "commission and fees", "total fees")
	netCol := FirstCol(cm, "net proceeds", "net amount")
	notesCol := FirstCol(cm, "order number", "notes", "plan")

	for i := hdrIdx + 1; i < len(tbl.RawRows); i++ {
		row := tbl.RawRows[i]
		if isEmptyRow(row) {
			continue
		}
		dt, err := ParseUSDate(getCell(row, dateCol))
		if err != nil {
			res.SkippedRows++
			continue
		}
		qty, _, _ := ParseMoney(getCell(row, qtyCol))
		qty = math.Abs(qty)
		price, _, _ := ParseMoney(getCell(row, priceCol))
		gross, hasGross, _ := ParseMoney(getCell(row, grossCol))
		gross = math.Abs(gross)
		fees, _, _ := ParseMoney(getCell(row, feesCol))
		fees = math.Abs(fees)
		net, hasNet, _ := ParseMoney(getCell(row, netCol))
		net = math.Abs(net)
		if !hasGross || gross == 0 {
			if qty > 0 && price > 0 {
				gross = round2(qty * price)
			} else if hasNet {
				gross = round2(net + fees)
			}
		}
		if !hasNet || net == 0 {
			net = round2(gross - fees)
		}
		if gross == 0 && net == 0 {
			res.SkippedRows++
			continue
		}

		res.Transactions = append(res.Transactions, model.Transaction{
			Date:           dt,
			Type:           "SELL",
			Symbol:         getCell(row, symCol),
			EntityName:     getCell(row, entityCol),
			Country:        "United States",
			Quantity:       qty,
			PriceUSD:       price,
			GrossAmountUSD: gross,
			FeesUSD:        fees,
			NetAmountUSD:   net,
			Notes:          getCell(row, notesCol),
			Broker:         m.Name(),
		})
	}
}

func (m *morganStanleyBroker) parseUnified(tbl Table, hdrIdx int, cm map[string]int, res *model.ImportResult) []pendingTax {
	dateCol := FirstCol(cm, "activity date", "execution date", "trade date", "date")
	typeCol := FirstCol(cm, "activity type", "transaction type", "order type")
	symCol := FirstCol(cm, "symbol", "ticker", "stock symbol")
	entityCol := FirstCol(cm, "entity name", "issuer", "company", "security description", "description", "plan")
	descCol := FirstCol(cm, "description", "notes", "activity description")
	qtyCol := FirstCol(cm, "quantity", "shares", "number of shares", "shares released", "net shares")
	priceCol := FirstCol(cm, "execution price", "price", "sale price", "fmv", "vest fmv")
	grossCol := FirstCol(cm, "gross amount", "gross proceeds", "gross dividend")
	feesCol := FirstCol(cm, "fees", "commission", "commission and fees", "total fees")
	taxCol := FirstCol(cm, "tax withheld", "withholding tax", "foreign tax withheld")
	netCol := FirstCol(cm, "net amount", "net proceeds", "amount")
	orderCol := FirstCol(cm, "order number", "confirmation id", "reference")

	var taxes []pendingTax
	for i := hdrIdx + 1; i < len(tbl.RawRows); i++ {
		row := tbl.RawRows[i]
		if isEmptyRow(row) {
			continue
		}
		dt, err := ParseUSDate(getCell(row, dateCol))
		if err != nil {
			res.SkippedRows++
			continue
		}

		actType := strings.ToUpper(getCell(row, typeCol))
		desc := getCell(row, descCol)
		combined := actType + " " + strings.ToUpper(desc)
		symbol := getCell(row, symCol)
		entity := getCell(row, entityCol)
		notes := desc
		if ord := getCell(row, orderCol); ord != "" {
			if notes != "" {
				notes += " | Order " + ord
			} else {
				notes = "Order " + ord
			}
		}

		qty, _, _ := ParseMoney(getCell(row, qtyCol))
		qty = math.Abs(qty)
		price, _, _ := ParseMoney(getCell(row, priceCol))
		gross, hasGross, _ := ParseMoney(getCell(row, grossCol))
		gross = math.Abs(gross)
		fees, _, _ := ParseMoney(getCell(row, feesCol))
		fees = math.Abs(fees)
		tax, _, _ := ParseMoney(getCell(row, taxCol))
		tax = math.Abs(tax)
		net, hasNet, _ := ParseMoney(getCell(row, netCol))
		net = math.Abs(net)

		switch {
		case strings.Contains(combined, "WITHHOLDING TAX") || strings.Contains(combined, "DIVIDEND TAX") || strings.Contains(combined, "TAX WITHHELD"):
			amt := tax
			if amt == 0 {
				amt = net
			}
			if amt == 0 {
				amt = gross
			}
			if amt > 0 {
				taxes = append(taxes, pendingTax{
					date: dt, symbol: symbol, amount: amt, notes: actType, source: tbl.FileName,
				})
			} else {
				res.SkippedRows++
			}

		case strings.Contains(combined, "DIVIDEND") || strings.Contains(actType, "DER"):
			if !hasGross || gross == 0 {
				gross = net
			}
			if !hasNet || net == 0 {
				net = round2(gross - tax)
			} else if tax == 0 && gross > net {
				tax = round2(gross - net)
			}
			if gross == 0 {
				res.SkippedRows++
				continue
			}
			res.Dividends = append(res.Dividends, model.Dividend{
				Date:             dt,
				Symbol:           symbol,
				EntityName:       entity,
				Country:          "United States",
				GrossDividendUSD: gross,
				TaxWithheldUSD:   tax,
				NetDividendUSD:   net,
				Notes:            notes,
				Broker:           m.Name(),
			})

		case strings.Contains(combined, "WIRE") || strings.Contains(combined, "CASH DISBURSEMENT") ||
			strings.Contains(combined, "TRANSFER") || strings.Contains(combined, "JOURNAL") ||
			strings.Contains(combined, "FUNDS"):
			res.SkippedRows++

		case strings.Contains(combined, "SALE") || strings.Contains(combined, "SELL") ||
			strings.Contains(combined, "WITHDRAWAL") || strings.Contains(combined, "SELL TO COVER"):
			if !hasGross || gross == 0 {
				if qty > 0 && price > 0 {
					gross = round2(qty * price)
				} else if hasNet {
					gross = round2(net + fees)
				}
			}
			if !hasNet || net == 0 {
				net = round2(gross - fees)
			}
			res.Transactions = append(res.Transactions, model.Transaction{
				Date:           dt,
				Type:           "SELL",
				Symbol:         symbol,
				EntityName:     entity,
				Country:        "United States",
				Quantity:       qty,
				PriceUSD:       price,
				GrossAmountUSD: gross,
				FeesUSD:        fees,
				NetAmountUSD:   net,
				Notes:          notes,
				Broker:         m.Name(),
			})

		case strings.Contains(combined, "RELEASE") || strings.Contains(combined, "VEST") ||
			strings.Contains(combined, "RSU") || strings.Contains(combined, "GSU") ||
			strings.Contains(combined, "SHARE DEPOSIT"):
			if !hasGross || gross == 0 {
				if qty > 0 && price > 0 {
					gross = round2(qty * price)
				} else {
					gross = net
				}
			}
			if !hasNet || net == 0 {
				net = round2(gross + fees)
			}
			res.Transactions = append(res.Transactions, model.Transaction{
				Date:           dt,
				Type:           "RSU VEST",
				Symbol:         symbol,
				EntityName:     entity,
				Country:        "United States",
				Quantity:       qty,
				PriceUSD:       price,
				GrossAmountUSD: gross,
				FeesUSD:        fees,
				NetAmountUSD:   net,
				Notes:          notes,
				Broker:         m.Name(),
			})

		case strings.Contains(combined, "ESPP"):
			if !hasGross || gross == 0 {
				gross = round2(qty * price)
			}
			if !hasNet || net == 0 {
				net = round2(gross + fees)
			}
			res.Transactions = append(res.Transactions, model.Transaction{
				Date:           dt,
				Type:           "ESPP",
				Symbol:         symbol,
				EntityName:     entity,
				Country:        "United States",
				Quantity:       qty,
				PriceUSD:       price,
				GrossAmountUSD: gross,
				FeesUSD:        fees,
				NetAmountUSD:   net,
				Notes:          notes,
				Broker:         m.Name(),
			})

		case strings.Contains(combined, "BUY") || strings.Contains(combined, "PURCHASE"):
			if !hasGross || gross == 0 {
				if qty > 0 && price > 0 {
					gross = round2(qty * price)
				} else {
					gross = net
				}
			}
			if !hasNet || net == 0 {
				net = round2(gross + fees)
			}
			res.Transactions = append(res.Transactions, model.Transaction{
				Date:           dt,
				Type:           "BUY",
				Symbol:         symbol,
				EntityName:     entity,
				Country:        "United States",
				Quantity:       qty,
				PriceUSD:       price,
				GrossAmountUSD: gross,
				FeesUSD:        fees,
				NetAmountUSD:   net,
				Notes:          notes,
				Broker:         m.Name(),
			})

		default:
			res.SkippedRows++
		}
	}
	return taxes
}
