package taxdocs

import (
	"fmt"
	"math"
	"regexp"
	"strings"

	"github.com/anandf/incometax-tool/internal/model"
)

// DetectSalaryDocType identifies Form 16, Form 12BA, or Form 12B from extracted text.
// Note: Form 16 Part B routinely cites "(as per Form No. 12BA)", so Form 16 is checked first.
func DetectSalaryDocType(text string) string {
	upper := strings.ToUpper(text)
	// Prefer checking the document header (first 10 lines) first.
	lines := strings.Split(upper, "\n")
	if len(lines) > 10 {
		lines = lines[:10]
	}
	header := strings.Join(lines, "\n")
	switch {
	case strings.Contains(header, "FORM NO. 16") || strings.Contains(header, "FORM 16"):
		return "form16"
	case strings.Contains(header, "FORM NO. 12BA") || strings.Contains(header, "FORM 12BA"):
		return "form12ba"
	case strings.Contains(header, "FORM NO. 12B") || strings.Contains(header, "FORM 12B"):
		return "form12b"
	}
	switch {
	case strings.Contains(upper, "FORM NO. 16") || strings.Contains(upper, "FORM 16"):
		return "form16"
	case strings.Contains(upper, "FORM NO. 12BA") || strings.Contains(upper, "FORM 12BA"):
		return "form12ba"
	case strings.Contains(upper, "FORM NO. 12B") || strings.Contains(upper, "FORM 12B"):
		return "form12b"
	default:
		return ""
	}
}

var (
	reEmployerTANLine = regexp.MustCompile(`(?i)\bTAN\b.*?([A-Z]{4}[0-9]{5}[A-Z])`)
	reForm16Sec17_1   = regexp.MustCompile(`(?i)(?:section\s+17\s*\(\s*1\s*\)|17\s*\(\s*1\s*\)\s*salary)`)
	reForm16Sec17_2   = regexp.MustCompile(`(?i)(?:value\s+of\s+perquisites.*?17\s*\(\s*2\s*\)|perquisites.*?under\s+section\s+17\s*\(\s*2\s*\)|17\s*\(\s*2\s*\)\s*perquisites)`)
	reForm16Sec17_3   = regexp.MustCompile(`(?i)(?:profits\s+in\s+lieu\s+of\s+salary.*?17\s*\(\s*3\s*\)|17\s*\(\s*3\s*\)\s*profits)`)
	reForm16Sec10     = regexp.MustCompile(`(?i)(?:total\s+amount\s+of\s+exemption\s+claimed\s+under\s+section\s+10|exemptions?\s+under\s+section\s+10)`)
	reForm16StdDed    = regexp.MustCompile(`(?i)(?:standard\s+deduction\s+(?:under\s+section\s+)?16\s*\(\s*ia\s*\)|standard\s+deduction)`)
	reForm16EntAllow  = regexp.MustCompile(`(?i)entertainment\s+allowance`)
	reForm16ProfTax   = regexp.MustCompile(`(?i)(?:tax\s+on\s+employment|professional\s+tax)`)
	reForm16ChapVIA   = regexp.MustCompile(`(?i)(?:aggregate\s+of\s+deductible\s+amount\s+under\s+chapter\s+vi-?a|total\s+deductions?\s+under\s+chapter\s+vi-?a)`)
	reForm16TDS       = regexp.MustCompile(`(?i)(?:total\s+tax\s+deducted|tds\s+deducted|tax\s+deducted\s+at\s+source)`)
	reForm16PartATot  = regexp.MustCompile(`(?i)^\s*total\s*\(\s*rs\.?\s*\)`)
	reForm12BATotal   = regexp.MustCompile(`(?i)total\s+value\s+of\s+perquisites`)
	reForm12BAStock   = regexp.MustCompile(`(?i)(?:stock\s+option|specified\s+security|sweat\s+equity|rsu|esop)`)
)

// ParseSalaryDoc parses Form 16, Form 12BA, or Form 12B text into a canonical SalaryRecord.
func ParseSalaryDoc(text, docType, fileName string) (*model.SalaryRecord, []string, error) {
	if docType == "" {
		docType = DetectSalaryDocType(text)
	}
	if docType == "" {
		return nil, nil, fmt.Errorf("could not identify salary document type in %s", fileName)
	}

	fy, ay := extractAYAndFY(text)
	rec := &model.SalaryRecord{
		EmployerName:   extractEmployerName(text),
		EmployerTAN:    extractEmployerTAN(text),
		FinancialYear:  fy,
		AssessmentYear: ay,
	}
	var warnings []string

	lines := strings.Split(text, "\n")

	switch docType {
	case "form16":
		rec.Source = "Form 16"
		parseForm16Lines(lines, rec)
		if rec.GrossSalary17_1 == 0 && rec.Perquisites17_2 == 0 && rec.TDSDeducted == 0 {
			warnings = append(warnings, fmt.Sprintf("Form 16 %s: no salary/TDS amounts matched; verify PDF text layout", fileName))
		}
	case "form12ba":
		rec.Source = "Form 12BA"
		parseForm12BALines(lines, rec)
		if rec.Perquisites17_2 == 0 {
			warnings = append(warnings, fmt.Sprintf("Form 12BA %s: no perquisite totals matched; verify PDF text layout", fileName))
		}
	case "form12b":
		rec.Source = "Form 12B"
		parseForm16Lines(lines, rec)
		rec.Notes = appendNote(rec.Notes, "Previous employer salary (Form 12B)")
	default:
		return nil, nil, fmt.Errorf("unsupported salary doc type %q", docType)
	}

	return rec, warnings, nil
}

