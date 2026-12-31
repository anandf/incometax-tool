package itrjson

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/anandf/incometax-tool/internal/itrform"
	"github.com/xuri/excelize/v2"
)

// Severity indicates the criticality of a verification finding.
type Severity string

const (
	SeverityError   Severity = "ERROR"
	SeverityWarning Severity = "WARNING"
	SeverityInfo    Severity = "INFO"
)

// Finding describes a single offline verification issue, warning, or reminder.
type Finding struct {
	Severity Severity
	Section  string
	Path     string
	Message  string
}

// VerifyOptions configures offline verification of an ITR-1/2/3/4 JSON file.
type VerifyOptions struct {
	JSONPath             string
	Form                 itrform.Form   // Empty or Auto detects ITR1..ITR4 inside the JSON.
	AY                   AssessmentYear // Zero value defaults to CurrentAY(time.Now()).
	WorkbookPath         string         // Optional .xlsx workbook for cross-checking totals.
	SchemaPath           string         // Optional CBDT JSON Schema file (or auto-discovered from cache/schemas dir).
	CacheDir             string         // Optional override for schema cache directory.
	DisableBundledSchema bool           // When true, skip auto-discovering repository schemas/<AY>/ files.
}

// VerifyResult contains the outcome and findings of offline verification.
type VerifyResult struct {
	Form             itrform.Form
	AY               AssessmentYear
	JSONPath         string
	SchemaUsed       string
	WorkbookVerified bool
	Findings         []Finding
}

// Count returns the number of findings matching sev.
func (r *VerifyResult) Count(sev Severity) int {
	n := 0
	for _, f := range r.Findings {
		if f.Severity == sev {
			n++
		}
	}
	return n
}

// Passed reports whether verification finished with zero ERROR findings.
func (r *VerifyResult) Passed() bool {
	return r.Count(SeverityError) == 0
}

var (
	rePAN  = regexp.MustCompile(`^[A-Z]{5}[0-9]{4}[A-Z]$`)
	reTAN  = regexp.MustCompile(`^[A-Z]{4}[0-9]{5}[A-Z]$`)
	reISIN = regexp.MustCompile(`^IN[A-Z0-9]{10}$`)
)

