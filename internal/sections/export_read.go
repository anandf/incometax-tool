package sections

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/anandf/incometax-tool/internal/config"
	"github.com/xuri/excelize/v2"
)

// ReadForExport reads an Excel workbook without modifying it and populates a sections.Context
// suitable for ITR JSON export. Foreign USD sheets (Transactions, Dividends, Holdings) must
// already have been converted via `incometax-tool convert` (so SBI TT rate columns are present);
// INR-native sheets are read directly without requiring FX conversion.
func ReadForExport(f *excelize.File, cfg config.Config, sectionFilter []string) (*Context, map[string]int, error) {
	ctx := &Context{
		File:   f,
		Config: cfg,
	}
	counts := make(map[string]int)

	filterSet := make(map[string]bool, len(sectionFilter))
	for _, id := range sectionFilter {
		if t := strings.ToLower(strings.TrimSpace(id)); t != "" {
			filterSet[t] = true
		}
	}
	allow := func(id string) bool {
		return len(filterSet) == 0 || filterSet[strings.ToLower(id)]
	}

	if allow("foreign-transactions") {
		if sheet := FindSheetName(f, cfg.TransactionsSheet); sheet != "" {
			txs, err := readConvertedTransactions(f, sheet, cfg)
			if err != nil {
				return nil, nil, err
			}
			ctx.Transactions = txs
			counts["foreign-transactions"] = len(txs)
		}
	}

	if allow("foreign-dividends") {
		if sheet := FindDividendsSheet(f, cfg); sheet != "" {
			divs, err := readConvertedDividends(f, sheet, cfg)
			if err != nil {
				return nil, nil, err
			}
			ctx.Dividends = divs
			counts["foreign-dividends"] = len(divs)
		}
	}

	if allow("foreign-holdings") {
		if sheet := FindHoldingsSheet(f, cfg); sheet != "" {
			holds, err := readConvertedHoldings(f, sheet, cfg)
			if err != nil {
				return nil, nil, err
			}
			ctx.Holdings = holds
			counts["foreign-holdings"] = len(holds)
		}
	}

	if allow("salary") {
		if sheet := FindSheetName(f, cfg.SalarySheet); sheet != "" {
			sals, err := readSalaryForExport(f, sheet, cfg)
			if err != nil {
				return nil, nil, err
			}
			ctx.Salaries = sals
			counts["salary"] = len(sals)
		}
	}

	if allow("house-property") {
		if sheet := FindSheetName(f, cfg.HousePropertySheet); sheet != "" {
			hps, err := readHousePropertyForExport(f, sheet, cfg)
			if err != nil {
				return nil, nil, err
			}
			ctx.HouseProperties = hps
			counts["house-property"] = len(hps)
		}
	}

	if allow("other-sources") {
		if sheet := FindSheetName(f, cfg.OtherSourcesSheet); sheet != "" {
			others, err := readOtherSourcesForExport(f, sheet, cfg)
			if err != nil {
				return nil, nil, err
			}
			ctx.OtherSources = others
			counts["other-sources"] = len(others)
		}
	}

	if allow("indian-capital-gains") {
		if sheet := FindSheetName(f, cfg.IndianCGSheet); sheet != "" {
			cgs, err := readIndianCGForExport(f, sheet, cfg)
			if err != nil {
				return nil, nil, err
			}
			ctx.IndianCGs = cgs
			counts["indian-capital-gains"] = len(cgs)
		}
	}

	if allow("capital-gains-112") {
		if sheet := FindSheetName(f, cfg.OtherAssetsCGSheet); sheet != "" {
			cgs112, err := readOtherAssetCGForExport(f, sheet, cfg)
			if err != nil {
				return nil, nil, err
			}
			ctx.OtherAssetCGs = cgs112
			counts["capital-gains-112"] = len(cgs112)
		}
	}

	if allow("vda") {
		if sheet := FindSheetName(f, cfg.VDASheet); sheet != "" {
			vdas, err := readVDAForExport(f, sheet, cfg)
			if err != nil {
				return nil, nil, err
			}
			ctx.VDAs = vdas
			counts["vda"] = len(vdas)
		}
	}

	if allow("deductions-via") {
		if sheet := FindSheetName(f, cfg.DeductionsVIASheet); sheet != "" {
			vias, err := readDeductionsVIAForExport(f, sheet, cfg)
			if err != nil {
				return nil, nil, err
			}
			ctx.DeductionsVIA = vias
			counts["deductions-via"] = len(vias)
		}
	}

	if allow("exempt-income") {
		if sheet := FindSheetName(f, cfg.ExemptIncomeSheet); sheet != "" {
			eis, err := readExemptIncomeForExport(f, sheet, cfg)
			if err != nil {
				return nil, nil, err
			}
			ctx.ExemptIncomes = eis
			counts["exempt-income"] = len(eis)
		}
	}

	if allow("assets-liabilities") {
		if sheet := FindSheetName(f, cfg.AssetsLiabilitiesSheet); sheet != "" {
			als, err := readAssetsLiabilitiesForExport(f, sheet, cfg)
			if err != nil {
				return nil, nil, err
			}
			ctx.AssetsLiabilities = als
			counts["assets-liabilities"] = len(als)
		}
	}

	if allow("carry-forward-losses") {
		if sheet := FindSheetName(f, cfg.CarryForwardLossSheet); sheet != "" {
			cfls, err := readCarryForwardLossesForExport(f, sheet, cfg)
			if err != nil {
				return nil, nil, err
			}
			ctx.CarryForwardLosses = cfls
			counts["carry-forward-losses"] = len(cfls)
		}
	}

	if allow("tax-payments") {
		if sheet := FindSheetName(f, cfg.TaxPaymentsSheet); sheet != "" {
			tps, err := readTaxPaymentsForExport(f, sheet, cfg)
			if err != nil {
				return nil, nil, err
			}
			ctx.TaxPayments = tps
			counts["tax-payments"] = len(tps)
		}
	}

	if allow("presumptive-business") {
		if sheet := FindSheetName(f, cfg.PresumptiveSheet); sheet != "" {
			pbs, err := readPresumptiveForExport(f, sheet, cfg)
			if err != nil {
				return nil, nil, err
			}
			ctx.PresumptiveBusinesses = pbs
			counts["presumptive-business"] = len(pbs)
		}
	}

	if allow("business-profession") {
		if sheet := FindSheetName(f, cfg.BusinessSheet); sheet != "" {
			biz, err := readBusinessForExport(f, sheet, cfg)
			if err != nil {
				return nil, nil, err
			}
			ctx.Businesses = biz
			counts["business-profession"] = len(biz)
		}
	}

	return ctx, counts, nil
}

