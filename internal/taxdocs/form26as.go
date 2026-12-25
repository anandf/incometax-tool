package taxdocs

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/anandf/incometax-tool/internal/model"
)

var (
	re26ASSectionDate = regexp.MustCompile(`\b(192A|192|193|194IA|194IB|194IC|194JB|194J|194K|194A|194B|194C|194D|194H|194I|194N|194O|194Q|194R|194S|194)\b\s+(\d{1,2}-[A-Za-z]{3}-\d{4}|\d{1,2}/\d{1,2}/\d{4}|\d{4}-\d{2}-\d{2})`)
	re26ASSrPrefix    = regexp.MustCompile(`^\s*\d+\s+`)
)

// ParseForm26AS parses TRACES Form 26AS Part A TDS entries.
// Section 192 (salary) entries are routed to salaryTDS instead of otherSources so salary is never double-counted.
// When a deductor block has detail rows, only the detail rows are emitted (never also the deductor summary row).
func ParseForm26AS(text, fileName string) ([]model.OtherSourceIncome, []model.SalaryRecord, []string, error) {
	lines := strings.Split(text, "\n")
	fy, ay := extractAYAndFY(text)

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
	for _, line := range lines {
		trim := strings.TrimSpace(line)
		if trim == "" {
			continue
		}
		upper := strings.ToUpper(trim)

		// Stop Part A TDS parsing when reaching subsequent parts (TCS, Self-Assessment Tax, Refund, SFT).
		if strings.Contains(upper, "PART B -") || strings.Contains(upper, "PART-B") ||
			strings.Contains(upper, "PART C -") || strings.Contains(upper, "PART-C") ||
			strings.Contains(upper, "PART D -") || strings.Contains(upper, "PART-D") ||
			strings.Contains(upper, "PART E -") || strings.Contains(upper, "PART-E") ||
			strings.Contains(upper, "DETAILS OF TAX COLLECTED AT SOURCE") {
			inPartB = true
		}
		if inPartB {
			continue
		}

		// Skip obvious table headers and column numbering lines.
		if strings.Contains(upper, "SR. NO.") || strings.Contains(upper, "TAN OF DEDUCTOR") ||
			strings.Contains(upper, "AMOUNT PAID / CREDITED") || strings.Contains(upper, "TOTAL AMOUNT PAID") ||
			strings.Contains(upper, "TRANSACTION DATE") {
			continue
		}

		// Check if this is a deductor summary line (contains a TAN + 3 trailing amounts).
		if tan := tanRegex.FindString(upper); tan != "" {
			// Ignore taxpayer metadata lines (e.g. PAN/TAN info without 3 trailing numbers).
			if vals, ok := extractTrailingAmounts(trim, 3); ok {
				namePart := trim[:strings.Index(upper, tan)]
				namePart = re26ASSrPrefix.ReplaceAllString(namePart, "")
				namePart = strings.TrimSpace(namePart)
				blk := &deductorBlock{
					payerName:     namePart,
					payerTAN:      tan,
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

		// Check if this is a detail transaction line under the current deductor.
		if current != nil {
			if m := re26ASSectionDate.FindStringSubmatch(trim); len(m) == 3 {
				sec := strings.ToUpper(m[1])
				dt, err := ParseIndianDate(m[2])
				if err != nil {
					continue
				}
				vals, ok := extractTrailingAmounts(trim, 3)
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
						Source:          "Form 26AS",
						Category:        categorize26ASSection(sec, current.payerName, trim),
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
			// Fallback when a PDF summary block had no individual detail rows.
			otherSources = append(otherSources, model.OtherSourceIncome{
				Source:          "Form 26AS",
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
		warnings = append(warnings, fmt.Sprintf("Form 26AS %s: no Part A TDS entries matched; verify PDF text layout", fileName))
	}
	return otherSources, salaryTDS, warnings, nil
}

func categorize26ASSection(sec, payer, line string) string {
	lower := strings.ToLower(payer + " " + line)
	switch sec {
	case "194A":
		if strings.Contains(lower, "savings") || strings.Contains(lower, "sb int") {
			return "Savings Interest"
		}
		return "Term Deposit / FD Interest"
	case "194":
		return "Indian Dividend"
	case "194K":
		return "Mutual Fund Dividend"
	case "193":
		return "Interest on Securities"
	default:
		return fmt.Sprintf("Other (Sec %s)", sec)
	}
}
