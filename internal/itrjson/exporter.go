package itrjson

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/anandf/incometax-tool/internal/itrform"
	"github.com/anandf/incometax-tool/internal/sections"
)

// ExportOptions configures ITR-1/2/3/4 JSON generation.
type ExportOptions struct {
	OutputPath   string
	BaseJSONPath string
	Form         itrform.Form // Defaults to ITR-2 if empty/auto.
	AY           AssessmentYear
	CalendarYear int // 0 uses AY.CalendarYearForFA()
}

// ExportData bundles all enriched section data from a processed workbook.
type ExportData struct {
	Transactions          []sections.EnrichedTx
	Dividends             []sections.EnrichedDividend
	Holdings              []sections.EnrichedHolding
	Salaries              []sections.EnrichedSalary
	OtherSources          []sections.EnrichedOtherSource
	IndianCGs             []sections.EnrichedIndianCG
	PresumptiveBusinesses []sections.EnrichedPresumptive
	Businesses            []sections.EnrichedBusiness
}

// Export generates an ITR-1, ITR-2, ITR-3, or ITR-4 JSON file by patching BaseJSONPath
// (if supplied) or creating a standalone draft.
func Export(opts ExportOptions, data ExportData) error {
	if strings.TrimSpace(opts.OutputPath) == "" {
		return fmt.Errorf("output JSON path is required")
	}
	ay := opts.AY
	if ay.IsZero() {
		ay = CurrentAY(time.Now())
	}
	form := opts.Form
	if form == "" || form == itrform.Auto {
		form = itrform.ITR2
	}

	root := make(map[string]any)
	if strings.TrimSpace(opts.BaseJSONPath) != "" {
		raw, err := os.ReadFile(opts.BaseJSONPath)
		if err != nil {
			return fmt.Errorf("read base JSON %q: %w", opts.BaseJSONPath, err)
		}
		if err := json.Unmarshal(raw, &root); err != nil {
			return fmt.Errorf("parse base JSON %q: %w", opts.BaseJSONPath, err)
		}
	}

	itr := ensureMap(root, "ITR")
	itrKey := form.JSONKey()
	metaKey := form.FormMetaKey()

	// If patching a base JSON that contained a different form key, keep only the target form key.
	body := ensureMap(itr, itrKey)

	if _, ok := body["CreationInfo"]; !ok {
		body["CreationInfo"] = map[string]any{
			"SWVersionNo":      "incometax-tool-1.0",
			"SWCreatedBy":      "incometax-tool",
			"JSONCreatedBy":    "incometax-tool",
			"JSONCreationDate": time.Now().Format("2006-01-02"),
			"Digest":           "",
		}
	}

	formMeta := ensureMap(body, metaKey)
	formMeta["FormName"] = string(form)
	formMeta["Description"] = formDescription(form)
	formMeta["AssessmentYear"] = ay.CBDTCode()
	if _, ok := formMeta["SchemaVer"]; !ok {
		formMeta["SchemaVer"] = "Ver1.0"
	}
	if _, ok := formMeta["FormVer"]; !ok {
		formMeta["FormVer"] = "Ver1.0"
	}

	switch form {
	case itrform.ITR1:
		applyITR1(body, data)
	case itrform.ITR4:
		applyITR4(body, data)
	case itrform.ITR3:
		applyITR2Schedules(body, opts.CalendarYear, data)
		applyRegularBusinessBP(body, data.Businesses, data.PresumptiveBusinesses)
	default: // ITR-2
		applyITR2Schedules(body, opts.CalendarYear, data)
	}

	out, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal %s JSON: %w", form, err)
	}
	if err := os.WriteFile(opts.OutputPath, out, 0o644); err != nil {
		return fmt.Errorf("write %s JSON %q: %w", form, opts.OutputPath, err)
	}
	return nil
}

