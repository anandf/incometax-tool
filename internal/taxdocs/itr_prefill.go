package taxdocs

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/anandf/incometax-tool/internal/model"
)

var rePrefillFileYear = regexp.MustCompile(`(?i)prefill[-_](20[0-9]{2})`)

// DetectJSONDocType inspects a JSON payload to distinguish encrypted AIS, AIS/TIS JSON, and ITR Pre-filled JSON.
func DetectJSONDocType(data []byte) string {
	var root map[string]any
	if err := json.Unmarshal(data, &root); err != nil {
		return ""
	}

	aisKeys := map[string]bool{
		"aisdata": true, "aisdetails": true, "tisdetails": true,
		"tisdata": true, "sftdetails": true, "tdstcsdetails": true,
	}
	itrKeys := map[string]bool{
		"itr": true, "form_itr1": true, "form_itr2": true, "form_itr3": true, "form_itr4": true,
		"schedules": true, "tdsomsalaries": true, "tdsosalaries": true,
		"tdsontsalaries": true, "tdsonsalaries": true, "tdsonoththansals": true,
		"incomedeductions": true, "partb-ti": true, "scheduleos": true,
		"personalinfo": true, "form24q": true, "form26as": true, "insights": true,
	}

	hasAIS := hasAnyKeyRecursive(root, aisKeys)
	hasITR := hasAnyKeyRecursive(root, itrKeys)
	if hasAIS {
		return "ais"
	}
	if hasITR {
		return "itr-prefill"
	}
	if hasAnyKeyRecursive(root, map[string]bool{"encrypteddata": true}) {
		return "ais-encrypted"
	}
	return ""
}

// IsRawPortalPrefillJSON reports whether root is a raw CBDT e-Filing Portal "Download Pre-filled Data"
// JSON (top-level personalInfo / form24q / form26as / insights) rather than a post-utility {"ITR": {...}} JSON.
func IsRawPortalPrefillJSON(root map[string]any) bool {
	if _, hasITR := getMapCI(root, "itr"); hasITR {
		return false
	}
	for _, k := range []string{"form_itr1", "form_itr2", "form_itr3", "form_itr4", "schedules"} {
		if _, ok := getMapCI(root, k); ok {
			return false
		}
	}
	for _, k := range []string{"form24q", "form26as", "insights", "personalinfo"} {
		if _, ok := getMapCI(root, k); ok {
			return true
		}
	}
	return false
}

