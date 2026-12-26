package cmd

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/xuri/excelize/v2"
)

const (
	form44SheetPartA    = "Part A - General"
	form44SheetPartB    = "Part B - FTC Summary"
	form44SheetPartC    = "Part C - Tax Refunds"
	form44SheetAudit    = "Audit Trail"
	form44SheetWarnings = "Warnings"

	form44EmbedPartA    = "Form 44 - Part A"
	form44EmbedPartB    = "Form 44 - Part B FTC"
	form44EmbedPartC    = "Form 44 - Part C Refunds"
	form44EmbedAudit    = "Form 44 - Audit Trail"
	form44EmbedWarnings = "Form 44 - Warnings"
)

type form44SheetNames struct {
	partA    string
	partB    string
	partC    string
	audit    string
	warnings string
}

var (
	standaloneForm44Sheets = form44SheetNames{
		partA:    form44SheetPartA,
		partB:    form44SheetPartB,
		partC:    form44SheetPartC,
		audit:    form44SheetAudit,
		warnings: form44SheetWarnings,
	}
	embeddedForm44Sheets = form44SheetNames{
		partA:    form44EmbedPartA,
		partB:    form44EmbedPartB,
		partC:    form44EmbedPartC,
		audit:    form44EmbedAudit,
		warnings: form44EmbedWarnings,
	}
)

type form44Styles struct {
	header int
	total  int
	inr    int
	fc     int
	rate   int
	pct    int
	bold   int
}

func newForm44Styles(f *excelize.File) (form44Styles, error) {
	var st form44Styles
	var err error
	if st.header, err = f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"#E8EEF5"}, Pattern: 1},
		Alignment: &excelize.Alignment{WrapText: true, Vertical: "center"},
	}); err != nil {
		return st, err
	}
	if st.total, err = f.NewStyle(&excelize.Style{
		Font:         &excelize.Font{Bold: true},
		CustomNumFmt: strPtr(inrNumFmt),
		Border: []excelize.Border{
			{Type: "top", Color: "000000", Style: 1},
		},
	}); err != nil {
		return st, err
	}
	if st.inr, err = newINRStyle(f); err != nil {
		return st, err
	}
	if st.fc, err = f.NewStyle(&excelize.Style{CustomNumFmt: strPtr("#,##0.00")}); err != nil {
		return st, err
	}
	if st.rate, err = f.NewStyle(&excelize.Style{CustomNumFmt: strPtr("#,##0.0000")}); err != nil {
		return st, err
	}
	if st.pct, err = f.NewStyle(&excelize.Style{CustomNumFmt: strPtr(`0.00"%"`)}); err != nil {
		return st, err
	}
	if st.bold, err = f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}}); err != nil {
		return st, err
	}
	return st, nil
}

func writeForm44HeaderRow(f *excelize.File, sheet string, headers []string, widths []float64, style int) error {
	for i, h := range headers {
		cell, err := excelize.CoordinatesToCellName(i+1, 1)
		if err != nil {
			return err
		}
		if err := f.SetCellValue(sheet, cell, h); err != nil {
			return err
		}
		if err := f.SetCellStyle(sheet, cell, cell, style); err != nil {
			return err
		}
		if i < len(widths) && widths[i] > 0 {
			col, err := excelize.ColumnNumberToName(i + 1)
			if err != nil {
				return err
			}
			if err := f.SetColWidth(sheet, col, col, widths[i]); err != nil {
				return err
			}
		}
	}
	return nil
}

// WriteForm44Workbook creates the standalone multi-sheet Form 44 prefill Excel workbook atomically.
func WriteForm44Workbook(report *Form44Report, outputPath string) error {
	f := excelize.NewFile()
	defer f.Close()

	if err := writeForm44SheetsToFile(f, report, standaloneForm44Sheets, true); err != nil {
		return err
	}
	return safeSaveWorkbook(f, outputPath)
}

// AppendForm44SheetsToWorkbook adds or updates Form 44 output sheets inside an existing workbook in-place.
func AppendForm44SheetsToWorkbook(workbookPath string, report *Form44Report) error {
	return WriteForm44IntoWorkbook(workbookPath, workbookPath, report)
}