// Verify runs offline Layer 1 ITR-1/2/3/4 rule & consistency checks, optional Excel workbook
// reconciliation, and optional Layer 2 CBDT JSON Schema validation.
func Verify(opts VerifyOptions) (*VerifyResult, error) {
	if strings.TrimSpace(opts.JSONPath) == "" {
		return nil, fmt.Errorf("JSON input path is required")
	}
	ay := opts.AY
	if ay.IsZero() {
		ay = CurrentAY(time.Now())
	}

	raw, err := os.ReadFile(opts.JSONPath)
	if err != nil {
		return nil, fmt.Errorf("read JSON %q: %w", opts.JSONPath, err)
	}

	res := &VerifyResult{
		AY:       ay,
		JSONPath: opts.JSONPath,
	}
	add := func(sev Severity, sec, path, msg string) {
		res.Findings = append(res.Findings, Finding{
			Severity: sev, Section: sec, Path: path, Message: msg,
		})
	}

	var root map[string]any
	if err := json.Unmarshal(raw, &root); err != nil {
		add(SeverityError, "JSON", "$", fmt.Sprintf("invalid JSON syntax: %v", err))
		return res, nil
	}

	itr, ok := root["ITR"].(map[string]any)
	if !ok {
		add(SeverityError, "Envelope", "$.ITR", "missing root ITR object")
		return res, nil
	}

	// Detect or enforce ITR form key.
	var detectedForm itrform.Form
	var body map[string]any
	for _, cand := range []itrform.Form{itrform.ITR1, itrform.ITR2, itrform.ITR3, itrform.ITR4} {
		if m, ok := itr[cand.JSONKey()].(map[string]any); ok {
			detectedForm = cand
			body = m
			break
		}
	}
	if body == nil {
		add(SeverityError, "Envelope", "$.ITR", "missing ITR1, ITR2, ITR3, or ITR4 object")
		return res, nil
	}

	if opts.Form != "" && opts.Form != itrform.Auto && opts.Form != detectedForm {
		add(SeverityError, "Envelope", "$.ITR."+detectedForm.JSONKey(),
			fmt.Sprintf("JSON contains %s, which does not match requested --form %s", detectedForm, opts.Form))
	}
	res.Form = detectedForm
	prefix := "$.ITR." + detectedForm.JSONKey()

	// 1. Form metadata & Assessment Year check.
	metaKey := detectedForm.FormMetaKey()
	if fm, ok := body[metaKey].(map[string]any); ok {
		gotAY := strings.TrimSpace(strVal(fm["AssessmentYear"]))
		if gotAY == "" {
			add(SeverityError, "Envelope", prefix+"."+metaKey+".AssessmentYear", "missing AssessmentYear")
		} else {
			parsedAY, err := ParseAY(gotAY, time.Now())
			if err != nil || parsedAY.StartYear != ay.StartYear {
				add(SeverityError, "Envelope", prefix+"."+metaKey+".AssessmentYear",
					fmt.Sprintf("AssessmentYear %q does not match expected %s (CBDT code %s)", gotAY, ay.Display(), ay.CBDTCode()))
			}
		}
	} else {
		add(SeverityError, "Envelope", prefix+"."+metaKey, fmt.Sprintf("missing %s metadata object", metaKey))
	}

	// 2. Personal info / portal mandatory sections.
	if pGen, ok := body["PartA_GEN1"].(map[string]any); !ok {
		add(SeverityWarning, "Envelope", prefix+".PartA_GEN1", "missing PartA_GEN1 (PAN/personal details) — merge with portal Pre-filled JSON before uploading")
	} else if pan := findStrDeep(pGen, "PAN"); pan != "" && !rePAN.MatchString(strings.ToUpper(pan)) {
		add(SeverityError, "Envelope", prefix+".PartA_GEN1.PAN", fmt.Sprintf("invalid PAN format %q", pan))
	}
	if _, ok := body["PartB_TTI"]; !ok {
		add(SeverityWarning, "Envelope", prefix+".PartB_TTI", "missing PartB_TTI (final tax computation) — open in CBDT ITR Utility to auto-compute before filing")
	}
	if _, ok := body["Verification"]; !ok {
		add(SeverityWarning, "Envelope", prefix+".Verification", "missing Verification block — required before portal upload")
	}

	// 3. Form-specific checks.
	switch detectedForm {
	case itrform.ITR1, itrform.ITR4:
		verifySimplifiedForm(detectedForm, body, prefix, add)
	case itrform.ITR2:
		verifyScheduleS(body, prefix, add)
		verifyScheduleOS(body, prefix, add)
		verifyScheduleFA(body, prefix, ay, add)
		verifyScheduleFSIAndTR1(body, prefix, add)
		verifyScheduleCG(body, prefix, add)
		verifyScheduleVDA(body, prefix, add)
	case itrform.ITR3:
		verifyScheduleS(body, prefix, add)
		verifyScheduleOS(body, prefix, add)
		verifyScheduleFA(body, prefix, ay, add)
		verifyScheduleFSIAndTR1(body, prefix, add)
		verifyScheduleCG(body, prefix, add)
		verifyScheduleVDA(body, prefix, add)
		verifyRegularBP(body, prefix, add)
	}

	// 4. Optional Excel workbook reconciliation.
	if strings.TrimSpace(opts.WorkbookPath) != "" {
		if err := reconcileWithWorkbook(opts.WorkbookPath, detectedForm, body, prefix, add); err != nil {
			add(SeverityError, "Workbook", opts.WorkbookPath, fmt.Sprintf("workbook reconciliation failed: %v", err))
		} else {
			res.WorkbookVerified = true
		}
	}

	// 5. Optional Layer 2 CBDT JSON Schema validation.
	schemaPath := strings.TrimSpace(opts.SchemaPath)
	if schemaPath == "" {
		schemaName := fmt.Sprintf("%s_%s.json", detectedForm.JSONKey(), ay.Short())
		var candidates []string
		cacheDir := strings.TrimSpace(opts.CacheDir)
		if cacheDir == "" {
			if dir, err := os.UserCacheDir(); err == nil {
				cacheDir = filepath.Join(dir, "incometax-tool", "schemas")
			}
		}
		if cacheDir != "" {
			candidates = append(candidates,
				filepath.Join(cacheDir, schemaName),
				filepath.Join(cacheDir, ay.Short(), schemaName),
			)
		}
		if !opts.DisableBundledSchema {
			candidates = append(candidates,
				filepath.Join("schemas", ay.Short(), schemaName),
				filepath.Join("schemas", schemaName),
			)
			if exe, err := os.Executable(); err == nil {
				exeDir := filepath.Dir(exe)
				candidates = append(candidates,
					filepath.Join(exeDir, "schemas", ay.Short(), schemaName),
					filepath.Join(exeDir, "schemas", schemaName),
				)
			}
		}
		for _, cand := range candidates {
			if info, err := os.Stat(cand); err == nil && !info.IsDir() {
				schemaPath = cand
				break
			}
		}
	}
	if schemaPath != "" {
		schemaBytes, err := os.ReadFile(schemaPath)
		if err != nil {
			return nil, fmt.Errorf("read schema file %q: %w", schemaPath, err)
		}
		sFindings, err := ValidateAgainstSchema(raw, schemaBytes)
		if err != nil {
			return nil, err
		}
		res.SchemaUsed = schemaPath
		res.Findings = append(res.Findings, sFindings...)
	} else {
		add(SeverityInfo, "Schema", "$", fmt.Sprintf("no CBDT JSON Schema supplied (pass --schema <file.json> or place %s_%s.json in schemas/%s/ or cache dir for strict schema validation)", detectedForm.JSONKey(), ay.Short(), ay.Short()))
	}

	return res, nil
}

type addFindingFn func(sev Severity, sec, path, msg string)

func verifySimplifiedForm(form itrform.Form, body map[string]any, prefix string, add addFindingFn) {
	if _, hasFA := body["ScheduleFA"]; hasFA {
		add(SeverityError, "Eligibility", prefix+".ScheduleFA", fmt.Sprintf("%s cannot include Foreign Assets (ScheduleFA); use ITR-2 or ITR-3", form))
	}
	if _, hasFSI := body["ScheduleFSI"]; hasFSI {
		add(SeverityError, "Eligibility", prefix+".ScheduleFSI", fmt.Sprintf("%s cannot include Foreign Source Income (ScheduleFSI); use ITR-2 or ITR-3", form))
	}
	if _, hasVDA := body["ScheduleVDA"]; hasVDA {
		add(SeverityError, "Eligibility", prefix+".ScheduleVDA", fmt.Sprintf("%s cannot include Virtual Digital Assets (ScheduleVDA); use ITR-2 or ITR-3", form))
	}
	if inc, ok := body["IncomeDeductions"].(map[string]any); ok {
		if ti := numVal0(inc["TotalIncome"]); ti > itrform.SimplifiedIncomeCap {
			add(SeverityError, "Eligibility", prefix+".IncomeDeductions.TotalIncome",
				fmt.Sprintf("%s TotalIncome (₹%.0f) exceeds ₹50,00,000 limit; use ITR-2 or ITR-3", form, ti))
		}
		if stdDed := numVal0(inc["DeductionUs16ia"]); stdDed > 75000 {
			add(SeverityWarning, "IncomeDeductions", prefix+".IncomeDeductions.DeductionUs16ia",
				fmt.Sprintf("Standard deduction %.0f exceeds ₹75,000 cap (New Regime)", stdDed))
		}
	}
	if ltcg, ok := body["LTCG112A"].(map[string]any); ok {
		if gain := numVal0(ltcg["LongCapGain112A"]); gain > itrform.SimplifiedLTCG112ACap {
			add(SeverityError, "Eligibility", prefix+".LTCG112A.LongCapGain112A",
				fmt.Sprintf("%s LTCG u/s 112A (₹%.0f) exceeds ₹1,25,000 limit; use ITR-2 or ITR-3", form, gain))
		}
	}
	verifyTDSArray(body, prefix, "TDSonSalaries", "TDSonSalary", add)
	verifyTDSArray(body, prefix, "TDSonOthThanSals", "TDSonOthThanSal", add)

	if form == itrform.ITR4 {
		verifyPresumptiveBP(body, prefix, add)
	}
}