// ParseITRPrefillJSON parses Indian Income Tax e-Filing Portal Pre-filled JSON
// (both post-utility ITR-1..ITR-4 JSON and raw portal "Download Pre-filled Data" JSON).
func ParseITRPrefillJSON(data []byte, fileName string) (*model.ImportResult, error) {
	var root map[string]any
	if err := json.Unmarshal(data, &root); err != nil {
		return nil, fmt.Errorf("parse ITR pre-fill JSON %q: %w", fileName, err)
	}

	if IsRawPortalPrefillJSON(root) {
		return parseRawPortalPrefillJSON(root, fileName)
	}

	res := &model.ImportResult{}
	fy, ay := extractJSONFYAY(root)

	// 1. Salaries from ScheduleS (ITR-2/3) or IncomeDeductions (ITR-1).
	schedS, _ := findMapByKey(root, "schedules")
	incDed, _ := findMapByKey(root, "incomedeductions")

	var salaries []model.SalaryRecord
	if schedS != nil {
		if salList, ok := findSliceByKey(schedS, "salaries"); ok {
			for _, item := range salList {
				m, ok := item.(map[string]any)
				if !ok {
					continue
				}
				rec := model.SalaryRecord{
					Source:         "ITR Pre-fill JSON",
					EmployerName:   firstString(m, "nameofemployer", "employername"),
					EmployerTAN:    strings.ToUpper(firstString(m, "tanofemployer", "tan")),
					FinancialYear:  fy,
					AssessmentYear: ay,
					Notes:          fmt.Sprintf("Imported from %s", fileName),
				}
				salObj := m
				if nested, ok := getMapCI(m, "salarys"); ok {
					salObj = nested
				}
				rec.GrossSalary17_1 = firstFloat(salObj, "salary")
				rec.Perquisites17_2 = firstFloat(salObj, "valueofperquisites")
				rec.ProfitsInLieu17_3 = firstFloat(salObj, "profitsinlieuofsalary")
				if rec.GrossSalary17_1 == 0 {
					gross := firstFloat(salObj, "grosssalary")
					if gross == 0 {
						gross = firstFloat(m, "totalgrosssalary", "grosssalary")
					}
					if gross > 0 {
						rec.GrossSalary17_1 = round2(gross - rec.Perquisites17_2 - rec.ProfitsInLieu17_3)
					}
				}
				salaries = append(salaries, rec)
			}
		}

		// Attach schedule-level Sec 10 & Sec 16 deductions onto the first employer only (never duplicate).
		if len(salaries) > 0 {
			salaries[0].ExemptionsSec10 = extractSec10FromMap(schedS)
			salaries[0].StandardDeduction = firstFloat(schedS, "deductionus16ia")
			salaries[0].EntertainmentAllowance = firstFloat(schedS, "entertainmentalw16ii")
			salaries[0].ProfessionalTax = firstFloat(schedS, "professionaltaxus16iii")
		}
	} else if incDed != nil {
		g171 := firstFloat(incDed, "salary", "grosssalary")
		g172 := firstFloat(incDed, "perquisitesvalue", "valueofperquisites")
		g173 := firstFloat(incDed, "profitsinsalary", "profitsinlieuofsalary")
		if g171 > 0 || g172 > 0 || g173 > 0 {
			salaries = append(salaries, model.SalaryRecord{
				Source:                 "ITR Pre-fill JSON",
				EmployerName:           "Employer (ITR-1 Pre-fill)",
				FinancialYear:          fy,
				AssessmentYear:         ay,
				GrossSalary17_1:        g171,
				Perquisites17_2:        g172,
				ProfitsInLieu17_3:      g173,
				ExemptionsSec10:        extractSec10FromMap(incDed),
				StandardDeduction:      firstFloat(incDed, "deductionus16ia"),
				EntertainmentAllowance: firstFloat(incDed, "entertainmentalw16ii"),
				ProfessionalTax:        firstFloat(incDed, "professionaltaxus16iii"),
				Notes:                  fmt.Sprintf("Imported from %s", fileName),
			})
		}
	}

	// Chapter VI-A deductions.
	if len(salaries) > 0 {
		if viaMap, ok := findMapByKey(root, "usrdeductundchapvia"); ok {
			salaries[0].ChapterVIADeductions = firstFloat(viaMap, "totalchapviadeductions")
		}
		if salaries[0].ChapterVIADeductions == 0 {
			if viaMap, ok := findMapByKey(root, "deductundchapvia"); ok {
				salaries[0].ChapterVIADeductions = firstFloat(viaMap, "totalchapviadeductions")
			}
		}
	}

	// 2. Pair TDSonSalaries onto employer records by TAN or name.
	if tdsSalObj, ok := findMapByKey(root, "tdsonsalaries"); ok {
		if tdsList, ok := findSliceByKey(tdsSalObj, "tdsonsalary"); ok {
			for _, item := range tdsList {
				m, ok := item.(map[string]any)
				if !ok {
					continue
				}
				det, _ := getMapCI(m, "employerordeductororcollectdetl")
				tan := strings.ToUpper(firstString(det, "tan"))
				if tan == "" {
					tan = strings.ToUpper(firstString(m, "tan"))
				}
				name := firstString(det, "employerordeductororcollectername", "employerordeductororcollectorname", "name")
				if name == "" {
					name = firstString(m, "employername", "name")
				}
				tdsAmt := firstFloat(m, "totaltdssal", "tdsdeducted")
				incSal := firstFloat(m, "incchrgsal", "grosssalary")

				matchIdx := -1
				for i := range salaries {
					if tan != "" && strings.EqualFold(salaries[i].EmployerTAN, tan) {
						matchIdx = i
						break
					}
					if name != "" && strings.EqualFold(strings.TrimSpace(salaries[i].EmployerName), strings.TrimSpace(name)) {
						matchIdx = i
						break
					}
				}
				if matchIdx != -1 {
					salaries[matchIdx].TDSDeducted = round2(salaries[matchIdx].TDSDeducted + tdsAmt)
					if salaries[matchIdx].EmployerTAN == "" && tan != "" {
						salaries[matchIdx].EmployerTAN = tan
					}
				} else {
					salaries = append(salaries, model.SalaryRecord{
						Source:          "ITR Pre-fill JSON",
						EmployerName:    name,
						EmployerTAN:     tan,
						FinancialYear:   fy,
						AssessmentYear:  ay,
						GrossSalary17_1: incSal,
						TDSDeducted:     tdsAmt,
						Notes:           fmt.Sprintf("From TDSonSalaries in %s", fileName),
					})
				}
			}
		}
	}
	res.Salaries = salaries

	// 3. TDSonOthThanSals -> Other Sources.
	var fdFromTDS, divFromTDS float64
	if tdsOthObj, ok := findMapByKey(root, "tdsonoththansals"); ok {
		if tdsList, ok := findSliceByKey(tdsOthObj, "tdsonoththansal"); ok {
			for _, item := range tdsList {
				m, ok := item.(map[string]any)
				if !ok {
					continue
				}
				det, _ := getMapCI(m, "employerordeductororcollectdetl")
				tan := strings.ToUpper(firstString(det, "tan"))
				if tan == "" {
					tan = strings.ToUpper(firstString(m, "tan"))
				}
				name := firstString(det, "employerordeductororcollectername", "employerordeductororcollectorname", "name")
				if name == "" {
					name = firstString(m, "deductorname", "name")
				}
				sec := strings.ToUpper(firstString(m, "tdsdeductedsec", "section", "sectioncode"))
				gross := firstFloat(m, "amtfortaxdeduct", "grossamount", "amount")
				tds := firstFloat(m, "totaltdsonoththansal", "tdsclaimed", "tdsdeducted")

				cat := ""
				if sec != "" {
					cat = categorize26ASSection(sec, name, "")
				} else {
					cat = inferOtherSourceCategoryFromName(name)
				}
				catLower := strings.ToLower(cat)
				if strings.Contains(catLower, "term deposit") || strings.Contains(catLower, "fd") {
					fdFromTDS += gross
				} else if strings.Contains(catLower, "dividend") {
					divFromTDS += gross
				}

				if gross == 0 && tds == 0 {
					continue
				}
				res.OtherSources = append(res.OtherSources, model.OtherSourceIncome{
					Source:          "ITR Pre-fill JSON",
					Category:        cat,
					PayerName:       name,
					PayerTAN:        tan,
					SectionCode:     sec,
					GrossAmountINR:  gross,
					TDSDeductedINR:  tds,
					TDSDepositedINR: tds,
					Notes:           fmt.Sprintf("From TDSonOthThanSals in %s", fileName),
				})
			}
		}
	}

	// 4. ScheduleOS -> Savings Interest + non-TDS excess FD interest / Dividends (no double-counting).
	if schedOS, ok := findMapByKey(root, "scheduleos"); ok {
		savings := findFloatRecursive(schedOS, "intrstfrmsavngbank", "interestfromsavingsbank")
		if savings > 0 {
			res.OtherSources = append(res.OtherSources, model.OtherSourceIncome{
				Source:         "ITR Pre-fill JSON",
				Category:       "Savings Interest",
				PayerName:      "Savings Bank Interest (Schedule OS)",
				GrossAmountINR: savings,
				Notes:          fmt.Sprintf("Imported from %s", fileName),
			})
		}

		fdTotal := findFloatRecursive(schedOS, "intrstfrmtermdeposit", "interestfromdeposits")
		if fdTotal > 0 {
			if fdFromTDS == 0 {
				res.OtherSources = append(res.OtherSources, model.OtherSourceIncome{
					Source:         "ITR Pre-fill JSON",
					Category:       "Term Deposit / FD Interest",
					PayerName:      "Term Deposit / FD Interest (Schedule OS)",
					GrossAmountINR: fdTotal,
					Notes:          fmt.Sprintf("Imported from %s", fileName),
				})
			} else if excess := round2(fdTotal - fdFromTDS); excess > 1.0 {
				res.OtherSources = append(res.OtherSources, model.OtherSourceIncome{
					Source:         "ITR Pre-fill JSON",
					Category:       "Term Deposit / FD Interest",
					PayerName:      "Additional FD/Deposit Interest (no TDS)",
					GrossAmountINR: excess,
					Notes:          fmt.Sprintf("Excess over TDSonOthThanSals (Schedule OS INR %.2f - TDS INR %.2f)", fdTotal, fdFromTDS),
				})
			}
		}

		divTotal := findFloatRecursive(schedOS, "dividendgross", "dividendincome")
		if divTotal > 0 {
			if divFromTDS == 0 {
				res.OtherSources = append(res.OtherSources, model.OtherSourceIncome{
					Source:         "ITR Pre-fill JSON",
					Category:       "Indian Dividend",
					PayerName:      "Dividend Income (Schedule OS)",
					GrossAmountINR: divTotal,
					Notes:          fmt.Sprintf("Imported from %s", fileName),
				})
			} else if excess := round2(divTotal - divFromTDS); excess > 1.0 {
				res.OtherSources = append(res.OtherSources, model.OtherSourceIncome{
					Source:         "ITR Pre-fill JSON",
					Category:       "Indian Dividend",
					PayerName:      "Additional Dividend Income (no TDS)",
					GrossAmountINR: excess,
					Notes:          fmt.Sprintf("Excess over TDSonOthThanSals (Schedule OS INR %.2f - TDS INR %.2f)", divTotal, divFromTDS),
				})
			}
		}
	}

	// 5. Optional ScheduleAL (Assets & Liabilities) and ScheduleFA (Foreign Assets) from post-utility ITR JSON.
	if schedAL, ok := findMapByKey(root, "scheduleal"); ok {
		res.AssetsLiabilities = append(res.AssetsLiabilities, extractScheduleAL(schedAL, fmt.Sprintf("Imported from ScheduleAL in %s", fileName))...)
	}
	if schedFA, ok := findMapByKey(root, "schedulefa"); ok {
		res.Holdings = append(res.Holdings, extractScheduleFA(schedFA, fmt.Sprintf("Imported from ScheduleFA in %s — verify/enter USD values for current CY", fileName))...)
	}

	if len(res.Salaries) == 0 && len(res.OtherSources) == 0 && len(res.AssetsLiabilities) == 0 && len(res.Holdings) == 0 {
		res.Warnings = append(res.Warnings, fmt.Sprintf("ITR pre-fill JSON %s: no Salary, Other Sources, Schedule AL, or Schedule FA fields matched", fileName))
	}
	return res, nil
}