// readNumericCell parses a numeric value from a cell, falling back to evaluating its Excel formula
// when the cached text is blank (e.g., formulas written by excelize before Excel recalculates).
func readNumericCell(f *excelize.File, sheet string, row []string, colIdx, excelRow int) (float64, bool, error) {
	if colIdx < 0 {
		return 0, false, nil
	}
	raw := GetCell(row, colIdx)
	if strings.TrimSpace(raw) != "" {
		v, ok, err := ParseAmount(raw)
		if err == nil && ok {
			return v, true, nil
		}
		// If the cell contains a formula string or error, fall through to CalcCellValue.
	}
	cell := CellName(colIdx+1, excelRow)
	formula, _ := f.GetCellFormula(sheet, cell)
	if strings.TrimSpace(formula) != "" {
		calc, err := f.CalcCellValue(sheet, cell)
		if err == nil && strings.TrimSpace(calc) != "" {
			v, ok, parseErr := ParseAmount(calc)
			if parseErr == nil && ok {
				return v, true, nil
			}
		}
	}
	return ParseAmount(raw)
}

func isTotalRow(row []string) bool {
	return strings.EqualFold(strings.TrimSpace(GetCell(row, 0)), "Total")
}

func readConvertedTransactions(f *excelize.File, sheet string, cfg config.Config) ([]EnrichedTx, error) {
	rows, err := f.GetRows(sheet)
	if err != nil {
		return nil, fmt.Errorf("sheet %q: %w", sheet, err)
	}
	if len(rows) == 0 {
		return nil, nil
	}

	idxMap := BuildHeaderIndex(rows[0])
	cols := cfg.TransactionsCols

	dateCol := FindCol(idxMap, cols.Date)
	if dateCol == -1 {
		return nil, fmt.Errorf("sheet %q: missing required date column %q", sheet, cols.Date)
	}
	typeCol := FindCol(idxMap, cols.Type)
	symCol := FindCol(idxMap, cols.Symbol)
	entityCol := FindCol(idxMap, cols.EntityName)
	countryCol := FindCol(idxMap, cols.Country)
	qtyCol := FindCol(idxMap, cols.Quantity)
	priceCol := FindCol(idxMap, cols.PriceUSD)
	grossCol := FindCol(idxMap, cols.GrossAmountUSD)
	feesCol := FindCol(idxMap, cols.FeesUSD)
	netCol := FindCol(idxMap, cols.NetAmountUSD)

	rateCol := FindCol(idxMap, "SBI TT Buy Rate")
	grossINRCol := FindCol(idxMap, "Gross Amount (INR)")
	netINRCol := FindCol(idxMap, "Net Amount (INR)")

	var entries []EnrichedTx
	for rIdx := 1; rIdx < len(rows); rIdx++ {
		row := rows[rIdx]
		if IsEmptyRow(row) || isTotalRow(row) {
			continue
		}
		excelRow := rIdx + 1
		rawDate := GetCell(row, dateCol)
		if strings.TrimSpace(rawDate) == "" {
			continue
		}
		txDate, err := ParseExcelDate(f, sheet, CellName(dateCol+1, excelRow), rawDate)
		if err != nil {
			return nil, fmt.Errorf("sheet %q row %d: %w", sheet, excelRow, err)
		}

		var rate float64
		var hasRate bool
		if rateCol != -1 {
			if r, ok, err := readNumericCell(f, sheet, row, rateCol, excelRow); err == nil && ok && r > 0 {
				rate, hasRate = r, true
			}
		}

		txType := strings.ToUpper(strings.TrimSpace(GetCell(row, typeCol)))
		symbol := strings.TrimSpace(GetCell(row, symCol))
		entity := strings.TrimSpace(GetCell(row, entityCol))
		country := strings.TrimSpace(GetCell(row, countryCol))
		qty, _, err := readNumericCell(f, sheet, row, qtyCol, excelRow)
		if err != nil {
			return nil, fmt.Errorf("sheet %q row %d quantity: %w", sheet, excelRow, err)
		}
		price, hasPrice, err := readNumericCell(f, sheet, row, priceCol, excelRow)
		if err != nil {
			return nil, fmt.Errorf("sheet %q row %d price: %w", sheet, excelRow, err)
		}
		grossUSD, hasGross, err := readNumericCell(f, sheet, row, grossCol, excelRow)
		if err != nil {
			return nil, fmt.Errorf("sheet %q row %d gross amount: %w", sheet, excelRow, err)
		}
		if !hasGross && hasPrice && qty != 0 {
			grossUSD = Round2(qty * price)
			hasGross = true
		}
		feesUSD, _, err := readNumericCell(f, sheet, row, feesCol, excelRow)
		if err != nil {
			return nil, fmt.Errorf("sheet %q row %d fees: %w", sheet, excelRow, err)
		}
		netUSD, hasNet, err := readNumericCell(f, sheet, row, netCol, excelRow)
		if err != nil {
			return nil, fmt.Errorf("sheet %q row %d net amount: %w", sheet, excelRow, err)
		}
		if !hasNet && hasGross {
			if strings.Contains(txType, "BUY") || strings.Contains(txType, "VEST") || strings.Contains(txType, "RSU") || strings.Contains(txType, "ESPP") {
				netUSD = Round2(grossUSD + feesUSD)
			} else {
				netUSD = Round2(grossUSD - feesUSD)
			}
		}

		var grossINR, netINR float64
		if hasRate {
			grossINR = Round2(grossUSD * rate)
			netINR = Round2(netUSD * rate)
		}
		if v, ok, err := readNumericCell(f, sheet, row, grossINRCol, excelRow); err == nil && ok {
			grossINR = Round2(v)
		}
		if v, ok, err := readNumericCell(f, sheet, row, netINRCol, excelRow); err == nil && ok {
			netINR = Round2(v)
		}

		entries = append(entries, EnrichedTx{
			Date: txDate, Type: txType, Country: country, Symbol: symbol,
			EntityName: entity, Quantity: qty, GrossUSD: grossUSD,
			GrossINR: grossINR, NetINR: netINR,
		})
	}
	return entries, nil
}