func formDescription(form itrform.Form) string {
	switch form {
	case itrform.ITR1:
		return "For Individuals being a Resident (other than not ordinarily resident) having total income up to Rs.50 lakh"
	case itrform.ITR3:
		return "For Individuals and HUFs having income from profits and gains of business or profession"
	case itrform.ITR4:
		return "For Individuals, HUFs and Firms (other than LLP) having presumptive income u/s 44AD, 44ADA, or 44AE"
	default:
		return "For Individuals and HUFs not having income from profits and gains of business or profession"
	}
}

func applyITR2Schedules(body map[string]any, filterCY int, data ExportData) {
	if len(data.Salaries) > 0 {
		applySalaries(body, data.Salaries)
	}
	if len(data.OtherSources) > 0 || len(data.Dividends) > 0 {
		applyOtherSources(body, data.OtherSources, data.Dividends)
	}
	if len(data.Holdings) > 0 {
		applyScheduleFA(body, data.Holdings, data.Transactions, data.Dividends, filterCY)
	}
	if len(data.Dividends) > 0 {
		applyScheduleFSIAndTR1(body, data.Dividends)
	}
	if len(data.IndianCGs) > 0 {
		applyIndianCG(body, data.IndianCGs)
	}
}

func applyITR1(body map[string]any, data ExportData) {
	var g171, g172, g173, sec10, stdDed, ent, pt, via, tdsSal float64
	tdsSalArr := make([]map[string]any, 0, len(data.Salaries))
	for _, s := range data.Salaries {
		g171 += s.Gross17_1
		g172 += s.Perquisites17_2
		g173 += s.Profits17_3
		sec10 += s.ExemptionsSec10
		stdDed += s.StdDed16ia
		ent += s.EntAllow16ii
		pt += s.ProfTax16iii
		via += s.ChapterVIA
		tdsSal += s.TDSDeducted
		if s.TDSDeducted > 0 || s.EmployerTAN != "" {
			tdsSalArr = append(tdsSalArr, map[string]any{
				"EmployerOrDeductorOrCollectDetl": map[string]any{
					"TAN":                               s.EmployerTAN,
					"EmployerOrDeductorOrCollecterName": s.EmployerName,
				},
				"IncChrgSal":  r0(s.ChargeableSalary),
				"TotalTDSSal": r0(s.TDSDeducted),
			})
		}
	}
	grossSal := r0(g171 + g172 + g173)
	netSal := grossSal - r0(sec10)
	if netSal < 0 {
		netSal = 0
	}
	totS16 := r0(stdDed + ent + pt)
	chgSal := netSal - totS16
	if chgSal < 0 {
		chgSal = 0
	}

	var incOS float64
	var tdsOthArr []map[string]any
	var totTDSOth int64
	for _, o := range data.OtherSources {
		incOS += o.GrossINR
		if o.TDSDepositedINR > 0 || o.TDSDeductedINR > 0 {
			tv := o.TDSDepositedINR
			if tv == 0 {
				tv = o.TDSDeductedINR
			}
			rtv := r0(tv)
			tdsOthArr = append(tdsOthArr, map[string]any{
				"EmployerOrDeductorOrCollectDetl": map[string]any{
					"TAN":                               o.PayerTAN,
					"EmployerOrDeductorOrCollecterName": o.PayerName,
				},
				"TDSDeductedSec":       o.SectionCode,
				"AmtForTaxDeduct":      r0(o.GrossINR),
				"TotalTDSOnOthThanSal": rtv,
			})
			totTDSOth += rtv
		}
	}
	ros := r0(incOS)
	grossTotInc := chgSal + ros
	totDed := r0(via)
	totInc := grossTotInc - totDed
	if totInc < 0 {
		totInc = 0
	}

	body["IncomeDeductions"] = map[string]any{
		"GrossSalary":            grossSal,
		"Salary":                 r0(g171),
		"PerquisitesValue":       r0(g172),
		"ProfitsInSalary":        r0(g173),
		"AllowancesExemptUs10":   r0(sec10),
		"NetSalary":              netSal,
		"DeductionUs16ia":        r0(stdDed),
		"EntertainmentAlw16ii":   r0(ent),
		"ProfessionalTaxUs16iii": r0(pt),
		"IncomeFromSal":          chgSal,
		"IncomeOthSrc":           ros,
		"GrossTotIncome":         grossTotInc,
		"TotalChapVIADeductions": totDed,
		"TotalIncome":            totInc,
	}
	if len(tdsSalArr) > 0 {
		body["TDSonSalaries"] = map[string]any{
			"TDSonSalary":        tdsSalArr,
			"TotalTDSonSalaries": r0(tdsSal),
		}
	}
	if len(tdsOthArr) > 0 {
		body["TDSonOthThanSals"] = map[string]any{
			"TDSonOthThanSal":       tdsOthArr,
			"TotalTDSonOthThanSals": totTDSOth,
		}
	}
	// AY 2025-26+: optional LTCG u/s 112A block (≤ ₹1.25L).
	var ltcg112a float64
	var sale112a float64
	var cost112a float64
	for _, c := range data.IndianCGs {
		if c.TaxCategory == "LTCG 112A" {
			ltcg112a += c.GainINR
			sale112a += c.SellValueINR
			cost112a += c.EffectiveCostINR + c.ExpensesINR
		}
	}
	if ltcg112a != 0 {
		body["LTCG112A"] = map[string]any{
			"TotSaleCnsdrn":   r0(sale112a),
			"TotCstAcqstn":    r0(cost112a),
			"LongCapGain112A": r0(ltcg112a),
		}
	}
}