// parseRawPortalPrefillJSON parses the raw CBDT e-Filing Portal "Download Pre-filled Data" JSON
// containing top-level personalInfo, form24q, form26as, insights, and lastFiledITR blocks.
// It deliberately ignores lastFiledITR (prior year's filed return) when extracting current-year income.
func parseRawPortalPrefillJSON(root map[string]any, fileName string) (*model.ImportResult, error) {
	res := &model.ImportResult{}
	fy, ay := extractRawPrefillFYAY(root, fileName)

	form24q, _ := getMapCI(root, "form24q")
	form26as, _ := getMapCI(root, "form26as")
	insights, _ := getMapCI(root, "insights")

	// 1. Salaries: prefer form24q.salaries.salary, fallback to insights.salaries.salary, then form24q.incomeDeductions / insights.cumulativeSalary.
	var salaries []model.SalaryRecord
	extractEmployerList := func(parent map[string]any) {
		if parent == nil {
			return
		}
		salWrap, ok := getMapCI(parent, "salaries")
		if !ok {
			return
		}
		salArr, ok := findSliceByKey(salWrap, "salary")
		if !ok {
			salArr, ok = findSliceByKey(salWrap, "salaries")
		}
		if !ok {
			return
		}
		for _, item := range salArr {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			rec := model.SalaryRecord{
				Source:             "ITR Pre-fill JSON",
				EmployerName:       firstString(m, "nameofemployer", "employername"),
				EmployerTAN:        strings.ToUpper(firstString(m, "tanofemployer", "tan")),
				NatureOfEmployment: defaultIfEmpty(strings.ToUpper(firstString(m, "natureofemployment")), "OTH"),
				FinancialYear:      fy,
				AssessmentYear:     ay,
				Notes:              fmt.Sprintf("Imported from %s (Form 24Q/Insights)", fileName),
			}
			if addr, ok := getMapCI(m, "addressdetail"); ok {
				rec.EmployerAddress = cleanSpaces(firstString(addr, "adddetail", "addrdetail"))
				rec.EmployerCity = cleanSpaces(firstString(addr, "cityortownordistrict"))
				rec.EmployerStateCode = cleanSpaces(firstString(addr, "statecode"))
				rec.EmployerPinCode = cleanSpaces(firstString(addr, "pincode"))
			}
			salObj := m
			if nested, ok := getMapCI(m, "salarys"); ok {
				salObj = nested
			}
			rec.GrossSalary17_1 = firstFloat(salObj, "salary")
			rec.Perquisites17_2 = firstFloat(salObj, "valueofperquisites", "perquisitesvalue")
			rec.ProfitsInLieu17_3 = firstFloat(salObj, "profitsinlieuofsalary", "profitsinsalary")
			if rec.GrossSalary17_1 == 0 {
				if gross := firstFloat(salObj, "grosssalary"); gross > 0 {
					rec.GrossSalary17_1 = round2(gross - rec.Perquisites17_2 - rec.ProfitsInLieu17_3)
				}
			}
			salaries = append(salaries, rec)
		}
	}

	extractEmployerList(form24q)
	if len(salaries) == 0 {
		extractEmployerList(insights)
	}
	if len(salaries) == 0 && form24q != nil {
		if incDed, ok := getMapCI(form24q, "incomedeductions"); ok {
			g171 := firstFloat(incDed, "salary", "grosssalary")
			g172 := firstFloat(incDed, "perquisitesvalue", "valueofperquisites")
			g173 := firstFloat(incDed, "profitsinsalary", "profitsinlieuofsalary")
			if g171 > 0 || g172 > 0 || g173 > 0 {
				salaries = append(salaries, model.SalaryRecord{
					Source:            "ITR Pre-fill JSON",
					EmployerName:      "Employer (Form 24Q Pre-fill)",
					FinancialYear:     fy,
					AssessmentYear:    ay,
					GrossSalary17_1:   g171,
					Perquisites17_2:   g172,
					ProfitsInLieu17_3: g173,
					Notes:             fmt.Sprintf("Imported from %s", fileName),
				})
			}
		}
	}
	if len(salaries) == 0 && insights != nil {
		if cumSal, ok := getMapCI(insights, "cumulativesalary"); ok {
			g171 := firstFloat(cumSal, "salary")
			g172 := firstFloat(cumSal, "perquisitesvalue")
			g173 := firstFloat(cumSal, "profitsinsalary")
			if g171 > 0 || g172 > 0 || g173 > 0 {
				salaries = append(salaries, model.SalaryRecord{
					Source:            "ITR Pre-fill JSON",
					EmployerName:      "Employer (Insights Pre-fill)",
					FinancialYear:     fy,
					AssessmentYear:    ay,
					GrossSalary17_1:   g171,
					Perquisites17_2:   g172,
					ProfitsInLieu17_3: g173,
					Notes:             fmt.Sprintf("Imported from %s", fileName),
				})
			}
		}
	}

	// Attach Form 24Q schedule-level Sec 10, Sec 16, and Chapter VI-A deductions onto first employer only.
	if len(salaries) > 0 && form24q != nil {
		salaries[0].ExemptionsSec10 = extractSec10FromMap(form24q)
		if incDed, ok := getMapCI(form24q, "incomedeductions"); ok {
			salaries[0].StandardDeduction = firstFloat(incDed, "deductionus16ia")
			salaries[0].EntertainmentAllowance = firstFloat(incDed, "entertainmentalw16ii")
			salaries[0].ProfessionalTax = firstFloat(incDed, "professionaltaxus16iii")
		}
		if viaMap, ok := getMapCI(form24q, "usrdeductundchapviatype"); ok {
			viaSum, viaNote := sumChapVIAMap(viaMap)
			if viaSum > 0 {
				salaries[0].ChapterVIADeductions = viaSum
				if viaNote != "" {
					salaries[0].Notes = appendNote(salaries[0].Notes, "Chap VI-A (24Q): "+viaNote)
				}
			}
			res.DeductionsVIA = append(res.DeductionsVIA, extractChapVIARows(viaMap, fmt.Sprintf("Imported from form24q in %s", fileName))...)
		}
	}

	// 2. Pair TDSonSalaries from form26as onto employer records by TAN or name.
	if form26as != nil {
		if tdsSalObj, ok := getMapCI(form26as, "tdsonsalaries"); ok {
			if tdsList, ok := findSliceByKey(tdsSalObj, "tdsonsalary"); ok {
				for _, item := range tdsList {
					m, ok := item.(map[string]any)
					if !ok {
						continue
					}
					det, _ := getMapCI(m, "employerordeductororcollectdetl")
					tan := strings.ToUpper(firstString(det, "tan"))
					if tan == "" {
						tan = strings.ToUpper(firstString(m, "tan"))
					}
					name := firstString(det, "employerordeductororcollectername", "employerordeductororcollectorname", "name")
					if name == "" {
						name = firstString(m, "employername", "name")
					}
					tdsAmt := firstFloat(m, "totaltdssal", "tdsdeducted")
					incSal := firstFloat(m, "incchrgsal", "grosssalary")

					matchIdx := -1
					for i := range salaries {
						if tan != "" && strings.EqualFold(salaries[i].EmployerTAN, tan) {
							matchIdx = i
							break
						}
						if name != "" && strings.EqualFold(strings.TrimSpace(salaries[i].EmployerName), strings.TrimSpace(name)) {
							matchIdx = i
							break
						}
					}
					if matchIdx == -1 && len(salaries) == 1 && salaries[0].EmployerTAN == "" && strings.HasPrefix(salaries[0].EmployerName, "Employer (") {
						matchIdx = 0
						if name != "" {
							salaries[0].EmployerName = name
						}
					}
					if matchIdx != -1 {
						salaries[matchIdx].TDSDeducted = round2(salaries[matchIdx].TDSDeducted + tdsAmt)
						if salaries[matchIdx].EmployerTAN == "" && tan != "" {
							salaries[matchIdx].EmployerTAN = tan
						}
					} else if incSal > 0 || tdsAmt > 0 {
						salaries = append(salaries, model.SalaryRecord{
							Source:          "ITR Pre-fill JSON",
							EmployerName:    name,
							EmployerTAN:     tan,
							FinancialYear:   fy,
							AssessmentYear:  ay,
							GrossSalary17_1: incSal,
							TDSDeducted:     tdsAmt,
							Notes:           fmt.Sprintf("From form26as.tdsOnSalaries in %s", fileName),
						})
					}
				}
			}
		}
	}
	res.Salaries = salaries

	// 3. TDSonOthThanSals from form26as.
	var fdFromTDS, divFromTDS float64
	if form26as != nil {
		if tdsOthObj, ok := getMapCI(form26as, "tdsonoththansals"); ok {
			if tdsList, ok := findSliceByKey(tdsOthObj, "tdsonoththansal"); ok {
				for _, item := range tdsList {
					m, ok := item.(map[string]any)
					if !ok {
						continue
					}
					det, _ := getMapCI(m, "employerordeductororcollectdetl")
					tan := strings.ToUpper(firstString(det, "tan"))
					if tan == "" {
						tan = strings.ToUpper(firstString(m, "tan"))
					}
					name := firstString(det, "employerordeductororcollectername", "employerordeductororcollectorname", "name")
					if name == "" {
						name = firstString(m, "deductorname", "name")
					}
					sec := strings.ToUpper(firstString(m, "tdsdeductedsec", "section", "sectioncode"))
					gross := firstFloat(m, "amtfortaxdeduct", "grossamount", "amount")
					tds := firstFloat(m, "totaltdsonoththansal", "tdsclaimed", "tdsdeducted")

					cat := ""
					if sec != "" {
						cat = categorize26ASSection(sec, name, "")
					} else {
						cat = inferOtherSourceCategoryFromName(name)
					}
					catLower := strings.ToLower(cat)
					if strings.Contains(catLower, "term deposit") || strings.Contains(catLower, "fd") {
						fdFromTDS += gross
					} else if strings.Contains(catLower, "dividend") {
						divFromTDS += gross
					}
					if gross == 0 && tds == 0 {
						continue
					}
					res.OtherSources = append(res.OtherSources, model.OtherSourceIncome{
						Source:          "ITR Pre-fill JSON",
						Category:        cat,
						PayerName:       name,
						PayerTAN:        tan,
						SectionCode:     sec,
						GrossAmountINR:  gross,
						TDSDeductedINR:  tds,
						TDSDepositedINR: tds,
						Notes:           fmt.Sprintf("From form26as.tdsOnOthThanSals in %s", fileName),
					})
				}
			}
		}
	}

	// 4. Consolidate Savings Interest, FD Interest, and Dividends across form26as, insights, and form24q (no double-counting).
	nature26as := extractOtherIncByNature(form26as)
	natureInsights := extractOtherIncByNature(insights)

	savingsAmt := firstPositive(
		firstFloat(insights, "intrstfrmsavingbank", "intrstfrmsavngbank"),
		firstFloat(form24q, "intrstfrmsavingbank", "intrstfrmsavngbank"),
		nature26as["SAV"],
		natureInsights["SAV"],
	)
	if savingsAmt > 0 {
		res.OtherSources = append(res.OtherSources, model.OtherSourceIncome{
			Source:         "ITR Pre-fill JSON",
			Category:       "Savings Interest",
			PayerName:      "Savings Bank Interest (Portal Pre-fill)",
			GrossAmountINR: savingsAmt,
			Notes:          fmt.Sprintf("Imported from %s", fileName),
		})
	}

	fdTotal := firstPositive(
		firstFloat(form26as, "intrstfrmtermdeposit"),
		firstFloat(insights, "intrstfrmtermdeposit"),
		nature26as["IFD"],
		natureInsights["IFD"],
	)
	if fdTotal > 0 {
		if fdFromTDS == 0 {
			res.OtherSources = append(res.OtherSources, model.OtherSourceIncome{
				Source:         "ITR Pre-fill JSON",
				Category:       "Term Deposit / FD Interest",
				PayerName:      "Term Deposit / FD Interest (Portal Pre-fill)",
				GrossAmountINR: fdTotal,
				Notes:          fmt.Sprintf("Imported from %s", fileName),
			})
		} else if excess := round2(fdTotal - fdFromTDS); excess > 1.0 {
			res.OtherSources = append(res.OtherSources, model.OtherSourceIncome{
				Source:         "ITR Pre-fill JSON",
				Category:       "Term Deposit / FD Interest",
				PayerName:      "Additional FD/Deposit Interest (no TDS)",
				GrossAmountINR: excess,
				Notes:          fmt.Sprintf("Excess over TDSonOthThanSals (Pre-fill INR %.2f - TDS INR %.2f)", fdTotal, fdFromTDS),
			})
		}
	}

	var div26as, divInsights float64
	if form26as != nil {
		if schedOS, ok := getMapCI(form26as, "scheduleos"); ok {
			div26as = findFloatRecursive(schedOS, "dividendgross", "dividendincome")
		}
	}
	if insights != nil {
		if schedOS, ok := getMapCI(insights, "scheduleos"); ok {
			divInsights = findFloatRecursive(schedOS, "dividendgross", "dividendincome")
		}
	}
	divTotal := firstPositive(div26as, divInsights, nature26as["DIV"], natureInsights["DIV"])
	if divTotal > 0 {
		if divFromTDS == 0 {
			res.OtherSources = append(res.OtherSources, model.OtherSourceIncome{
				Source:         "ITR Pre-fill JSON",
				Category:       "Indian Dividend",
				PayerName:      "Dividend Income (Portal Pre-fill)",
				GrossAmountINR: divTotal,
				Notes:          fmt.Sprintf("Imported from %s", fileName),
			})
		} else if excess := round2(divTotal - divFromTDS); excess > 1.0 {
			res.OtherSources = append(res.OtherSources, model.OtherSourceIncome{
				Source:         "ITR Pre-fill JSON",
				Category:       "Indian Dividend",
				PayerName:      "Additional Dividend Income (no TDS)",
				GrossAmountINR: excess,
				Notes:          fmt.Sprintf("Excess over TDSonOthThanSals (Pre-fill INR %.2f - TDS INR %.2f)", divTotal, divFromTDS),
			})
		}
	}

	// Income Tax Refund interest from incDeductionsOthIncCPC (if > 0).
	if cpcArr, ok := findSliceByKey(root, "incdeductionsothinccpc"); ok {
		var taxRefInt float64
		for _, item := range cpcArr {
			if m, ok := item.(map[string]any); ok {
				if strings.EqualFold(firstString(m, "othsrcnaturedesc"), "TAX") {
					taxRefInt += firstFloat(m, "othsrcothamount")
				}
			}
		}
		if taxRefInt > 0 {
			res.OtherSources = append(res.OtherSources, model.OtherSourceIncome{
				Source:         "ITR Pre-fill JSON",
				Category:       "Other Interest",
				PayerName:      "Income Tax Refund Interest (CPC)",
				GrossAmountINR: round2(taxRefInt),
				Notes:          fmt.Sprintf("Imported from incDeductionsOthIncCPC in %s", fileName),
			})
		}
	}

	// 5. Assets & Liabilities (Schedule AL): prefer top-level scheduleAL, fallback to lastFiledITR.scheduleAL.
	lastITR, _ := getMapCI(root, "lastfileditr")
	if topAL, ok := getMapCI(root, "scheduleal"); ok {
		res.AssetsLiabilities = append(res.AssetsLiabilities, extractScheduleAL(topAL, fmt.Sprintf("Imported from scheduleAL in %s", fileName))...)
	} else if lastITR != nil {
		if lastAL, ok := getMapCI(lastITR, "scheduleal"); ok {
			res.AssetsLiabilities = append(res.AssetsLiabilities, extractScheduleAL(lastAL, fmt.Sprintf("Carried over from lastFiledITR.scheduleAL in %s — update for current FY", fileName))...)
		}
	}

	// 6. Foreign Assets & Accounts (Schedule FA): prefer top-level scheduleFA, fallback to lastFiledITR.scheduleFA.
	if topFA, ok := getMapCI(root, "schedulefa"); ok {
		res.Holdings = append(res.Holdings, extractScheduleFA(topFA, fmt.Sprintf("Imported from scheduleFA in %s — enter USD values for current CY", fileName))...)
	} else if lastITR != nil {
		if lastFA, ok := getMapCI(lastITR, "schedulefa"); ok {
			res.Holdings = append(res.Holdings, extractScheduleFA(lastFA, fmt.Sprintf("Carried over from lastFiledITR.scheduleFA in %s — enter current-CY USD values", fileName))...)
		}
	}

	// 7. House Properties (Schedule HP): prefer top-level scheduleHP, fallback to lastFiledITR.scheduleHP.
	if topHP, ok := getMapCI(root, "schedulehp"); ok {
		res.HouseProperties = append(res.HouseProperties, extractScheduleHP(topHP, fmt.Sprintf("Imported from scheduleHP in %s", fileName))...)
	} else if lastITR != nil {
		if lastHP, ok := getMapCI(lastITR, "schedulehp"); ok {
			res.HouseProperties = append(res.HouseProperties, extractScheduleHP(lastHP, fmt.Sprintf("Carried over from lastFiledITR.scheduleHP in %s — enter current-FY rent/interest", fileName))...)
		}
	}

	// 8. Tax Payments (Schedule IT): from form26as.taxPayments.
	if form26as != nil {
		if tpWrap, ok := getMapCI(form26as, "taxpayments"); ok {
			res.TaxPayments = append(res.TaxPayments, extractTaxPayments(tpWrap, fmt.Sprintf("Imported from form26as.taxPayments in %s", fileName))...)
		}
	}

	// Carry nature of employment from lastFiledITR if available.
	if lastITR != nil && len(res.Salaries) > 0 {
		if natArr, ok := findSliceByKey(lastITR, "natofemployment"); ok && len(natArr) > 0 {
			if s, ok := natArr[0].(string); ok && strings.TrimSpace(s) != "" {
				for i := range res.Salaries {
					if res.Salaries[i].NatureOfEmployment == "" || res.Salaries[i].NatureOfEmployment == "OTH" {
						res.Salaries[i].NatureOfEmployment = strings.ToUpper(strings.TrimSpace(s))
					}
				}
			}
		}
	}

	if len(res.Salaries) == 0 && len(res.OtherSources) == 0 && len(res.AssetsLiabilities) == 0 && len(res.Holdings) == 0 &&
		len(res.HouseProperties) == 0 && len(res.DeductionsVIA) == 0 && len(res.TaxPayments) == 0 {
		res.Warnings = append(res.Warnings, fmt.Sprintf("ITR pre-fill JSON %s: no Salary, Other Sources, House Property, Chapter VI-A, Tax Payments, Schedule AL, or Schedule FA fields matched", fileName))
	}
	return res, nil
}