func verifyPresumptiveBP(body map[string]any, prefix string, add addFindingFn) {
	bp, ok := body["ScheduleBP"].(map[string]any)
	if !ok {
		return
	}
	if ad, ok := bp["PersumptiveInc44AD"].(map[string]any); ok {
		bank := numVal0(ad["GrsTrnOverBank"])
		cash := numVal0(ad["GrsTrnOverAnyOthMode"])
		tot := numVal0(ad["TotGrsTrnOver"])
		decl := numVal0(ad["TotPersumptiveInc44AD"])
		if tot > 30000000 {
			add(SeverityError, "ScheduleBP", prefix+".ScheduleBP.PersumptiveInc44AD.TotGrsTrnOver",
				fmt.Sprintf("Sec 44AD turnover (₹%.0f) exceeds ₹3 Crore limit", tot))
		}
		minFloor := bank*0.06 + cash*0.08
		if tot > 0 && decl+1 < minFloor {
			add(SeverityError, "ScheduleBP", prefix+".ScheduleBP.PersumptiveInc44AD.TotPersumptiveInc44AD",
				fmt.Sprintf("Sec 44AD declared income (₹%.0f) is below statutory floor 6%%/8%% (₹%.0f)", decl, minFloor))
		}
	}
	if ada, ok := bp["PersumptiveInc44ADA"].(map[string]any); ok {
		rec := numVal0(ada["GrsReceipt"])
		decl := numVal0(ada["TotPersumptiveInc44ADA"])
		if rec > 7500000 {
			add(SeverityError, "ScheduleBP", prefix+".ScheduleBP.PersumptiveInc44ADA.GrsReceipt",
				fmt.Sprintf("Sec 44ADA gross receipts (₹%.0f) exceed ₹75 Lakh limit", rec))
		}
		if rec > 0 && decl+1 < rec*0.50 {
			add(SeverityError, "ScheduleBP", prefix+".ScheduleBP.PersumptiveInc44ADA.TotPersumptiveInc44ADA",
				fmt.Sprintf("Sec 44ADA declared income (₹%.0f) is below 50%% statutory floor (₹%.0f)", decl, rec*0.50))
		}
	}
}

func verifyRegularBP(body map[string]any, prefix string, add addFindingFn) {
	bp, ok := body["ScheduleBP"].(map[string]any)
	if !ok {
		return
	}
	turn := numVal0(bp["TotalTurnover"])
	exp := numVal0(bp["TotalExpenses"])
	profit := numVal0(bp["NetProfitFromBP"])
	if exp > 0 && math.Abs((turn-exp)-profit) > 2 {
		add(SeverityError, "ScheduleBP", prefix+".ScheduleBP.NetProfitFromBP",
			fmt.Sprintf("NetProfitFromBP (%.0f) != TotalTurnover (%.0f) - TotalExpenses (%.0f)", profit, turn, exp))
	}
}

func verifyTDSArray(body map[string]any, prefix, objKey, arrKey string, add addFindingFn) {
	tdsObj, ok := body[objKey].(map[string]any)
	if !ok {
		return
	}
	arr, ok := tdsObj[arrKey].([]any)
	if !ok {
		return
	}
	for i, item := range arr {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if det, ok := m["EmployerOrDeductorOrCollectDetl"].(map[string]any); ok {
			if tan := strings.ToUpper(strVal(det["TAN"])); tan != "" && !reTAN.MatchString(tan) {
				add(SeverityError, objKey, fmt.Sprintf("%s.%s.%s[%d].TAN", prefix, objKey, arrKey, i), fmt.Sprintf("invalid deductor TAN %q", tan))
			}
		}
		if tan := strings.ToUpper(strVal(m["TANOfDeductor"])); tan != "" && !reTAN.MatchString(tan) {
			add(SeverityError, objKey, fmt.Sprintf("%s.%s.%s[%d].TANOfDeductor", prefix, objKey, arrKey, i), fmt.Sprintf("invalid deductor TAN %q", tan))
		}
	}
}

