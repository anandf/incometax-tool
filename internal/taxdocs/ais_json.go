package taxdocs

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"github.com/anandf/incometax-tool/internal/model"
)

type aisTaggedOther struct {
	entry model.OtherSourceIncome
	isSFT bool
	isTDS bool
}

// ParseAISJSON parses Indian Income Tax AIS / TIS JSON exports.
// Deduplicates overlapping SFT-016 + TDS-194A (and SFT-015 + TDS-194) entries for the same payer and amount.
// Falls back to tisDetails / tisData summary entries only when no detailed AIS entries are present.
func ParseAISJSON(data []byte, fileName string) (*model.ImportResult, error) {
	if DetectJSONDocType(data) == "ais-encrypted" {
		return nil, fmt.Errorf("file %q appears to be an encrypted AIS Utility JSON; export/save an unencrypted AIS JSON or PDF from the AIS portal/utility", fileName)
	}

	var root map[string]any
	if err := json.Unmarshal(data, &root); err != nil {
		return nil, fmt.Errorf("parse AIS JSON %q: %w", fileName, err)
	}

	res := &model.ImportResult{}
	fy, ay := extractJSONFYAY(root)

	var tagged []aisTaggedOther
	detailSliceNames := []string{"sftdetails", "tdstcsdetails", "aisdetails", "partb", "partb1", "partb2", "partb3"}
	foundDetailed := false

	for _, key := range detailSliceNames {
		sl, ok := findSliceByKey(root, key)
		if !ok || len(sl) == 0 {
			continue
		}
		for _, item := range sl {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			// If an entry nests sub-transactions, iterate over them; otherwise parse the item directly.
			if subs, ok := findSliceByKey(m, "transactions"); ok && len(subs) > 0 {
				parentCat := firstString(m, "infocat", "informationcategory")
				parentDesc := firstString(m, "infodesc", "informationdescription", "subcategory")
				parentCode := strings.ToUpper(firstString(m, "infocode", "sftcode", "section"))
				parentSrc := firstString(m, "sourcename", "infosource", "reportingentityname", "deductorname")
				parentTAN := strings.ToUpper(firstString(m, "sourcetan", "tan", "deductortan"))
				for _, sub := range subs {
					sm, ok := sub.(map[string]any)
					if !ok {
						continue
					}
					if handleAISEntry(sm, key, parentCode, parentCat, parentDesc, parentSrc, parentTAN, fy, ay, fileName, res, &tagged) {
						foundDetailed = true
					}
				}
				continue
			}
			if handleAISEntry(m, key, "", "", "", "", "", fy, ay, fileName, res, &tagged) {
				foundDetailed = true
			}
		}
	}

	if foundDetailed {
		res.OtherSources = deduplicateAISSFTAndTDS(tagged)
	} else {
		// TIS-only fallback.
		for _, key := range []string{"tisdetails", "tisdata"} {
			sl, ok := findSliceByKey(root, key)
			if !ok {
				continue
			}
			for _, item := range sl {
				m, ok := item.(map[string]any)
				if !ok {
					continue
				}
				cat := firstString(m, "infocat", "informationcategory", "category")
				desc := firstString(m, "infodesc", "informationdescription", "subcategory")
				amt := firstFloat(m, "derivedvalue", "processedvalue", "reportedvalue", "reportedamt", "amount")
				if amt == 0 {
					continue
				}
				lower := strings.ToLower(cat + " " + desc)
				if strings.Contains(lower, "salary") {
					res.Salaries = append(res.Salaries, model.SalaryRecord{
						Source:          "AIS JSON",
						EmployerName:    firstString(m, "sourcename", "infosource"),
						FinancialYear:   fy,
						AssessmentYear:  ay,
						GrossSalary17_1: amt,
						Notes:           fmt.Sprintf("From TIS summary (%s) in %s", cat, fileName),
					})
					continue
				}
				outCat := classifyAISCategory("", cat, desc, "")
				res.OtherSources = append(res.OtherSources, model.OtherSourceIncome{
					Source:         "TIS JSON",
					Category:       outCat,
					PayerName:      firstString(m, "sourcename", "infosource", "informationcategory"),
					GrossAmountINR: amt,
					Notes:          fmt.Sprintf("TIS summary from %s", fileName),
				})
			}
		}
	}

	if len(res.Salaries) == 0 && len(res.OtherSources) == 0 {
		res.Warnings = append(res.Warnings, fmt.Sprintf("AIS JSON %s: no Salary or Other Sources entries matched", fileName))
	}
	return res, nil
}