func extractRawPrefillFYAY(root map[string]any, fileName string) (fy, ay string) {
	if cpcArr, ok := findSliceByKey(root, "incdeductionsothinccpc"); ok {
		for _, item := range cpcArr {
			if m, ok := item.(map[string]any); ok {
				if raw := firstString(m, "itray", "assessmentyear", "ay"); raw != "" {
					if f, a := parseYearPair(raw, true); f != "" {
						return f, a
					}
				}
			}
		}
	}
	if m := rePrefillFileYear.FindStringSubmatch(fileName); len(m) >= 2 {
		if f, a := parseYearPair(m[1], true); f != "" {
			return f, a
		}
	}
	// Avoid scanning lastFiledITR (which holds prior-year AY/assYr values).
	filtered := make(map[string]any, len(root))
	for k, v := range root {
		if !strings.EqualFold(k, "lastfileditr") {
			filtered[k] = v
		}
	}
	return extractJSONFYAY(filtered)
}

func extractOtherIncByNature(parent map[string]any) map[string]float64 {
	out := make(map[string]float64)
	if parent == nil {
		return out
	}
	arr, ok := findSliceByKey(parent, "incomedeductionsothersinc")
	if !ok {
		return out
	}
	for _, item := range arr {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		desc := strings.ToUpper(strings.TrimSpace(firstString(m, "othsrcnaturedesc")))
		amt := firstFloat(m, "othsrcothamount")
		if desc != "" && amt > 0 {
			out[desc] = round2(out[desc] + amt)
		}
	}
	return out
}