func verifyScheduleS(body map[string]any, prefix string, add addFindingFn) {
	schedS, ok := body["ScheduleS"].(map[string]any)
	if !ok {
		return
	}
	if salArr, ok := schedS["Salaries"].([]any); ok {
		var sumGross float64
		for i, item := range salArr {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			p := fmt.Sprintf("%s.ScheduleS.Salaries[%d]", prefix, i)
			if tan := strings.ToUpper(strVal(m["TANofEmployer"])); tan != "" && !reTAN.MatchString(tan) {
				add(SeverityError, "ScheduleS", p+".TANofEmployer", fmt.Sprintf("invalid employer TAN %q", tan))
			}
			if sObj, ok := m["Salarys"].(map[string]any); ok {
				g := numVal0(sObj["Salary"]) + numVal0(sObj["ValueOfPerquisites"]) + numVal0(sObj["ProfitsinLieuOfSalary"])
				if declared := numVal0(sObj["GrossSalary"]); declared > 0 && math.Abs(declared-g) > 2 {
					add(SeverityError, "ScheduleS", p+".Salarys.GrossSalary", fmt.Sprintf("GrossSalary %.0f != 17(1)+17(2)+17(3) (%.0f)", declared, g))
				}
				sumGross += g
			}
		}
		if totGross := numVal0(schedS["TotalGrossSalary"]); totGross > 0 && math.Abs(totGross-sumGross) > 2 {
			add(SeverityError, "ScheduleS", prefix+".ScheduleS.TotalGrossSalary", fmt.Sprintf("TotalGrossSalary %.0f != sum of employers (%.0f)", totGross, sumGross))
		}
	}
	stdDed := numVal0(schedS["DeductionUnderSection16ia"])
	if stdDed == 0 {
		stdDed = numVal0(schedS["DeductionUs16ia"])
	}
	if stdDed > 75000 {
		add(SeverityWarning, "ScheduleS", prefix+".ScheduleS.DeductionUnderSection16ia", fmt.Sprintf("Standard deduction %.0f exceeds ₹75,000 cap (New Regime)", stdDed))
	}
	verifyTDSArray(body, prefix, "ScheduleTDS1", "TDSonSalary", add)
	verifyTDSArray(body, prefix, "TDSonSalaries", "TDSonSalary", add)
}

func verifyScheduleOS(body map[string]any, prefix string, add addFindingFn) {
	schedOS, ok := body["ScheduleOS"].(map[string]any)
	if !ok {
		return
	}
	inc, ok := schedOS["IncOthThanOwnRaceHorse"].(map[string]any)
	if !ok {
		return
	}
	sav := numVal0(inc["IntrstFrmSavingBank"])
	if sav == 0 {
		sav = numVal0(inc["IntrstFrmSavngBank"])
	}
	if sav < 0 {
		add(SeverityError, "ScheduleOS", prefix+".ScheduleOS.IncOthThanOwnRaceHorse.IntrstFrmSavingBank", "savings bank interest cannot be negative")
	}
	if fd := numVal0(inc["IntrstFrmTermDeposit"]); fd < 0 {
		add(SeverityError, "ScheduleOS", prefix+".ScheduleOS.IncOthThanOwnRaceHorse.IntrstFrmTermDeposit", "term deposit interest cannot be negative")
	}
	divGross := numVal0(inc["DividendGross"])
	if bbda, ok := schedOS["DividendIncUs115BBDA"].(map[string]any); ok {
		if dtMap, ok := bbda["DateRange"].(map[string]any); ok {
			bucketSum := numVal0(dtMap["Upto15Of6"]) + numVal0(dtMap["Upto15Of9"]) +
				numVal0(dtMap["Up16Of9To15Of12"]) + numVal0(dtMap["Up16Of12To15Of3"]) + numVal0(dtMap["Up16Of3To31Of3"])
			if math.Abs(divGross-bucketSum) > 2 {
				add(SeverityError, "ScheduleOS", prefix+".ScheduleOS.DividendIncUs115BBDA.DateRange",
					fmt.Sprintf("sum of 5 advance-tax dividend buckets (%.0f) != DividendGross (%.0f)", bucketSum, divGross))
			}
		}
	} else if dtMap, ok := inc["DividendIncDt"].(map[string]any); ok {
		bucketSum := numVal0(dtMap["UpTo15Of6"]) + numVal0(dtMap["UpTo15Of9"]) +
			numVal0(dtMap["UpTo15Of12"]) + numVal0(dtMap["UpTo15Of3"]) + numVal0(dtMap["UpTo31Of3"])
		if math.Abs(divGross-bucketSum) > 2 {
			add(SeverityError, "ScheduleOS", prefix+".ScheduleOS.IncOthThanOwnRaceHorse.DividendIncDt",
				fmt.Sprintf("sum of 5 advance-tax dividend buckets (%.0f) != DividendGross (%.0f)", bucketSum, divGross))
		}
	} else if divGross > 0 {
		add(SeverityWarning, "ScheduleOS", prefix+".ScheduleOS.DividendIncUs115BBDA", "DividendGross > 0 but 5 advance-tax quarterly buckets are missing")
	}
	verifyTDSArray(body, prefix, "ScheduleTDS2", "TDSOthThanSalaryDtls", add)
	verifyTDSArray(body, prefix, "TDSonOthThanSals", "TDSonOthThanSal", add)
}