func applyITR4(body map[string]any, data ExportData) {
	// Populate IncomeDeductions using the same Salary/OS/VI-A helper as ITR-1.
	applyITR1(body, data)

	var p44AD, p44ADA, p44AE float64
	var t44AD, t44ADA float64
	var d44AD, c44AD float64
	for _, pb := range data.PresumptiveBusinesses {
		switch strings.ToUpper(pb.Section) {
		case "44AD":
			p44AD += pb.DeclaredIncome
			t44AD += pb.TotalTurnover
			d44AD += pb.DigitalReceipts
			c44AD += pb.CashReceipts
		case "44ADA":
			p44ADA += pb.DeclaredIncome
			t44ADA += pb.TotalTurnover
		case "44AE":
			p44AE += pb.DeclaredIncome
		default:
			p44AD += pb.DeclaredIncome
			t44AD += pb.TotalTurnover
			d44AD += pb.DigitalReceipts
			c44AD += pb.CashReceipts
		}
	}
	totPresumptive := r0(p44AD) + r0(p44ADA) + r0(p44AE)
	body["ScheduleBP"] = map[string]any{
		"PersumptiveInc44AD": map[string]any{
			"GrsTrnOverBank":      r0(d44AD),
			"GrsTrnOverAnyOthMode": r0(c44AD),
			"TotGrsTrnOver":       r0(t44AD),
			"TotPersumptiveInc44AD": r0(p44AD),
		},
		"PersumptiveInc44ADA": map[string]any{
			"GrsReceipt":            r0(t44ADA),
			"TotPersumptiveInc44ADA": r0(p44ADA),
		},
		"PersumptiveInc44AE": map[string]any{
			"TotPersumptiveInc44AE": r0(p44AE),
		},
		"IncomeFromBusinessProf": totPresumptive,
	}

	// Fold presumptive business income into GrossTotIncome and TotalIncome.
	if inc, ok := body["IncomeDeductions"].(map[string]any); ok {
		inc["IncomeFromBusinessProf"] = totPresumptive
		gti := inc["IncomeFromSal"].(int64) + inc["IncomeOthSrc"].(int64) + totPresumptive
		inc["GrossTotIncome"] = gti
		ti := gti - inc["TotalChapVIADeductions"].(int64)
		if ti < 0 {
			ti = 0
		}
		inc["TotalIncome"] = ti
	}
}