func sumChapVIAMap(m map[string]any) (float64, string) {
	if tot := firstFloat(m, "totalchapviadeductions"); tot > 0 {
		return round2(tot), ""
	}
	type kv struct {
		k string
		v float64
	}
	var items []kv
	var total float64
	for k, raw := range m {
		if strings.HasPrefix(strings.ToLower(k), "total") {
			continue
		}
		if v, ok := toFloat(raw); ok && v > 0 {
			total += v
			label := strings.TrimPrefix(strings.TrimPrefix(k, "section"), "Section")
			items = append(items, kv{k: label, v: v})
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].k < items[j].k })
	parts := make([]string, 0, len(items))
	for _, it := range items {
		parts = append(parts, fmt.Sprintf("%s=%.0f", it.k, it.v))
	}
	return round2(total), strings.Join(parts, ", ")
}

func firstPositive(vals ...float64) float64 {
	for _, v := range vals {
		if v > 0 {
			return round2(v)
		}
	}
	return 0
}

func cleanSpaces(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func normalizePortalCountry(raw, code string) string {
	c := cleanSpaces(raw)
	switch strings.ToUpper(c) {
	case "UNITED STATES OF AMERICA", "USA", "US", "UNITED STATES":
		return "United States"
	case "UNITED KINGDOM", "UK", "GREAT BRITAIN":
		return "United Kingdom"
	case "SINGAPORE":
		return "Singapore"
	case "IRELAND":
		return "Ireland"
	case "CANADA":
		return "Canada"
	case "AUSTRALIA":
		return "Australia"
	case "GERMANY":
		return "Germany"
	case "JAPAN":
		return "Japan"
	case "SWITZERLAND":
		return "Switzerland"
	case "NETHERLANDS":
		return "Netherlands"
	case "FRANCE":
		return "France"
	case "HONG KONG":
		return "Hong Kong"
	case "":
		switch strings.TrimSpace(code) {
		case "2":
			return "United States"
		case "44":
			return "United Kingdom"
		case "65":
			return "Singapore"
		default:
			return ""
		}
	default:
		return c
	}
}

func extractScheduleAL(al map[string]any, sourceNote string) []model.AssetLiability {
	if al == nil {
		return nil
	}
	var out []model.AssetLiability

	// 1. Immovable assets.
	if immArr, ok := findSliceByKey(al, "immovabledetails"); ok {
		for _, item := range immArr {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			desc := cleanSpaces(firstString(m, "description", "assetdescription"))
			amt := firstFloat(m, "amount", "cost")
			var addrParts []string
			var city, stateCode, pinCode string
			if addrMap, ok := getMapCI(m, "addressal"); ok {
				for _, k := range []string{"residenceno", "residencename", "roadorstreet", "roadstreet", "localityorarea"} {
					if v := cleanSpaces(firstString(addrMap, k)); v != "" {
						addrParts = append(addrParts, v)
					}
				}
				city = cleanSpaces(firstString(addrMap, "cityortownordistrict", "city"))
				stateCode = cleanSpaces(firstString(addrMap, "statecode"))
				pinCode = cleanSpaces(firstString(addrMap, "pincode", "zipcode"))
			}
			if desc == "" && amt == 0 && len(addrParts) == 0 {
				continue
			}
			out = append(out, model.AssetLiability{
				Category:        "Immovable Asset",
				AssetType:       defaultIfEmpty(desc, "Immovable Property"),
				Description:     desc,
				Address:         strings.Join(addrParts, ", "),
				City:            city,
				StateCode:       stateCode,
				PinCode:         pinCode,
				CostOrAmountINR: round2(amt),
				Notes:           sourceNote,
			})
		}
	}

	// 2. Movable assets (in canonical CBDT Schedule AL order).
	if mov, ok := getMapCI(al, "movableasset"); ok {
		movableFields := []struct {
			key   string
			label string
		}{
			{"cashinhand", "Cash in Hand"},
			{"depositsinbank", "Deposits in Bank"},
			{"sharesandsecurities", "Shares & Securities"},
			{"insurancepolicies", "Insurance Policies"},
			{"loansandadvancesgiven", "Loans & Advances Given"},
			{"jewellerybullionetc", "Jewellery / Bullion"},
			{"archcolldrawpaintsulpart", "Art / Archaeological Collections"},
			{"vehiclyachtsboatsaircrafts", "Vehicles / Yachts / Boats / Aircrafts"},
		}
		for _, mf := range movableFields {
			if v := firstFloat(mov, mf.key); v > 0 {
				out = append(out, model.AssetLiability{
					Category:        "Movable Asset",
					AssetType:       mf.label,
					Description:     mf.label,
					CostOrAmountINR: round2(v),
					Notes:           sourceNote,
				})
			}
		}
	}

	// 3. Liabilities incurred in relation to above assets.
	if liab := firstFloat(al, "liabilityinrelatassets", "interstliab", "totalliability"); liab > 0 {
		out = append(out, model.AssetLiability{
			Category:        "Liability",
			AssetType:       "Liability in Relation to Assets",
			Description:     "Liability in Relation to Schedule AL Assets",
			CostOrAmountINR: round2(liab),
			Notes:           sourceNote,
		})
	}

	return out
}

func extractScheduleFA(fa map[string]any, sourceNote string) []model.Holding {
	if fa == nil {
		return nil
	}
	var out []model.Holding

	// 1. Table A1 — Foreign Depository / Bank / Brokerage Accounts (note CBDT spelling "detailsForiegnBank").
	for _, key := range []string{"detailsforiegnbank", "detailsforeignbank"} {
		arr, ok := findSliceByKey(fa, key)
		if !ok || len(arr) == 0 {
			continue
		}
		for _, item := range arr {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			bankName := cleanSpaces(firstString(m, "bankname", "nameofbank", "nameofentity"))
			accNo := cleanSpaces(firstString(m, "foreignaccountnumber", "accountnumber"))
			if bankName == "" && accNo == "" {
				continue
			}
			addr := cleanSpaces(firstString(m, "addressofbank", "addressofentity"))
			zipCode := cleanSpaces(firstString(m, "zipcode"))
			countryCode := cleanSpaces(firstString(m, "countrycode", "countrynameexcludingindia"))
			country := normalizePortalCountry(firstString(m, "countryname"), countryCode)
			owner := cleanSpaces(firstString(m, "ownerstatus"))
			h := model.Holding{
				EntityName:           bankName,
				EntityAddress:        addr,
				ZipCode:              zipCode,
				Country:              country,
				CountryCode:          countryCode,
				NatureOfInterest:     "Foreign Bank / Depository Account",
				OwnerStatus:          owner,
				ForeignAccountNumber: accNo,
				Notes:                buildFAHoldingNote(accNo, firstFloat(m, "initialvalofinvstmnt"), firstFloat(m, "peakbalanceduringperiod"), firstFloat(m, "closingbalance"), sourceNote),
			}
			if dtStr := firstString(m, "accopendate", "dateofopening"); dtStr != "" {
				if dt, err := ParseIndianDate(dtStr); err == nil {
					h.AcquisitionDate = dt
					h.HasAcqDate = true
				}
			}
			out = append(out, h)
		}
		break
	}

	// 2. Table A2 — Foreign Custodial Accounts.
	if arr, ok := findSliceByKey(fa, "dtlsforeigncustodialacc"); ok {
		for _, item := range arr {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			name := cleanSpaces(firstString(m, "nameoffinancialinst", "nameofentity", "institutionname"))
			accNo := cleanSpaces(firstString(m, "accountnumber", "foreignaccountnumber"))
			if name == "" && accNo == "" {
				continue
			}
			countryCode := cleanSpaces(firstString(m, "countrycode", "countrynameexcludingindia"))
			h := model.Holding{
				EntityName:           name,
				EntityAddress:        cleanSpaces(firstString(m, "addressoffinancialinst", "addressofentity")),
				ZipCode:              cleanSpaces(firstString(m, "zipcode")),
				Country:              normalizePortalCountry(firstString(m, "countryname"), countryCode),
				CountryCode:          countryCode,
				NatureOfInterest:     "Foreign Custodial Account",
				OwnerStatus:          cleanSpaces(firstString(m, "ownerstatus")),
				ForeignAccountNumber: accNo,
				Notes:                buildFAHoldingNote(accNo, 0, firstFloat(m, "peakbalanceduringperiod"), firstFloat(m, "closingbalance"), sourceNote),
			}
			if dtStr := firstString(m, "accopendate", "dateofopening"); dtStr != "" {
				if dt, err := ParseIndianDate(dtStr); err == nil {
					h.AcquisitionDate = dt
					h.HasAcqDate = true
				}
			}
			out = append(out, h)
		}
	}

	// 3. Table A3 — Foreign Equity & Debt Interest.
	for _, key := range []string{"dtlsforeignequitydebtinterest", "detailsofequityanddebtinterest"} {
		arr, ok := findSliceByKey(fa, key)
		if !ok || len(arr) == 0 {
			continue
		}
		for _, item := range arr {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			name := cleanSpaces(firstString(m, "nameofentity"))
			if name == "" {
				continue
			}
			addr := cleanSpaces(firstString(m, "addressofentity"))
			zipCode := cleanSpaces(firstString(m, "zipcode"))
			countryCode := cleanSpaces(firstString(m, "countrycode", "countrynameexcludingindia"))
			country := normalizePortalCountry(firstString(m, "countryname"), countryCode)
			nature := cleanSpaces(firstString(m, "natureofentity"))
			if nature == "" {
				nature = "Direct (Equity Shares)"
			}
			h := model.Holding{
				EntityName:       name,
				EntityAddress:    addr,
				ZipCode:          zipCode,
				Country:          country,
				CountryCode:      countryCode,
				NatureOfInterest: nature,
				OwnerStatus:      cleanSpaces(firstString(m, "ownerstatus")),
				Notes: buildFAHoldingNote(
					"",
					firstFloat(m, "initialvalofinvstmnt"),
					firstFloat(m, "peakbalanceduringperiod"),
					firstFloat(m, "closingbalance"),
					sourceNote,
				),
			}
			if dtStr := firstString(m, "interestacquiringdate", "interestacqdate", "dateofacq"); dtStr != "" {
				if dt, err := ParseIndianDate(dtStr); err == nil {
					h.AcquisitionDate = dt
					h.HasAcqDate = true
				}
			}
			out = append(out, h)
		}
		break
	}

	// 4. Table D / Other Foreign Capital Assets (Immovable Property, Financial Interest, Other Assets).
	extraTables := []struct {
		key    string
		nature string
	}{
		{"detailsimmovableproperty", "Foreign Immovable Property"},
		{"detailsfinancialinterest", "Foreign Financial Interest"},
		{"detailsothassets", "Other Foreign Capital Asset"},
	}
	for _, et := range extraTables {
		arr, ok := findSliceByKey(fa, et.key)
		if !ok {
			continue
		}
		for _, item := range arr {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			name := cleanSpaces(firstString(m, "nameofentity", "description", "addressofproperty"))
			if name == "" {
				continue
			}
			countryCode := cleanSpaces(firstString(m, "countrycode", "countrynameexcludingindia"))
			h := model.Holding{
				EntityName:       name,
				EntityAddress:    cleanSpaces(firstString(m, "addressofentity", "addressofproperty")),
				ZipCode:          cleanSpaces(firstString(m, "zipcode")),
				Country:          normalizePortalCountry(firstString(m, "countryname"), countryCode),
				CountryCode:      countryCode,
				NatureOfInterest: defaultIfEmpty(cleanSpaces(firstString(m, "natureofentity", "natureofasset")), et.nature),
				OwnerStatus:      cleanSpaces(firstString(m, "ownerstatus")),
				Notes: buildFAHoldingNote(
					"",
					firstFloat(m, "totalinvestment", "initialvalofinvstmnt"),
					firstFloat(m, "peakbalanceduringperiod"),
					firstFloat(m, "closingbalance"),
					sourceNote,
				),
			}
			if dtStr := firstString(m, "dateofacq", "interestacquiringdate", "interestacqdate"); dtStr != "" {
				if dt, err := ParseIndianDate(dtStr); err == nil {
					h.AcquisitionDate = dt
					h.HasAcqDate = true
				}
			}
			out = append(out, h)
		}
	}

	return out
}

func buildFAHoldingNote(accNo string, initINR, peakINR, closeINR float64, baseNote string) string {
	var parts []string
	if accNo != "" {
		parts = append(parts, "Acc: "+accNo)
	}
	var vals []string
	if initINR > 0 {
		vals = append(vals, fmt.Sprintf("Initial INR %.0f", initINR))
	}
	if peakINR > 0 {
		vals = append(vals, fmt.Sprintf("Peak INR %.0f", peakINR))
	}
	if closeINR > 0 {
		vals = append(vals, fmt.Sprintf("Closing INR %.0f", closeINR))
	}
	if len(vals) > 0 {
		parts = append(parts, "Prior-yr: "+strings.Join(vals, ", "))
	}
	if baseNote != "" {
		parts = append(parts, baseNote)
	}
	return strings.Join(parts, " | ")
}

func defaultIfEmpty(s, fallback string) string {
	if strings.TrimSpace(s) == "" {
		return fallback
	}
	return s
}

func extractChapVIARows(m map[string]any, sourceNote string) []model.DeductionVIA {
	if m == nil {
		return nil
	}
	var out []model.DeductionVIA
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		kl := strings.ToLower(k)
		if strings.HasPrefix(kl, "total") {
			continue
		}
		v, ok := toFloat(m[k])
		if !ok || v <= 0 {
			continue
		}
		sec := strings.TrimPrefix(strings.TrimPrefix(k, "section"), "Section")
		switch strings.ToLower(sec) {
		case "80ccdemployer":
			sec = "80CCD(2)"
		case "80ccdemployeeorse":
			sec = "80CCD(1)"
		case "80ccd1b":
			sec = "80CCD(1B)"
		default:
			sec = strings.ToUpper(sec)
		}
		out = append(out, model.DeductionVIA{
			Section:     sec,
			Description: fmt.Sprintf("Section %s deduction", sec),
			ClaimedINR:  round2(v),
			Notes:       sourceNote,
		})
	}
	return out
}