func verifyScheduleFA(body map[string]any, prefix string, ay AssessmentYear, add addFindingFn) {
	schedFA, ok := body["ScheduleFA"].(map[string]any)
	if !ok {
		return
	}
	arrKey := "DtlsForeignEquityDebtInterest"
	arr, ok := schedFA[arrKey].([]any)
	if !ok {
		arrKey = "DetailsOfEquityAndDebtInterest"
		arr, ok = schedFA[arrKey].([]any)
		if !ok {
			return
		}
	}
	cyEnd := time.Date(ay.CalendarYearForFA(), time.December, 31, 0, 0, 0, 0, time.UTC)

	for i, item := range arr {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		p := fmt.Sprintf("%s.ScheduleFA.%s[%d]", prefix, arrKey, i)
		cCode := strings.TrimSpace(strVal(m["CountryCodeExcludingIndia"]))
		if cCode == "" {
			cCode = strings.TrimSpace(strVal(m["CountryNameExcludingIndia"]))
		}
		if cCode == "" {
			add(SeverityError, "ScheduleFA", p+".CountryCodeExcludingIndia", "missing CBDT country code")
		}
		if strings.TrimSpace(strVal(m["NameOfEntity"])) == "" {
			add(SeverityError, "ScheduleFA", p+".NameOfEntity", "missing entity name")
		}
		if strings.TrimSpace(strVal(m["AddressOfEntity"])) == "" {
			add(SeverityWarning, "ScheduleFA", p+".AddressOfEntity", "missing entity address (required by CBDT portal)")
		}
		acqStr := strings.TrimSpace(strVal(m["InterestAcquiringDate"]))
		if acqStr == "" {
			acqStr = strings.TrimSpace(strVal(m["InterestAcqDate"]))
		}
		if acqStr != "" {
			if dt, err := time.Parse("2006-01-02", acqStr); err != nil {
				add(SeverityError, "ScheduleFA", p+".InterestAcquiringDate", fmt.Sprintf("invalid date %q (expected YYYY-MM-DD)", acqStr))
			} else if dt.After(cyEnd) {
				add(SeverityError, "ScheduleFA", p+".InterestAcquiringDate",
					fmt.Sprintf("acquisition date %s is after Schedule FA calendar year end %s for %s", acqStr, cyEnd.Format("2006-01-02"), ay.Display()))
			}
		} else {
			add(SeverityError, "ScheduleFA", p+".InterestAcquiringDate", "missing acquisition date")
		}

		initV := numVal0(m["InitialValOfInvstmnt"])
		peakV := numVal0(m["PeakBalanceDuringPeriod"])
		closeV := numVal0(m["ClosingBalance"])
		if initV < 0 || peakV < 0 || closeV < 0 {
			add(SeverityError, "ScheduleFA", p, "Initial/Peak/Closing values cannot be negative")
		}
		if peakV < closeV {
			add(SeverityWarning, "ScheduleFA", p+".PeakBalanceDuringPeriod",
				fmt.Sprintf("Peak balance (%.0f) is less than Closing balance (%.0f)", peakV, closeV))
		}
	}
}

func verifyScheduleFSIAndTR1(body map[string]any, prefix string, add addFindingFn) {
	var fsiRelief float64
	hasFSI := false
	if fsi, ok := body["ScheduleFSI"].(map[string]any); ok {
		hasFSI = true
		if arr, ok := fsi["ScheduleFSIDtls"].([]any); ok {
			for i, item := range arr {
				m, ok := item.(map[string]any)
				if !ok {
					continue
				}
				p := fmt.Sprintf("%s.ScheduleFSI.ScheduleFSIDtls[%d]", prefix, i)
				var paid, relief float64
				if cw, ok := m["TotalCountryWise"].(map[string]any); ok {
					paid = numVal0(cw["TaxPaidOutsideInd"])
					relief = numVal0(cw["TaxReliefinInd"])
				} else {
					paid = numVal0(m["TaxPaidOutsideIndia"])
					relief = numVal0(m["TaxReliefOutsideIndia"])
				}
				if relief > paid+1 {
					add(SeverityError, "ScheduleFSI", p+".TaxReliefOutsideIndia",
						fmt.Sprintf("tax relief claimed (%.0f) exceeds foreign tax paid (%.0f)", relief, paid))
				}
				fsiRelief += relief
			}
		}
	}
	var trRelief float64
	hasTR1 := false
	if tr1, ok := body["ScheduleTR1"].(map[string]any); ok {
		hasTR1 = true
		if _, hasNew := tr1["TotalTaxReliefOutsideIndia"]; hasNew {
			trRelief = numVal0(tr1["TotalTaxReliefOutsideIndia"])
		} else {
			trRelief = numVal0(tr1["TotalTaxRelief"])
		}
	}
	if hasFSI && hasTR1 && math.Abs(fsiRelief-trRelief) > 2 {
		add(SeverityError, "ScheduleTR1", prefix+".ScheduleTR1.TotalTaxReliefOutsideIndia",
			fmt.Sprintf("ScheduleTR1 TotalTaxReliefOutsideIndia (%.0f) != sum of ScheduleFSI TaxReliefinInd (%.0f)", trRelief, fsiRelief))
	}
	if trRelief > 0 {
		add(SeverityInfo, "ScheduleTR1", prefix+".ScheduleTR1", "Foreign Tax Credit claimed: ensure Form 67 is filed on the e-Filing portal before submitting return")
	}
}