func applyRegularBusinessBP(body map[string]any, businesses []sections.EnrichedBusiness, presumptives []sections.EnrichedPresumptive) {
	if len(businesses) == 0 && len(presumptives) == 0 {
		return
	}
	var totTurn, totExp, totProfit float64
	details := make([]map[string]any, 0, len(businesses)+len(presumptives))
	for _, b := range businesses {
		details = append(details, map[string]any{
			"BusinessName":    b.BusinessName,
			"NatureOfBusiness": b.NatureOfBusiness,
			"GrossReceipts":   r0(b.GrossReceipts),
			"TotalExpenses":   r0(b.TotalExpenses),
			"NetProfit":       r0(b.NetProfit),
		})
		totTurn += b.GrossReceipts
		totExp += b.TotalExpenses
		totProfit += b.NetProfit
	}
	for _, p := range presumptives {
		details = append(details, map[string]any{
			"BusinessName":    p.BusinessName,
			"NatureOfBusiness": p.NatureOfBusiness,
			"Section":         p.Section,
			"GrossReceipts":   r0(p.TotalTurnover),
			"TotalExpenses":   0,
			"NetProfit":       r0(p.DeclaredIncome),
		})
		totTurn += p.TotalTurnover
		totProfit += p.DeclaredIncome
	}
	body["ScheduleBP"] = map[string]any{
		"BusinessDetails": details,
		"TotalTurnover":   r0(totTurn),
		"TotalExpenses":   r0(totExp),
		"NetProfitFromBP": r0(totProfit),
	}
}

func applySalaries(itr2 map[string]any, salaries []sections.EnrichedSalary) {
	salArr := make([]map[string]any, 0, len(salaries))
	tdsArr := make([]map[string]any, 0, len(salaries))
	var totGross, totSec10, totStd, totEnt, totPT, totChargeable, totVIA, totTDS int64

	for _, s := range salaries {
		g171 := r0(s.Gross17_1)
		g172 := r0(s.Perquisites17_2)
		g173 := r0(s.Profits17_3)
		gross := g171 + g172 + g173
		salArr = append(salArr, map[string]any{
			"NameOfEmployer": s.EmployerName,
			"TANofEmployer":  s.EmployerTAN,
			"Salarys": map[string]any{
				"GrossSalary":           gross,
				"Salary":                g171,
				"ValueOfPerquisites":    g172,
				"ProfitsinLieuOfSalary": g173,
			},
			"TotalGrossSalary": gross,
		})
		if s.TDSDeducted > 0 || s.EmployerTAN != "" {
			tdsAmt := r0(s.TDSDeducted)
			tdsArr = append(tdsArr, map[string]any{
				"EmployerOrDeductorOrCollectDetl": map[string]any{
					"TAN":                               s.EmployerTAN,
					"EmployerOrDeductorOrCollecterName": s.EmployerName,
				},
				"IncChrgSal":  r0(s.ChargeableSalary),
				"TotalTDSSal": tdsAmt,
			})
			totTDS += tdsAmt
		}
		totGross += gross
		totSec10 += r0(s.ExemptionsSec10)
		totStd += r0(s.StdDed16ia)
		totEnt += r0(s.EntAllow16ii)
		totPT += r0(s.ProfTax16iii)
		totChargeable += r0(s.ChargeableSalary)
		totVIA += r0(s.ChapterVIA)
	}

	netAfter10 := totGross - totSec10
	if netAfter10 < 0 {
		netAfter10 = 0
	}
	itr2["ScheduleS"] = map[string]any{
		"Salaries":         salArr,
		"TotalGrossSalary": totGross,
		"AllwncExemptUs10": map[string]any{
			"TotalAllwncExemptUs10": totSec10,
		},
		"NetSalary":               netAfter10,
		"DeductionUs16ia":         totStd,
		"EntertainmentAlw16ii":    totEnt,
		"ProfessionalTaxUs16iii":  totPT,
		"TotIncUnderHeadSalaries": totChargeable,
	}

	itr2["TDSonSalaries"] = map[string]any{
		"TDSonSalary":        tdsArr,
		"TotalTDSonSalaries": totTDS,
	}

	if totVIA > 0 {
		via := ensureMap(itr2, "UsrDeductUndChapVIA")
		via["TotalChapVIADeductions"] = totVIA
	}
}