func handleAISEntry(
	m map[string]any,
	containerKey string,
	parentCode, parentCat, parentDesc, parentSrc, parentTAN string,
	fy, ay, fileName string,
	res *model.ImportResult,
	tagged *[]aisTaggedOther,
) bool {
	code := strings.ToUpper(firstString(m, "infocode", "sftcode", "section", "sectioncode"))
	if code == "" {
		code = parentCode
	}
	infoCat := firstString(m, "infocat", "informationcategory", "category")
	if infoCat == "" {
		infoCat = parentCat
	}
	infoDesc := firstString(m, "infodesc", "informationdescription", "subcategory", "description")
	if infoDesc == "" {
		infoDesc = parentDesc
	}
	payer := firstString(m, "sourcename", "infosource", "reportingentityname", "deductorname", "name")
	if payer == "" {
		payer = parentSrc
	}
	tan := strings.ToUpper(firstString(m, "sourcetan", "tan", "deductortan"))
	if tan == "" {
		tan = parentTAN
	}

	amount := firstFloat(m, "reportedamt", "reportedvalue", "derivedvalue", "processedvalue", "amountpaid", "amount")
	tdsDed := firstFloat(m, "tdsdeducted", "taxdeducted")
	tdsDep := firstFloat(m, "tdsdeposited", "taxdeposited")
	if tdsDep == 0 && tdsDed > 0 {
		tdsDep = tdsDed
	}
	if amount == 0 && tdsDed == 0 && tdsDep == 0 {
		return false
	}

	dtStr := firstString(m, "date", "transactiondate", "paymentdate")
	dt, dtErr := ParseIndianDate(dtStr)
	hasDate := dtErr == nil

	codeUpper := strings.ToUpper(code)
	combinedLower := strings.ToLower(code + " " + infoCat + " " + infoDesc)

	// Salary entries (TDS-192 / 192 / Salary category).
	if codeUpper == "192" || codeUpper == "TDS-192" || strings.Contains(combinedLower, "salary") {
		res.Salaries = append(res.Salaries, model.SalaryRecord{
			Source:          "AIS JSON",
			EmployerName:    payer,
			EmployerTAN:     tan,
			FinancialYear:   fy,
			AssessmentYear:  ay,
			GrossSalary17_1: amount,
			TDSDeducted:     tdsDed,
			Notes:           fmt.Sprintf("From AIS JSON (%s) in %s", codeUpper, fileName),
		})
		return true
	}

	isSFT := strings.HasPrefix(codeUpper, "SFT") || containerKey == "sftdetails"
	isTDS := strings.HasPrefix(codeUpper, "TDS") || containerKey == "tdstcsdetails" || tdsDed > 0

	secClean := strings.TrimPrefix(codeUpper, "TDS-")
	outCat := classifyAISCategory(codeUpper, infoCat, infoDesc, payer)

	entry := model.OtherSourceIncome{
		Source:          "AIS JSON",
		Category:        outCat,
		PayerName:       payer,
		PayerTAN:        tan,
		SectionCode:     secClean,
		TransactionDate: dt,
		HasDate:         hasDate,
		GrossAmountINR:  amount,
		TDSDeductedINR:  tdsDed,
		TDSDepositedINR: tdsDep,
		Notes:           fmt.Sprintf("Imported from %s (%s)", fileName, infoDesc),
	}
	*tagged = append(*tagged, aisTaggedOther{entry: entry, isSFT: isSFT, isTDS: isTDS})
	return true
}