func verifyScheduleCG(body map[string]any, prefix string, add addFindingFn) {
	if cg, ok := body["ScheduleCGFor23"].(map[string]any); ok {
		if st, ok := cg["ShortTermCapGainFor23"].(map[string]any); ok {
			if _, hasOld := st["EquityMFonSTT111APre23Jul"]; hasOld {
				sum := numVal0(st["EquityMFonSTT111APre23Jul"]) + numVal0(st["EquityMFonSTT111APost23Jul"]) + numVal0(st["ShortTermCapGainSlab"])
				if tot := numVal0(st["TotalSTCG"]); tot != 0 && math.Abs(tot-sum) > 2 {
					add(SeverityError, "ScheduleCG", prefix+".ScheduleCGFor23.ShortTermCapGainFor23.TotalSTCG",
						fmt.Sprintf("TotalSTCG (%.0f) != sum of STCG components (%.0f)", tot, sum))
				}
			}
			verifyLandBuildDetails(st, prefix+".ScheduleCGFor23.ShortTermCapGainFor23", add)
		}
		if lt, ok := cg["LongTermCapGain23"].(map[string]any); ok {
			if _, hasOld := lt["SaleOfEquity112APre23Jul"]; hasOld {
				sum := numVal0(lt["SaleOfEquity112APre23Jul"]) + numVal0(lt["SaleOfEquity112APost23Jul"]) +
					numVal0(lt["SaleOfOtherAssets112Pre23Jul"]) + numVal0(lt["SaleOfOtherAssets112Post23Jul"]) +
					numVal0(lt["LongTermCapGainOther"])
				if tot := numVal0(lt["TotalLTCG"]); tot != 0 && math.Abs(tot-sum) > 2 {
					add(SeverityError, "ScheduleCG", prefix+".ScheduleCGFor23.LongTermCapGain23.TotalLTCG",
						fmt.Sprintf("TotalLTCG (%.0f) != sum of LTCG components (%.0f)", tot, sum))
				}
			}
			verifyLandBuildDetails(lt, prefix+".ScheduleCGFor23.LongTermCapGain23", add)
		}
	}
	if s112a, ok := body["Schedule112A"].(map[string]any); ok {
		if arr, ok := s112a["Schedule112ADtls"].([]any); ok {
			for i, item := range arr {
				m, ok := item.(map[string]any)
				if !ok {
					continue
				}
				p := fmt.Sprintf("%s.Schedule112A.Schedule112ADtls[%d]", prefix, i)
				if isin := strings.ToUpper(strVal(m["ISINCode"])); isin != "" && isin != "INNOTREQUIRD" && !reISIN.MatchString(isin) {
					add(SeverityError, "Schedule112A", p+".ISINCode", fmt.Sprintf("invalid Indian ISIN %q (expected ^IN[A-Z0-9]{10}$)", isin))
				}
				fvc := numVal0(m["TotSaleValue"])
				if fvc == 0 {
					fvc = numVal0(m["FullValueConsd"])
				}
				ded := numVal0(m["TotalDeductions"])
				bal := numVal0(m["Balance"])
				if math.Abs((fvc-ded)-bal) > 2 {
					add(SeverityError, "Schedule112A", p+".Balance",
						fmt.Sprintf("Balance (%.0f) != TotSaleValue (%.0f) - TotalDeductions (%.0f)", bal, fvc, ded))
				}
			}
		}
	}
}

func verifyLandBuildDetails(parent map[string]any, pathPrefix string, add addFindingFn) {
	lb, ok := parent["SaleofLandBuild"].(map[string]any)
	if !ok {
		return
	}
	arr, ok := lb["SaleofLandBuildDtls"].([]any)
	if !ok {
		return
	}
	for i, item := range arr {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		p := fmt.Sprintf("%s.SaleofLandBuild.SaleofLandBuildDtls[%d]", pathPrefix, i)
		if pan := strings.ToUpper(strings.TrimSpace(strVal(m["BuyerPAN"]))); pan != "" && !rePAN.MatchString(pan) {
			add(SeverityError, "ScheduleCG", p+".BuyerPAN", fmt.Sprintf("invalid buyer PAN %q", pan))
		}
		acqStr := strings.TrimSpace(strVal(m["DateofPurchase"]))
		if acqStr == "" {
			acqStr = strings.TrimSpace(strVal(m["DateOfAcquisition"]))
		}
		saleStr := strings.TrimSpace(strVal(m["DateofSale"]))
		if saleStr == "" {
			saleStr = strings.TrimSpace(strVal(m["DateOfSale"]))
		}
		var acqDt, saleDt time.Time
		var hasAcq, hasSale bool
		if acqStr != "" {
			if dt, err := time.Parse("2006-01-02", acqStr); err != nil {
				add(SeverityError, "ScheduleCG", p+".DateofPurchase", fmt.Sprintf("invalid acquisition date %q (expected YYYY-MM-DD)", acqStr))
			} else {
				acqDt, hasAcq = dt, true
			}
		}
		if saleStr != "" {
			if dt, err := time.Parse("2006-01-02", saleStr); err != nil {
				add(SeverityError, "ScheduleCG", p+".DateofSale", fmt.Sprintf("invalid sale date %q (expected YYYY-MM-DD)", saleStr))
			} else {
				saleDt, hasSale = dt, true
			}
		}
		if hasAcq && hasSale && saleDt.Before(acqDt) {
			add(SeverityError, "ScheduleCG", p+".DateofSale",
				fmt.Sprintf("sale date %s is earlier than acquisition date %s", saleStr, acqStr))
		}
	}
}