func applyOtherSources(itr2 map[string]any, others []sections.EnrichedOtherSource, foreignDivs []sections.EnrichedDividend) {
	var savingsINR, fdINR, otherDivINR, otherIncINR float64
	var tdsOthArr []map[string]any
	var totTDSOth int64

	for _, o := range others {
		cat := strings.ToLower(o.Category)
		switch {
		case strings.Contains(cat, "saving"):
			savingsINR += o.GrossINR
		case strings.Contains(cat, "term deposit") || strings.Contains(cat, "fd"):
			fdINR += o.GrossINR
		case strings.Contains(cat, "dividend"):
			otherDivINR += o.GrossINR
		default:
			otherIncINR += o.GrossINR
		}
		if o.TDSDepositedINR > 0 || o.TDSDeductedINR > 0 {
			tdsVal := o.TDSDepositedINR
			if tdsVal == 0 {
				tdsVal = o.TDSDeductedINR
			}
			tdsRounded := r0(tdsVal)
			tdsOthArr = append(tdsOthArr, map[string]any{
				"EmployerOrDeductorOrCollectDetl": map[string]any{
					"TAN":                               o.PayerTAN,
					"EmployerOrDeductorOrCollecterName": o.PayerName,
				},
				"TDSDeductedSec":       o.SectionCode,
				"AmtForTaxDeduct":      r0(o.GrossINR),
				"TotalTDSOnOthThanSal": tdsRounded,
			})
			totTDSOth += tdsRounded
		}
	}

	var b1, b2, b3, b4, b5 float64
	var foreignDivTotal float64
	for _, d := range foreignDivs {
		foreignDivTotal += d.GrossINR
		switch d.BucketOrder {
		case 1:
			b1 += d.GrossINR
		case 2:
			b2 += d.GrossINR
		case 3:
			b3 += d.GrossINR
		case 4:
			b4 += d.GrossINR
		default:
			b5 += d.GrossINR
		}
	}
	for _, o := range others {
		if !strings.Contains(strings.ToLower(o.Category), "dividend") {
			continue
		}
		if o.HasDate {
			ord, _ := sections.AdvanceTaxPeriod(o.Date)
			switch ord {
			case 1:
				b1 += o.GrossINR
			case 2:
				b2 += o.GrossINR
			case 3:
				b3 += o.GrossINR
			case 4:
				b4 += o.GrossINR
			default:
				b5 += o.GrossINR
			}
		} else {
			b5 += o.GrossINR
		}
	}

	divGross := r0(otherDivINR + foreignDivTotal)
	rb1, rb2, rb3, rb4, rb5 := r0(b1), r0(b2), r0(b3), r0(b4), r0(b5)
	if diff := divGross - (rb1 + rb2 + rb3 + rb4 + rb5); diff != 0 {
		switch {
		case rb5 > 0 || (rb1 == 0 && rb2 == 0 && rb3 == 0 && rb4 == 0):
			rb5 += diff
		case rb4 > 0:
			rb4 += diff
		case rb3 > 0:
			rb3 += diff
		case rb2 > 0:
			rb2 += diff
		default:
			rb1 += diff
		}
	}

	rsav := r0(savingsINR)
	rfd := r0(fdINR)
	roth := r0(otherIncINR)
	schedOS := ensureMap(itr2, "ScheduleOS")
	incMap := ensureMap(schedOS, "IncOthThanOwnRaceHorse")
	incMap["IntrstFrmSavngBank"] = rsav
	incMap["IntrstFrmTermDeposit"] = rfd
	incMap["DividendGross"] = divGross
	incMap["OthersGross"] = roth
	incMap["DividendIncDt"] = map[string]any{
		"UpTo15Of6":  rb1,
		"UpTo15Of9":  rb2,
		"UpTo15Of12": rb3,
		"UpTo15Of3":  rb4,
		"UpTo31Of3":  rb5,
	}
	schedOS["TotOthSrcNoRaceHorse"] = rsav + rfd + divGross + roth

	if len(tdsOthArr) > 0 {
		itr2["TDSonOthThanSals"] = map[string]any{
			"TDSonOthThanSal":       tdsOthArr,
			"TotalTDSonOthThanSals": totTDSOth,
		}
	}
}