// WriteForm44IntoWorkbook opens srcWorkbookPath, adds or replaces the Form 44 output sheets
// without disturbing existing tabs, and saves atomically to destWorkbookPath.
func WriteForm44IntoWorkbook(srcWorkbookPath, destWorkbookPath string, report *Form44Report) error {
	f, err := excelize.OpenFile(srcWorkbookPath)
	if err != nil {
		return fmt.Errorf("open workbook %q: %w", srcWorkbookPath, err)
	}
	defer f.Close()

	if err := writeForm44SheetsToFile(f, report, embeddedForm44Sheets, false); err != nil {
		return err
	}
	return safeSaveWorkbook(f, destWorkbookPath)
}

func recreateSheet(f *excelize.File, name string) error {
	if idx, err := f.GetSheetIndex(name); err == nil && idx != -1 {
		if err := f.DeleteSheet(name); err != nil {
			return err
		}
	}
	_, err := f.NewSheet(name)
	return err
}

func writeForm44SheetsToFile(f *excelize.File, report *Form44Report, names form44SheetNames, renameFirst bool) error {
	st, err := newForm44Styles(f)
	if err != nil {
		return fmt.Errorf("create styles: %w", err)
	}

	if renameFirst {
		defaultSheet := f.GetSheetName(0)
		if err := f.SetSheetName(defaultSheet, names.partA); err != nil {
			return err
		}
	} else {
		if err := recreateSheet(f, names.partA); err != nil {
			return err
		}
	}
	if err := recreateSheet(f, names.partB); err != nil {
		return err
	}
	if err := recreateSheet(f, names.partC); err != nil {
		return err
	}
	if err := recreateSheet(f, names.audit); err != nil {
		return err
	}
	if len(report.Warnings) > 0 {
		if err := recreateSheet(f, names.warnings); err != nil {
			return err
		}
	} else if !renameFirst {
		if idx, err := f.GetSheetIndex(names.warnings); err == nil && idx != -1 {
			_ = f.DeleteSheet(names.warnings)
		}
	}

	// --- Sheet 1: Part A - General ---
	if err := writeForm44HeaderRow(f, names.partA, []string{"Field", "Value"}, []float64{36, 48}, st.header); err != nil {
		return err
	}
	kvRows := []struct {
		k     string
		v     any
		style int
	}{
		{"Form", "Form No. 44 (Statement of Foreign Income & FTC)", 0},
		{"Applicable Rule", report.Rule, 0},
		{"Tax Year", report.TaxYear, 0},
		{"Assessment Year", report.AssessmentYear, 0},
		{"Generated At (UTC)", report.GeneratedAt, 0},
		{"Name", report.PartA.Name, 0},
		{"PAN", report.PartA.PAN, 0},
		{"Residential Status", report.PartA.ResidentialStatus, 0},
		{"Email", report.PartA.Email, 0},
		{"Mobile", report.PartA.Mobile, 0},
		{"Total Indian Tax (INR)", report.PartA.TotalIndianTax, st.inr},
		{"Total Taxable Income (INR)", report.PartA.TotalTaxableIncome, st.inr},
		{"Effective Indian Tax Rate (%)", report.PartA.EffectiveIndianRate, st.pct},
		{"Total Foreign Income (INR)", report.Totals.TotalForeignIncomeINR, st.inr},
		{"Total Foreign Tax Paid (INR)", report.Totals.TotalForeignTaxPaidINR, st.inr},
		{"Total Eligible Foreign Tax (INR)", report.Totals.TotalEligibleForeignTaxINR, st.inr},
		{"Total Indian Tax Payable on Foreign Income (INR)", report.Totals.TotalIndianTaxPayableINR, st.inr},
		{"Total FTC Claimed (INR)", report.Totals.TotalFTCClaimedINR, st.total},
		{"Part C - Total Foreign Tax Refund (INR)", report.Totals.TotalPartCRefundINR, st.inr},
		{"Part C - FTC Portion of Refund (INR)", report.Totals.TotalPartCFTCPortionINR, st.inr},
		{"Warnings Count", len(report.Warnings), 0},
	}
	for i, kv := range kvRows {
		rowNum := i + 2
		kCell, _ := excelize.CoordinatesToCellName(1, rowNum)
		vCell, _ := excelize.CoordinatesToCellName(2, rowNum)
		if err := f.SetCellValue(names.partA, kCell, kv.k); err != nil {
			return err
		}
		if err := f.SetCellStyle(names.partA, kCell, kCell, st.bold); err != nil {
			return err
		}
		if err := f.SetCellValue(names.partA, vCell, kv.v); err != nil {
			return err
		}
		if kv.style != 0 {
			if err := f.SetCellStyle(names.partA, vCell, vCell, kv.style); err != nil {
				return err
			}
		}
	}
	// Add portal filing checklist below Part A summary.
	chkStart := len(kvRows) + 4
	titleCell, _ := excelize.CoordinatesToCellName(1, chkStart)
	_ = f.SetCellValue(names.partA, titleCell, "e-Filing Portal Checklist")
	_ = f.SetCellStyle(names.partA, titleCell, titleCell, st.header)
	_ = f.SetCellStyle(names.partA, fmt.Sprintf("B%d", chkStart), fmt.Sprintf("B%d", chkStart), st.header)
	checklist := []string{
		"Log in to incometax.gov.in -> e-File -> Income Tax Forms -> Form 44 (Rule 76).",
		"Verify Part A profile details auto-prefilled from your PAN profile.",
		fmt.Sprintf("Enter each row from '%s' under the corresponding Country & Head of Income.", names.partB),
		"If Part C has refund rows, report them under Rule 76(14) foreign tax refund disclosures.",
		"Attach supporting proof (Form 1042-S / brokerage tax withholding statements / foreign return) as PDF/ZIP.",
		"Verify using EVC (Aadhaar OTP) or DSC (and CA certification/UDIN if required).",
	}
	for i, item := range checklist {
		r := chkStart + 1 + i
		_ = f.SetCellValue(names.partA, fmt.Sprintf("A%d", r), fmt.Sprintf("Step %d", i+1))
		_ = f.SetCellValue(names.partA, fmt.Sprintf("B%d", r), item)
	}

	// --- Sheet 2: Part B - FTC Summary ---
	partBHeaders := []string{
		"Sl No", "Country / Territory", "Head of Income", "Relief Type", "DTAA Article",
		"DTAA Rate (%)", "Currency", "Foreign Income (FC)", "Foreign Income (INR)",
		"Foreign Tax Paid (FC)", "Foreign Tax Paid (INR)", "Eligible Foreign Tax (INR)",
		"Indian Tax Rate (%)", "Indian Tax Payable (INR)", "FTC Claimed (INR)",
	}
	partBWidths := []float64{8, 28, 28, 24, 18, 13, 10, 18, 20, 18, 20, 22, 16, 22, 20}
	if err := writeForm44HeaderRow(f, names.partB, partBHeaders, partBWidths, st.header); err != nil {
		return err
	}
	for i, row := range report.PartB {
		r := i + 2
		_ = f.SetCellValue(names.partB, fmt.Sprintf("A%d", r), row.SlNo)
		_ = f.SetCellStr(names.partB, fmt.Sprintf("B%d", r), row.Country)
		_ = f.SetCellStr(names.partB, fmt.Sprintf("C%d", r), row.HeadOfIncome)
		_ = f.SetCellStr(names.partB, fmt.Sprintf("D%d", r), row.ReliefSection)
		_ = f.SetCellStr(names.partB, fmt.Sprintf("E%d", r), row.DTAAArticle)
		_ = f.SetCellValue(names.partB, fmt.Sprintf("F%d", r), row.DTAARate)
		_ = f.SetCellStyle(names.partB, fmt.Sprintf("F%d", r), fmt.Sprintf("F%d", r), st.pct)
		_ = f.SetCellStr(names.partB, fmt.Sprintf("G%d", r), row.Currency)
		_ = f.SetCellValue(names.partB, fmt.Sprintf("H%d", r), row.GrossIncomeFC)
		_ = f.SetCellStyle(names.partB, fmt.Sprintf("H%d", r), fmt.Sprintf("H%d", r), st.fc)
		_ = f.SetCellValue(names.partB, fmt.Sprintf("I%d", r), row.GrossIncomeINR)
		_ = f.SetCellStyle(names.partB, fmt.Sprintf("I%d", r), fmt.Sprintf("I%d", r), st.inr)
		_ = f.SetCellValue(names.partB, fmt.Sprintf("J%d", r), row.TaxPaidFC)
		_ = f.SetCellStyle(names.partB, fmt.Sprintf("J%d", r), fmt.Sprintf("J%d", r), st.fc)
		_ = f.SetCellValue(names.partB, fmt.Sprintf("K%d", r), row.TaxPaidINR)
		_ = f.SetCellStyle(names.partB, fmt.Sprintf("K%d", r), fmt.Sprintf("K%d", r), st.inr)
		_ = f.SetCellValue(names.partB, fmt.Sprintf("L%d", r), row.EligibleForeignTaxINR)
		_ = f.SetCellStyle(names.partB, fmt.Sprintf("L%d", r), fmt.Sprintf("L%d", r), st.inr)
		_ = f.SetCellValue(names.partB, fmt.Sprintf("M%d", r), row.IndianTaxRate)
		_ = f.SetCellStyle(names.partB, fmt.Sprintf("M%d", r), fmt.Sprintf("M%d", r), st.pct)
		_ = f.SetCellValue(names.partB, fmt.Sprintf("N%d", r), row.IndianTaxPayableINR)
		_ = f.SetCellStyle(names.partB, fmt.Sprintf("N%d", r), fmt.Sprintf("N%d", r), st.inr)
		_ = f.SetCellFormula(names.partB, fmt.Sprintf("O%d", r), fmt.Sprintf("MIN(L%d,N%d)", r, r))
		_ = f.SetCellStyle(names.partB, fmt.Sprintf("O%d", r), fmt.Sprintf("O%d", r), st.inr)
	}
	if len(report.PartB) > 0 {
		lastRow := len(report.PartB) + 1
		totRow := lastRow + 1
		_ = f.SetCellValue(names.partB, fmt.Sprintf("B%d", totRow), "Total")
		_ = f.SetCellStyle(names.partB, fmt.Sprintf("B%d", totRow), fmt.Sprintf("B%d", totRow), st.bold)
		for _, col := range []string{"I", "K", "L", "N", "O"} {
			_ = f.SetCellFormula(names.partB, fmt.Sprintf("%s%d", col, totRow), fmt.Sprintf("SUM(%s2:%s%d)", col, col, lastRow))
			_ = f.SetCellStyle(names.partB, fmt.Sprintf("%s%d", col, totRow), fmt.Sprintf("%s%d", col, totRow), st.total)
		}
	} else {
		_ = f.SetCellValue(names.partB, "A2", "No Part B foreign income events for the selected tax year.")
	}

	// --- Sheet 3: Part C - Tax Refunds ---
	partCHeaders := []string{
		"Sl No", "Refund Date", "Country / Territory", "Original Tax Year", "Reason for Refund",
		"Currency", "Foreign Tax Refund (FC)", "SBI TTBR Target Date", "SBI TTBR Effective Date",
		"SBI TTBR", "Foreign Tax Refund (INR)", "Portion for Which FTC Claimed (INR)",
		"Original FTC Claimed (INR)", "Source Reference",
	}
	partCWidths := []float64{8, 14, 28, 18, 30, 10, 20, 18, 20, 12, 22, 28, 24, 30}
	if err := writeForm44HeaderRow(f, names.partC, partCHeaders, partCWidths, st.header); err != nil {
		return err
	}
	for i, row := range report.PartC {
		r := i + 2
		_ = f.SetCellValue(names.partC, fmt.Sprintf("A%d", r), row.SlNo)
		_ = f.SetCellStr(names.partC, fmt.Sprintf("B%d", r), row.RefundDate)
		_ = f.SetCellStr(names.partC, fmt.Sprintf("C%d", r), row.Country)
		_ = f.SetCellStr(names.partC, fmt.Sprintf("D%d", r), row.OriginalTaxYear)
		_ = f.SetCellStr(names.partC, fmt.Sprintf("E%d", r), row.Reason)
		_ = f.SetCellStr(names.partC, fmt.Sprintf("F%d", r), row.Currency)
		_ = f.SetCellValue(names.partC, fmt.Sprintf("G%d", r), row.RefundAmountFC)
		_ = f.SetCellStyle(names.partC, fmt.Sprintf("G%d", r), fmt.Sprintf("G%d", r), st.fc)
		_ = f.SetCellStr(names.partC, fmt.Sprintf("H%d", r), row.TTBRTargetDate)
		_ = f.SetCellStr(names.partC, fmt.Sprintf("I%d", r), row.TTBREffectiveDate)
		_ = f.SetCellValue(names.partC, fmt.Sprintf("J%d", r), row.TTBRRate)
		_ = f.SetCellStyle(names.partC, fmt.Sprintf("J%d", r), fmt.Sprintf("J%d", r), st.rate)
		_ = f.SetCellValue(names.partC, fmt.Sprintf("K%d", r), row.RefundAmountINR)
		_ = f.SetCellStyle(names.partC, fmt.Sprintf("K%d", r), fmt.Sprintf("K%d", r), st.inr)
		_ = f.SetCellValue(names.partC, fmt.Sprintf("L%d", r), row.FTCPortionINR)
		_ = f.SetCellStyle(names.partC, fmt.Sprintf("L%d", r), fmt.Sprintf("L%d", r), st.inr)
		_ = f.SetCellValue(names.partC, fmt.Sprintf("M%d", r), row.OriginalFTCClaimedINR)
		_ = f.SetCellStyle(names.partC, fmt.Sprintf("M%d", r), fmt.Sprintf("M%d", r), st.inr)
		_ = f.SetCellStr(names.partC, fmt.Sprintf("N%d", r), row.SourceRef)
	}
	if len(report.PartC) > 0 {
		lastRow := len(report.PartC) + 1
		totRow := lastRow + 1
		_ = f.SetCellValue(names.partC, fmt.Sprintf("C%d", totRow), "Total")
		_ = f.SetCellStyle(names.partC, fmt.Sprintf("C%d", totRow), fmt.Sprintf("C%d", totRow), st.bold)
		for _, col := range []string{"K", "L"} {
			_ = f.SetCellFormula(names.partC, fmt.Sprintf("%s%d", col, totRow), fmt.Sprintf("SUM(%s2:%s%d)", col, col, lastRow))
			_ = f.SetCellStyle(names.partC, fmt.Sprintf("%s%d", col, totRow), fmt.Sprintf("%s%d", col, totRow), st.total)
		}
	} else {
		_ = f.SetCellValue(names.partC, "A2", "No Part C foreign tax refund disclosures for the selected tax year.")
	}

	// --- Sheet 4: Audit Trail ---
	auditHeaders := []string{
		"Event Date", "Country", "Head of Income", "Nature", "Symbol",
		"Currency", "Gross Income (FC)", "Tax Withheld (FC)", "TTBR Target Date",
		"SBI TTBR Effective Date", "SBI TTBR", "Gross Income (INR)", "Tax Paid (INR)",
		"DTAA Cap Status", "Eligible Tax (INR)", "Source Ref", "SBI PDF Ref",
	}
	auditWidths := []float64{13, 26, 26, 22, 10, 10, 16, 16, 16, 20, 12, 18, 18, 34, 18, 30, 32}
	if err := writeForm44HeaderRow(f, names.audit, auditHeaders, auditWidths, st.header); err != nil {
		return err
	}
	for i, row := range report.AuditTrail {
		r := i + 2
		_ = f.SetCellStr(names.audit, fmt.Sprintf("A%d", r), row.Date)
		_ = f.SetCellStr(names.audit, fmt.Sprintf("B%d", r), row.Country)
		_ = f.SetCellStr(names.audit, fmt.Sprintf("C%d", r), row.HeadOfIncome)
		_ = f.SetCellStr(names.audit, fmt.Sprintf("D%d", r), row.IncomeNature)
		_ = f.SetCellStr(names.audit, fmt.Sprintf("E%d", r), row.Symbol)
		_ = f.SetCellStr(names.audit, fmt.Sprintf("F%d", r), row.Currency)
		_ = f.SetCellValue(names.audit, fmt.Sprintf("G%d", r), row.GrossIncomeFC)
		_ = f.SetCellStyle(names.audit, fmt.Sprintf("G%d", r), fmt.Sprintf("G%d", r), st.fc)
		_ = f.SetCellValue(names.audit, fmt.Sprintf("H%d", r), row.TaxWithheldFC)
		_ = f.SetCellStyle(names.audit, fmt.Sprintf("H%d", r), fmt.Sprintf("H%d", r), st.fc)
		_ = f.SetCellStr(names.audit, fmt.Sprintf("I%d", r), row.TTBRTargetDate)
		_ = f.SetCellStr(names.audit, fmt.Sprintf("J%d", r), row.TTBREffectiveDate)
		_ = f.SetCellValue(names.audit, fmt.Sprintf("K%d", r), row.TTBRRate)
		_ = f.SetCellStyle(names.audit, fmt.Sprintf("K%d", r), fmt.Sprintf("K%d", r), st.rate)
		_ = f.SetCellValue(names.audit, fmt.Sprintf("L%d", r), row.GrossIncomeINR)
		_ = f.SetCellStyle(names.audit, fmt.Sprintf("L%d", r), fmt.Sprintf("L%d", r), st.inr)
		_ = f.SetCellValue(names.audit, fmt.Sprintf("M%d", r), row.TaxPaidINR)
		_ = f.SetCellStyle(names.audit, fmt.Sprintf("M%d", r), fmt.Sprintf("M%d", r), st.inr)
		_ = f.SetCellStr(names.audit, fmt.Sprintf("N%d", r), row.DTAAStatusNote)
		_ = f.SetCellValue(names.audit, fmt.Sprintf("O%d", r), row.EligibleForeignTaxINR)
		_ = f.SetCellStyle(names.audit, fmt.Sprintf("O%d", r), fmt.Sprintf("O%d", r), st.inr)
		_ = f.SetCellStr(names.audit, fmt.Sprintf("P%d", r), row.SourceRef)
		_ = f.SetCellStr(names.audit, fmt.Sprintf("Q%d", r), row.TTBRSourcePDF)
	}

	// --- Sheet 5: Warnings (only when non-empty) ---
	if len(report.Warnings) > 0 {
		if err := writeForm44HeaderRow(f, names.warnings, []string{"#", "Warning"}, []float64{6, 100}, st.header); err != nil {
			return err
		}
		for i, w := range report.Warnings {
			r := i + 2
			_ = f.SetCellValue(names.warnings, fmt.Sprintf("A%d", r), i+1)
			_ = f.SetCellStr(names.warnings, fmt.Sprintf("B%d", r), w)
		}
	}

	return nil
}

