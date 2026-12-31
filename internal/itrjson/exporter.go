package itrjson

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"regexp"
	"sort"
	"strconv"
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
	HouseProperties       []sections.EnrichedHouseProperty
	OtherSources          []sections.EnrichedOtherSource
	IndianCGs             []sections.EnrichedIndianCG
	OtherAssetCGs         []sections.EnrichedOtherAssetCG
	VDAs                  []sections.EnrichedVDA
	DeductionsVIA         []sections.EnrichedDeductionVIA
	ExemptIncomes         []sections.EnrichedExemptIncome
	AssetsLiabilities     []sections.EnrichedAssetLiability
	CarryForwardLosses    []sections.EnrichedCarryForwardLoss
	TaxPayments           []sections.EnrichedTaxPayment
	PresumptiveBusinesses []sections.EnrichedPresumptive
	Businesses            []sections.EnrichedBusiness
}

var (
	re12Digits   = regexp.MustCompile(`^[0-9]{12}$`)
	re6PinDigits = regexp.MustCompile(`^[1-9][0-9]{5}$`)
	re7BSR       = regexp.MustCompile(`^[0-9]{3}[0-9A-Z]{4}$`)
)

// Export generates an ITR-1, ITR-2, ITR-3, or ITR-4 JSON file by patching BaseJSONPath
// (if supplied) or creating a standalone draft aligned to official CBDT JSON Schemas.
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
	var prefillBanks []map[string]any
	var prefillChallans []sections.EnrichedTaxPayment

	if strings.TrimSpace(opts.BaseJSONPath) != "" {
		raw, err := os.ReadFile(opts.BaseJSONPath)
		if err != nil {
			return fmt.Errorf("read base JSON %q: %w", opts.BaseJSONPath, err)
		}
		var base map[string]any
		if err := json.Unmarshal(raw, &base); err != nil {
			return fmt.Errorf("parse base JSON %q: %w", opts.BaseJSONPath, err)
		}
		if _, hasITR := base["ITR"]; hasITR {
			root = base
		} else if isRawPortalPrefillBase(base) {
			root, prefillBanks, prefillChallans = buildRootFromRawPortalPrefill(base, form, ay)
		} else {
			root = base
		}
	}

	itr := ensureMap(root, "ITR")
	itrKey := form.JSONKey()
	metaKey := form.FormMetaKey()
	body := ensureMap(itr, itrKey)

	if _, ok := body["CreationInfo"]; !ok {
		body["CreationInfo"] = map[string]any{
			"SWVersionNo":      "R1",
			"SWCreatedBy":      "SW90002627",
			"JSONCreatedBy":    "SW90002627",
			"JSONCreationDate": time.Now().Format("2006-01-02"),
			"IntermediaryCity": "Delhi",
			"Digest":           "-",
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

	// Merge challans from prefill if user's Excel Tax Payments tab was empty.
	if len(data.TaxPayments) == 0 && len(prefillChallans) > 0 {
		data.TaxPayments = prefillChallans
	}

	switch form {
	case itrform.ITR1:
		applyITR1(body, data)
	case itrform.ITR4:
		applyITR4(body, data)
	case itrform.ITR3:
		applyITR2Schedules(body, ay, opts.CalendarYear, data, prefillBanks)
		applyRegularBusinessBP(body, data.Businesses, data.PresumptiveBusinesses)
	default: // ITR-2
		applyITR2Schedules(body, ay, opts.CalendarYear, data, prefillBanks)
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

type itr2Totals struct {
	salaryIncome    int64
	hpIncome        int64
	stcg20          int64
	stcgSlab        int64
	ltcg12_5        int64
	vdaIncome       int64
	osNormal        int64
	viaDeduction    int64
	ftcRelief90     int64
	ftcRelief91     int64
	tdsSal          int64
	tdsOth          int64
	advanceTax      int64
	selfAssessTax   int64
	hasForeignAsset bool
}

func applyITR2Schedules(body map[string]any, ay AssessmentYear, filterCY int, data ExportData, prefillBanks []map[string]any) {
	var tot itr2Totals

	if len(data.Salaries) > 0 {
		tot.salaryIncome, tot.tdsSal = applySalaries(body, data.Salaries)
	}
	if len(data.HouseProperties) > 0 {
		tot.hpIncome = applyScheduleHP(body, data.HouseProperties)
	}
	if len(data.OtherSources) > 0 || len(data.Dividends) > 0 {
		tot.osNormal, tot.tdsOth = applyOtherSources(body, data.OtherSources, data.Dividends)
	}
	if len(data.Holdings) > 0 {
		applyScheduleFA(body, data.Holdings, data.Transactions, data.Dividends, filterCY)
		tot.hasForeignAsset = true
	}
	if len(data.Dividends) > 0 {
		tot.ftcRelief90, tot.ftcRelief91 = applyScheduleFSIAndTR1(body, data.Dividends)
	}
	if len(data.IndianCGs) > 0 || len(data.OtherAssetCGs) > 0 || len(data.VDAs) > 0 {
		tot.stcg20, tot.stcgSlab, tot.ltcg12_5, tot.vdaIncome = applyCapitalGainsAndVDA(body, data.IndianCGs, data.OtherAssetCGs, data.VDAs)
	}
	if len(data.VDAs) > 0 {
		applyScheduleVDA(body, data.VDAs)
	}
	if len(data.DeductionsVIA) > 0 || salaryChapVIATotal(data.Salaries) > 0 {
		tot.viaDeduction = applyScheduleVIA(body, data.DeductionsVIA, data.Salaries)
	}
	if len(data.ExemptIncomes) > 0 {
		applyScheduleEI(body, data.ExemptIncomes)
	}
	if len(data.AssetsLiabilities) > 0 {
		applyScheduleAL(body, data.AssetsLiabilities)
	}
	if len(data.CarryForwardLosses) > 0 {
		applyScheduleCFL(body, data.CarryForwardLosses, ay)
	}
	if len(data.TaxPayments) > 0 {
		tot.advanceTax, tot.selfAssessTax = applyScheduleIT(body, data.TaxPayments, ay)
	}

	// Required top-level schedules per CBDT ITR-2 AY 2026-27 schema:
	// ScheduleCYLA, ScheduleBFLA, PartB-TI, PartB_TTI.
	applyCYLAAndBFLAAndPartB(body, tot, prefillBanks)
}

func salaryChapVIATotal(salaries []sections.EnrichedSalary) int64 {
	var sum int64
	for _, s := range salaries {
		sum += r0(s.ChapterVIA)
	}
	return sum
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
	var ltcg112a, sale112a, cost112a float64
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
			"GrsTrnOverBank":        r0(d44AD),
			"GrsTrnOverAnyOthMode":  r0(c44AD),
			"TotGrsTrnOver":         r0(t44AD),
			"TotPersumptiveInc44AD": r0(p44AD),
		},
		"PersumptiveInc44ADA": map[string]any{
			"GrsReceipt":             r0(t44ADA),
			"TotPersumptiveInc44ADA": r0(p44ADA),
		},
		"PersumptiveInc44AE": map[string]any{
			"TotPersumptiveInc44AE": r0(p44AE),
		},
		"IncomeFromBusinessProf": totPresumptive,
	}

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
			"BusinessName":     b.BusinessName,
			"NatureOfBusiness": b.NatureOfBusiness,
			"GrossReceipts":    r0(b.GrossReceipts),
			"TotalExpenses":    r0(b.TotalExpenses),
			"NetProfit":        r0(b.NetProfit),
		})
		totTurn += b.GrossReceipts
		totExp += b.TotalExpenses
		totProfit += b.NetProfit
	}
	for _, p := range presumptives {
		details = append(details, map[string]any{
			"BusinessName":     p.BusinessName,
			"NatureOfBusiness": p.NatureOfBusiness,
			"Section":          p.Section,
			"GrossReceipts":    r0(p.TotalTurnover),
			"TotalExpenses":    0,
			"NetProfit":        r0(p.DeclaredIncome),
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

func applySalaries(itr2 map[string]any, salaries []sections.EnrichedSalary) (int64, int64) {
	salArr := make([]map[string]any, 0, len(salaries))
	tdsArr := make([]map[string]any, 0, len(salaries))
	var totGross, totSec10, totStd, totEnt, totPT, totChargeable, totTDS int64

	for _, s := range salaries {
		g171 := r0(s.Gross17_1)
		g172 := r0(s.Perquisites17_2)
		g173 := r0(s.Profits17_3)
		gross := g171 + g172 + g173
		addrDetail := map[string]any{
			"AddrDetail":           defaultStr(s.EmployerAddress, "India"),
			"CityOrTownOrDistrict": defaultStr(s.EmployerCity, "Bengaluru"),
			"StateCode":            normalizeStateCode(s.EmployerStateCode),
		}
		if pin, ok := parseValidPin(s.EmployerPinCode); ok {
			addrDetail["PinCode"] = pin
		}

		salEntry := map[string]any{
			"NameOfEmployer":     defaultStr(s.EmployerName, "Employer"),
			"NatureOfEmployment": normalizeNatureOfEmployment(s.NatureOfEmployment),
			"AddressDetail":      addrDetail,
			"Salarys": map[string]any{
				"GrossSalary":            gross,
				"Salary":                 g171,
				"ValueOfPerquisites":     g172,
				"ProfitsinLieuOfSalary":  g173,
				"IncomeNotified89A":      int64(0),
				"IncomeNotifiedOther89A": int64(0),
			},
		}
		if tan := strings.ToUpper(strings.TrimSpace(s.EmployerTAN)); reTAN.MatchString(tan) {
			salEntry["TANofEmployer"] = tan
		}
		salArr = append(salArr, salEntry)

		if s.TDSDeducted > 0 && reTAN.MatchString(strings.ToUpper(strings.TrimSpace(s.EmployerTAN))) {
			tdsAmt := r0(s.TDSDeducted)
			tdsArr = append(tdsArr, map[string]any{
				"EmployerOrDeductorOrCollectDetl": map[string]any{
					"TAN":                               strings.ToUpper(strings.TrimSpace(s.EmployerTAN)),
					"EmployerOrDeductorOrCollecterName": defaultStr(s.EmployerName, "Employer"),
				},
				"IncChrgSal":  maxInt64(0, r0(s.ChargeableSalary)),
				"TotalTDSSal": maxInt64(0, tdsAmt),
			})
			totTDS += tdsAmt
		}
		totGross += gross
		totSec10 += r0(s.ExemptionsSec10)
		totStd += r0(s.StdDed16ia)
		totEnt += r0(s.EntAllow16ii)
		totPT += r0(s.ProfTax16iii)
		totChargeable += r0(s.ChargeableSalary)
	}

	if totStd > 75000 {
		totStd = 75000
	}
	if totEnt > 5000 {
		totEnt = 5000
	}
	if totPT > 5000 {
		totPT = 5000
	}
	netAfter10 := maxInt64(0, totGross-totSec10)
	ded16 := totStd + totEnt + totPT
	totIncSal := maxInt64(0, netAfter10-ded16)
	if totChargeable < 0 {
		totChargeable = 0
	}

	itr2["ScheduleS"] = map[string]any{
		"Salaries":                 salArr,
		"TotalGrossSalary":         totGross,
		"AllwncExtentExemptUs10":   totSec10,
		"NetSalary":                netAfter10,
		"DeductionUS16":            ded16,
		"DeductionUnderSection16ia": totStd,
		"EntertainmntalwncUs16ii":  totEnt,
		"ProfessionalTaxUs16iii":   totPT,
		"TotIncUnderHeadSalaries":  totIncSal,
	}

	if len(tdsArr) > 0 {
		itr2["ScheduleTDS1"] = map[string]any{
			"TDSonSalary":        tdsArr,
			"TotalTDSonSalaries": totTDS,
		}
	}
	return totIncSal, totTDS
}

func applyScheduleHP(itr2 map[string]any, hps []sections.EnrichedHouseProperty) int64 {
	details := make([]map[string]any, 0, len(hps))
	var totalHP int64

	for i, hp := range hps {
		addr := map[string]any{
			"AddrDetail":           defaultStr(hp.Address, "Property Address"),
			"CityOrTownOrDistrict": defaultStr(hp.City, "Bengaluru"),
			"StateCode":            normalizeStateCode(hp.StateCode),
			"CountryCode":          defaultStr(hp.CountryCode, "91"),
		}
		if pin, ok := parseValidPin(hp.PinCode); ok {
			addr["PinCode"] = pin
		}

		rent := map[string]any{
			"AnnualLetableValue":        maxInt64(0, r0(hp.GrossRentINR)),
			"RentNotRealized":           maxInt64(0, r0(hp.UnrealizedRentINR)),
			"LocalTaxes":                maxInt64(0, r0(hp.MunicipalTaxINR)),
			"TotalUnrealizedAndTax":     maxInt64(0, r0(hp.TotalUnrealTaxINR)),
			"BalanceALV":                maxInt64(0, r0(hp.BalanceALVINR)),
			"AnnualOfPropOwned":         maxInt64(0, r0(hp.AnnualPropOwnedINR)),
			"ThirtyPercentOfBalance":    maxInt64(0, r0(hp.StdDed30PctINR)),
			"IntOnBorwCap":              maxInt64(0, r0(hp.Interest24bINR)),
			"TotalDeduct":               maxInt64(0, r0(hp.TotalDeductionsINR)),
			"ArrearsUnrealizedRentRcvd": maxInt64(0, r0(hp.ArrearsRentINR)),
			"IncomeOfHP":                r0(hp.IncomeOfHPINR),
		}
		if hp.LenderName != "" && hp.LoanAccountNo != "" && hp.HasLoanDate {
			ltf := strings.ToUpper(strings.TrimSpace(hp.LoanTakenFrom))
			if ltf != "B" && ltf != "I" {
				ltf = "B"
			}
			i24 := maxInt64(0, r0(hp.Interest24bINR))
			rent["Section24B"] = map[string]any{
				"Section24BDtls": []map[string]any{{
					"LoanTknFrom":                 ltf,
					"BankOrInstnName":             hp.LenderName,
					"LoanAccNoOfBankOrInstnRefNo": hp.LoanAccountNo,
					"DateofLoan":                  hp.LoanDate.Format("2006-01-02"),
					"TotalLoanAmt":                maxInt64(0, r0(hp.TotalLoanINR)),
					"LoanOutstndngAmt":            maxInt64(0, r0(hp.OutstandingLoanINR)),
					"InterestUs24B":               i24,
				}},
				"TotalInterestUs24B": i24,
			}
		}

		owner := strings.ToUpper(strings.TrimSpace(hp.PropertyOwner))
		switch owner {
		case "SE", "MI", "SP", "OT":
		default:
			owner = "SE"
		}
		ifLetOut := strings.ToUpper(strings.TrimSpace(hp.PropertyType))
		switch ifLetOut {
		case "L", "D", "S":
		default:
			ifLetOut = "S"
		}
		coFlag := strings.ToUpper(strings.TrimSpace(hp.CoOwned))
		if coFlag != "YES" {
			coFlag = "NO"
		}

		entry := map[string]any{
			"HPSNo":                    int64(i + 1),
			"AddressDetailWithZipCode": addr,
			"PropertyOwner":            owner,
			"PropCoOwnedFlg":           coFlag,
			"AsseseeShareProperty":     hp.OwnerSharePct,
			"ifLetOut":                 ifLetOut,
			"Rentdetails":              rent,
		}
		if coFlag == "YES" && hp.CoOwnerName != "" {
			co := map[string]any{
				"CoOwnersSNo":          int64(1),
				"NameCoOwner":          hp.CoOwnerName,
				"PercentShareProperty": hp.CoOwnerSharePct,
			}
			if rePAN.MatchString(hp.CoOwnerPAN) {
				co["PAN_CoOwner"] = hp.CoOwnerPAN
			}
			entry["CoOwners"] = []map[string]any{co}
		}
		if ifLetOut == "L" && hp.TenantName != "" {
			ten := map[string]any{
				"TenantSNo":    int64(1),
				"NameofTenant": hp.TenantName,
			}
			if rePAN.MatchString(hp.TenantPAN) {
				ten["PANofTenant"] = hp.TenantPAN
			}
			entry["TenantDetails"] = []map[string]any{ten}
		}

		details = append(details, entry)
		totalHP += r0(hp.IncomeOfHPINR)
	}

	itr2["ScheduleHP"] = map[string]any{
		"PropertyDetails":           details,
		"TotalIncomeChargeableUnHP": totalHP,
	}
	return totalHP
}

func zeroDateRange() map[string]any {
	return map[string]any{
		"DateRange": map[string]any{
			"Upto15Of6":       int64(0),
			"Upto15Of9":       int64(0),
			"Up16Of9To15Of12": int64(0),
			"Up16Of12To15Of3": int64(0),
			"Up16Of3To31Of3":  int64(0),
		},
	}
}

func applyOtherSources(itr2 map[string]any, others []sections.EnrichedOtherSource, foreignDivs []sections.EnrichedDividend) (int64, int64) {
	var savingsINR, fdINR, refundIntINR, otherDivINR, otherIncINR float64
	var tdsOthArr []map[string]any
	var totTDSOth int64

	for _, o := range others {
		cat := strings.ToLower(o.Category)
		payerL := strings.ToLower(o.PayerName)
		switch {
		case strings.Contains(cat, "saving"):
			savingsINR += o.GrossINR
		case strings.Contains(cat, "term deposit") || strings.Contains(cat, "fd"):
			fdINR += o.GrossINR
		case strings.Contains(cat, "refund") || strings.Contains(payerL, "refund"):
			refundIntINR += o.GrossINR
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
			tdsRounded := maxInt64(0, r0(tdsVal))
			tan := strings.ToUpper(strings.TrimSpace(o.PayerTAN))
			if tdsRounded > 0 && reTAN.MatchString(tan) {
				tdsOthArr = append(tdsOthArr, map[string]any{
					"TDSCreditName": "S",
					"TANOfDeductor": tan,
					"TDSSection":    mapCBDTTDSSection(o.SectionCode),
					"TaxDeductCreditDtls": map[string]any{
						"TaxDeductedOwnHands": tdsRounded,
						"TaxClaimedOwnHands":  tdsRounded,
					},
					"GrossAmount":   maxInt64(0, r0(o.GrossINR)),
					"HeadOfIncome":  "OS",
					"AmtCarriedFwd": int64(0),
				})
				totTDSOth += tdsRounded
			}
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

	divGross := maxInt64(0, r0(otherDivINR+foreignDivTotal))
	rb1, rb2, rb3, rb4, rb5 := maxInt64(0, r0(b1)), maxInt64(0, r0(b2)), maxInt64(0, r0(b3)), maxInt64(0, r0(b4)), maxInt64(0, r0(b5))
	if diff := divGross - (rb1 + rb2 + rb3 + rb4 + rb5); diff != 0 {
		switch {
		case rb5 > 0 || (rb1 == 0 && rb2 == 0 && rb3 == 0 && rb4 == 0):
			rb5 = maxInt64(0, rb5+diff)
		case rb4 > 0:
			rb4 = maxInt64(0, rb4+diff)
		case rb3 > 0:
			rb3 = maxInt64(0, rb3+diff)
		case rb2 > 0:
			rb2 = maxInt64(0, rb2+diff)
		default:
			rb1 = maxInt64(0, rb1+diff)
		}
	}

	rsav := maxInt64(0, r0(savingsINR))
	rfd := maxInt64(0, r0(fdINR))
	rref := maxInt64(0, r0(refundIntINR))
	roth := maxInt64(0, r0(otherIncINR))
	intGross := rsav + rfd + rref + roth
	grossAppRate := divGross + intGross

	itr2["ScheduleOS"] = map[string]any{
		"IncOthThanOwnRaceHorse": map[string]any{
			"GrossIncChrgblTaxAtAppRate":  grossAppRate,
			"DividendGross":               divGross,
			"DividendOthThan22e":          divGross,
			"InterestGross":               intGross,
			"IntrstFrmSavingBank":         rsav,
			"IntrstFrmTermDeposit":        rfd,
			"IntrstFrmIncmTaxRefund":      rref,
			"NatofPassThrghIncome":        int64(0),
			"IntrstFrmOthers":             roth,
			"RentFromMachPlantBldgs":      int64(0),
			"Tot562x":                     int64(0),
			"Aggrtvaluewithoutcons562x":   int64(0),
			"Immovpropwithoutcons562x":    int64(0),
			"Immovpropinadeqcons562x":     int64(0),
			"Anyotherpropwithoutcons562x": int64(0),
			"Anyotherpropinadeqcons562x":  int64(0),
			"FamilyPension":               int64(0),
			"IncomeNotified89AOS":         int64(0),
			"AnyOtherIncome":              int64(0),
			"IncChargeableSpecialRates":   int64(0),
			"LtryPzzlChrgblUs115BB":       int64(0),
			"IncChrgblUs115BBE":           int64(0),
			"CashCreditsUs68":             int64(0),
			"UnExplndInvstmntsUs69":       int64(0),
			"UnExplndMoneyUs69A":          int64(0),
			"UnDsclsdInvstmntsUs69B":      int64(0),
			"UnExplndExpndtrUs69C":        int64(0),
			"AmtBrwdRepaidOnHundiUs69D":   int64(0),
			"TaxAccumulatedBalRecPF": map[string]any{
				"TotalIncomeBenefit": int64(0),
				"TotalTaxBenefit":    int64(0),
			},
			"OthersGross":               int64(0),
			"PassThrIncOSChrgblSplRate": int64(0),
			"Deductions": map[string]any{
				"Expenses":         int64(0),
				"DeductionUs57iia": int64(0),
				"Depreciation":     int64(0),
				"TotDeductions":    int64(0),
			},
			"BalanceNoRaceHorse": grossAppRate,
		},
		"TotOthSrcNoRaceHorse": grossAppRate,
		"IncChargeable":        grossAppRate,
		"IncFrmLottery":        zeroDateRange(),
		"DividendIncUs115BBDA": map[string]any{
			"DateRange": map[string]any{
				"Upto15Of6":       rb1,
				"Upto15Of9":       rb2,
				"Up16Of9To15Of12": rb3,
				"Up16Of12To15Of3": rb4,
				"Up16Of3To31Of3":  rb5,
			},
		},
		"DividendIncUs115BBDAaiii": zeroDateRange(),
		"DividendIncUs115A1ai":     zeroDateRange(),
		"DividendIncUs115AC":       zeroDateRange(),
		"DividendIncUs115ACA":      zeroDateRange(),
		"DividendIncUs115AD1i":     zeroDateRange(),
		"DividendDTAA":             zeroDateRange(),
		"NOT89A":                   zeroDateRange(),
	}

	if len(tdsOthArr) > 0 {
		itr2["ScheduleTDS2"] = map[string]any{
			"TDSOthThanSalaryDtls":  tdsOthArr,
			"TotalTDSonOthThanSals": totTDSOth,
		}
	}
	return grossAppRate, totTDSOth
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
	bankDetails := make([]map[string]any, 0)
	for _, h := range holds {
		acqDate := "2020-01-01"
		if h.HasAcqDate {
			acqDate = h.AcqDate.Format("2006-01-02")
		}
		cCode := normalizeCBDTCountryCode(h.CountryCode, h.Country)
		cName := defaultStr(h.Country, "UNITED STATES OF AMERICA")
		zip := defaultStr(h.ZipCode, "00000")

		natureLower := strings.ToLower(h.NatureOfInterest)
		if strings.Contains(natureLower, "foreign bank") || strings.Contains(natureLower, "depository") {
			var intrstINR float64
			if h.HasGrossInterest && h.DivRate > 0 {
				intrstINR = h.GrossInterestUSD * h.DivRate
			}
			bankDetails = append(bankDetails, map[string]any{
				"CountryName":               cName,
				"CountryCodeExcludingIndia": cCode,
				"Bankname":                  defaultStr(h.EntityName, "Foreign Bank"),
				"AddressOfBank":             defaultStr(h.EntityAddress, "Foreign Address"),
				"ZipCode":                   zip,
				"ForeignAccountNumber":      defaultStr(h.ForeignAccountNumber, defaultStr(h.Symbol, "NA")),
				"OwnerStatus":               normalizeOwnerStatus(h.OwnerStatus),
				"AccOpenDate":               acqDate,
				"PeakBalanceDuringYear":     r0(h.PeakINR),
				"ClosingBalance":            r0(h.ClosingINR),
				"IntrstAccured":             r0(intrstINR),
			})
			continue
		}
		symKey := strings.ToUpper(h.Symbol)
		grossDiv := divBySym[symKey]
		if h.HasGrossDividends && h.DivRate > 0 {
			grossDiv = h.GrossDividendsUSD * h.DivRate
		}
		grossSale := saleBySym[symKey]
		if h.HasGrossSales && h.SaleRate > 0 {
			grossSale = h.GrossSaleProceedsUSD * h.SaleRate
		}
		details = append(details, map[string]any{
			"CountryName":               cName,
			"CountryCodeExcludingIndia": cCode,
			"NameOfEntity":              defaultStr(h.EntityName, defaultStr(h.Symbol, "Foreign Entity")),
			"AddressOfEntity":           defaultStr(h.EntityAddress, "Foreign Address"),
			"ZipCode":                   zip,
			"NatureOfEntity":            defaultStr(h.NatureOfInterest, "Direct (Equity Shares)"),
			"InterestAcquiringDate":     acqDate,
			"InitialValOfInvstmnt":      r0(h.InitialINR),
			"PeakBalanceDuringPeriod":   r0(h.PeakINR),
			"ClosingBalance":            r0(h.ClosingINR),
			"TotGrossAmtPaidCredited":   r0(grossDiv),
			"TotGrossProceeds":          r0(grossSale),
		})
	}

	schedFA := ensureMap(itr2, "ScheduleFA")
	if len(details) > 0 {
		schedFA["DtlsForeignEquityDebtInterest"] = details
	}
	if len(bankDetails) > 0 {
		schedFA["DetailsForiegnBank"] = bankDetails
	}
}

func zeroFSIHead() map[string]any {
	return map[string]any{
		"IncFrmOutsideInd":  int64(0),
		"TaxPaidOutsideInd": int64(0),
		"TaxPayableinInd":   int64(0),
		"TaxReliefinInd":    int64(0),
	}
}

func applyScheduleFSIAndTR1(itr2 map[string]any, divs []sections.EnrichedDividend) (int64, int64) {
	type cAgg struct {
		country     string
		code        string
		tin         string
		articleDTAA string
		relSec      string
		income      float64
		taxPaid     float64
		taxPayInd   float64
	}
	byCountry := make(map[string]*cAgg)
	for _, d := range divs {
		code := normalizeCBDTCountryCode(d.CountryCode, d.Country)
		a := byCountry[code]
		if a == nil {
			a = &cAgg{
				country:     defaultStr(d.Country, "UNITED STATES OF AMERICA"),
				code:        code,
				tin:         defaultStr(d.TaxpayerID, "NA"),
				articleDTAA: defaultStr(d.ArticleDTAA, "Article 10(2)"),
				relSec:      normalizeReliefSection(d.ReliefSection),
			}
			byCountry[code] = a
		}
		if a.tin == "NA" && d.TaxpayerID != "" {
			a.tin = d.TaxpayerID
		}
		a.income += d.GrossINR
		a.taxPaid += d.TaxWithheldINR
		a.taxPayInd += d.TaxPayableIndiaINR
	}

	codes := make([]string, 0, len(byCountry))
	for c := range byCountry {
		codes = append(codes, c)
	}
	sort.Strings(codes)

	fsiRows := make([]map[string]any, 0, len(codes))
	tr1Rows := make([]map[string]any, 0, len(codes))
	var totPaid, totRelief, totDTAA, totNotDTAA int64

	for _, code := range codes {
		a := byCountry[code]
		inc := maxInt64(0, r0(a.income))
		paid := maxInt64(0, r0(a.taxPaid))
		payInd := maxInt64(0, r0(a.taxPayInd))
		if payInd == 0 {
			// Default Indian tax payable on foreign dividend at 30% marginal rate reference if not supplied.
			payInd = maxInt64(paid, r0(float64(inc)*0.30))
		}
		relief := paid
		if payInd < relief {
			relief = payInd
		}

		osHead := map[string]any{
			"IncFrmOutsideInd":    inc,
			"TaxPaidOutsideInd":   paid,
			"TaxPayableinInd":     payInd,
			"TaxReliefinInd":      relief,
			"DTAAReliefUs90or90A": a.articleDTAA,
		}
		fsiRows = append(fsiRows, map[string]any{
			"CountryName":               a.country,
			"CountryCodeExcludingIndia": a.code,
			"TaxIdentificationNo":       a.tin,
			"IncFromSal":                zeroFSIHead(),
			"IncFromHP":                 zeroFSIHead(),
			"IncCapGain":                zeroFSIHead(),
			"IncOthSrc":                 osHead,
			"TotalCountryWise": map[string]any{
				"IncFrmOutsideInd":  inc,
				"TaxPaidOutsideInd": paid,
				"TaxPayableinInd":   payInd,
				"TaxReliefinInd":    relief,
			},
		})
		tr1Rows = append(tr1Rows, map[string]any{
			"CountryName":               a.country,
			"CountryCodeExcludingIndia": a.code,
			"TaxIdentificationNo":       a.tin,
			"TaxPaidOutsideIndia":       paid,
			"TaxReliefOutsideIndia":     relief,
			"ReliefClaimedUsSection":    a.relSec,
		})
		totPaid += paid
		totRelief += relief
		if a.relSec == "91" {
			totNotDTAA += relief
		} else {
			totDTAA += relief
		}
	}

	itr2["ScheduleFSI"] = map[string]any{
		"ScheduleFSIDtls": fsiRows,
	}
	itr2["ScheduleTR1"] = map[string]any{
		"ScheduleTR":                  tr1Rows,
		"TotalTaxPaidOutsideIndia":    totPaid,
		"TotalTaxReliefOutsideIndia":  totRelief,
		"TaxReliefOutsideIndiaDTAA":   totDTAA,
		"TaxReliefOutsideIndiaNotDTAA": totNotDTAA,
	}
	return totDTAA, totNotDTAA
}

func zeroDeductSec48() map[string]any {
	return map[string]any{
		"AquisitCost": int64(0),
		"ImproveCost": int64(0),
		"ExpOnTrans":  int64(0),
		"TotalDedn":   int64(0),
	}
}

func applyCapitalGainsAndVDA(itr2 map[string]any, cgs []sections.EnrichedIndianCG, otherCGs []sections.EnrichedOtherAssetCG, vdas []sections.EnrichedVDA) (stcg20, stcgSlab, ltcg12_5, vdaInc int64) {
	var stcg111ASale, stcg111ACost, stcg111AExp, stcg111AGain float64
	var stcgSlabSale, stcgSlabCost, stcgSlabExp, stcgSlabGain float64
	var ltcg112AGain, ltcgOtherSale, ltcgOtherCost, ltcgOtherExp, ltcgOtherGain float64

	var list112A []map[string]any
	var sum112ASale, sum112ACostNoIdx, sum112AAcq, sum112ALower, sum112AFMV, sum112AExp, sum112ADed, sum112ABal int64

	var landBuildSTCG, landBuildLTCG []map[string]any
	var landBuildSTCGNet, landBuildLTCGNet int64

	grandfatherDate := time.Date(2018, time.February, 1, 0, 0, 0, 0, time.UTC)

	for _, c := range cgs {
		switch c.TaxCategory {
		case "STCG 111A":
			stcg111ASale += c.SellValueINR
			stcg111ACost += c.EffectiveCostINR
			stcg111AExp += c.ExpensesINR
			stcg111AGain += c.GainINR
		case "LTCG 112A":
			ltcg112AGain += c.GainINR
			shareBefore := "AE"
			if c.HasBuyDate && c.BuyDate.Before(grandfatherDate) {
				shareBefore = "BE"
			}
			isin := strings.ToUpper(strings.TrimSpace(c.ISIN))
			if !reISIN.MatchString(isin) {
				isin = "INNOTREQUIRD"
			}
			saleVal := maxInt64(0, r0(c.SellValueINR))
			acqCost := maxInt64(0, r0(c.BuyValueINR))
			totFMV := maxInt64(0, r0(c.FMV31Jan2018INR))
			lowerB1B2 := int64(0)
			if shareBefore == "BE" && totFMV > 0 {
				lowerB1B2 = totFMV
				if saleVal < lowerB1B2 {
					lowerB1B2 = saleVal
				}
			}
			costNoIdx := maxInt64(acqCost, lowerB1B2)
			exp := maxInt64(0, r0(c.ExpensesINR))
			totDed := costNoIdx + exp
			bal := saleVal - totDed
			var salePriceUnit, fmvUnit float64
			if c.Quantity > 0 {
				salePriceUnit = sections.Round2(c.SellValueINR / c.Quantity)
				fmvUnit = sections.Round2(c.FMV31Jan2018INR / c.Quantity)
			}
			list112A = append(list112A, map[string]any{
				"ShareOnOrBefore":          shareBefore,
				"ISINCode":                 isin,
				"ShareUnitName":            defaultStr(c.SymbolOrScheme, "Equity Share"),
				"NumSharesUnits":           c.Quantity,
				"SalePricePerShareUnit":    salePriceUnit,
				"TotSaleValue":             saleVal,
				"CostAcqWithoutIndx":       costNoIdx,
				"AcquisitionCost":          float64(acqCost),
				"LTCGBeforelowerB1B2":      lowerB1B2,
				"FairMktValuePerShareunit": fmvUnit,
				"TotFairMktValueCapAst":    totFMV,
				"ExpExclCnctTransfer":      float64(exp),
				"TotalDeductions":          totDed,
				"Balance":                  bal,
			})
			sum112ASale += saleVal
			sum112ACostNoIdx += costNoIdx
			sum112AAcq += acqCost
			sum112ALower += lowerB1B2
			sum112AFMV += totFMV
			sum112AExp += exp
			sum112ADed += totDed
			sum112ABal += bal
		case "LTCG Other":
			ltcgOtherSale += c.SellValueINR
			ltcgOtherCost += c.EffectiveCostINR
			ltcgOtherExp += c.ExpensesINR
			ltcgOtherGain += c.GainINR
		default:
			stcgSlabSale += c.SellValueINR
			stcgSlabCost += c.EffectiveCostINR
			stcgSlabExp += c.ExpensesINR
			stcgSlabGain += c.GainINR
		}
	}

	for _, o := range otherCGs {
		fvc50C := maxInt64(0, r0(o.EffectiveFVCINR))
		cost := maxInt64(0, r0(o.CostOfAcquisitionINR))
		imp := maxInt64(0, r0(o.CostOfImprovementINR))
		exp := maxInt64(0, r0(o.TransferExpensesINR))
		exemp := maxInt64(0, r0(o.ExemptionClaimedINR))

		if o.TaxCategory == "LTCG 112" {
			if o.IsImmovableProperty {
				idxCost := maxInt64(cost, r0(o.IndexedCostINR))
				totDed := cost + imp + exp
				bal := fvc50C - totDed
				netGain := r0(o.TaxableGainINR)
				row := map[string]any{
					"FullConsideration":    maxInt64(0, r0(o.SaleConsiderationINR)),
					"PropertyValuation":    maxInt64(0, r0(o.StampDutyValueINR)),
					"FullConsideration50C": fvc50C,
					"AquisitCost":          cost,
					"AquisitCostIndex":     idxCost,
					"ExpOnTrans":           exp,
					"TotalDedn":            totDed,
					"Balance":              bal,
					"ExemptionOrDednUs54": map[string]any{
						"ExemptionGrandTotal": exemp,
					},
					"LTCGonImmvblPrprty": netGain,
				}
				if o.HasAcqDate {
					row["DateofPurchase"] = o.AcqDate.Format("2006-01-02")
				}
				if o.HasSaleDate {
					row["DateofSale"] = o.SaleDate.Format("2006-01-02")
				}
				landBuildLTCG = append(landBuildLTCG, row)
				landBuildLTCGNet += netGain
			} else {
				ltcgOtherSale += o.EffectiveFVCINR
				ltcgOtherCost += o.CostOfAcquisitionINR + o.CostOfImprovementINR
				ltcgOtherExp += o.TransferExpensesINR
				ltcgOtherGain += o.TaxableGainINR
			}
		} else {
			if o.IsImmovableProperty {
				totDed := cost + imp + exp
				bal := fvc50C - totDed
				netGain := r0(o.TaxableGainINR)
				row := map[string]any{
					"FullConsideration":    maxInt64(0, r0(o.SaleConsiderationINR)),
					"PropertyValuation":    maxInt64(0, r0(o.StampDutyValueINR)),
					"FullConsideration50C": fvc50C,
					"AquisitCost":          cost,
					"ImproveCost":          imp,
					"ExpOnTrans":           exp,
					"TotalDedn":            totDed,
					"Balance":              bal,
					"DeductionUs54B":       exemp,
					"STCGonImmvblPrprty":   netGain,
				}
				if o.HasAcqDate {
					row["DateofPurchase"] = o.AcqDate.Format("2006-01-02")
				}
				if o.HasSaleDate {
					row["DateofSale"] = o.SaleDate.Format("2006-01-02")
				}
				landBuildSTCG = append(landBuildSTCG, row)
				landBuildSTCGNet += netGain
			} else {
				stcgSlabSale += o.EffectiveFVCINR
				stcgSlabCost += o.CostOfAcquisitionINR + o.CostOfImprovementINR
				stcgSlabExp += o.TransferExpensesINR
				stcgSlabGain += o.TaxableGainINR
			}
		}
	}

	var totVDA int64
	for _, v := range vdas {
		inc := r0(v.SaleConsiderationINR) - r0(v.CostOfAcquisitionINR)
		if inc > 0 {
			totVDA += inc
		}
	}

	stcg20 = r0(stcg111AGain)
	stcgSlab = r0(stcgSlabGain) + landBuildSTCGNet
	totSTCG := stcg20 + stcgSlab

	ltcg112AInt := sum112ABal
	if len(list112A) == 0 {
		ltcg112AInt = r0(ltcg112AGain)
	}
	ltcgOtherInt := r0(ltcgOtherGain)
	ltcg12_5 = ltcg112AInt + ltcgOtherInt + landBuildLTCGNet
	totLTCG := ltcg12_5

	stMap := map[string]any{
		"NRITransacSec48Dtl": map[string]any{
			"NRItaxSTTPaid":    int64(0),
			"NRItaxSTTNotPaid": int64(0),
		},
		"NRISecur115AD": map[string]any{
			"FullValueConsdRecvUnqshr": int64(0),
			"FairMrktValueUnqshr":      int64(0),
			"FullValueConsdSec50CA":    int64(0),
			"FullValueConsdOthUnqshr":  int64(0),
			"FullConsideration":        int64(0),
			"DeductSec48":              zeroDeductSec48(),
			"BalanceCG":                int64(0),
			"LossSec94of7Or94of8":      int64(0),
			"CapgainonAssets":          int64(0),
		},
		"SaleOnOtherAssets": map[string]any{
			"FullValueConsdRecvUnqshr": int64(0),
			"FairMrktValueUnqshr":      int64(0),
			"FullValueConsdSec50CA":    int64(0),
			"FullValueConsdOthUnqshr":  maxInt64(0, r0(stcgSlabSale)),
			"FullConsideration":        maxInt64(0, r0(stcgSlabSale)),
			"DeductSec48": map[string]any{
				"AquisitCost": maxInt64(0, r0(stcgSlabCost)),
				"ImproveCost": int64(0),
				"ExpOnTrans":  maxInt64(0, r0(stcgSlabExp)),
				"TotalDedn":   maxInt64(0, r0(stcgSlabCost+stcgSlabExp)),
			},
			"BalanceCG":           r0(stcgSlabGain),
			"LossSec94of7Or94of8": int64(0),
			"CapgainonAssets":     r0(stcgSlabGain),
		},
		"TotalAmtDeemedStcg":      int64(0),
		"PassThrIncNatureSTCG":    int64(0),
		"TotalAmtNotTaxUsDTAAStcg": int64(0),
		"TotalAmtTaxUsDTAAStcg":   int64(0),
		"TotalSTCG":               totSTCG,
	}
	if len(landBuildSTCG) > 0 {
		stMap["SaleofLandBuild"] = map[string]any{
			"SaleofLandBuildDtls": landBuildSTCG,
		}
	}
	if stcg111ASale > 0 || stcg20 != 0 {
		stMap["EquityMFonSTT"] = []map[string]any{{
			"MFSectionCode": "1A",
			"EquityMFonSTTDtls": map[string]any{
				"FullConsideration": maxInt64(0, r0(stcg111ASale)),
				"DeductSec48": map[string]any{
					"AquisitCost": maxInt64(0, r0(stcg111ACost)),
					"ImproveCost": int64(0),
					"ExpOnTrans":  maxInt64(0, r0(stcg111AExp)),
					"TotalDedn":   maxInt64(0, r0(stcg111ACost+stcg111AExp)),
				},
				"BalanceCG":           stcg20,
				"LossSec94of7Or94of8": int64(0),
				"CapgainonAssets":     stcg20,
			},
		}}
	}

	ltMap := map[string]any{
		"SaleOfEquityShareUs112A": map[string]any{
			"BalanceCG":       ltcg112AInt,
			"DeductionUs54F":  int64(0),
			"CapgainonAssets": ltcg112AInt,
		},
		"NRISaleOfEquityShareUs112A": map[string]any{
			"BalanceCG":       int64(0),
			"DeductionUs54F":  int64(0),
			"CapgainonAssets": int64(0),
		},
		"NRISaleofForeignAsset": map[string]any{
			"SaleonSpecAsset":  int64(0),
			"DednSpecAssetus115": int64(0),
			"BalonSpeciAsset":  int64(0),
		},
		"SaleofAssetNADtls": map[string]any{
			"SaleofAssetNA": map[string]any{
				"FullValueConsdRecvUnqshr": int64(0),
				"FairMrktValueUnqshr":      int64(0),
				"FullValueConsdSec50CA":    int64(0),
				"FullValueConsdOthUnqshr":  maxInt64(0, r0(ltcgOtherSale)),
				"FullConsideration":        maxInt64(0, r0(ltcgOtherSale)),
				"DeductSec48": map[string]any{
					"AquisitCost": maxInt64(0, r0(ltcgOtherCost)),
					"ImproveCost": int64(0),
					"ExpOnTrans":  maxInt64(0, r0(ltcgOtherExp)),
					"TotalDedn":   maxInt64(0, r0(ltcgOtherCost+ltcgOtherExp)),
				},
				"BalanceCG":       ltcgOtherInt,
				"DeductionUs54F":  int64(0),
				"CapgainonAssets": ltcgOtherInt,
			},
		},
		"TotalAmtDeemedLtcg":       int64(0),
		"PassThrIncNatureLTCG":     int64(0),
		"TotalAmtNotTaxUsDTAALtcg": int64(0),
		"TotalAmtTaxUsDTAALtcg":    int64(0),
		"TotalLTCG":                totLTCG,
	}
	if len(landBuildLTCG) > 0 {
		ltMap["SaleofLandBuild"] = map[string]any{
			"SaleofLandBuildDtls":  landBuildLTCG,
			"TotalLTCGImmblPrprty": landBuildLTCGNet,
			"TotalExcessTax":       int64(0),
		}
	}

	posSTCG20 := maxInt64(0, stcg20)
	posSTCGSlab := maxInt64(0, stcgSlab)
	posLTCG12_5 := maxInt64(0, ltcg12_5)
	sumCG := posSTCG20 + posSTCGSlab + posLTCG12_5

	zeroLossRow := map[string]any{
		"StclSetoff20Per":    int64(0),
		"StclSetoff30Per":    int64(0),
		"StclSetoffAppRate":  int64(0),
		"StclSetoffDTAARate": int64(0),
		"LtclSetOff12_5Per":  int64(0),
		"LtclSetOffDTAARate": int64(0),
	}

	itr2["ScheduleCGFor23"] = map[string]any{
		"ShortTermCapGainFor23": stMap,
		"LongTermCapGain23":     ltMap,
		"SumOfCGIncm":           sumCG,
		"IncmFromVDATrnsf":      totVDA,
		"TotScheduleCGFor23":    sumCG + totVDA,
		"CurrYrLosses": map[string]any{
			"InLossSetOff": zeroLossRow,
			"InStcg20Per": map[string]any{
				"CurrYearIncome":     posSTCG20,
				"StclSetoff30Per":    int64(0),
				"StclSetoffAppRate":  int64(0),
				"StclSetoffDTAARate": int64(0),
				"CurrYrCapGain":      posSTCG20,
			},
			"InStcg30Per": map[string]any{
				"CurrYearIncome":     int64(0),
				"StclSetoff20Per":    int64(0),
				"StclSetoffAppRate":  int64(0),
				"StclSetoffDTAARate": int64(0),
				"CurrYrCapGain":      int64(0),
			},
			"InStcgAppRate": map[string]any{
				"CurrYearIncome":     posSTCGSlab,
				"StclSetoff20Per":    int64(0),
				"StclSetoff30Per":    int64(0),
				"StclSetoffDTAARate": int64(0),
				"CurrYrCapGain":      posSTCGSlab,
			},
			"InStcgDTAARate": map[string]any{
				"CurrYearIncome":    int64(0),
				"StclSetoff20Per":   int64(0),
				"StclSetoff30Per":   int64(0),
				"StclSetoffAppRate": int64(0),
				"CurrYrCapGain":     int64(0),
			},
			"InLtcg12_5Per": map[string]any{
				"CurrYearIncome":     posLTCG12_5,
				"StclSetoff20Per":    int64(0),
				"StclSetoff30Per":    int64(0),
				"StclSetoffAppRate":  int64(0),
				"StclSetoffDTAARate": int64(0),
				"LtclSetOffDTAARate": int64(0),
				"CurrYrCapGain":      posLTCG12_5,
			},
			"InLtcgDTAARate": map[string]any{
				"CurrYearIncome":    int64(0),
				"StclSetoff20Per":   int64(0),
				"StclSetoff30Per":   int64(0),
				"StclSetoffAppRate": int64(0),
				"StclSetoffDTAARate": int64(0),
				"LtclSetOff12_5Per": int64(0),
				"CurrYrCapGain":     int64(0),
			},
			"TotLossSetOff":    zeroLossRow,
			"LossRemainSetOff": zeroLossRow,
		},
		"AccruOrRecOfCG": map[string]any{
			"ShortTermUnder20Per":   singleBucketDateRange(posSTCG20),
			"ShortTermUnder30Per":   zeroDateRange(),
			"ShortTermUnderAppRate": singleBucketDateRange(posSTCGSlab),
			"ShortTermUnderDTAARate": zeroDateRange(),
			"LongTermUnder12_5Per":  singleBucketDateRange(posLTCG12_5),
			"LongTermUnderDTAARate": zeroDateRange(),
			"VDATrnsfGainsUnder30Per": singleBucketDateRange(totVDA),
		},
	}

	if len(list112A) > 0 {
		itr2["Schedule112A"] = map[string]any{
			"Schedule112ADtls":      list112A,
			"SaleValue112A":         sum112ASale,
			"CostAcqWithoutIndx112A": sum112ACostNoIdx,
			"AcquisitionCost112A":   sum112AAcq,
			"LTCGBeforelowerB1B2112A": sum112ALower,
			"FairMktValueCapAst112A": sum112AFMV,
			"ExpExclCnctTransfer112A": sum112AExp,
			"Deductions112A":        sum112ADed,
			"Balance112A":           sum112ABal,
			"TotalBalance112A":      sum112ABal,
		}
	}

	return posSTCG20, posSTCGSlab, posLTCG12_5, totVDA
}

func singleBucketDateRange(val int64) map[string]any {
	return map[string]any{
		"DateRange": map[string]any{
			"Upto15Of6":       int64(0),
			"Upto15Of9":       int64(0),
			"Up16Of9To15Of12": int64(0),
			"Up16Of12To15Of3": int64(0),
			"Up16Of3To31Of3":  maxInt64(0, val),
		},
	}
}

func applyScheduleVDA(itr2 map[string]any, vdas []sections.EnrichedVDA) {
	rows := make([]map[string]any, 0, len(vdas))
	var totIncome int64

	for _, v := range vdas {
		acqStr := "2024-01-01"
		if v.HasAcqDate {
			acqStr = v.AcqDate.Format("2006-01-02")
		}
		trfStr := "2024-12-31"
		if v.HasTransferDate {
			trfStr = v.TransferDate.Format("2006-01-02")
		}
		costR := maxInt64(0, r0(v.CostOfAcquisitionINR))
		considR := maxInt64(0, r0(v.SaleConsiderationINR))
		incR := maxInt64(0, considR-costR)

		rows = append(rows, map[string]any{
			"DateofAcquisition": acqStr,
			"DateofTransfer":    trfStr,
			"HeadUndIncTaxed":   "CG",
			"AcquisitionCost":   costR,
			"ConsidReceived":    considR,
			"IncomeFromVDA":     incR,
		})
		totIncome += incR
	}

	itr2["ScheduleVDA"] = map[string]any{
		"ScheduleVDADtls": rows,
		"TotIncCapGain":   totIncome,
	}
}

func applyScheduleVIA(itr2 map[string]any, items []sections.EnrichedDeductionVIA, salaries []sections.EnrichedSalary) int64 {
	usr := make(map[string]any)
	ded := map[string]any{
		"Section80D":   int64(0),
		"Section80G":   int64(0),
		"Section80GGA": int64(0),
	}
	var sumUsr, sumDed int64

	addSec := func(key string, claimed, eligible int64, capMax int64) {
		if claimed < 0 {
			claimed = 0
		}
		if eligible < 0 {
			eligible = 0
		}
		if capMax > 0 && eligible > capMax {
			eligible = capMax
		}
		if prev, ok := usr[key].(int64); ok {
			usr[key] = prev + claimed
		} else {
			usr[key] = claimed
		}
		if prev, ok := ded[key].(int64); ok {
			ded[key] = prev + eligible
		} else {
			ded[key] = eligible
		}
		sumUsr += claimed
		sumDed += eligible
	}

	if len(items) > 0 {
		for _, it := range items {
			c := maxInt64(0, r0(it.ClaimedINR))
			e := maxInt64(0, r0(it.EligibleINR))
			switch sections.NormalizeChapVIASection(it.Section) {
			case "80C":
				addSec("Section80C", c, e, 150000)
			case "80CCC":
				addSec("Section80CCC", c, e, 150000)
			case "80CCD(1)":
				addSec("Section80CCDEmployeeOrSE", c, e, 150000)
			case "80CCD(1B)":
				addSec("Section80CCD1B", c, e, 50000)
			case "80CCD(2)":
				addSec("Section80CCDEmployer", c, e, 0)
			case "80D":
				addSec("Section80D", c, e, 100000)
			case "80DD":
				addSec("Section80DD", c, e, 125000)
			case "80DDB":
				addSec("Section80DDB", c, e, 100000)
			case "80E":
				addSec("Section80E", c, e, 0)
			case "80EE":
				addSec("Section80EE", c, e, 50000)
			case "80EEA":
				addSec("Section80EEA", c, e, 150000)
			case "80EEB":
				addSec("Section80EEB", c, e, 150000)
			case "80G":
				addSec("Section80G", c, e, 0)
			case "80GG":
				addSec("Section80GG", c, e, 60000)
			case "80GGA":
				addSec("Section80GGA", c, e, 0)
			case "80GGC":
				addSec("Section80GGC", c, e, 0)
			case "80U":
				addSec("Section80U", c, e, 125000)
			case "80TTA":
				addSec("Section80TTA", c, e, 10000)
			case "80TTB":
				addSec("Section80TTB", c, e, 50000)
			case "80CCH":
				addSec("AnyOthSec80CCH", c, e, 288000)
			default:
				addSec("Section80C", c, e, 150000)
			}
		}
	} else {
		salVIA := salaryChapVIATotal(salaries)
		if salVIA > 0 {
			addSec("Section80C", salVIA, salVIA, 150000)
		}
	}

	usr["TotalChapVIADeductions"] = sumUsr
	ded["TotalChapVIADeductions"] = sumDed

	itr2["ScheduleVIA"] = map[string]any{
		"UsrDeductUndChapVIA": usr,
		"DeductUndChapVIA":    ded,
	}
	return sumDed
}

func applyScheduleEI(itr2 map[string]any, items []sections.EnrichedExemptIncome) {
	var intInc, grossAgri, expAgri, netAgri, othersTot, dtaaTot int64
	var othDtls []map[string]any

	for _, it := range items {
		cl := strings.ToLower(it.Category)
		gr := maxInt64(0, r0(it.GrossAmountINR))
		ex := maxInt64(0, r0(it.ExpenditureINR))
		net := maxInt64(0, r0(it.NetAmountINR))
		switch {
		case strings.Contains(cl, "interest"):
			intInc += net
		case strings.Contains(cl, "agri"):
			grossAgri += gr
			expAgri += ex
			netAgri += net
		case strings.Contains(cl, "dtaa"):
			dtaaTot += net
		default:
			othersTot += net
			othDtls = append(othDtls, map[string]any{
				"Description": defaultStr(it.Description, it.Category),
				"OthAmount":   net,
			})
		}
	}

	schedEI := map[string]any{
		"InterestInc":              intInc,
		"GrossAgriRecpt":           grossAgri,
		"ExpIncAgri":               expAgri,
		"NetAgriIncOrOthrIncRule7": netAgri,
		"Others":                   othersTot,
		"IncNotChrgblToTax":        dtaaTot,
		"TotalExemptInc":           intInc + netAgri + othersTot + dtaaTot,
	}
	if len(othDtls) > 0 {
		schedEI["OthersInc"] = map[string]any{
			"OthersIncDtls": othDtls,
		}
	}
	itr2["ScheduleEI"] = schedEI
}

func applyScheduleAL(itr2 map[string]any, items []sections.EnrichedAssetLiability) {
	var immDetails []map[string]any
	movable := map[string]int64{
		"CashInHand":                 0,
		"DepositsInBank":             0,
		"SharesAndSecurities":        0,
		"InsurancePolicies":          0,
		"LoansAndAdvancesGiven":      0,
		"JewelleryBullionEtc":        0,
		"ArchCollDrawPaintSulpArt":   0,
		"VehiclYachtsBoatsAircrafts": 0,
	}
	var liability int64

	for _, it := range items {
		amt := maxInt64(0, r0(it.CostOrAmountINR))
		switch it.Category {
		case "Immovable Asset":
			resNo, resName, road, loc := splitAddressAL(it.Address, it.City)
			addrAL := map[string]any{
				"ResidenceNo":          truncateStr(resNo, 50),
				"ResidenceName":        truncateStr(resName, 50),
				"LocalityOrArea":       truncateStr(loc, 50),
				"CityOrTownOrDistrict": truncateStr(defaultStr(it.City, "Bengaluru"), 50),
				"StateCode":            normalizeStateCode(it.StateCode),
				"CountryCode":          "91",
			}
			if road != "" {
				addrAL["RoadOrStreet"] = truncateStr(road, 50)
			}
			if pin, ok := parseValidPin(it.PinCode); ok {
				addrAL["PinCode"] = pin
			}
			immDetails = append(immDetails, map[string]any{
				"Description": truncateStr(defaultStr(it.Description, it.AssetType), 50),
				"Amount":      amt,
				"AddressAL":   addrAL,
			})
		case "Liability":
			liability += amt
		default:
			tl := strings.ToLower(it.AssetType + " " + it.Description)
			switch {
			case strings.Contains(tl, "cash"):
				movable["CashInHand"] += amt
			case strings.Contains(tl, "deposit") || strings.Contains(tl, "bank"):
				movable["DepositsInBank"] += amt
			case strings.Contains(tl, "share") || strings.Contains(tl, "securit"):
				movable["SharesAndSecurities"] += amt
			case strings.Contains(tl, "insur"):
				movable["InsurancePolicies"] += amt
			case strings.Contains(tl, "loan") || strings.Contains(tl, "advance"):
				movable["LoansAndAdvancesGiven"] += amt
			case strings.Contains(tl, "jewel") || strings.Contains(tl, "bullion") || strings.Contains(tl, "gold"):
				movable["JewelleryBullionEtc"] += amt
			case strings.Contains(tl, "art") || strings.Contains(tl, "arch") || strings.Contains(tl, "paint"):
				movable["ArchCollDrawPaintSulpArt"] += amt
			case strings.Contains(tl, "vehicl") || strings.Contains(tl, "yacht") || strings.Contains(tl, "boat") || strings.Contains(tl, "car"):
				movable["VehiclYachtsBoatsAircrafts"] += amt
			default:
				movable["DepositsInBank"] += amt
			}
		}
	}

	schedAL := map[string]any{
		"MovableAsset":           movable,
		"LiabilityInRelatAssets": liability,
	}
	if len(immDetails) > 0 {
		schedAL["ImmovableDetails"] = immDetails
	}
	itr2["ScheduleAL"] = schedAL
}

func applyScheduleCFL(itr2 map[string]any, items []sections.EnrichedCarryForwardLoss, ay AssessmentYear) {
	cfl := make(map[string]any)
	var totHP, totSTCG, totLTCG, totRace int64

	yearKey := func(diff int) string {
		switch diff {
		case 1:
			return "LossCFFromPrevYrToAY"
		case 2:
			return "LossCFFromPrev2ndYearFromAY"
		case 3:
			return "LossCFFromPrev3rdYearFromAY"
		case 4:
			return "LossCFFromPrev4thYearFromAY"
		case 5:
			return "LossCFFromPrev5thYearFromAY"
		case 6:
			return "LossCFFromPrev6thYearFromAY"
		case 7:
			return "LossCFFromPrev7thYearFromAY"
		case 8:
			return "LossCFFromPrev8thYearFromAY"
		default:
			return ""
		}
	}

	for _, it := range items {
		hp := maxInt64(0, r0(it.HousePropertyLoss))
		st := maxInt64(0, r0(it.STCGLoss))
		lt := maxInt64(0, r0(it.LTCGLoss))
		rc := maxInt64(0, r0(it.RaceHorseLoss))
		totHP += hp
		totSTCG += st
		totLTCG += lt
		totRace += rc

		if parsedAY, err := ParseAY(it.AssessmentYear, time.Now()); err == nil {
			diff := ay.StartYear - parsedAY.StartYear
			if key := yearKey(diff); key != "" {
				fDate := fmt.Sprintf("%d-07-31", parsedAY.StartYear)
				if it.HasFilingDate {
					fDate = it.DateOfFiling.Format("2006-01-02")
				}
				det := map[string]any{
					"DateOfFiling":      fDate,
					"TotalSTCGPTILossCF": st,
					"TotalLTCGPTILossCF": lt,
					"TotalHPPTILossCF":   hp,
				}
				if diff <= 4 && rc > 0 {
					det["OthSrcLossRaceHorseCF"] = rc
				}
				cfl[key] = map[string]any{
					"CarryFwdLossDetail": det,
				}
			}
		}
	}

	summary := map[string]any{
		"LossSummaryDetail": map[string]any{
			"TotalHPPTILossCF":   totHP,
			"TotalSTCGPTILossCF": totSTCG,
			"TotalLTCGPTILossCF": totLTCG,
		},
	}
	cfl["TotalOfBFLossesEarlierYrs"] = summary
	cfl["TotalLossCFSummary"] = summary
	itr2["ScheduleCFL"] = cfl
}

func applyScheduleIT(itr2 map[string]any, items []sections.EnrichedTaxPayment, ay AssessmentYear) (advTax, saTax int64) {
	arr := make([]map[string]any, 0, len(items))
	var tot int64
	fyEnd := time.Date(ay.StartYear, time.March, 31, 0, 0, 0, 0, time.UTC)

	for _, it := range items {
		amt := maxInt64(0, r0(it.AmountINR))
		if amt == 0 {
			continue
		}
		bsr := strings.ToUpper(strings.TrimSpace(it.BSRCode))
		if !re7BSR.MatchString(bsr) {
			bsr = "0000000"
		}
		dtStr := fmt.Sprintf("%d-07-31", ay.StartYear)
		isSA := strings.Contains(strings.ToLower(it.PaymentType), "self")
		if it.HasDate {
			dtStr = it.DateOfDeposit.Format("2006-01-02")
			if it.DateOfDeposit.After(fyEnd) {
				isSA = true
			}
		}
		srl, _ := strconv.ParseInt(strings.TrimSpace(it.ChallanSerial), 10, 64)
		if srl < 0 || srl > 99999 {
			srl = 0
		}
		arr = append(arr, map[string]any{
			"BSRCode":      bsr,
			"DateDep":      dtStr,
			"SrlNoOfChaln": srl,
			"Amt":          amt,
		})
		tot += amt
		if isSA {
			saTax += amt
		} else {
			advTax += amt
		}
	}

	if len(arr) > 0 {
		itr2["ScheduleIT"] = map[string]any{
			"TaxPayment":       arr,
			"TotalTaxPayments": tot,
		}
	}
	return advTax, saTax
}

func applyCYLAAndBFLAAndPartB(itr2 map[string]any, tot itr2Totals, prefillBanks []map[string]any) {
	posSal := maxInt64(0, tot.salaryIncome)
	posHP := maxInt64(0, tot.hpIncome)
	hpLoss := int64(0)
	if tot.hpIncome < 0 {
		hpLoss = -tot.hpIncome
	}
	hpLossSetOffSal := hpLoss
	if hpLossSetOffSal > 200000 {
		hpLossSetOffSal = 200000
	}
	if hpLossSetOffSal > posSal {
		hpLossSetOffSal = posSal
	}
	salAfterCYLA := posSal - hpLossSetOffSal
	hpLossRem := hpLoss - hpLossSetOffSal

	posOS := maxInt64(0, tot.osNormal)
	posSTCG20 := maxInt64(0, tot.stcg20)
	posSTCGSlab := maxInt64(0, tot.stcgSlab)
	posLTCG12_5 := maxInt64(0, tot.ltcg12_5)
	posVDA := maxInt64(0, tot.vdaIncome)

	cylaHead := func(inc int64) map[string]any {
		return map[string]any{
			"IncCYLA": map[string]any{
				"IncOfCurYrUnderThatHead": inc,
				"IncOfCurYrAfterSetOff":   inc,
			},
		}
	}
	itr2["ScheduleCYLA"] = map[string]any{
		"Salary": map[string]any{
			"IncCYLA": map[string]any{
				"IncOfCurYrUnderThatHead": posSal,
				"HPlossCurYrSetoff":       hpLossSetOffSal,
				"IncOfCurYrAfterSetOff":   salAfterCYLA,
			},
		},
		"HP":                  cylaHead(posHP),
		"STCG20Per":           cylaHead(posSTCG20),
		"STCG30Per":           cylaHead(0),
		"STCGAppRate":         cylaHead(posSTCGSlab),
		"STCGDTAARate":        cylaHead(0),
		"LTCG12_5Per":         cylaHead(posLTCG12_5),
		"LTCGDTAARate":        cylaHead(0),
		"OthSrcExclRaceHorse": cylaHead(posOS),
		"TotalCurYr": map[string]any{
			"TotHPlossCurYr":           hpLoss,
			"TotOthSrcLossNoRaceHorse": int64(0),
		},
		"TotalLossSetOff": map[string]any{
			"TotHPlossCurYrSetoff":           hpLossSetOffSal,
			"TotOthSrcLossNoRaceHorseSetoff": int64(0),
		},
		"LossRemAftSetOff": map[string]any{
			"BalHPlossCurYrAftSetoff":           hpLossRem,
			"BalOthSrcLossNoRaceHorseAftSetoff": int64(0),
		},
	}

	bflaHead := func(inc int64) map[string]any {
		return map[string]any{
			"IncBFLA": map[string]any{
				"IncOfCurYrUndHeadFromCYLA":     inc,
				"BFlossPrevYrUndSameHeadSetoff": int64(0),
				"IncOfCurYrAfterSetOffBFLosses": inc,
			},
		}
	}
	afterCYLABFLA := salAfterCYLA + posHP + posSTCG20 + posSTCGSlab + posLTCG12_5 + posOS
	itr2["ScheduleBFLA"] = map[string]any{
		"Salary": map[string]any{
			"IncBFLA": map[string]any{
				"IncOfCurYrUndHeadFromCYLA":     salAfterCYLA,
				"IncOfCurYrAfterSetOffBFLosses": salAfterCYLA,
			},
		},
		"HP":           bflaHead(posHP),
		"STCG20Per":    bflaHead(posSTCG20),
		"STCG30Per":    bflaHead(0),
		"STCGAppRate":  bflaHead(posSTCGSlab),
		"STCGDTAARate": bflaHead(0),
		"LTCG12_5Per":  bflaHead(posLTCG12_5),
		"LTCGDTAARate": bflaHead(0),
		"OthSrcExclRaceHorse": map[string]any{
			"IncBFLA": map[string]any{
				"IncOfCurYrUndHeadFromCYLA":     posOS,
				"IncOfCurYrAfterSetOffBFLosses": posOS,
			},
		},
		"TotalBFLossSetOff": map[string]any{
			"TotBFLossSetoff": int64(0),
		},
		"IncomeOfCurrYrAftCYLABFLA": afterCYLABFLA,
	}

	totShortTerm := posSTCG20 + posSTCGSlab
	totLongTerm := posLTCG12_5
	totCG := totShortTerm + totLongTerm + posVDA
	totalTI := posSal + posHP + totCG + posOS
	balAfterLoss := maxInt64(0, totalTI-hpLossSetOffSal)
	splRateInc := posSTCG20 + posLTCG12_5 + posVDA
	gti := balAfterLoss
	dedVIA := tot.viaDeduction
	normalInc := maxInt64(0, gti-splRateInc)
	if dedVIA > normalInc {
		dedVIA = normalInc
	}
	totalIncome := maxInt64(0, gti-dedVIA)
	aggNormalInc := maxInt64(0, totalIncome-splRateInc)

	itr2["PartB-TI"] = map[string]any{
		"Salaries":     posSal,
		"IncomeFromHP": posHP,
		"CapGain": map[string]any{
			"ShortTerm": map[string]any{
				"ShortTerm20Per":       posSTCG20,
				"ShortTerm30Per":       int64(0),
				"ShortTermAppRate":     posSTCGSlab,
				"ShortTermSplRateDTAA": int64(0),
				"TotalShortTerm":       totShortTerm,
			},
			"LongTerm": map[string]any{
				"LongTerm12_5Per":     posLTCG12_5,
				"LongTermSplRateDTAA": int64(0),
				"TotalLongTerm":       totLongTerm,
			},
			"ShortTermLongTermTotal": totShortTerm + totLongTerm,
			"CapGains30Per115BBH":    posVDA,
			"TotalCapGains":          totCG,
		},
		"IncFromOS": map[string]any{
			"OtherSrcThanOwnRaceHorse": posOS,
			"IncChargblSplRate":        int64(0),
			"FromOwnRaceHorse":         int64(0),
			"TotIncFromOS":             posOS,
		},
		"TotalTI":                                  totalTI,
		"CurrentYearLoss":                          hpLossSetOffSal,
		"BalanceAfterSetoffLosses":                 balAfterLoss,
		"BroughtFwdLossesSetoff":                   int64(0),
		"GrossTotalIncome":                         gti,
		"IncChargeTaxSplRate111A112":               posSTCG20 + posLTCG12_5,
		"DeductionsUnderScheduleVIA":               dedVIA,
		"TotalIncome":                              totalIncome,
		"IncChargeableTaxSplRates":                 splRateInc,
		"NetAgricultureIncomeOrOtherIncomeForRate": int64(0),
		"AggregateIncome":                          aggNormalInc,
		"LossesOfCurrentYearCarriedFwd":            hpLossRem,
		"DeemedIncomeUs115JC":                      int64(0),
	}

	// Only populate PartB_TTI if not already present from a full portal JSON; populate taxes paid & bank details.
	if _, exists := itr2["PartB_TTI"]; !exists {
		totTDS := tot.tdsSal + tot.tdsOth
		totTaxesPaid := tot.advanceTax + totTDS + tot.selfAssessTax
		ftcTot := tot.ftcRelief90 + tot.ftcRelief91

		bankDtls := map[string]any{
			"BankDtlsFlag": "Y",
		}
		if len(prefillBanks) > 0 {
			bankDtls["AddtnlBankDetails"] = prefillBanks
		}
		assetFlag := "NO"
		if tot.hasForeignAsset {
			assetFlag = "YES"
		}

		compTax := map[string]any{
			"TaxPayableOnTI": map[string]any{
				"TaxAtNormalRatesOnAggrInc": int64(0),
				"TaxAtSpecialRates":         int64(0),
				"RebateOnAgriInc":           int64(0),
				"TaxPayableOnTotInc":        int64(0),
			},
			"Rebate87A":                           int64(0),
			"TaxPayableOnRebate":                  int64(0),
			"Surcharge25ofSI":                     int64(0),
			"SurchargeOnAboveCrore":               int64(0),
			"Surcharge25ofSIBeforeMarginal":       int64(0),
			"SurchargeOnAboveCroreBeforeMarginal": int64(0),
			"TotalSurcharge":                      int64(0),
			"EducationCess":                       int64(0),
			"GrossTaxLiability":                   int64(0),
			"GrossTaxPayable":                     int64(0),
			"CreditUS115JD":                       int64(0),
			"TaxPayAfterCreditUs115JD":            int64(0),
			"NetTaxLiability":                     int64(0),
			"IntrstPay": map[string]any{
				"IntrstPayUs234A":  int64(0),
				"IntrstPayUs234B":  int64(0),
				"IntrstPayUs234C":  int64(0),
				"LateFilingFee234F": int64(0),
				"TotalIntrstPay":   int64(0),
			},
			"AggregateTaxInterestLiability": int64(0),
		}
		if ftcTot > 0 {
			compTax["TaxRelief"] = map[string]any{
				"Section89":    int64(0),
				"Section90":    tot.ftcRelief90,
				"Section91":    tot.ftcRelief91,
				"TotTaxRelief": ftcTot,
			}
		}

		itr2["PartB_TTI"] = map[string]any{
			"TaxPayDeemedTotIncUs115JC":  int64(0),
			"Surcharge":                  int64(0),
			"HealthEduCess":              int64(0),
			"TotalTaxPayablDeemedTotInc": int64(0),
			"ComputationOfTaxLiability":  compTax,
			"TaxPaid": map[string]any{
				"TaxesPaid": map[string]any{
					"AdvanceTax":        tot.advanceTax,
					"TDS":               totTDS,
					"TCS":               int64(0),
					"SelfAssessmentTax": tot.selfAssessTax,
					"TotalTaxesPaid":    totTaxesPaid,
				},
				"BalTaxPayable": int64(0),
			},
			"Refund": map[string]any{
				"RefundDue":       int64(0),
				"BankAccountDtls": bankDtls,
			},
			"AssetOutIndiaFlag": assetFlag,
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
		return "9999"
	}
}

func normalizeCBDTCountryCode(code, country string) string {
	c := strings.TrimSpace(code)
	if c != "" && c != "99" {
		return c
	}
	return CBDTCountryCode(country)
}

func normalizeOwnerStatus(raw string) string {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case "OWNER", "BENEFICIAL_OWNER", "BENIFICIARY":
		return strings.ToUpper(strings.TrimSpace(raw))
	case "BENEFICIARY":
		return "BENIFICIARY"
	default:
		return "OWNER"
	}
}

func normalizeReliefSection(raw string) string {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case "90", "90A", "91":
		return strings.ToUpper(strings.TrimSpace(raw))
	default:
		return "90"
	}
}

func normalizeNatureOfEmployment(raw string) string {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case "CGOV", "SGOV", "PSU", "PE", "PESG", "PEPS", "PEO", "OTH":
		return strings.ToUpper(strings.TrimSpace(raw))
	default:
		return "OTH"
	}
}

func normalizeStateCode(raw string) string {
	s := strings.TrimSpace(raw)
	if len(s) == 1 && s[0] >= '1' && s[0] <= '9' {
		return "0" + s
	}
	if len(s) == 2 && s[0] >= '0' && s[0] <= '9' && s[1] >= '0' && s[1] <= '9' {
		return s
	}
	return "15" // Karnataka default if unspecified
}

func parseValidPin(raw string) (int64, bool) {
	s := strings.TrimSpace(raw)
	if !re6PinDigits.MatchString(s) {
		return 0, false
	}
	v, err := strconv.ParseInt(s, 10, 64)
	return v, err == nil
}

func mapCBDTTDSSection(sec string) string {
	s := strings.ToUpper(strings.TrimSpace(sec))
	switch s {
	case "194A", "94A":
		return "94A"
	case "194K", "94K":
		return "94K"
	case "194", "193", "195", "192A":
		return s
	case "194C", "94C":
		return "94C"
	case "194J", "194JB", "94J-B":
		return "94J-B"
	case "194JA", "94J-A":
		return "94J-A"
	case "194H", "94H":
		return "94H"
	case "194S", "94S":
		return "94S"
	case "194I", "194IB", "4IB":
		return "4IB"
	case "194IA", "4IA":
		return "4IA"
	case "194O", "94O":
		return "94O"
	case "194N", "94N":
		return "94N"
	case "194Q", "94Q":
		return "94Q"
	case "194R", "94R":
		return "94R"
	default:
		return "94A"
	}
}

func truncateStr(s string, maxLen int) string {
	s = strings.TrimSpace(s)
	if maxLen <= 0 {
		return s
	}
	runes := []rune(s)
	if len(runes) <= maxLen {
		return s
	}
	return strings.TrimSpace(string(runes[:maxLen]))
}

func splitAddressAL(addr, city string) (resNo, resName, road, loc string) {
	var parts []string
	for _, p := range strings.Split(addr, ",") {
		p = strings.TrimSpace(p)
		if p != "" {
			parts = append(parts, p)
		}
	}
	fallbackLoc := defaultStr(city, "Area")
	switch len(parts) {
	case 0:
		return "1", "Property", "", fallbackLoc
	case 1:
		return parts[0], parts[0], "", fallbackLoc
	case 2:
		return parts[0], parts[1], "", fallbackLoc
	case 3:
		return parts[0], parts[1], parts[2], fallbackLoc
	default:
		return parts[0], parts[1], parts[2], strings.Join(parts[3:], ", ")
	}
}

func firstPart(addr string) string {
	s := strings.TrimSpace(addr)
	if s == "" {
		return ""
	}
	if idx := strings.Index(s, ","); idx > 0 {
		s = strings.TrimSpace(s[:idx])
	}
	if len(s) > 50 {
		return s[:50]
	}
	return s
}

func r0(v float64) int64 {
	return int64(math.Round(v))
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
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
	return strings.TrimSpace(s)
}

func isRawPortalPrefillBase(base map[string]any) bool {
	if _, hasITR := base["ITR"]; hasITR {
		return false
	}
	for _, k := range []string{"personalInfo", "form24q", "form26as", "insights"} {
		if _, ok := base[k]; ok {
			return true
		}
	}
	return false
}

// buildRootFromRawPortalPrefill converts a raw CBDT e-Filing Portal "Download Pre-filled Data" JSON
// into a clean, schema-compliant {"ITR": {"<ITRKey>": {...}}} envelope carrying PersonalInfo,
// FilingStatus, Verification, Refund bank details, and TaxPayments (ScheduleIT).
func buildRootFromRawPortalPrefill(base map[string]any, form itrform.Form, ay AssessmentYear) (map[string]any, []map[string]any, []sections.EnrichedTaxPayment) {
	body := make(map[string]any)
	var banksOut []map[string]any
	var challansOut []sections.EnrichedTaxPayment
	var placeCity string

	partA := make(map[string]any)
	if pi, ok := base["personalInfo"].(map[string]any); ok {
		personalInfo := make(map[string]any)
		if name, ok := pi["assesseeName"].(map[string]any); ok {
			an := map[string]any{
				"SurNameOrOrgName": defaultStr(strVal(name["surNameOrOrgName"]), "ASSESSEE"),
			}
			if fn := strings.TrimSpace(strVal(name["firstName"])); fn != "" {
				an["FirstName"] = fn
			}
			if mn := strings.TrimSpace(strVal(name["middleName"])); mn != "" {
				an["MiddleName"] = mn
			}
			personalInfo["AssesseeName"] = an
		}
		if pan := strings.ToUpper(strings.TrimSpace(strVal(pi["pan"]))); pan != "" {
			personalInfo["PAN"] = pan
		}
		if dob := strings.TrimSpace(strVal(pi["dob"])); dob != "" {
			personalInfo["DOB"] = dob
		}
		status := strings.ToUpper(strings.TrimSpace(strVal(pi["status"])))
		if status != "I" && status != "H" {
			status = "I"
		}
		personalInfo["Status"] = status
		personalInfo["SecondaryAdd"] = "N"

		if rawAadhaar := strings.TrimSpace(strVal(pi["aadhaarCardNo"])); rawAadhaar != "" {
			if re12Digits.MatchString(rawAadhaar) {
				personalInfo["AadhaarCardNo"] = rawAadhaar
			} else if dec, err := base64.StdEncoding.DecodeString(rawAadhaar); err == nil && re12Digits.MatchString(strings.TrimSpace(string(dec))) {
				personalInfo["AadhaarCardNo"] = strings.TrimSpace(string(dec))
			}
		}

		// Map camelCase prefill address -> strict PascalCase CBDT Address.
		addrMap := map[string]any{
			"ResidenceNo":          "1",
			"LocalityOrArea":       "Area",
			"CityOrTownOrDistrict": "Bengaluru",
			"StateCode":            "15",
			"CountryCode":          "91",
			"CountryCodeMobile":    int64(91),
			"MobileNo":             int64(9999999999),
			"EmailAddress":         "user@example.com",
		}
		if addr, ok := pi["address"].(map[string]any); ok {
			if v := strings.TrimSpace(strVal(addr["residenceNo"])); v != "" {
				addrMap["ResidenceNo"] = v
			}
			if v := strings.TrimSpace(strVal(addr["residenceName"])); v != "" {
				addrMap["ResidenceName"] = v
			}
			if v := strings.TrimSpace(strVal(addr["roadOrStreet"])); v != "" {
				addrMap["RoadOrStreet"] = v
			}
			if v := strings.TrimSpace(strVal(addr["localityOrArea"])); v != "" {
				addrMap["LocalityOrArea"] = v
			}
			if v := strings.TrimSpace(strVal(addr["cityOrTownOrDistrict"])); v != "" {
				addrMap["CityOrTownOrDistrict"] = v
				placeCity = v
			}
			if v := strings.TrimSpace(strVal(addr["stateCode"])); v != "" {
				addrMap["StateCode"] = normalizeStateCode(v)
			}
			if v := strings.TrimSpace(strVal(addr["countryCode"])); v != "" {
				addrMap["CountryCode"] = v
			}
			if pin, ok := parseValidPin(strVal(addr["pinCode"])); ok {
				addrMap["PinCode"] = pin
			}
			if v := r0(numVal0(addr["countryCodeMobile"])); v > 0 {
				addrMap["CountryCodeMobile"] = v
			}
			if v := r0(numVal0(addr["mobileNo"])); v > 0 {
				addrMap["MobileNo"] = v
			}
			if v := r0(numVal0(addr["countryCodeMobileNoSec"])); v > 0 {
				addrMap["CountryCodeMobileNoSec"] = v
			}
			if v := r0(numVal0(addr["mobileNoSec"])); v > 0 {
				addrMap["MobileNoSec"] = v
			}
			if v := strings.TrimSpace(strVal(addr["emailAddress"])); v != "" {
				addrMap["EmailAddress"] = v
			}
			if v := strings.TrimSpace(strVal(addr["emailAddressSecondary"])); v != "" {
				addrMap["EmailAddressSec"] = v
			}
		}
		personalInfo["Address"] = addrMap
		partA["PersonalInfo"] = personalInfo

		// Build schema-compliant FilingStatus.
		resStatus := "RES"
		if fs, ok := pi["filingStatus"].(map[string]any); ok {
			if rs := strings.ToUpper(strings.TrimSpace(strVal(fs["residentialStatus"]))); rs == "RES" || rs == "NRI" || rs == "NOR" {
				resStatus = rs
			}
		}
		retSec := int64(11)
		seventhProv := "N"
		optOutNew := "N"
		if fs, ok := base["filingStatus"].(map[string]any); ok {
			if sec := r0(numVal0(fs["returnFileSec"])); sec >= 11 && sec <= 20 {
				retSec = sec
			}
			if sp := strings.ToUpper(strings.TrimSpace(strVal(fs["SeventhProvisio139"]))); sp == "Y" || sp == "N" {
				seventhProv = sp
			}
		}
		if f10, ok := base["form10IF"].(map[string]any); ok {
			if strings.EqualFold(strings.TrimSpace(strVal(f10["newTaxRegime"])), "Y") {
				optOutNew = "Y"
			}
		}
		compDir := "N"
		unlisted := "N"
		if last, ok := base["lastFiledITR"].(map[string]any); ok {
			if v := strings.ToUpper(strings.TrimSpace(strVal(last["compDirectorPrvYrFlg"]))); v == "Y" || v == "N" {
				compDir = v
			}
			if v := strings.ToUpper(strings.TrimSpace(strVal(last["heldUnlistedEqShrPrYrFlg"]))); v == "Y" || v == "N" {
				unlisted = v
			}
		}
		partA["FilingStatus"] = map[string]any{
			"ReturnFileSec":            retSec,
			"OptOutNewTaxRegime":       optOutNew,
			"SeventhProvisio139":       seventhProv,
			"ResidentialStatus":        resStatus,
			"FiiFpiFlag":               "N",
			"CompDirectorPrvYrFlg":     compDir,
			"HeldUnlistedEqShrPrYrFlg": unlisted,
			"ItrFilingDueDate":         fmt.Sprintf("%d-07-31", ay.StartYear),
		}
	}
	if len(partA) > 0 {
		body["PartA_GEN1"] = partA
	}

	// Map Verification to strict PascalCase schema keys.
	if ver, ok := base["verification"].(map[string]any); ok {
		declOut := map[string]any{
			"AssesseeVerName": "ASSESSEE",
			"FatherName":      "FATHER",
			"AssesseeVerPAN":  "AAAAA0000A",
		}
		if decl, ok := ver["declaration"].(map[string]any); ok {
			if v := strings.TrimSpace(strVal(decl["assesseeVerName"])); v != "" {
				declOut["AssesseeVerName"] = v
			}
			if v := strings.TrimSpace(strVal(decl["fatherName"])); v != "" {
				declOut["FatherName"] = v
			}
			if v := strings.ToUpper(strings.TrimSpace(strVal(decl["assesseeVerPAN"]))); v != "" {
				declOut["AssesseeVerPAN"] = v
			}
		}
		capStr := strings.ToUpper(strings.TrimSpace(strVal(ver["capacity"])))
		switch capStr {
		case "S", "R", "K", "A":
		default:
			capStr = "S"
		}
		verMap := map[string]any{
			"Declaration": declOut,
			"Capacity":    capStr,
			"Date":        time.Now().Format("2006-01-02"),
		}
		if placeCity != "" {
			verMap["Place"] = placeCity
		}
		body["Verification"] = verMap
	}

	// Extract bank accounts for PartB_TTI.Refund.BankAccountDtls.
	if banksRaw, ok := base["bankAccountDtls"].([]any); ok {
		for _, grp := range banksRaw {
			gm, ok := grp.(map[string]any)
			if !ok {
				continue
			}
			addArr, ok := gm["addtnlBankDetails"].([]any)
			if !ok {
				continue
			}
			for _, bItem := range addArr {
				bm, ok := bItem.(map[string]any)
				if !ok {
					continue
				}
				ifsc := strings.ToUpper(strings.TrimSpace(strVal(bm["ifsccode"])))
				bName := strings.TrimSpace(strVal(bm["bankName"]))
				accNo := strings.TrimSpace(strVal(bm["bankAccountNo"]))
				accType := strings.ToUpper(strings.TrimSpace(strVal(bm["AccountType"])))
				switch accType {
				case "SB", "CA", "CC", "OD", "NRO", "CGAS", "OTH":
				default:
					accType = "SB"
				}
				useRef := strings.ToLower(strings.TrimSpace(strVal(bm["useForRefund"])))
				if useRef != "true" {
					useRef = "false"
				}
				if ifsc != "" && bName != "" && accNo != "" {
					banksOut = append(banksOut, map[string]any{
						"IFSCCode":      ifsc,
						"BankName":      bName,
						"BankAccountNo": accNo,
						"AccountType":   accType,
						"UseForRefund":  useRef,
					})
				}
			}
		}
	}

	// Extract self-assessment / advance tax challans from form26as.taxPayments.
	if f26, ok := base["form26as"].(map[string]any); ok {
		if tpWrap, ok := f26["taxPayments"].(map[string]any); ok {
			if tpArr, ok := tpWrap["taxPayment"].([]any); ok {
				for _, it := range tpArr {
					m, ok := it.(map[string]any)
					if !ok {
						continue
					}
					amt := numVal0(m["amt"])
					if amt <= 0 {
						continue
					}
					tp := sections.EnrichedTaxPayment{
						PaymentType:   "Self-Assessment Tax",
						BSRCode:       strings.TrimSpace(strVal(m["bsrCode"])),
						ChallanSerial: strings.TrimSpace(strVal(m["srlNoOfChaln"])),
						AmountINR:     amt,
					}
					if dt, err := time.Parse("2006-01-02", strings.TrimSpace(strVal(m["dateDep"]))); err == nil {
						tp.DateOfDeposit = dt
						tp.HasDate = true
					}
					challansOut = append(challansOut, tp)
				}
			}
		}
	}

	return map[string]any{
		"ITR": map[string]any{
			form.JSONKey(): body,
		},
	}, banksOut, challansOut
}