func extractScheduleHP(hp map[string]any, sourceNote string) []model.HouseProperty {
	if hp == nil {
		return nil
	}
	arr, ok := findSliceByKey(hp, "propertydetails")
	if !ok {
		return nil
	}
	var out []model.HouseProperty
	for _, item := range arr {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		rec := model.HouseProperty{
			PropertyType:  defaultIfEmpty(strings.ToUpper(firstString(m, "ifletout")), "S"),
			PropertyOwner: defaultIfEmpty(strings.ToUpper(firstString(m, "propertyowner")), "SE"),
			CoOwned:       defaultIfEmpty(strings.ToUpper(firstString(m, "propcoownedflg")), "NO"),
			OwnerSharePct: firstFloat(m, "asseseeshareproperty"),
			Notes:         sourceNote,
		}
		if rec.OwnerSharePct <= 0 {
			rec.OwnerSharePct = 100
		}
		if addr, ok := getMapCI(m, "addressdetailwithzipcode"); ok {
			rec.Address = cleanSpaces(firstString(addr, "addrdetail"))
			rec.City = cleanSpaces(firstString(addr, "cityortownordistrict"))
			rec.StateCode = cleanSpaces(firstString(addr, "statecode"))
			rec.CountryCode = defaultIfEmpty(cleanSpaces(firstString(addr, "countrycode")), "91")
			rec.PinCode = cleanSpaces(firstString(addr, "pincode"))
		}
		if coArr, ok := findSliceByKey(m, "coowners"); ok && len(coArr) > 0 {
			if cm, ok := coArr[0].(map[string]any); ok {
				rec.CoOwnerName = cleanSpaces(firstString(cm, "namecoowner"))
				rec.CoOwnerPAN = strings.ToUpper(firstString(cm, "pancoowner", "pan_coowner"))
				rec.CoOwnerSharePct = firstFloat(cm, "percentshareproperty")
			}
		}
		if tenArr, ok := findSliceByKey(m, "tenantdetails"); ok && len(tenArr) > 0 {
			if tm, ok := tenArr[0].(map[string]any); ok {
				rec.TenantName = cleanSpaces(firstString(tm, "nameoftenant"))
				rec.TenantPAN = strings.ToUpper(firstString(tm, "panoftenant"))
			}
		}
		if rent, ok := getMapCI(m, "rentdetails"); ok {
			rec.GrossRentINR = firstFloat(rent, "annualletablevalue")
			rec.UnrealizedRentINR = firstFloat(rent, "rentnotrealized")
			rec.MunicipalTaxINR = firstFloat(rent, "localtaxes")
			rec.Interest24bINR = firstFloat(rent, "intonborwcap")
			rec.ArrearsRentINR = firstFloat(rent, "arrearsunrealizedrentrcvd")
			if s24b, ok := getMapCI(rent, "section24b"); ok {
				if dtls, ok := findSliceByKey(s24b, "section24bdtls"); ok && len(dtls) > 0 {
					if lm, ok := dtls[0].(map[string]any); ok {
						rec.LoanTakenFrom = strings.ToUpper(firstString(lm, "loantknfrom"))
						rec.LenderName = cleanSpaces(firstString(lm, "bankorinstnname"))
						rec.LoanAccountNo = cleanSpaces(firstString(lm, "loanaccnoofbankorinstnrefno"))
						rec.TotalLoanINR = firstFloat(lm, "totalloanamt")
						rec.OutstandingLoanINR = firstFloat(lm, "loanoutstndngamt")
						if i24 := firstFloat(lm, "interestus24b"); i24 > 0 && rec.Interest24bINR == 0 {
							rec.Interest24bINR = i24
						}
						if dtStr := firstString(lm, "dateofloan"); dtStr != "" {
							if dt, err := ParseIndianDate(dtStr); err == nil {
								rec.LoanDate = dt
								rec.HasLoanDate = true
							}
						}
					}
				}
			}
		}
		out = append(out, rec)
	}
	return out
}