func readConvertedDividends(f *excelize.File, sheet string, cfg config.Config) ([]EnrichedDividend, error) {
	rows, err := f.GetRows(sheet)
	if err != nil {
		return nil, fmt.Errorf("sheet %q: %w", sheet, err)
	}
	if len(rows) == 0 {
		return nil, nil
	}

	idxMap := BuildHeaderIndex(rows[0])
	cols := cfg.DividendsCols

	dateCol := FindCol(idxMap, cols.Date)
	if dateCol == -1 {
		return nil, fmt.Errorf("sheet %q: missing required date column %q", sheet, cols.Date)
	}
	symCol := FindCol(idxMap, cols.Symbol)
	entityCol := FindCol(idxMap, cols.EntityName)
	countryCol := FindCol(idxMap, cols.Country)
	countryCodeCol := FindCol(idxMap, cols.CountryCode)
	tinCol := FindCol(idxMap, cols.TaxpayerID)
	headCol := FindCol(idxMap, cols.IncomeHead)
	dtaaCol := FindCol(idxMap, cols.ArticleDTAA)
	relSecCol := FindCol(idxMap, cols.ReliefSection)
	grossCol := FindCol(idxMap, cols.GrossDividendUSD)
	if grossCol == -1 {
		return nil, fmt.Errorf("sheet %q: missing required gross dividend column %q", sheet, cols.GrossDividendUSD)
	}
	taxCol := FindCol(idxMap, cols.TaxWithheldUSD)
	netCol := FindCol(idxMap, cols.NetDividendUSD)
	taxIndCol := FindCol(idxMap, cols.TaxPayableIndiaINR)

	rateCol := FindCol(idxMap, "SBI TT Buy Rate")
	grossINRCol := FindCol(idxMap, "Gross Dividend (INR)")
	taxINRCol := FindCol(idxMap, "Tax Withheld (INR)")
	netINRCol := FindCol(idxMap, "Net Dividend (INR)")

	var entries []EnrichedDividend
	for rIdx := 1; rIdx < len(rows); rIdx++ {
		row := rows[rIdx]
		if IsEmptyRow(row) || isTotalRow(row) {
			continue
		}
		excelRow := rIdx + 1
		rawDate := GetCell(row, dateCol)
		if strings.TrimSpace(rawDate) == "" {
			continue
		}
		if rateCol == -1 {
			return nil, fmt.Errorf("sheet %q has not been converted yet (missing \"SBI TT Buy Rate\" column): run 'incometax-tool convert' first before 'export'", sheet)
		}
		divDate, err := ParseExcelDate(f, sheet, CellName(dateCol+1, excelRow), rawDate)
		if err != nil {
			return nil, fmt.Errorf("sheet %q row %d: %w", sheet, excelRow, err)
		}
		rate, hasRate, err := readNumericCell(f, sheet, row, rateCol, excelRow)
		if err != nil || !hasRate || rate <= 0 {
			return nil, fmt.Errorf("sheet %q row %d is missing a valid SBI TT Buy Rate: run 'incometax-tool convert' first before 'export'", sheet, excelRow)
		}

		grossUSD, _, err := readNumericCell(f, sheet, row, grossCol, excelRow)
		if err != nil {
			return nil, fmt.Errorf("sheet %q row %d gross dividend: %w", sheet, excelRow, err)
		}
		taxUSD, hasTax, err := readNumericCell(f, sheet, row, taxCol, excelRow)
		if err != nil {
			return nil, fmt.Errorf("sheet %q row %d tax withheld: %w", sheet, excelRow, err)
		}
		if !hasTax && grossUSD > 0 {
			taxUSD = Round2(grossUSD * DefaultForeignDividendTaxRate)
		}
		netUSD, hasNet, err := readNumericCell(f, sheet, row, netCol, excelRow)
		if err != nil {
			return nil, fmt.Errorf("sheet %q row %d net dividend: %w", sheet, excelRow, err)
		}
		if !hasNet && grossUSD > 0 {
			netUSD = Round2(grossUSD - taxUSD)
		}

		grossINR := Round2(grossUSD * rate)
		if v, ok, err := readNumericCell(f, sheet, row, grossINRCol, excelRow); err == nil && ok {
			grossINR = Round2(v)
		}
		taxINR := Round2(taxUSD * rate)
		if v, ok, err := readNumericCell(f, sheet, row, taxINRCol, excelRow); err == nil && ok {
			taxINR = Round2(v)
		}
		netINR := Round2(netUSD * rate)
		if v, ok, err := readNumericCell(f, sheet, row, netINRCol, excelRow); err == nil && ok {
			netINR = Round2(v)
		}

		taxPayInd, _, _ := readNumericCell(f, sheet, row, taxIndCol, excelRow)
		order, label := AdvanceTaxPeriod(divDate)
		entries = append(entries, EnrichedDividend{
			Date:               divDate,
			FY:                 IndianFinancialYear(divDate),
			BucketOrder:        order,
			BucketLabel:        label,
			Country:            DefaultStr(strings.TrimSpace(GetCell(row, countryCol)), "Unknown"),
			CountryCode:        strings.TrimSpace(GetCell(row, countryCodeCol)),
			TaxpayerID:         strings.TrimSpace(GetCell(row, tinCol)),
			IncomeHead:         DefaultStr(strings.TrimSpace(GetCell(row, headCol)), "OS"),
			ArticleDTAA:        DefaultStr(strings.TrimSpace(GetCell(row, dtaaCol)), "Article 10(2)"),
			ReliefSection:      DefaultStr(strings.TrimSpace(GetCell(row, relSecCol)), "90"),
			Symbol:             strings.TrimSpace(GetCell(row, symCol)),
			EntityName:         strings.TrimSpace(GetCell(row, entityCol)),
			GrossUSD:           grossUSD,
			TaxWithheldUSD:     taxUSD,
			GrossINR:           grossINR,
			TaxWithheldINR:     taxINR,
			NetINR:             netINR,
			TaxPayableIndiaINR: Round2(taxPayInd),
		})
	}
	return entries, nil
}