func verifyScheduleVDA(body map[string]any, prefix string, add addFindingFn) {
	vda, ok := body["ScheduleVDA"].(map[string]any)
	if !ok {
		return
	}
	arrKey := "ScheduleVDADtls"
	arr, ok := vda[arrKey].([]any)
	if !ok {
		arrKey = "VDAIncomeDtls"
		arr, ok = vda[arrKey].([]any)
		if !ok {
			return
		}
	}
	var sumIncome float64
	for i, item := range arr {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		p := fmt.Sprintf("%s.ScheduleVDA.%s[%d]", prefix, arrKey, i)
		acqStr := strings.TrimSpace(strVal(m["DateofAcquisition"]))
		if acqStr == "" {
			acqStr = strings.TrimSpace(strVal(m["DateOfAcquisition"]))
		}
		trfStr := strings.TrimSpace(strVal(m["DateofTransfer"]))
		if trfStr == "" {
			trfStr = strings.TrimSpace(strVal(m["DateOfTransfer"]))
		}
		var acqDt, trfDt time.Time
		var hasAcq, hasTrf bool
		if acqStr == "" {
			add(SeverityError, "ScheduleVDA", p+".DateofAcquisition", "missing DateofAcquisition")
		} else if dt, err := time.Parse("2006-01-02", acqStr); err != nil {
			add(SeverityError, "ScheduleVDA", p+".DateofAcquisition", fmt.Sprintf("invalid acquisition date %q (expected YYYY-MM-DD)", acqStr))
		} else {
			acqDt, hasAcq = dt, true
		}
		if trfStr == "" {
			add(SeverityError, "ScheduleVDA", p+".DateofTransfer", "missing DateofTransfer")
		} else if dt, err := time.Parse("2006-01-02", trfStr); err != nil {
			add(SeverityError, "ScheduleVDA", p+".DateofTransfer", fmt.Sprintf("invalid transfer date %q (expected YYYY-MM-DD)", trfStr))
		} else {
			trfDt, hasTrf = dt, true
		}
		if hasAcq && hasTrf && trfDt.Before(acqDt) {
			add(SeverityError, "ScheduleVDA", p+".DateofTransfer",
				fmt.Sprintf("transfer date %s is earlier than acquisition date %s", trfStr, acqStr))
		}

		cost := numVal0(m["AcquisitionCost"])
		if _, hasNew := m["AcquisitionCost"]; !hasNew {
			cost = numVal0(m["CostOfAcquisition"])
		}
		consid := numVal0(m["ConsidReceived"])
		if _, hasNew := m["ConsidReceived"]; !hasNew {
			consid = numVal0(m["ConsiderationRec"])
		}
		inc := numVal0(m["IncomeFromVDA"])
		if _, hasNew := m["IncomeFromVDA"]; !hasNew {
			inc = numVal0(m["IncomeUnderVDA"])
		}
		if inc < 0 {
			add(SeverityError, "ScheduleVDA", p+".IncomeFromVDA",
				fmt.Sprintf("IncomeFromVDA (%.0f) cannot be negative (Sec 115BBH(2)(b) disallows VDA loss set-off)", inc))
		} else {
			expected := math.Max(0, consid-cost)
			if math.Abs(inc-expected) > 2 {
				add(SeverityError, "ScheduleVDA", p+".IncomeFromVDA",
					fmt.Sprintf("IncomeFromVDA (%.0f) != max(0, ConsidReceived %.0f - AcquisitionCost %.0f) = %.0f", inc, consid, cost, expected))
			}
		}
		sumIncome += inc
	}
	tot := numVal0(vda["TotIncCapGain"])
	if _, hasNew := vda["TotIncCapGain"]; !hasNew {
		tot = numVal0(vda["TotalVDAIncome"])
	}
	if math.Abs(tot-sumIncome) > 2 {
		add(SeverityError, "ScheduleVDA", prefix+".ScheduleVDA.TotIncCapGain",
			fmt.Sprintf("TotIncCapGain (%.0f) != sum of VDA incomes (%.0f)", tot, sumIncome))
	}
}