func extractTaxPayments(tpWrap map[string]any, sourceNote string) []model.TaxPayment {
	if tpWrap == nil {
		return nil
	}
	arr, ok := findSliceByKey(tpWrap, "taxpayment")
	if !ok {
		return nil
	}
	var out []model.TaxPayment
	for _, item := range arr {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		amt := firstFloat(m, "amt")
		bsr := cleanSpaces(firstString(m, "bsrcode"))
		srl := cleanSpaces(firstString(m, "srlnoofchaln"))
		if amt == 0 && bsr == "" && srl == "" {
			continue
		}
		rec := model.TaxPayment{
			PaymentType:   "Self-Assessment Tax",
			BSRCode:       bsr,
			ChallanSerial: srl,
			AmountINR:     round2(amt),
			Notes:         sourceNote,
		}
		if bnk, ok := getMapCI(m, "nameofbankandbranch"); ok {
			bName := cleanSpaces(firstString(bnk, "nameofbank"))
			bBranch := cleanSpaces(firstString(bnk, "nameofbranch"))
			if bBranch != "" && bName != "" {
				rec.BankName = bName + " - " + bBranch
			} else {
				rec.BankName = bName
			}
		}
		if dtStr := firstString(m, "datedep"); dtStr != "" {
			if dt, err := ParseIndianDate(dtStr); err == nil {
				rec.DateOfDeposit = dt
				rec.HasDate = true
			}
		}
		out = append(out, rec)
	}
	return out
}