func classifyAISCategory(codeUpper, infoCat, infoDesc, payer string) string {
	lower := strings.ToLower(infoCat + " " + infoDesc + " " + payer)
	switch {
	case codeUpper == "SFT-016" || strings.Contains(lower, "interest"):
		if strings.Contains(lower, "saving") {
			return "Savings Interest"
		}
		if strings.Contains(lower, "deposit") || strings.Contains(lower, "term") || strings.Contains(lower, "fd") || strings.Contains(lower, "recurring") {
			return "Term Deposit / FD Interest"
		}
		return "Other Interest"
	case codeUpper == "SFT-015" || strings.Contains(lower, "dividend"):
		if strings.Contains(lower, "mutual fund") || strings.Contains(lower, "amc") {
			return "Mutual Fund Dividend"
		}
		return "Indian Dividend"
	case strings.HasPrefix(codeUpper, "TDS-"):
		sec := strings.TrimPrefix(codeUpper, "TDS-")
		return categorize26ASSection(sec, payer, infoDesc)
	case codeUpper == "194A" || codeUpper == "194" || codeUpper == "194K" || codeUpper == "193":
		return categorize26ASSection(codeUpper, payer, infoDesc)
	default:
		if infoCat != "" {
			return infoCat
		}
		return "Other"
	}
}

func deduplicateAISSFTAndTDS(tagged []aisTaggedOther) []model.OtherSourceIncome {
	used := make([]bool, len(tagged))
	var out []model.OtherSourceIncome

	for i := range tagged {
		if used[i] {
			continue
		}
		cur := tagged[i]
		// If this is an SFT row without TDS, look for a matching TDS row (same payer/TAN & amount within ₹1).
		if cur.isSFT && cur.entry.TDSDeductedINR == 0 {
			for j := i + 1; j < len(tagged); j++ {
				if used[j] || !tagged[j].isTDS {
					continue
				}
				if aisPayerMatches(cur.entry, tagged[j].entry) && math.Abs(cur.entry.GrossAmountINR-tagged[j].entry.GrossAmountINR) <= 1.0 {
					cur.entry.TDSDeductedINR = tagged[j].entry.TDSDeductedINR
					cur.entry.TDSDepositedINR = tagged[j].entry.TDSDepositedINR
					if cur.entry.PayerTAN == "" && tagged[j].entry.PayerTAN != "" {
						cur.entry.PayerTAN = tagged[j].entry.PayerTAN
					}
					if tagged[j].entry.SectionCode != "" {
						cur.entry.SectionCode = tagged[j].entry.SectionCode
					}
					cur.entry.Notes = appendNote(cur.entry.Notes, "Deduplicated AIS SFT + TDS entry")
					used[j] = true
					break
				}
			}
		} else if cur.isTDS && cur.entry.TDSDeductedINR > 0 {
			// Also handle TDS appearing before SFT.
			for j := i + 1; j < len(tagged); j++ {
				if used[j] || !tagged[j].isSFT || tagged[j].entry.TDSDeductedINR > 0 {
					continue
				}
				if aisPayerMatches(cur.entry, tagged[j].entry) && math.Abs(cur.entry.GrossAmountINR-tagged[j].entry.GrossAmountINR) <= 1.0 {
					// Prefer SFT category if more specific (e.g. Savings vs Term Deposit).
					if strings.Contains(strings.ToLower(tagged[j].entry.Category), "saving") {
						cur.entry.Category = tagged[j].entry.Category
					}
					cur.entry.Notes = appendNote(cur.entry.Notes, "Deduplicated AIS SFT + TDS entry")
					used[j] = true
					break
				}
			}
		}
		used[i] = true
		out = append(out, cur.entry)
	}
	return out
}

func aisPayerMatches(a, b model.OtherSourceIncome) bool {
	if a.PayerTAN != "" && b.PayerTAN != "" {
		return strings.EqualFold(a.PayerTAN, b.PayerTAN)
	}
	pa := strings.ToLower(strings.TrimSpace(a.PayerName))
	pb := strings.ToLower(strings.TrimSpace(b.PayerName))
	if pa == "" || pb == "" {
		return false
	}
	return pa == pb || strings.Contains(pa, pb) || strings.Contains(pb, pa)
}