func readConvertedHoldings(f *excelize.File, sheet string, cfg config.Config) ([]EnrichedHolding, error) {
	rows, err := f.GetRows(sheet)
	if err != nil {
		return nil, fmt.Errorf("sheet %q: %w", sheet, err)
	}
	if len(rows) == 0 {
		return nil, nil
	}

	idxMap := BuildHeaderIndex(rows[0])
	cols := cfg.HoldingsCols

	symCol := FindCol(idxMap, cols.Symbol)
	entityCol := FindCol(idxMap, cols.EntityName)
	addrCol := FindCol(idxMap, cols.EntityAddress)
	zipCol := FindCol(idxMap, cols.ZipCode)
	countryCol := FindCol(idxMap, cols.Country)
	countryCodeCol := FindCol(idxMap, cols.CountryCode)
	natureCol := FindCol(idxMap, cols.NatureOfInterest)
	ownerCol := FindCol(idxMap, cols.OwnerStatus)
	acctCol := FindCol(idxMap, cols.ForeignAccountNumber)
	acqDateCol := FindCol(idxMap, cols.AcquisitionDate)
	initUSDCol := FindCol(idxMap, cols.InitialValueUSD)
	peakDateCol := FindCol(idxMap, cols.PeakDate)
	peakUSDCol := FindCol(idxMap, cols.PeakValueUSD)
	closeDateCol := FindCol(idxMap, cols.ClosingDate)
	closeUSDCol := FindCol(idxMap, cols.ClosingValueUSD)
	grossIntCol := FindCol(idxMap, cols.GrossInterestUSD)
	grossDivCol := FindCol(idxMap, cols.GrossDividendsUSD)
	grossSaleCol := FindCol(idxMap, cols.GrossSaleProceedsUSD)
	notesCol := FindCol(idxMap, cols.Notes)

	acqRateCol := FindCol(idxMap, "Acq. TT Rate")
	initINRCol := FindCol(idxMap, "Initial Value (INR)")
	peakRateCol := FindCol(idxMap, "Peak TT Rate")
	peakINRCol := FindCol(idxMap, "Peak Value (INR)")
	closeRateCol := FindCol(idxMap, "Closing TT Rate")
	closeINRCol := FindCol(idxMap, "Closing Value (INR)")

	var entries []EnrichedHolding
	for rIdx := 1; rIdx < len(rows); rIdx++ {
		row := rows[rIdx]
		if IsEmptyRow(row) || isTotalRow(row) {
			continue
		}
		excelRow := rIdx + 1
		h := EnrichedHolding{
			Symbol:               strings.TrimSpace(GetCell(row, symCol)),
			EntityName:           strings.TrimSpace(GetCell(row, entityCol)),
			EntityAddress:        strings.TrimSpace(GetCell(row, addrCol)),
			ZipCode:              strings.TrimSpace(GetCell(row, zipCol)),
			Country:              DefaultStr(strings.TrimSpace(GetCell(row, countryCol)), "Unknown"),
			CountryCode:          strings.TrimSpace(GetCell(row, countryCodeCol)),
			NatureOfInterest:     strings.TrimSpace(GetCell(row, natureCol)),
			OwnerStatus:          strings.TrimSpace(GetCell(row, ownerCol)),
			ForeignAccountNumber: strings.TrimSpace(GetCell(row, acctCol)),
			Notes:                strings.TrimSpace(GetCell(row, notesCol)),
		}
		if h.Symbol == "" && h.EntityName == "" && h.ForeignAccountNumber == "" {
			continue
		}

		readVal := func(dateColIdx, usdColIdx, rateColIdx, inrColIdx int, fieldName string) (time.Time, bool, float64, float64, float64, error) {
			rawDate := strings.TrimSpace(GetCell(row, dateColIdx))
			usdVal, hasUSD, err := readNumericCell(f, sheet, row, usdColIdx, excelRow)
			if err != nil {
				return time.Time{}, false, 0, 0, 0, fmt.Errorf("sheet %q row %d %s USD: %w", sheet, excelRow, fieldName, err)
			}
			if rawDate == "" {
				return time.Time{}, false, usdVal, 0, 0, nil
			}
			dt, err := ParseExcelDate(f, sheet, CellName(dateColIdx+1, excelRow), rawDate)
			if err != nil {
				return time.Time{}, false, 0, 0, 0, fmt.Errorf("sheet %q row %d %s date: %w", sheet, excelRow, fieldName, err)
			}
			if !hasUSD && usdVal == 0 {
				return dt, true, 0, 0, 0, nil
			}
			if rateColIdx == -1 {
				return time.Time{}, false, 0, 0, 0, fmt.Errorf("sheet %q has not been converted yet (missing SBI TT rate columns): run 'incometax-tool convert' first before 'export'", sheet)
			}
			rate, hasRate, err := readNumericCell(f, sheet, row, rateColIdx, excelRow)
			if err != nil || !hasRate || rate <= 0 {
				return time.Time{}, false, 0, 0, 0, fmt.Errorf("sheet %q row %d is missing converted %s TT rate: run 'incometax-tool convert' first before 'export'", sheet, excelRow, fieldName)
			}
			inrVal := Round2(usdVal * rate)
			if v, ok, err := readNumericCell(f, sheet, row, inrColIdx, excelRow); err == nil && ok {
				inrVal = Round2(v)
			}
			return dt, true, usdVal, inrVal, rate, nil
		}

		h.AcqDate, h.HasAcqDate, h.InitialUSD, h.InitialINR, _, err = readVal(acqDateCol, initUSDCol, acqRateCol, initINRCol, "acquisition")
		if err != nil {
			return nil, err
		}
		h.PeakDate, h.HasPeakDate, h.PeakUSD, h.PeakINR, _, err = readVal(peakDateCol, peakUSDCol, peakRateCol, peakINRCol, "peak")
		if err != nil {
			return nil, err
		}
		h.ClosingDate, h.HasClosingDate, h.ClosingUSD, h.ClosingINR, h.DivRate, err = readVal(closeDateCol, closeUSDCol, closeRateCol, closeINRCol, "closing")
		if err != nil {
			return nil, err
		}
		h.SaleRate = h.DivRate

		if intUSD, ok, err := readNumericCell(f, sheet, row, grossIntCol, excelRow); err != nil {
			return nil, fmt.Errorf("sheet %q row %d gross interest: %w", sheet, excelRow, err)
		} else if ok {
			h.GrossInterestUSD = intUSD
			h.HasGrossInterest = true
		}
		if divUSD, ok, err := readNumericCell(f, sheet, row, grossDivCol, excelRow); err != nil {
			return nil, fmt.Errorf("sheet %q row %d gross dividends: %w", sheet, excelRow, err)
		} else if ok {
			h.GrossDividendsUSD = divUSD
			h.HasGrossDividends = true
		}
		if saleUSD, ok, err := readNumericCell(f, sheet, row, grossSaleCol, excelRow); err != nil {
			return nil, fmt.Errorf("sheet %q row %d gross sale proceeds: %w", sheet, excelRow, err)
		} else if ok {
			h.GrossSaleProceedsUSD = saleUSD
			h.HasGrossSales = true
		}

		entries = append(entries, h)
	}
	return entries, nil
}