func parseForm16Lines(lines []string, rec *model.SalaryRecord) {
	for _, line := range lines {
		trim := strings.TrimSpace(line)
		if trim == "" {
			continue
		}
		lower := strings.ToLower(trim)
		if strings.Contains(lower, "certificate under section 203") || strings.Contains(lower, "income-tax act") {
			continue
		}
		if reForm16Sec17_1.MatchString(trim) && rec.GrossSalary17_1 == 0 {
			if v, ok := extractRightmostAmount(trim); ok && v > 0 {
				rec.GrossSalary17_1 = v
			}
			continue
		}
		if reForm16Sec17_2.MatchString(trim) && rec.Perquisites17_2 == 0 {
			if v, ok := extractRightmostAmount(trim); ok {
				rec.Perquisites17_2 = v
			}
			continue
		}
		if reForm16Sec17_3.MatchString(trim) && rec.ProfitsInLieu17_3 == 0 {
			if v, ok := extractRightmostAmount(trim); ok {
				rec.ProfitsInLieu17_3 = v
			}
			continue
		}
		if reForm16Sec10.MatchString(trim) && rec.ExemptionsSec10 == 0 {
			if v, ok := extractRightmostAmount(trim); ok {
				rec.ExemptionsSec10 = v
			}
			continue
		}
		if reForm16StdDed.MatchString(trim) && rec.StandardDeduction == 0 {
			if v, ok := extractRightmostAmount(trim); ok {
				rec.StandardDeduction = v
			}
			continue
		}
		if reForm16EntAllow.MatchString(trim) && rec.EntertainmentAllowance == 0 {
			if v, ok := extractRightmostAmount(trim); ok {
				rec.EntertainmentAllowance = v
			}
			continue
		}
		if reForm16ProfTax.MatchString(trim) && rec.ProfessionalTax == 0 {
			if v, ok := extractRightmostAmount(trim); ok {
				rec.ProfessionalTax = v
			}
			continue
		}
		if reForm16ChapVIA.MatchString(trim) && rec.ChapterVIADeductions == 0 {
			if v, ok := extractRightmostAmount(trim); ok {
				rec.ChapterVIADeductions = v
			}
			continue
		}
		if reForm16PartATot.MatchString(trim) {
			// Part A summary row typically has: Total (Rs.) <Paid/Credited> <Tax Deducted> <Tax Deposited>
			if vals, ok := extractTrailingAmounts(trim, 2); ok && vals[1] > 0 {
				// Use rightmost deposited/deducted if not already set or larger
				if vals[0] > 0 && rec.TDSDeducted == 0 {
					rec.TDSDeducted = vals[0]
				}
			} else if v, ok := extractRightmostAmount(trim); ok && v > 0 && rec.TDSDeducted == 0 {
				rec.TDSDeducted = v
			}
			continue
		}
		if reForm16TDS.MatchString(trim) && rec.TDSDeducted == 0 {
			if v, ok := extractRightmostAmount(trim); ok && v > 0 {
				rec.TDSDeducted = v
			}
		}
	}
}

func parseForm12BALines(lines []string, rec *model.SalaryRecord) {
	var stockPerq float64
	var totalPerq float64
	var sumItems float64

	for _, line := range lines {
		trim := strings.TrimSpace(line)
		if trim == "" {
			continue
		}
		lower := strings.ToLower(trim)
		if strings.Contains(lower, "certificate under section 203") || strings.Contains(lower, "income-tax act") {
			continue
		}
		if reForm12BATotal.MatchString(trim) {
			if v, ok := extractRightmostAmount(trim); ok && v >= 0 {
				totalPerq = v
			}
			continue
		}
		if reForm12BAStock.MatchString(trim) {
			if v, ok := extractRightmostAmount(trim); ok && v > 0 {
				stockPerq += v
				sumItems += v
			}
			continue
		}
	}

	if totalPerq > 0 {
		rec.Perquisites17_2 = totalPerq
	} else {
		rec.Perquisites17_2 = sumItems
	}
	if stockPerq > 0 {
		rec.Notes = appendNote(rec.Notes, fmt.Sprintf("Form 12BA RSU/ESOP/specified security perquisite: INR %.2f", stockPerq))
	}
}

func extractEmployerTAN(text string) string {
	for _, line := range strings.Split(text, "\n") {
		if m := reEmployerTANLine.FindStringSubmatch(line); len(m) == 2 {
			return strings.ToUpper(m[1])
		}
	}
	if m := tanRegex.FindString(text); m != "" {
		return strings.ToUpper(m)
	}
	return ""
}