func extractSec10FromMap(m map[string]any) float64 {
	if allow, ok := getMapCI(m, "allwncexemptus10"); ok {
		if v := firstFloat(allow, "totalallwncexemptus10"); v > 0 {
			return v
		}
	}
	return firstFloat(m, "allowancesexemptus10", "totalallwncexemptus10", "allwncexemptus10")
}

func inferOtherSourceCategoryFromName(name string) string {
	lower := strings.ToLower(name)
	switch {
	case strings.Contains(lower, "savings"):
		return "Savings Interest"
	case strings.Contains(lower, "bank"):
		return "Term Deposit / FD Interest"
	case strings.Contains(lower, "mutual fund") || strings.Contains(lower, "amc"):
		return "Mutual Fund Dividend"
	default:
		return "Other (TDS)"
	}
}

func extractJSONFYAY(root map[string]any) (fy, ay string) {
	if raw := findStringRecursive(root, "assessmentyear", "ay"); raw != "" {
		return parseYearPair(raw, true)
	}
	if raw := findStringRecursive(root, "financialyear", "finyr", "fy"); raw != "" {
		return parseYearPair(raw, false)
	}
	return "", ""
}

func parseYearPair(raw string, isAY bool) (fy, ay string) {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(strings.TrimPrefix(strings.ToUpper(s), "AY"), "FY")
	s = strings.TrimSpace(s)
	if len(s) >= 4 {
		yr, err := strconv.Atoi(s[:4])
		if err == nil && yr >= 2000 && yr <= 2100 {
			if isAY {
				return normalizeFY(yr - 1), fmt.Sprintf("AY %d-%02d", yr, (yr+1)%100)
			}
			return normalizeFY(yr), fmt.Sprintf("AY %d-%02d", yr+1, (yr+2)%100)
		}
	}
	return "", ""
}

func hasAnyKeyRecursive(v any, targets map[string]bool) bool {
	switch node := v.(type) {
	case map[string]any:
		for k, val := range node {
			if targets[strings.ToLower(k)] {
				return true
			}
			if hasAnyKeyRecursive(val, targets) {
				return true
			}
		}
	case []any:
		for _, item := range node {
			if hasAnyKeyRecursive(item, targets) {
				return true
			}
		}
	}
	return false
}

func findMapByKey(v any, target string) (map[string]any, bool) {
	want := strings.ToLower(target)
	switch node := v.(type) {
	case map[string]any:
		for k, val := range node {
			if strings.ToLower(k) == want {
				if m, ok := val.(map[string]any); ok {
					return m, true
				}
			}
		}
		for _, val := range node {
			if m, ok := findMapByKey(val, want); ok {
				return m, true
			}
		}
	case []any:
		for _, item := range node {
			if m, ok := findMapByKey(item, want); ok {
				return m, true
			}
		}
	}
	return nil, false
}

func findSliceByKey(v any, target string) ([]any, bool) {
	want := strings.ToLower(target)
	switch node := v.(type) {
	case map[string]any:
		for k, val := range node {
			if strings.ToLower(k) == want {
				if sl, ok := val.([]any); ok {
					return sl, true
				}
			}
		}
		for _, val := range node {
			if sl, ok := findSliceByKey(val, want); ok {
				return sl, true
			}
		}
	case []any:
		for _, item := range node {
			if sl, ok := findSliceByKey(item, want); ok {
				return sl, true
			}
		}
	}
	return nil, false
}

func getMapCI(m map[string]any, key string) (map[string]any, bool) {
	if m == nil {
		return nil, false
	}
	want := strings.ToLower(key)
	for k, v := range m {
		if strings.ToLower(k) == want {
			sub, ok := v.(map[string]any)
			return sub, ok
		}
	}
	return nil, false
}

func firstString(m map[string]any, keys ...string) string {
	if m == nil {
		return ""
	}
	for _, key := range keys {
		want := strings.ToLower(key)
		for k, v := range m {
			if strings.ToLower(k) == want {
				if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
					return strings.TrimSpace(s)
				}
				if num, ok := toFloat(v); ok {
					return strconv.FormatFloat(num, 'f', -1, 64)
				}
			}
		}
	}
	return ""
}

func firstFloat(m map[string]any, keys ...string) float64 {
	if m == nil {
		return 0
	}
	for _, key := range keys {
		want := strings.ToLower(key)
		for k, v := range m {
			if strings.ToLower(k) == want {
				if f, ok := toFloat(v); ok {
					return f
				}
			}
		}
	}
	return 0
}

func findStringRecursive(v any, keys ...string) string {
	for _, key := range keys {
		if s := findOneString(v, strings.ToLower(key)); s != "" {
			return s
		}
	}
	return ""
}

func findOneString(v any, want string) string {
	switch node := v.(type) {
	case map[string]any:
		for k, val := range node {
			if strings.ToLower(k) == want {
				if s, ok := val.(string); ok && strings.TrimSpace(s) != "" {
					return strings.TrimSpace(s)
				}
				if f, ok := toFloat(val); ok && f > 0 {
					return strconv.FormatFloat(f, 'f', 0, 64)
				}
			}
		}
		for _, val := range node {
			if s := findOneString(val, want); s != "" {
				return s
			}
		}
	case []any:
		for _, item := range node {
			if s := findOneString(item, want); s != "" {
				return s
			}
		}
	}
	return ""
}

func findFloatRecursive(v any, keys ...string) float64 {
	for _, key := range keys {
		if val, ok := findOneFloat(v, strings.ToLower(key)); ok {
			return val
		}
	}
	return 0
}

func findOneFloat(v any, want string) (float64, bool) {
	switch node := v.(type) {
	case map[string]any:
		for k, val := range node {
			if strings.ToLower(k) == want {
				if f, ok := toFloat(val); ok {
					return f, true
				}
			}
		}
		for _, val := range node {
			if f, ok := findOneFloat(val, want); ok {
				return f, true
			}
		}
	case []any:
		for _, item := range node {
			if f, ok := findOneFloat(item, want); ok {
				return f, true
			}
		}
	}
	return 0, false
}

func toFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return 0, false
		}
		return x, true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case string:
		val, ok, err := ParseINR(x)
		if err != nil || !ok {
			return 0, false
		}
		return val, true
	default:
		return 0, false
	}
}