func readSalaryForExport(f *excelize.File, sheet string, cfg config.Config) ([]EnrichedSalary, error) {
	rows, err := f.GetRows(sheet)
	if err != nil {
		return nil, fmt.Errorf("sheet %q: %w", sheet, err)
	}
	if len(rows) == 0 {
		return nil, nil
	}

	idxMap := BuildHeaderIndex(rows[0])
	cols := cfg.SalaryCols

	srcCol := FindCol(idxMap, cols.Source)
	empCol := FindCol(idxMap, cols.EmployerName)
	tanCol := FindCol(idxMap, cols.EmployerTAN)
	natCol := FindCol(idxMap, cols.NatureOfEmployment)
	addrCol := FindCol(idxMap, cols.EmployerAddress)
	cityCol := FindCol(idxMap, cols.EmployerCity)
	stateCol := FindCol(idxMap, cols.EmployerStateCode)
	pinCol := FindCol(idxMap, cols.EmployerPinCode)
	fyCol := FindCol(idxMap, cols.FinancialYear)
	g171Col := FindCol(idxMap, cols.GrossSalary17_1)
	g172Col := FindCol(idxMap, cols.Perquisites17_2)
	g173Col := FindCol(idxMap, cols.ProfitsInLieu17_3)
	s10Col := FindCol(idxMap, cols.ExemptionsSec10)
	stdCol := FindCol(idxMap, cols.StandardDeduction)
	entCol := FindCol(idxMap, cols.EntertainmentAllowance)
	ptCol := FindCol(idxMap, cols.ProfessionalTax)
	viaCol := FindCol(idxMap, cols.ChapterVIADeductions)
	tdsCol := FindCol(idxMap, cols.TDSDeducted)

	var enriched []EnrichedSalary
	for rIdx := 1; rIdx < len(rows); rIdx++ {
		row := rows[rIdx]
		if IsEmptyRow(row) || isTotalRow(row) {
			continue
		}
		excelRow := rIdx + 1

		g171, _, _ := readNumericCell(f, sheet, row, g171Col, excelRow)
		g172, _, _ := readNumericCell(f, sheet, row, g172Col, excelRow)
		g173, _, _ := readNumericCell(f, sheet, row, g173Col, excelRow)
		s10, _, _ := readNumericCell(f, sheet, row, s10Col, excelRow)
		stdDed, _, _ := readNumericCell(f, sheet, row, stdCol, excelRow)
		entAllow, _, _ := readNumericCell(f, sheet, row, entCol, excelRow)
		profTax, _, _ := readNumericCell(f, sheet, row, ptCol, excelRow)
		via, _, _ := readNumericCell(f, sheet, row, viaCol, excelRow)
		tds, _, _ := readNumericCell(f, sheet, row, tdsCol, excelRow)

		if empCol != -1 && strings.TrimSpace(GetCell(row, empCol)) == "" && g171 == 0 && g172 == 0 && g173 == 0 && tds == 0 {
			continue
		}

		totalGross := Round2(g171 + g172 + g173)
		netS10 := Round2(totalGross - s10)
		totalS16 := Round2(stdDed + entAllow + profTax)
		chargeable := Round2(netS10 - totalS16)

		enriched = append(enriched, EnrichedSalary{
			Source:             strings.TrimSpace(GetCell(row, srcCol)),
			EmployerName:       strings.TrimSpace(GetCell(row, empCol)),
			EmployerTAN:        strings.ToUpper(strings.TrimSpace(GetCell(row, tanCol))),
			NatureOfEmployment: DefaultStr(strings.ToUpper(strings.TrimSpace(GetCell(row, natCol))), "OTH"),
			EmployerAddress:    strings.TrimSpace(GetCell(row, addrCol)),
			EmployerCity:       strings.TrimSpace(GetCell(row, cityCol)),
			EmployerStateCode:  strings.TrimSpace(GetCell(row, stateCol)),
			EmployerPinCode:    strings.TrimSpace(GetCell(row, pinCol)),
			FinancialYear:      strings.TrimSpace(GetCell(row, fyCol)),
			Gross17_1:          g171,
			Perquisites17_2:  g172,
			Profits17_3:      g173,
			TotalGross:       totalGross,
			ExemptionsSec10:  s10,
			NetSalary:        netS10,
			StdDed16ia:       stdDed,
			EntAllow16ii:     entAllow,
			ProfTax16iii:     profTax,
			TotalSec16:       totalS16,
			ChargeableSalary: chargeable,
			ChapterVIA:       via,
			TDSDeducted:      tds,
		})
	}
	return enriched, nil
}

func readOtherSourcesForExport(f *excelize.File, sheet string, cfg config.Config) ([]EnrichedOtherSource, error) {
	rows, err := f.GetRows(sheet)
	if err != nil {
		return nil, fmt.Errorf("sheet %q: %w", sheet, err)
	}
	if len(rows) == 0 {
		return nil, nil
	}

	idxMap := BuildHeaderIndex(rows[0])
	cols := cfg.OtherSourcesCols

	srcCol := FindCol(idxMap, cols.Source)
	catCol := FindCol(idxMap, cols.Category)
	payerCol := FindCol(idxMap, cols.PayerName)
	tanCol := FindCol(idxMap, cols.PayerTAN)
	secCol := FindCol(idxMap, cols.SectionCode)
	dateCol := FindCol(idxMap, cols.Date)
	grossCol := FindCol(idxMap, cols.GrossAmountINR)
	if grossCol == -1 {
		return nil, fmt.Errorf("sheet %q: missing required gross amount column %q", sheet, cols.GrossAmountINR)
	}
	tdsDedCol := FindCol(idxMap, cols.TDSDeductedINR)
	tdsDepCol := FindCol(idxMap, cols.TDSDepositedINR)

	var enriched []EnrichedOtherSource
	for rIdx := 1; rIdx < len(rows); rIdx++ {
		row := rows[rIdx]
		if IsEmptyRow(row) || isTotalRow(row) {
			continue
		}
		excelRow := rIdx + 1
		gross, hasGross, err := readNumericCell(f, sheet, row, grossCol, excelRow)
		if err != nil {
			return nil, fmt.Errorf("sheet %q row %d gross amount: %w", sheet, excelRow, err)
		}
		tdsDed, _, err := readNumericCell(f, sheet, row, tdsDedCol, excelRow)
		if err != nil {
			return nil, fmt.Errorf("sheet %q row %d TDS deducted: %w", sheet, excelRow, err)
		}
		tdsDep, _, err := readNumericCell(f, sheet, row, tdsDepCol, excelRow)
		if err != nil {
			return nil, fmt.Errorf("sheet %q row %d TDS deposited: %w", sheet, excelRow, err)
		}
		if !hasGross && tdsDed == 0 && tdsDep == 0 {
			continue
		}

		var dt time.Time
		var hasDate bool
		if dateCol != -1 {
			if raw := strings.TrimSpace(GetCell(row, dateCol)); raw != "" {
				if parsed, err := ParseExcelDate(f, sheet, CellName(dateCol+1, excelRow), raw); err == nil {
					dt = parsed
					hasDate = true
				}
			}
		}

		enriched = append(enriched, EnrichedOtherSource{
			Source:          strings.TrimSpace(GetCell(row, srcCol)),
			Category:        DefaultStr(strings.TrimSpace(GetCell(row, catCol)), "Other"),
			PayerName:       strings.TrimSpace(GetCell(row, payerCol)),
			PayerTAN:        strings.ToUpper(strings.TrimSpace(GetCell(row, tanCol))),
			SectionCode:     strings.ToUpper(strings.TrimSpace(GetCell(row, secCol))),
			Date:            dt,
			HasDate:         hasDate,
			GrossINR:        gross,
			TDSDeductedINR:  tdsDed,
			TDSDepositedINR: tdsDep,
		})
	}
	return enriched, nil
}

