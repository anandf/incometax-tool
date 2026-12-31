package taxdocs

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/anandf/incometax-tool/internal/model"
)

// DetectTextDocType identifies TRACES caret-delimited Form 26AS text, PDF/plain Form 26AS,
// Form 16, Form 12BA, or Form 12B from extracted text.
func DetectTextDocType(text string) string {
	if IsCaret26AS(text) {
		return "26as-text"
	}
	upper := strings.ToUpper(text)
	if strings.Contains(upper, "FORM 26AS") ||
		strings.Contains(upper, "ANNUAL TAX STATEMENT") ||
		strings.Contains(upper, "SECTION 203AA") {
		return "26as"
	}
	return DetectSalaryDocType(text)
}

// ImportFile imports a single Indian tax document (ITR Pre-fill JSON, AIS/TIS JSON, TRACES 26AS text,
// Form 16/12BA/12B/26AS PDF or TXT, or Indian Equity/MF XLSX).
func ImportFile(path, docType, pdfPassword string) (*model.ImportResult, error) {
	return ImportFiles([]string{path}, docType, pdfPassword)
}

// ImportFiles imports and merges multiple Indian tax documents, automatically reconciling
// Form 12BA and AIS JSON salary records with Form 16 / ITR Pre-fill JSON records.
func ImportFiles(paths []string, docType, pdfPassword string) (*model.ImportResult, error) {
	if len(paths) == 0 {
		return nil, fmt.Errorf("at least one input file is required")
	}

	merged := &model.ImportResult{}
	mode := normalizeDocType(docType)

	for _, p := range paths {
		ext := strings.ToLower(filepath.Ext(p))
		base := filepath.Base(p)

		// Legacy .xls guidance.
		if ext == ".xls" {
			return nil, fmt.Errorf("legacy .xls file %q is not supported directly; open it in Excel/LibreOffice and save as .xlsx or .csv", p)
		}

		// JSON exports (ITR Pre-filled JSON, AIS / TIS JSON).
		if mode == "itr-prefill" || mode == "ais" || (mode == "auto" && ext == ".json") {
			data, err := os.ReadFile(p)
			if err != nil {
				return nil, fmt.Errorf("read JSON %q: %w", p, err)
			}
			resolved := mode
			if resolved == "auto" {
				resolved = DetectJSONDocType(data)
				if resolved == "" {
					return nil, fmt.Errorf("could not auto-detect JSON format for %q (specify --type itr-prefill or --type ais)", p)
				}
			}
			var part *model.ImportResult
			switch resolved {
			case "itr-prefill":
				part, err = ParseITRPrefillJSON(data, base)
			case "ais", "ais-encrypted":
				part, err = ParseAISJSON(data, base)
			default:
				return nil, fmt.Errorf("unsupported JSON doc type %q for %q", resolved, p)
			}
			if err != nil {
				return nil, err
			}
			mergeImportResult(merged, part)
			continue
		}

		// Indian Equity / MF XLSX reports.
		if mode == "indian-cg" || (mode == "auto" && (ext == ".xlsx" || ext == ".xlsm")) {
			if mode == "auto" && !DetectIndianInvestmentsXLSX(p) {
				return nil, fmt.Errorf("file %q does not match Indian Equity/Mutual Fund capital-gains headers", p)
			}
			cgs, skipped, warns, err := ParseIndianInvestmentsXLSX(p)
			if err != nil {
				return nil, err
			}
			merged.IndianCapitalGains = append(merged.IndianCapitalGains, cgs...)
			merged.SkippedRows += skipped
			merged.Warnings = append(merged.Warnings, warns...)
			continue
		}

		// PDF / TXT documents (Form 16, 12BA, 12B, 26AS PDF, TRACES 26AS caret text).
		text, err := ExtractPDFText(p, pdfPassword)
		if err != nil {
			return nil, err
		}
		resolved := mode
		if resolved == "auto" {
			resolved = DetectTextDocType(text)
			if resolved == "" {
				return nil, fmt.Errorf("could not auto-detect document type for %q (specify --type form16|form12ba|form12b|26as|26as-text)", p)
			}
		}

		switch resolved {
		case "26as-text":
			other, salTDS, warns, err := ParseForm26ASCaretText(text, base)
			if err != nil {
				return nil, err
			}
			merged.OtherSources = append(merged.OtherSources, other...)
			if len(salTDS) > 0 {
				merged.Warnings = append(merged.Warnings, fmt.Sprintf("Form 26AS text %s: routed %d Sec 192 salary row(s) away from Other Sources to avoid double-counting with Form 16 / ITR Pre-fill", base, len(salTDS)))
			}
			merged.Warnings = append(merged.Warnings, warns...)
		case "26as":
			other, salTDS, warns, err := ParseForm26AS(text, base)
			if err != nil {
				return nil, err
			}
			merged.OtherSources = append(merged.OtherSources, other...)
			if len(salTDS) > 0 {
				merged.Warnings = append(merged.Warnings, fmt.Sprintf("Form 26AS %s: routed %d Sec 192 salary row(s) away from Other Sources to avoid double-counting with Form 16 / ITR Pre-fill", base, len(salTDS)))
			}
			merged.Warnings = append(merged.Warnings, warns...)
		case "form16", "form12ba", "form12b":
			rec, warns, err := ParseSalaryDoc(text, resolved, base)
			if err != nil {
				return nil, err
			}
			merged.Salaries = append(merged.Salaries, *rec)
			merged.Warnings = append(merged.Warnings, warns...)
		default:
			return nil, fmt.Errorf("unsupported Indian tax document type %q (expected auto, itr-prefill, ais, 26as-text, 26as, form16, form12ba, form12b, indian-cg)", resolved)
		}
	}

	if len(merged.Salaries) > 1 {
		merged.Salaries = MergeSalaryRecords(merged.Salaries)
	}
	return merged, nil
}

func normalizeDocType(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "auto":
		return "auto"
	case "itr-prefill", "prefill", "itr-json":
		return "itr-prefill"
	case "ais", "tis", "ais-json":
		return "ais"
	case "26as-text", "traces-text":
		return "26as-text"
	default:
		return strings.ToLower(strings.TrimSpace(raw))
	}
}

func mergeImportResult(dst, src *model.ImportResult) {
	dst.Transactions = append(dst.Transactions, src.Transactions...)
	dst.Dividends = append(dst.Dividends, src.Dividends...)
	dst.Holdings = append(dst.Holdings, src.Holdings...)
	dst.Salaries = append(dst.Salaries, src.Salaries...)
	dst.HouseProperties = append(dst.HouseProperties, src.HouseProperties...)
	dst.OtherSources = append(dst.OtherSources, src.OtherSources...)
	dst.IndianCapitalGains = append(dst.IndianCapitalGains, src.IndianCapitalGains...)
	dst.OtherAssetCapitalGains = append(dst.OtherAssetCapitalGains, src.OtherAssetCapitalGains...)
	dst.VDATransactions = append(dst.VDATransactions, src.VDATransactions...)
	dst.DeductionsVIA = append(dst.DeductionsVIA, src.DeductionsVIA...)
	dst.ExemptIncomes = append(dst.ExemptIncomes, src.ExemptIncomes...)
	dst.AssetsLiabilities = append(dst.AssetsLiabilities, src.AssetsLiabilities...)
	dst.CarryForwardLosses = append(dst.CarryForwardLosses, src.CarryForwardLosses...)
	dst.TaxPayments = append(dst.TaxPayments, src.TaxPayments...)
	dst.SkippedRows += src.SkippedRows
	dst.Warnings = append(dst.Warnings, src.Warnings...)
}