// WriteForm44JSON writes the computed Form44Report as pretty-printed JSON atomically.
func WriteForm44JSON(report *Form44Report, jsonPath string) error {
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal Form 44 JSON: %w", err)
	}
	data = append(data, '\n')

	dir := filepath.Dir(jsonPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create JSON output directory: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".incometax-form44-*.json")
	if err != nil {
		return fmt.Errorf("create temp JSON file: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp JSON file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp JSON file: %w", err)
	}
	if err := os.Rename(tmpName, jsonPath); err != nil {
		return fmt.Errorf("replace JSON file '%s': %w", jsonPath, err)
	}
	cleanup = false
	return nil
}

// WriteForm44Template creates a starter CSV or XLSX template with realistic TY 2026-27 sample rows.
func WriteForm44Template(path string) error {
	ext := strings.ToLower(filepath.Ext(path))
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create template directory: %w", err)
	}

	partBHeaders := []string{
		"Date", "Country", "Currency", "Head of Income", "Income Nature",
		"Symbol", "Gross Income (FC)", "Tax Withheld (FC)", "DTAA Article", "DTAA Rate (%)", "Source Ref",
	}
	partBSamples := [][]string{
		{"2026-06-15", "US", "USD", HeadOtherSources, "Dividend", "AAPL", "200.00", "50.00", "Article 10(2)(b)", "25", "Sample Brokerage Dividend"},
		{"2026-09-20", "US", "USD", HeadCapitalGainsLT, "Capital Gain - Stock Sale", "MSFT", "1500.00", "0.00", "Article 13", "0", "Sample RSU LTCG Sale"},
	}

	if ext == ".csv" {
		tmp, err := os.CreateTemp(dir, ".incometax-tmpl-*.csv")
		if err != nil {
			return fmt.Errorf("create temp template CSV: %w", err)
		}
		tmpName := tmp.Name()
		cleanup := true
		defer func() {
			if cleanup {
				_ = os.Remove(tmpName)
			}
		}()
		cw := csv.NewWriter(tmp)
		if err := cw.Write(partBHeaders); err != nil {
			_ = tmp.Close()
			return err
		}
		for _, r := range partBSamples {
			if err := cw.Write(r); err != nil {
				_ = tmp.Close()
				return err
			}
		}
		cw.Flush()
		if err := cw.Error(); err != nil {
			_ = tmp.Close()
			return err
		}
		if err := tmp.Close(); err != nil {
			return err
		}
		if err := os.Rename(tmpName, path); err != nil {
			return err
		}
		cleanup = false
		return nil
	}

	f := excelize.NewFile()
	defer f.Close()
	st, err := newForm44Styles(f)
	if err != nil {
		return err
	}

	_ = f.SetSheetName(f.GetSheetName(0), "Profile")
	_, _ = f.NewSheet("PartB_Income")
	_, _ = f.NewSheet("PartC_Refunds")

	if err := writeForm44HeaderRow(f, "Profile", []string{"Field", "Value"}, []float64{28, 36}, st.header); err != nil {
		return err
	}
	profileRows := [][]string{
		{"Name", "Your Full Name"},
		{"PAN", "ABCDE1234F"},
		{"Residential Status", "Resident"},
		{"Email", "you@example.com"},
		{"Mobile", "9876543210"},
		{"Total Indian Tax", "850000"},
		{"Total Taxable Income", "3000000"},
		{"Indian Tax Rate (%)", ""},
		{"LTCG Rate (%)", "13.0"},
		{"STCG Rate (%)", "20.8"},
	}
	for i, r := range profileRows {
		row := r
		cell, _ := excelize.CoordinatesToCellName(1, i+2)
		_ = f.SetSheetRow("Profile", cell, &row)
	}

	if err := writeForm44HeaderRow(f, "PartB_Income", partBHeaders, []float64{13, 10, 10, 26, 24, 10, 18, 18, 18, 14, 28}, st.header); err != nil {
		return err
	}
	for i, r := range partBSamples {
		row := r
		cell, _ := excelize.CoordinatesToCellName(1, i+2)
		_ = f.SetSheetRow("PartB_Income", cell, &row)
	}

	partCHeaders := []string{
		"Refund Date", "Country", "Currency", "Original Tax Year", "Reason",
		"Refund Amount (FC)", "FTC Portion (FC)", "Original FTC (INR)", "Source Ref",
	}
	partCSamples := [][]string{
		{"2026-08-10", "US", "USD", "2024-25", "Revision of foreign tax return", "100.00", "100.00", "8350.00", "Sample IRS Refund Notice"},
	}
	if err := writeForm44HeaderRow(f, "PartC_Refunds", partCHeaders, []float64{14, 10, 10, 18, 30, 18, 18, 18, 28}, st.header); err != nil {
		return err
	}
	for i, r := range partCSamples {
		row := r
		cell, _ := excelize.CoordinatesToCellName(1, i+2)
		_ = f.SetSheetRow("PartC_Refunds", cell, &row)
	}

	return safeSaveWorkbook(f, path)
}