func reconcileWithWorkbook(wbPath string, form itrform.Form, body map[string]any, prefix string, add addFindingFn) error {
	f, err := excelize.OpenFile(wbPath)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()

	rows, err := f.GetRows("ITR Overview")
	if err != nil {
		return fmt.Errorf("missing 'ITR Overview' sheet in %s", wbPath)
	}
	metrics := make(map[string]float64)
	for i := 3; i < len(rows); i++ {
		if len(rows[i]) < 4 {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(rows[i][2]))
		cleanNum := strings.ReplaceAll(strings.TrimSpace(rows[i][3]), ",", "")
		if v, err := strconv.ParseFloat(cleanNum, 64); err == nil {
			metrics[key] = v
		}
	}

	check := func(metricKey, jsonPath string, jsonVal float64) {
		wbVal, exists := metrics[strings.ToLower(metricKey)]
		if !exists {
			return
		}
		if math.Abs(wbVal-jsonVal) > 5 {
			add(SeverityError, "Workbook", jsonPath,
				fmt.Sprintf("JSON value (%.0f) disagrees with workbook 'ITR Overview' %q (%.2f)", jsonVal, metricKey, wbVal))
		}
	}

	if form == itrform.ITR1 || form == itrform.ITR4 {
		if inc, ok := body["IncomeDeductions"].(map[string]any); ok {
			check("Income Chargeable under Salary (INR)", prefix+".IncomeDeductions.IncomeFromSal", numVal0(inc["IncomeFromSal"]))
		}
		if bp, ok := body["ScheduleBP"].(map[string]any); ok && form == itrform.ITR4 {
			check("Presumptive Business Income (INR)", prefix+".ScheduleBP.IncomeFromBusinessProf", numVal0(bp["IncomeFromBusinessProf"]))
		}
		return nil
	}

	if schedS, ok := body["ScheduleS"].(map[string]any); ok {
		check("Income Chargeable under Salary (INR)", prefix+".ScheduleS.TotIncUnderHeadSalaries", numVal0(schedS["TotIncUnderHeadSalaries"]))
	}
	if schedHP, ok := body["ScheduleHP"].(map[string]any); ok {
		check("Income Chargeable under House Property (INR)", prefix+".ScheduleHP.TotalIncomeChargeableUnHP", numVal0(schedHP["TotalIncomeChargeableUnHP"]))
	}
	if schedOS, ok := body["ScheduleOS"].(map[string]any); ok {
		if inc, ok := schedOS["IncOthThanOwnRaceHorse"].(map[string]any); ok {
			sav := numVal0(inc["IntrstFrmSavingBank"])
			if sav == 0 {
				sav = numVal0(inc["IntrstFrmSavngBank"])
			}
			check("Savings Bank Interest (INR)", prefix+".ScheduleOS.IncOthThanOwnRaceHorse.IntrstFrmSavingBank", sav)
			check("Term Deposit / FD Interest (INR)", prefix+".ScheduleOS.IncOthThanOwnRaceHorse.IntrstFrmTermDeposit", numVal0(inc["IntrstFrmTermDeposit"]))
		}
	}
	if schedFA, ok := body["ScheduleFA"].(map[string]any); ok {
		var closeSum float64
		hasFA := false
		arr, ok := schedFA["DtlsForeignEquityDebtInterest"].([]any)
		if !ok {
			arr, _ = schedFA["DetailsOfEquityAndDebtInterest"].([]any)
		}
		for _, it := range arr {
			if m, ok := it.(map[string]any); ok {
				closeSum += numVal0(m["ClosingBalance"])
				hasFA = true
			}
		}
		if bankArr, ok := schedFA["DetailsForiegnBank"].([]any); ok {
			for _, it := range bankArr {
				if m, ok := it.(map[string]any); ok {
					closeSum += numVal0(m["ClosingBalance"])
					hasFA = true
				}
			}
		}
		if hasFA {
			check("Total Foreign Assets Closing Value (INR)", prefix+".ScheduleFA", closeSum)
		}
	}
	if cg, ok := body["ScheduleCGFor23"].(map[string]any); ok {
		if st, ok := cg["ShortTermCapGainFor23"].(map[string]any); ok {
			var st111A float64
			if eqArr, ok := st["EquityMFonSTT"].([]any); ok {
				for _, it := range eqArr {
					if m, ok := it.(map[string]any); ok {
						if d, ok := m["EquityMFonSTTDtls"].(map[string]any); ok {
							st111A += numVal0(d["CapgainonAssets"])
						}
					}
				}
			} else {
				st111A = numVal0(st["EquityMFonSTT111APre23Jul"]) + numVal0(st["EquityMFonSTT111APost23Jul"])
			}
			check("STCG u/s 111A (INR)", prefix+".ScheduleCGFor23.ShortTermCapGainFor23", st111A)
		}
		if lt, ok := cg["LongTermCapGain23"].(map[string]any); ok {
			if eq112A, ok := lt["SaleOfEquityShareUs112A"].(map[string]any); ok {
				check("LTCG u/s 112A (INR)", prefix+".ScheduleCGFor23.LongTermCapGain23.SaleOfEquityShareUs112A", numVal0(eq112A["CapgainonAssets"]))
			} else {
				check("LTCG u/s 112A (INR)", prefix+".ScheduleCGFor23.LongTermCapGain23", numVal0(lt["SaleOfEquity112APre23Jul"])+numVal0(lt["SaleOfEquity112APost23Jul"]))
			}
			if _, hasNew := lt["SaleOfEquityShareUs112A"]; hasNew {
				var lt112 float64
				if slb, ok := lt["SaleofLandBuild"].(map[string]any); ok {
					lt112 += numVal0(slb["TotalLTCGImmblPrprty"])
				} else if _, hasOld := lt["TotalLTCGImmblPrprty"]; hasOld {
					lt112 += numVal0(lt["TotalLTCGImmblPrprty"])
				}
				if naWrap, ok := lt["SaleofAssetNADtls"].(map[string]any); ok {
					if na, ok := naWrap["SaleofAssetNA"].(map[string]any); ok {
						lt112 += numVal0(na["CapgainonAssets"])
					}
				}
				check("LTCG u/s 112 (Property & Other Assets) (INR)", prefix+".ScheduleCGFor23.LongTermCapGain23", lt112)
			} else {
				check("LTCG u/s 112 (Property & Other Assets) (INR)", prefix+".ScheduleCGFor23.LongTermCapGain23", numVal0(lt["SaleOfOtherAssets112Pre23Jul"])+numVal0(lt["SaleOfOtherAssets112Post23Jul"]))
			}
		}
	}
	if vda, ok := body["ScheduleVDA"].(map[string]any); ok {
		tot := numVal0(vda["TotIncCapGain"])
		if _, hasNew := vda["TotIncCapGain"]; !hasNew {
			tot = numVal0(vda["TotalVDAIncome"])
		}
		check("Taxable VDA Income u/s 115BBH (INR)", prefix+".ScheduleVDA.TotIncCapGain", tot)
	}
	if via, ok := body["ScheduleVIA"].(map[string]any); ok {
		if ded, ok := via["DeductUndChapVIA"].(map[string]any); ok {
			check("Total Eligible Chapter VI-A Deductions (INR)", prefix+".ScheduleVIA.DeductUndChapVIA.TotalChapVIADeductions", numVal0(ded["TotalChapVIADeductions"]))
		}
	}
	if ei, ok := body["ScheduleEI"].(map[string]any); ok {
		check("Total Exempt Income (INR)", prefix+".ScheduleEI.TotalExemptInc", numVal0(ei["TotalExemptInc"]))
	}
	if it, ok := body["ScheduleIT"].(map[string]any); ok {
		check("Total Advance & Self-Assessment Tax Paid (INR)", prefix+".ScheduleIT.TotalTaxPayments", numVal0(it["TotalTaxPayments"]))
	}
	if al, ok := body["ScheduleAL"].(map[string]any); ok {
		var totAL float64
		if arr, ok := al["ImmovableDetails"].([]any); ok {
			for _, it := range arr {
				if m, ok := it.(map[string]any); ok {
					totAL += numVal0(m["Amount"])
				}
			}
		}
		if mov, ok := al["MovableAsset"].(map[string]any); ok {
			for _, v := range mov {
				totAL += numVal0(v)
			}
		}
		check("Total Assets (Schedule AL) (INR)", prefix+".ScheduleAL", totAL)
	}
	if bp, ok := body["ScheduleBP"].(map[string]any); ok && form == itrform.ITR3 {
		check("Business & Profession Net Profit (INR)", prefix+".ScheduleBP.NetProfitFromBP", numVal0(bp["NetProfitFromBP"]))
	}
	return nil
}

func strVal(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	default:
		return ""
	}
}

func numVal0(v any) float64 {
	if f, ok := numVal(v); ok {
		return f
	}
	return 0
}

func findStrDeep(v any, key string) string {
	want := strings.ToLower(key)
	switch node := v.(type) {
	case map[string]any:
		for k, val := range node {
			if strings.ToLower(k) == want {
				if s, ok := val.(string); ok {
					return s
				}
			}
			if s := findStrDeep(val, key); s != "" {
				return s
			}
		}
	case []any:
		for _, it := range node {
			if s := findStrDeep(it, key); s != "" {
				return s
			}
		}
	}
	return ""
}