func readIndianCGForExport(f *excelize.File, sheet string, cfg config.Config) ([]EnrichedIndianCG, error) {
	rows, err := f.GetRows(sheet)
	if err != nil {
		return nil, fmt.Errorf("sheet %q: %w", sheet, err)
	}
	if len(rows) == 0 {
		return nil, nil
	}

	idxMap := BuildHeaderIndex(rows[0])
	cols := cfg.IndianCGCols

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

	var enriched []EnrichedIndianCG
	for rIdx := 1; rIdx < len(rows); rIdx++ {
		row := rows[rIdx]
		if IsEmptyRow(row) || isTotalRow(row) {
			continue
		}
		excelRow := rIdx + 1

		sym := strings.TrimSpace(GetCell(row, symCol))
		buyVal, hasBuyVal, _ := readNumericCell(f, sheet, row, buyValCol, excelRow)
		sellVal, hasSellVal, _ := readNumericCell(f, sheet, row, sellValCol, excelRow)
		expVal, _, _ := readNumericCell(f, sheet, row, expCol, excelRow)
		fmvVal, _, _ := readNumericCell(f, sheet, row, fmvCol, excelRow)
		expGain, hasExpGain, _ := readNumericCell(f, sheet, row, gainCol, excelRow)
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

		qtyVal, _, _ := readNumericCell(f, sheet, row, qtyCol, excelRow)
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
	}
	return enriched, nil
}

func readPresumptiveForExport(f *excelize.File, sheet string, cfg config.Config) ([]EnrichedPresumptive, error) {
	rows, err := f.GetRows(sheet)
	if err != nil {
		return nil, fmt.Errorf("sheet %q: %w", sheet, err)
	}
	if len(rows) == 0 {
		return nil, nil
	}

	idxMap := BuildHeaderIndex(rows[0])
	cols := cfg.PresumptiveCols

	secCol := FindCol(idxMap, cols.Section)
	nameCol := FindCol(idxMap, cols.BusinessName)
	natureCol := FindCol(idxMap, cols.NatureOfBusiness)
	digCol := FindCol(idxMap, cols.DigitalReceipts)
	cashCol := FindCol(idxMap, cols.CashReceipts)
	declCol := FindCol(idxMap, cols.DeclaredIncomeINR)
	tdsCol := FindCol(idxMap, cols.TDSDeductedINR)
	notesCol := FindCol(idxMap, cols.Notes)

	var enriched []EnrichedPresumptive
	for rIdx := 1; rIdx < len(rows); rIdx++ {
		row := rows[rIdx]
		if IsEmptyRow(row) || isTotalRow(row) {
			continue
		}
		excelRow := rIdx + 1

		secCode := strings.ToUpper(DefaultStr(strings.TrimSpace(GetCell(row, secCol)), "44ADA"))
		digVal, _, _ := readNumericCell(f, sheet, row, digCol, excelRow)
		cashVal, _, _ := readNumericCell(f, sheet, row, cashCol, excelRow)
		declVal, hasDecl, _ := readNumericCell(f, sheet, row, declCol, excelRow)
		tdsVal, _, _ := readNumericCell(f, sheet, row, tdsCol, excelRow)
		name := strings.TrimSpace(GetCell(row, nameCol))
		if name == "" && digVal == 0 && cashVal == 0 && declVal == 0 {
			continue
		}

		totalTurn := Round2(digVal + cashVal)
		var minStat float64
		switch secCode {
		case "44AD":
			minStat = Round2(digVal*0.06 + cashVal*0.08)
		case "44ADA":
			minStat = Round2(totalTurn * 0.50)
		case "44AE":
			minStat = declVal
		default:
			minStat = Round2(digVal*0.06 + cashVal*0.08)
		}

		taxable := minStat
		if hasDecl && declVal > 0 {
			taxable = Round2(declVal)
		}

		enriched = append(enriched, EnrichedPresumptive{
			Section:          secCode,
			BusinessName:     name,
			NatureOfBusiness: strings.TrimSpace(GetCell(row, natureCol)),
			DigitalReceipts:  digVal,
			CashReceipts:     cashVal,
			TotalTurnover:    totalTurn,
			MinStatutory:     minStat,
			DeclaredIncome:   taxable,
			TDSDeducted:      tdsVal,
			Notes:            strings.TrimSpace(GetCell(row, notesCol)),
		})
	}
	return enriched, nil
}

func readBusinessForExport(f *excelize.File, sheet string, cfg config.Config) ([]EnrichedBusiness, error) {
	rows, err := f.GetRows(sheet)
	if err != nil {
		return nil, fmt.Errorf("sheet %q: %w", sheet, err)
	}
	if len(rows) == 0 {
		return nil, nil
	}

	idxMap := BuildHeaderIndex(rows[0])
	cols := cfg.BusinessCols

	nameCol := FindCol(idxMap, cols.BusinessName)
	natureCol := FindCol(idxMap, cols.NatureOfBusiness)
	grossCol := FindCol(idxMap, cols.GrossReceiptsINR)
	dirCol := FindCol(idxMap, cols.DirectExpensesINR)
	opCol := FindCol(idxMap, cols.OperatingExpINR)
	depCol := FindCol(idxMap, cols.DepreciationINR)
	tdsCol := FindCol(idxMap, cols.TDSDeductedINR)
	notesCol := FindCol(idxMap, cols.Notes)

	var enriched []EnrichedBusiness
	for rIdx := 1; rIdx < len(rows); rIdx++ {
		row := rows[rIdx]
		if IsEmptyRow(row) || isTotalRow(row) {
			continue
		}
		excelRow := rIdx + 1

		name := strings.TrimSpace(GetCell(row, nameCol))
		gross, _, _ := readNumericCell(f, sheet, row, grossCol, excelRow)
		dirExp, _, _ := readNumericCell(f, sheet, row, dirCol, excelRow)
		opExp, _, _ := readNumericCell(f, sheet, row, opCol, excelRow)
		dep, _, _ := readNumericCell(f, sheet, row, depCol, excelRow)
		tds, _, _ := readNumericCell(f, sheet, row, tdsCol, excelRow)
		if name == "" && gross == 0 && dirExp == 0 && opExp == 0 && dep == 0 {
			continue
		}

		totExp := Round2(dirExp + opExp + dep)
		netProfit := Round2(gross - totExp)

		enriched = append(enriched, EnrichedBusiness{
			BusinessName:     name,
			NatureOfBusiness: strings.TrimSpace(GetCell(row, natureCol)),
			GrossReceipts:    gross,
			DirectExpenses:   dirExp,
			OperatingExp:     opExp,
			Depreciation:     dep,
			TotalExpenses:    totExp,
			NetProfit:        netProfit,
			TDSDeducted:      tds,
			Notes:            strings.TrimSpace(GetCell(row, notesCol)),
		})
	}
	return enriched, nil
}

