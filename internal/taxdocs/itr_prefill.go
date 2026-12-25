package taxdocs

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/anandf/incometax-tool/internal/model"
)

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
		"itr": true, "form_itr1": true, "form_itr2": true, "form_itr3": true,
		"schedules": true, "tdsomsalaries": true, "tdsosalaries": true,
		"tdsontsalaries": true, "tdsonsalaries": true, "tdsonoththansals": true,
		"incomedeductions": true, "partb-ti": true, "scheduleos": true,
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

// ParseITRPrefillJSON parses Indian Income Tax e-Filing Portal Pre-filled JSON (ITR-1 / ITR-2 / ITR-3 / raw prefill).
func ParseITRPrefillJSON(data []byte, fileName string) (*model.ImportResult, error) {
	var root map[string]any
	if err := json.Unmarshal(data, &root); err != nil {
		return nil, fmt.Errorf("parse ITR pre-fill JSON %q: %w", fileName, err)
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

	if len(res.Salaries) == 0 && len(res.OtherSources) == 0 {
		res.Warnings = append(res.Warnings, fmt.Sprintf("ITR pre-fill JSON %s: no Salary or Other Sources fields matched", fileName))
	}
	return res, nil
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