func extractEmployerName(text string) string {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		lower := strings.ToLower(line)
		if strings.Contains(lower, "name and address of the employer") ||
			strings.Contains(lower, "name of employer") ||
			strings.Contains(lower, "name of previous employer") {
			// Check inline value after colon first.
			if idx := strings.Index(line, ":"); idx != -1 {
				after := strings.TrimSpace(line[idx+1:])
				if after != "" && !strings.Contains(strings.ToLower(after), "employee") {
					return cleanEmployerLine(after)
				}
			}
			// Otherwise take the next non-empty line (splitting off right-side column if multi-column layout).
			for j := i + 1; j < len(lines) && j <= i+3; j++ {
				cand := strings.TrimSpace(lines[j])
				if cand == "" {
					continue
				}
				return cleanEmployerLine(cand)
			}
		}
	}
	return ""
}

func cleanEmployerLine(s string) string {
	// Split on 3+ consecutive spaces to drop right-hand column text (like employee name).
	parts := regexp.MustCompile(`\s{3,}`).Split(strings.TrimSpace(s), -1)
	if len(parts) > 0 {
		return strings.TrimSpace(parts[0])
	}
	return strings.TrimSpace(s)
}

// MergeSalaryRecords deduplicates Form 12BA into matching Form 16 records (preventing double-counting
// of Section 17(2) perquisites) and reconciles summary AIS JSON salary rows against richer
// Form 16 / ITR Pre-fill JSON records, while keeping Form 12B previous-employer records separate.
func MergeSalaryRecords(records []model.SalaryRecord) []model.SalaryRecord {
	var detailed []model.SalaryRecord // Form 16, ITR Pre-fill JSON
	var form12BAs []model.SalaryRecord
	var aisRows []model.SalaryRecord
	var others []model.SalaryRecord

	for _, r := range records {
		switch strings.ToUpper(strings.TrimSpace(r.Source)) {
		case "FORM 16", "ITR PRE-FILL JSON":
			detailed = append(detailed, r)
		case "FORM 12BA":
			form12BAs = append(form12BAs, r)
		case "AIS JSON":
			aisRows = append(aisRows, r)
		default:
			others = append(others, r)
		}
	}

	matchEmployer := func(cand model.SalaryRecord, pool []model.SalaryRecord) int {
		for i := range pool {
			if cand.EmployerTAN != "" && strings.EqualFold(cand.EmployerTAN, pool[i].EmployerTAN) {
				return i
			}
			if cand.EmployerName != "" && strings.EqualFold(strings.TrimSpace(cand.EmployerName), strings.TrimSpace(pool[i].EmployerName)) {
				return i
			}
		}
		if len(pool) == 1 && cand.EmployerTAN == "" {
			return 0
		}
		return -1
	}

	for _, p := range form12BAs {
		matchIdx := matchEmployer(p, detailed)
		if matchIdx == -1 {
			others = append(others, p)
			continue
		}

		target := &detailed[matchIdx]
		if target.Perquisites17_2 == 0 {
			target.Perquisites17_2 = p.Perquisites17_2
			target.Notes = appendNote(target.Notes, p.Notes)
			target.Notes = appendNote(target.Notes, fmt.Sprintf("Perquisites 17(2) populated from Form 12BA (INR %.2f)", p.Perquisites17_2))
		} else {
			diff := math.Abs(target.Perquisites17_2 - p.Perquisites17_2)
			target.Notes = appendNote(target.Notes, p.Notes)
			if diff > 1.0 {
				target.Notes = appendNote(target.Notes, fmt.Sprintf("Reconcile Form 12BA perquisites (INR %.2f) vs %s 17(2) (INR %.2f)", p.Perquisites17_2, target.Source, target.Perquisites17_2))
			} else {
				target.Notes = appendNote(target.Notes, fmt.Sprintf("Form 12BA reconciled with %s 17(2) (INR %.2f)", target.Source, p.Perquisites17_2))
			}
		}
	}

	for _, a := range aisRows {
		matchIdx := matchEmployer(a, detailed)
		if matchIdx == -1 {
			others = append(others, a)
			continue
		}
		target := &detailed[matchIdx]
		if target.TDSDeducted == 0 && a.TDSDeducted > 0 {
			target.TDSDeducted = a.TDSDeducted
		}
		target.Notes = appendNote(target.Notes, fmt.Sprintf("Reconciled with AIS JSON salary (gross INR %.2f, TDS INR %.2f)", a.GrossSalary17_1, a.TDSDeducted))
	}

	out := make([]model.SalaryRecord, 0, len(detailed)+len(others))
	out = append(out, detailed...)
	out = append(out, others...)
	return out
}

func appendNote(base, extra string) string {
	b := strings.TrimSpace(base)
	e := strings.TrimSpace(extra)
	if e == "" {
		return b
	}
	if b == "" {
		return e
	}
	if strings.Contains(b, e) {
		return b
	}
	return b + "; " + e
}