func readOtherAssetCGForExport(f *excelize.File, sheet string, cfg config.Config) ([]EnrichedOtherAssetCG, error) {
	rows, err := f.GetRows(sheet)
	if err != nil {
		return nil, fmt.Errorf("sheet %q: %w", sheet, err)
	}
	if len(rows) == 0 {
		return nil, nil
	}

	idxMap := BuildHeaderIndex(rows[0])
	cols := cfg.OtherAssetsCGCols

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

	var enriched []EnrichedOtherAssetCG
	for rIdx := 1; rIdx < len(rows); rIdx++ {
		row := rows[rIdx]
		if IsEmptyRow(row) || isTotalRow(row) {
			continue
		}
		excelRow := rIdx + 1

		desc := strings.TrimSpace(GetCell(row, descCol))
		saleVal, hasSaleVal, _ := readNumericCell(f, sheet, row, saleValCol, excelRow)
		stampVal, _, _ := readNumericCell(f, sheet, row, stampCol, excelRow)
		costAcq, hasCostAcq, _ := readNumericCell(f, sheet, row, costAcqCol, excelRow)
		costImp, _, _ := readNumericCell(f, sheet, row, costImpCol, excelRow)
		expVal, _, _ := readNumericCell(f, sheet, row, expCol, excelRow)
		idxCostVal, _, _ := readNumericCell(f, sheet, row, idxCostCol, excelRow)
		exAmtVal, _, _ := readNumericCell(f, sheet, row, exAmtCol, excelRow)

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
	}
	return enriched, nil
}