func applyScheduleFA(itr2 map[string]any, holds []sections.EnrichedHolding, txs []sections.EnrichedTx, divs []sections.EnrichedDividend, filterCY int) {
	divBySym := make(map[string]float64)
	for _, d := range divs {
		if filterCY > 0 && d.Date.Year() != filterCY {
			continue
		}
		divBySym[strings.ToUpper(d.Symbol)] += d.GrossINR
	}
	saleBySym := make(map[string]float64)
	for _, t := range txs {
		if filterCY > 0 && t.Date.Year() != filterCY {
			continue
		}
		if strings.Contains(t.Type, "SELL") {
			saleBySym[strings.ToUpper(t.Symbol)] += t.GrossINR
		}
	}

	details := make([]map[string]any, 0, len(holds))
	for _, h := range holds {
		symKey := strings.ToUpper(h.Symbol)
		grossDiv := divBySym[symKey]
		if h.HasGrossDividends && h.DivRate > 0 {
			grossDiv = h.GrossDividendsUSD * h.DivRate
		}
		grossSale := saleBySym[symKey]
		if h.HasGrossSales && h.SaleRate > 0 {
			grossSale = h.GrossSaleProceedsUSD * h.SaleRate
		}
		acqDate := ""
		if h.HasAcqDate {
			acqDate = h.AcqDate.Format("2006-01-02")
		}
		details = append(details, map[string]any{
			"CountryNameExcludingIndia": CBDTCountryCode(h.Country),
			"CountryName":               h.Country,
			"NameOfEntity":              h.EntityName,
			"AddressOfEntity":           h.EntityAddress,
			"NatureOfEntity":            defaultStr(h.NatureOfInterest, "Direct (Equity Shares)"),
			"InterestAcqDate":           acqDate,
			"InitialValOfInvstmnt":      r0(h.InitialINR),
			"PeakBalanceDuringPeriod":   r0(h.PeakINR),
			"ClosingBalance":            r0(h.ClosingINR),
			"TotGrossAmtPaidCredited":   r0(grossDiv),
			"TotGrossProceeds":          r0(grossSale),
		})
	}

	schedFA := ensureMap(itr2, "ScheduleFA")
	schedFA["DetailsOfEquityAndDebtInterest"] = details
}

func applyScheduleFSIAndTR1(itr2 map[string]any, divs []sections.EnrichedDividend) {
	type cAgg struct {
		country string
		code    string
		income  float64
		taxPaid float64
	}
	byCountry := make(map[string]*cAgg)
	for _, d := range divs {
		code := CBDTCountryCode(d.Country)
		a := byCountry[code]
		if a == nil {
			a = &cAgg{country: d.Country, code: code}
			byCountry[code] = a
		}
		a.income += d.GrossINR
		a.taxPaid += d.TaxWithheldINR
	}

	codes := make([]string, 0, len(byCountry))
	for c := range byCountry {
		codes = append(codes, c)
	}
	sort.Strings(codes)

	fsiRows := make([]map[string]any, 0, len(codes))
	tr1Rows := make([]map[string]any, 0, len(codes))
	var totRelief int64

	for _, code := range codes {
		a := byCountry[code]
		inc := r0(a.income)
		tax := r0(a.taxPaid)
		relief := tax
		totRelief += relief
		fsiRows = append(fsiRows, map[string]any{
			"CountryCode":           a.code,
			"CountryName":           a.country,
			"IncHead":               "OS",
			"IncFrmOutsideIndia":    inc,
			"TaxPaidOutsideIndia":   tax,
			"TaxReliefOutsideIndia": relief,
			"ArticleDTAA":           "Article 10(2)",
		})
		tr1Rows = append(tr1Rows, map[string]any{
			"CountryCode":           a.code,
			"CountryName":           a.country,
			"TotalTaxPaidOutIndia":  tax,
			"TotalTaxReliefClaimed": relief,
		})
	}

	itr2["ScheduleFSI"] = map[string]any{
		"ScheduleFSIDtls":     fsiRows,
		"TotalTaxReliefClaim": totRelief,
	}
	itr2["ScheduleTR1"] = map[string]any{
		"ScheduleTR":     tr1Rows,
		"TotalTaxRelief": totRelief,
	}
}

