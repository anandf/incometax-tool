package taxdocs

import (
	"fmt"
	"strings"

	"github.com/anandf/incometax-tool/internal/model"
)

var valid26ASSections = map[string]bool{
	"192": true, "192A": true, "193": true, "194": true,
	"194A": true, "194B": true, "194C": true, "194D": true,
	"194H": true, "194I": true, "194IA": true, "194IB": true,
	"194IC": true, "194J": true, "194JB": true, "194K": true,
	"194N": true, "194O": true, "194Q": true, "194R": true, "194S": true,
}

// IsCaret26AS returns true when text looks like a TRACES Form 26AS "Export as Text" (^ delimited) file.
func IsCaret26AS(text string) bool {
	caretLines := 0
	for _, line := range strings.Split(text, "\n") {
		if strings.Contains(line, "^") {
			caretLines++
			if caretLines >= 3 {
				break
			}
		}
	}
	if caretLines < 3 {
		return false
	}
	upper := strings.ToUpper(text)
	return strings.Contains(upper, "26AS") ||
		strings.Contains(upper, "TAN OF DEDUCTOR") ||
		strings.Contains(upper, "PART A") ||
		strings.Contains(upper, "TRANSACTION DATE")
}

// ParseForm26ASCaretText parses TRACES Form 26AS "Export as Text" (caret '^' delimited) Part A TDS records.
// Routes Sec 192 salary into salaryTDS and avoids double-counting deductor totals vs detail rows.
func ParseForm26ASCaretText(text, fileName string) ([]model.OtherSourceIncome, []model.SalaryRecord, []string, error) {
	lines := strings.Split(text, "\n")
	// Normalize "Financial Year^2024-25" and "Assessment Year^2025-26" into colon format for FY/AY extraction.
	fyText := strings.ReplaceAll(text, "^", ": ")
	fy, ay := extractAYAndFY(fyText)

	type deductorBlock struct {
		payerName     string
		payerTAN      string
		hasSummary    bool
		summaryAmount float64
		summaryTDSDed float64
		summaryTDSDep float64
		details       []model.OtherSourceIncome
		salaryDetails []model.SalaryRecord
	}

	var blocks []*deductorBlock
	var current *deductorBlock

	inPartB := false
	for _, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if line == "" || !strings.Contains(line, "^") {
			continue
		}
		upper := strings.ToUpper(line)
		if strings.Contains(upper, "PART B") || strings.Contains(upper, "PART-B") ||
			strings.Contains(upper, "PART C") || strings.Contains(upper, "PART-C") ||
			strings.Contains(upper, "PART D") || strings.Contains(upper, "PART-D") ||
			strings.Contains(upper, "PART E") || strings.Contains(upper, "PART-E") ||
			strings.Contains(upper, "DETAILS OF TAX COLLECTED AT SOURCE") {
			inPartB = true
		}
		if inPartB {
			continue
		}

		fields := strings.Split(line, "^")
		for i := range fields {
			fields[i] = strings.TrimSpace(fields[i])
		}

		// Skip table header lines.
		if strings.Contains(upper, "SR. NO.") || strings.Contains(upper, "TAN OF DEDUCTOR") ||
			strings.Contains(upper, "TRANSACTION DATE") || strings.Contains(upper, "TOTAL AMOUNT PAID") {
			continue
		}

		// Deductor summary row: contains a TAN field and 3 trailing numeric amounts.
		tanIdx := -1
		for i, f := range fields {
			if tanRegex.MatchString(strings.ToUpper(f)) && len(f) == 10 {
				tanIdx = i
				break
			}
		}
		if tanIdx != -1 {
			if vals, ok := trailingFieldAmounts(fields, 3); ok {
				name := ""
				for i := tanIdx - 1; i >= 0; i-- {
					if fields[i] != "" {
						name = fields[i]
						break
					}
				}
				blk := &deductorBlock{
					payerName:     name,
					payerTAN:      strings.ToUpper(fields[tanIdx]),
					hasSummary:    true,
					summaryAmount: vals[0],
					summaryTDSDed: vals[1],
					summaryTDSDep: vals[2],
				}
				blocks = append(blocks, blk)
				current = blk
				continue
			}
		}

		// Transaction detail row under current deductor.
		if current != nil {
			sec := ""
			dtStr := ""
			for i, f := range fields {
				uf := strings.ToUpper(f)
				if sec == "" && valid26ASSections[uf] {
					sec = uf
					// Look for date in the next field (or anywhere after).
					for j := i + 1; j < len(fields); j++ {
						if _, err := ParseIndianDate(fields[j]); err == nil {
							dtStr = fields[j]
							break
						}
					}
					break
				}
			}
			if sec != "" && dtStr != "" {
				dt, err := ParseIndianDate(dtStr)
				if err != nil {
					continue
				}
				vals, ok := trailingFieldAmounts(fields, 3)
				if !ok {
					continue
				}
				if sec == "192" {
					current.salaryDetails = append(current.salaryDetails, model.SalaryRecord{
						Source:         "Form 26AS (Sec 192)",
						EmployerName:   current.payerName,
						EmployerTAN:    current.payerTAN,
						FinancialYear:  fy,
						AssessmentYear: ay,
						TDSDeducted:    vals[1],
						Notes:          fmt.Sprintf("Sec 192 payment on %s: INR %.2f (TDS deposited INR %.2f)", dt.Format("2006-01-02"), vals[0], vals[2]),
					})
				} else {
					current.details = append(current.details, model.OtherSourceIncome{
						Source:          "Form 26AS Text",
						Category:        categorize26ASSection(sec, current.payerName, line),
						PayerName:       current.payerName,
						PayerTAN:        current.payerTAN,
						SectionCode:     sec,
						TransactionDate: dt,
						HasDate:         true,
						GrossAmountINR:  vals[0],
						TDSDeductedINR:  vals[1],
						TDSDepositedINR: vals[2],
						Notes:           fmt.Sprintf("Imported from %s", fileName),
					})
				}
			}
		}
	}

	var otherSources []model.OtherSourceIncome
	var salaryTDS []model.SalaryRecord
	var warnings []string

	for _, blk := range blocks {
		if len(blk.details) > 0 || len(blk.salaryDetails) > 0 {
			otherSources = append(otherSources, blk.details...)
			salaryTDS = append(salaryTDS, blk.salaryDetails...)
		} else if blk.hasSummary && blk.summaryAmount > 0 {
			otherSources = append(otherSources, model.OtherSourceIncome{
				Source:          "Form 26AS Text",
				Category:        "Other (Check Section)",
				PayerName:       blk.payerName,
				PayerTAN:        blk.payerTAN,
				GrossAmountINR:  blk.summaryAmount,
				TDSDeductedINR:  blk.summaryTDSDed,
				TDSDepositedINR: blk.summaryTDSDep,
				Notes:           fmt.Sprintf("Summary row from %s (no detail lines parsed)", fileName),
			})
		}
	}

	if len(otherSources) == 0 && len(salaryTDS) == 0 {
		warnings = append(warnings, fmt.Sprintf("Form 26AS text %s: no Part A TDS entries matched", fileName))
	}
	return otherSources, salaryTDS, warnings, nil
}

func trailingFieldAmounts(fields []string, n int) ([]float64, bool) {
	var nums []float64
	for i := len(fields) - 1; i >= 0 && len(nums) < n; i-- {
		s := strings.TrimSpace(fields[i])
		if s == "" {
			continue
		}
		v, ok, err := ParseINR(s)
		if err != nil || !ok {
			return nil, false
		}
		nums = append(nums, v)
	}
	if len(nums) != n {
		return nil, false
	}
	// Reverse to restore left-to-right order.
	for i, j := 0, len(nums)-1; i < j; i, j = i+1, j-1 {
		nums[i], nums[j] = nums[j], nums[i]
	}
	return nums, true
}