func readVDAForExport(f *excelize.File, sheet string, cfg config.Config) ([]EnrichedVDA, error) {
	rows, err := f.GetRows(sheet)
	if err != nil {
		return nil, fmt.Errorf("sheet %q: %w", sheet, err)
	}
	if len(rows) == 0 {
		return nil, nil
	}

	idxMap := BuildHeaderIndex(rows[0])
	cols := cfg.VDACols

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

	var enriched []EnrichedVDA
	for rIdx := 1; rIdx < len(rows); rIdx++ {
		row := rows[rIdx]
		if IsEmptyRow(row) || isTotalRow(row) {
			continue
		}
		excelRow := rIdx + 1

		asset := strings.TrimSpace(GetCell(row, assetCol))
		costVal, hasCost, _ := readNumericCell(f, sheet, row, costCol, excelRow)
		saleVal, hasSale, _ := readNumericCell(f, sheet, row, saleCol, excelRow)
		tdsVal, _, _ := readNumericCell(f, sheet, row, tdsCol, excelRow)
		qtyVal, _, _ := readNumericCell(f, sheet, row, qtyCol, excelRow)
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

		enriched = append(enriched, EnrichedVDA{
			AssetName:            strings.ToUpper(DefaultStr(asset, "VDA")),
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
	}
	return enriched, nil
}

func readAssetsLiabilitiesForExport(f *excelize.File, sheet string, cfg config.Config) ([]EnrichedAssetLiability, error) {
	rows, err := f.GetRows(sheet)
	if err != nil {
		return nil, fmt.Errorf("sheet %q: %w", sheet, err)
	}
	if len(rows) == 0 {
		return nil, nil
	}

	idxMap := BuildHeaderIndex(rows[0])
	cols := cfg.AssetsLiabilitiesCols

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
	for rIdx := 1; rIdx < len(rows); rIdx++ {
		row := rows[rIdx]
		if IsEmptyRow(row) || isTotalRow(row) {
			continue
		}
		excelRow := rIdx + 1

		cat := strings.TrimSpace(GetCell(row, catCol))
		aType := strings.TrimSpace(GetCell(row, typeCol))
		desc := strings.TrimSpace(GetCell(row, descCol))
		amt, hasAmt, _ := readNumericCell(f, sheet, row, amtCol, excelRow)
		if cat == "" && aType == "" && desc == "" && !hasAmt {
			continue
		}

		enriched = append(enriched, EnrichedAssetLiability{
			Category:        normalizeALCategory(cat, aType),
			AssetType:       aType,
			Description:     desc,
			Address:         strings.TrimSpace(GetCell(row, addrCol)),
			City:            strings.TrimSpace(GetCell(row, cityCol)),
			StateCode:       strings.TrimSpace(GetCell(row, stateCol)),
			PinCode:         strings.TrimSpace(GetCell(row, pinCol)),
			CostOrAmountINR: amt,
			Notes:           strings.TrimSpace(GetCell(row, notesCol)),
		})
	}
	return enriched, nil
}

func readHousePropertyForExport(f *excelize.File, sheet string, cfg config.Config) ([]EnrichedHouseProperty, error) {
	rows, err := f.GetRows(sheet)
	if err != nil {
		return nil, fmt.Errorf("sheet %q: %w", sheet, err)
	}
	if len(rows) == 0 {
		return nil, nil
	}

	idxMap := BuildHeaderIndex(rows[0])
	cols := cfg.HousePropertyCols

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

	var enriched []EnrichedHouseProperty
	for rIdx := 1; rIdx < len(rows); rIdx++ {
		row := rows[rIdx]
		if IsEmptyRow(row) || isTotalRow(row) {
			continue
		}
		excelRow := rIdx + 1
		addr := strings.TrimSpace(GetCell(row, addrCol))
		city := strings.TrimSpace(GetCell(row, cityCol))
		rent, hasRent, _ := readNumericCell(f, sheet, row, rentCol, excelRow)
		int24b, hasInt, _ := readNumericCell(f, sheet, row, int24bCol, excelRow)
		if addr == "" && city == "" && !hasRent && !hasInt {
			continue
		}
		share, hasShare, _ := readNumericCell(f, sheet, row, shareCol, excelRow)
		if !hasShare || share <= 0 {
			share = 100
		}
		coShare, _, _ := readNumericCell(f, sheet, row, coShareCol, excelRow)
		unreal, _, _ := readNumericCell(f, sheet, row, unrealCol, excelRow)
		mTax, _, _ := readNumericCell(f, sheet, row, taxCol, excelRow)
		totLoan, _, _ := readNumericCell(f, sheet, row, loanTotCol, excelRow)
		outLoan, _, _ := readNumericCell(f, sheet, row, loanOutCol, excelRow)
		arrears, _, _ := readNumericCell(f, sheet, row, arrearsCol, excelRow)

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
		enriched = append(enriched, hp)
	}
	return enriched, nil
}

func readDeductionsVIAForExport(f *excelize.File, sheet string, cfg config.Config) ([]EnrichedDeductionVIA, error) {
	rows, err := f.GetRows(sheet)
	if err != nil {
		return nil, fmt.Errorf("sheet %q: %w", sheet, err)
	}
	if len(rows) == 0 {
		return nil, nil
	}

	idxMap := BuildHeaderIndex(rows[0])
	cols := cfg.DeductionsVIACols

	secCol := FindCol(idxMap, cols.Section)
	subCol := FindCol(idxMap, cols.SubCategory)
	descCol := FindCol(idxMap, cols.Description)
	idCol := FindCol(idxMap, cols.Identifier)
	claimedCol := FindCol(idxMap, cols.ClaimedINR)
	capCol := FindCol(idxMap, cols.EligibleCapINR)
	notesCol := FindCol(idxMap, cols.Notes)

	var enriched []EnrichedDeductionVIA
	for rIdx := 1; rIdx < len(rows); rIdx++ {
		row := rows[rIdx]
		if IsEmptyRow(row) || isTotalRow(row) {
			continue
		}
		excelRow := rIdx + 1
		sec := NormalizeChapVIASection(GetCell(row, secCol))
		sub := strings.TrimSpace(GetCell(row, subCol))
		claimed, hasClaimed, _ := readNumericCell(f, sheet, row, claimedCol, excelRow)
		if sec == "" && !hasClaimed {
			continue
		}
		capVal, hasCap, _ := readNumericCell(f, sheet, row, capCol, excelRow)
		if !hasCap || capVal == 0 {
			capVal = DefaultChapVIACap(sec, sub)
		}
		eligible := claimed
		if capVal > 0 {
			eligible = math.Min(claimed, capVal)
		}
		eligible = Round2(math.Max(0, eligible))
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
	}
	return enriched, nil
}

func readExemptIncomeForExport(f *excelize.File, sheet string, cfg config.Config) ([]EnrichedExemptIncome, error) {
	rows, err := f.GetRows(sheet)
	if err != nil {
		return nil, fmt.Errorf("sheet %q: %w", sheet, err)
	}
	if len(rows) == 0 {
		return nil, nil
	}

	idxMap := BuildHeaderIndex(rows[0])
	cols := cfg.ExemptIncomeCols

	catCol := FindCol(idxMap, cols.Category)
	descCol := FindCol(idxMap, cols.Description)
	grossCol := FindCol(idxMap, cols.GrossAmountINR)
	expCol := FindCol(idxMap, cols.ExpenditureINR)
	ccCol := FindCol(idxMap, cols.CountryCode)
	dtaaCol := FindCol(idxMap, cols.ArticleDTAA)
	notesCol := FindCol(idxMap, cols.Notes)

	var enriched []EnrichedExemptIncome
	for rIdx := 1; rIdx < len(rows); rIdx++ {
		row := rows[rIdx]
		if IsEmptyRow(row) || isTotalRow(row) {
			continue
		}
		excelRow := rIdx + 1
		cat := strings.TrimSpace(GetCell(row, catCol))
		desc := strings.TrimSpace(GetCell(row, descCol))
		gross, hasGross, _ := readNumericCell(f, sheet, row, grossCol, excelRow)
		exp, _, _ := readNumericCell(f, sheet, row, expCol, excelRow)
		if cat == "" && desc == "" && !hasGross {
			continue
		}
		enriched = append(enriched, EnrichedExemptIncome{
			Category:       DefaultStr(cat, "Other Exempt"),
			Description:    desc,
			GrossAmountINR: Round2(gross),
			ExpenditureINR: Round2(exp),
			NetAmountINR:   Round2(math.Max(0, gross-exp)),
			CountryCode:    strings.TrimSpace(GetCell(row, ccCol)),
			ArticleDTAA:    strings.TrimSpace(GetCell(row, dtaaCol)),
			Notes:          strings.TrimSpace(GetCell(row, notesCol)),
		})
	}
	return enriched, nil
}

func readCarryForwardLossesForExport(f *excelize.File, sheet string, cfg config.Config) ([]EnrichedCarryForwardLoss, error) {
	rows, err := f.GetRows(sheet)
	if err != nil {
		return nil, fmt.Errorf("sheet %q: %w", sheet, err)
	}
	if len(rows) == 0 {
		return nil, nil
	}

	idxMap := BuildHeaderIndex(rows[0])
	cols := cfg.CarryForwardLossCols

	ayCol := FindCol(idxMap, cols.AssessmentYear)
	dateCol := FindCol(idxMap, cols.DateOfFiling)
	hpCol := FindCol(idxMap, cols.HousePropertyLoss)
	stcgCol := FindCol(idxMap, cols.STCGLoss)
	ltcgCol := FindCol(idxMap, cols.LTCGLoss)
	raceCol := FindCol(idxMap, cols.RaceHorseLoss)
	notesCol := FindCol(idxMap, cols.Notes)

	var enriched []EnrichedCarryForwardLoss
	for rIdx := 1; rIdx < len(rows); rIdx++ {
		row := rows[rIdx]
		if IsEmptyRow(row) || isTotalRow(row) {
			continue
		}
		excelRow := rIdx + 1
		ay := strings.TrimSpace(GetCell(row, ayCol))
		hp, _, _ := readNumericCell(f, sheet, row, hpCol, excelRow)
		stcg, _, _ := readNumericCell(f, sheet, row, stcgCol, excelRow)
		ltcg, _, _ := readNumericCell(f, sheet, row, ltcgCol, excelRow)
		race, _, _ := readNumericCell(f, sheet, row, raceCol, excelRow)
		if ay == "" && hp == 0 && stcg == 0 && ltcg == 0 && race == 0 {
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
		enriched = append(enriched, EnrichedCarryForwardLoss{
			AssessmentYear:    ay,
			DateOfFiling:      dt,
			HasFilingDate:     hasDt,
			HousePropertyLoss: Round2(hp),
			STCGLoss:          Round2(stcg),
			LTCGLoss:          Round2(ltcg),
			RaceHorseLoss:     Round2(race),
			Notes:             strings.TrimSpace(GetCell(row, notesCol)),
		})
	}
	return enriched, nil
}

func readTaxPaymentsForExport(f *excelize.File, sheet string, cfg config.Config) ([]EnrichedTaxPayment, error) {
	rows, err := f.GetRows(sheet)
	if err != nil {
		return nil, fmt.Errorf("sheet %q: %w", sheet, err)
	}
	if len(rows) == 0 {
		return nil, nil
	}

	idxMap := BuildHeaderIndex(rows[0])
	cols := cfg.TaxPaymentsCols

	typeCol := FindCol(idxMap, cols.PaymentType)
	bsrCol := FindCol(idxMap, cols.BSRCode)
	dateCol := FindCol(idxMap, cols.DateOfDeposit)
	srlCol := FindCol(idxMap, cols.ChallanSerial)
	amtCol := FindCol(idxMap, cols.AmountINR)
	bankCol := FindCol(idxMap, cols.BankName)
	notesCol := FindCol(idxMap, cols.Notes)

	var enriched []EnrichedTaxPayment
	for rIdx := 1; rIdx < len(rows); rIdx++ {
		row := rows[rIdx]
		if IsEmptyRow(row) || isTotalRow(row) {
			continue
		}
		excelRow := rIdx + 1
		bsr := strings.TrimSpace(GetCell(row, bsrCol))
		srl := strings.TrimSpace(GetCell(row, srlCol))
		amt, hasAmt, _ := readNumericCell(f, sheet, row, amtCol, excelRow)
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
		enriched = append(enriched, EnrichedTaxPayment{
			PaymentType:   DefaultStr(strings.TrimSpace(GetCell(row, typeCol)), "Self-Assessment Tax"),
			BSRCode:       bsr,
			DateOfDeposit: dt,
			HasDate:       hasDt,
			ChallanSerial: srl,
			AmountINR:     Round2(amt),
			BankName:      strings.TrimSpace(GetCell(row, bankCol)),
			Notes:         strings.TrimSpace(GetCell(row, notesCol)),
		})
	}
	return enriched, nil
}