func applyIndianCG(itr2 map[string]any, cgs []sections.EnrichedIndianCG) {
	var stcg111APre, stcg111APost, stcgSlab float64
	var ltcg112APre, ltcg112APost, ltcgOther float64
	var list112A []map[string]any

	for _, c := range cgs {
		pre := c.BudgetPeriod == "Before 23-Jul-2024"
		switch c.TaxCategory {
		case "STCG 111A":
			if pre {
				stcg111APre += c.GainINR
			} else {
				stcg111APost += c.GainINR
			}
		case "LTCG 112A":
			if pre {
				ltcg112APre += c.GainINR
			} else {
				ltcg112APost += c.GainINR
			}
			list112A = append(list112A, map[string]any{
				"ISINCode":           c.ISIN,
				"NameOfShare":        c.SymbolOrScheme,
				"NoOfShares":         c.Quantity,
				"FullValueConsd":     r0(c.SellValueINR),
				"CostAcqWithoutIndx": r0(c.BuyValueINR),
				"FMVAsOn31Jan2018":   r0(c.FMV31Jan2018INR),
				"TotalDeductions":    r0(c.EffectiveCostINR + c.ExpensesINR),
				"Balance":            r0(c.GainINR),
				"Budget2024Period":   c.BudgetPeriod,
			})
		case "LTCG Other":
			ltcgOther += c.GainINR
		default:
			stcgSlab += c.GainINR
		}
	}

	totSTCG := r0(stcg111APre) + r0(stcg111APost) + r0(stcgSlab)
	totLTCG := r0(ltcg112APre) + r0(ltcg112APost) + r0(ltcgOther)

	itr2["ScheduleCGFor23"] = map[string]any{
		"ShortTermCapGainFor23": map[string]any{
			"EquityMFonSTT111APre23Jul":  r0(stcg111APre),
			"EquityMFonSTT111APost23Jul": r0(stcg111APost),
			"ShortTermCapGainSlab":       r0(stcgSlab),
			"TotalSTCG":                  totSTCG,
		},
		"LongTermCapGain23": map[string]any{
			"SaleOfEquity112APre23Jul":  r0(ltcg112APre),
			"SaleOfEquity112APost23Jul": r0(ltcg112APost),
			"LongTermCapGainOther":      r0(ltcgOther),
			"TotalLTCG":                 totLTCG,
		},
	}

	if len(list112A) > 0 {
		itr2["Schedule112A"] = map[string]any{
			"Schedule112ADtls": list112A,
			"TotalSaleValue":   sumField(list112A, "FullValueConsd"),
			"TotalBalance":     sumField(list112A, "Balance"),
		}
	}
}

// CBDTCountryCode maps common country names to Income Tax e-Filing portal numeric country codes.
func CBDTCountryCode(country string) string {
	switch strings.ToLower(strings.TrimSpace(country)) {
	case "united states", "united states of america", "usa", "us":
		return "2"
	case "united kingdom", "uk", "great britain":
		return "44"
	case "singapore":
		return "65"
	case "ireland":
		return "353"
	case "germany":
		return "49"
	case "canada":
		return "1"
	case "australia":
		return "61"
	case "japan":
		return "81"
	case "switzerland":
		return "41"
	case "netherlands":
		return "31"
	case "france":
		return "33"
	case "hong kong":
		return "852"
	default:
		return "99"
	}
}

func r0(v float64) int64 {
	return int64(math.Round(v))
}

func ensureMap(parent map[string]any, key string) map[string]any {
	if existing, ok := parent[key].(map[string]any); ok {
		return existing
	}
	m := make(map[string]any)
	parent[key] = m
	return m
}

func defaultStr(s, fallback string) string {
	if strings.TrimSpace(s) == "" {
		return fallback
	}
	return s
}

func sumField(rows []map[string]any, field string) int64 {
	var total int64
	for _, r := range rows {
		if v, ok := r[field].(int64); ok {
			total += v
		}
	}
	return total
}
