package taxdocs

import (
	"bytes"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/anandf/incometax-tool/internal/model"
	"github.com/xuri/excelize/v2"
)

func approx(a, b float64) bool {
	return math.Abs(a-b) < 0.011
}

func TestParseForm16Form12BAAndMerge(t *testing.T) {
	res, err := ImportFiles([]string{
		filepath.Join("..", "..", "testdata", "form16_sample.txt"),
		filepath.Join("..", "..", "testdata", "form12ba_sample.txt"),
	}, "auto", "")
	if err != nil {
		t.Fatalf("ImportFiles Form16+12BA failed: %v", err)
	}
	if len(res.Salaries) != 1 {
		t.Fatalf("expected Form 12BA merged into 1 Form 16 row, got %d: %+v", len(res.Salaries), res.Salaries)
	}
	s := res.Salaries[0]
	if s.EmployerTAN != "BLRA12345B" || s.FinancialYear != "FY 2024-25" {
		t.Errorf("unexpected metadata: %+v", s)
	}
	if !approx(s.GrossSalary17_1, 2400000) {
		t.Errorf("17(1) = %v, want 2400000", s.GrossSalary17_1)
	}
	if !approx(s.Perquisites17_2, 350000) {
		t.Errorf("17(2) from 12BA = %v, want 350000", s.Perquisites17_2)
	}
	if !approx(s.ExemptionsSec10, 120000) || !approx(s.StandardDeduction, 75000) || !approx(s.ProfessionalTax, 2400) || !approx(s.ChapterVIADeductions, 150000) {
		t.Errorf("unexpected deductions: %+v", s)
	}
	if !approx(s.TDSDeducted, 512000) {
		t.Errorf("TDS = %v, want 512000", s.TDSDeducted)
	}

	// Ensure Form 16 with existing non-zero 17(2) is NOT double-counted when merged with Form 12BA.
	merged := MergeSalaryRecords([]model.SalaryRecord{
		{Source: "Form 16", EmployerTAN: "BLRA12345B", EmployerName: "Acme", Perquisites17_2: 350000},
		{Source: "Form 12BA", EmployerTAN: "BLRA12345B", EmployerName: "Acme", Perquisites17_2: 350000},
		{Source: "Form 12B", EmployerTAN: "PREV00001A", EmployerName: "Previous Co", GrossSalary17_1: 500000},
	})
	if len(merged) != 2 {
		t.Fatalf("expected 2 rows (Form 16 + Form 12B), got %d", len(merged))
	}
	if !approx(merged[0].Perquisites17_2, 350000) {
		t.Errorf("expected no double-counting of 17(2), got %v", merged[0].Perquisites17_2)
	}
}

func TestParseForm26AS_NoDoubleCountAndSec192Routing(t *testing.T) {
	res, err := ImportFile(filepath.Join("..", "..", "testdata", "form26as_sample.txt"), "auto", "")
	if err != nil {
		t.Fatalf("ImportFile 26AS failed: %v", err)
	}
	// Expected OtherSources:
	// - SBI: 2 detail rows (24000 each = 48000, NOT also the 48000 summary row!)
	// - HDFC Savings: 1 summary row (no detail rows -> 15000)
	// - Infosys (194): 1 detail row (12000)
	// - PPFAS (194K): 1 detail row (8000)
	// Sec 192 (Acme) must NOT appear in OtherSources!
	if len(res.OtherSources) != 5 {
		t.Fatalf("expected 5 OtherSources entries, got %d: %+v", len(res.OtherSources), res.OtherSources)
	}
	var totalGross, totalTDS float64
	for _, o := range res.OtherSources {
		if o.SectionCode == "192" {
			t.Errorf("Sec 192 salary leaked into OtherSources: %+v", o)
		}
		totalGross += o.GrossAmountINR
		totalTDS += o.TDSDepositedINR
	}
	wantGross := 24000.0 + 24000.0 + 15000.0 + 12000.0 + 8000.0
	wantTDS := 2400.0 + 2400.0 + 0.0 + 1200.0 + 800.0
	if !approx(totalGross, wantGross) || !approx(totalTDS, wantTDS) {
		t.Errorf("26AS totals = (gross %.2f, tds %.2f), want (%.2f, %.2f)", totalGross, totalTDS, wantGross, wantTDS)
	}
}

func TestExtractPDFText_RealPDF(t *testing.T) {
	tmp := t.TempDir()
	pdfPath := filepath.Join(tmp, "form16_test.pdf")
	lines := []string{
		"FORM NO. 16",
		"Name and address of the Employer",
		"TestCorp India Pvt Ltd",
		"TAN of the Deductor: TEST12345A",
		"Assessment Year: 2025-26",
		"Salary as per provisions contained in section 17(1) 18,00,000.00",
		"Standard deduction under section 16(ia) 75,000.00",
		"Total tax deducted 2,50,000.00",
	}
	if err := os.WriteFile(pdfPath, buildMinimalPDF(lines), 0o644); err != nil {
		t.Fatalf("write minimal pdf: %v", err)
	}

	res, err := ImportFile(pdfPath, "auto", "")
	if err != nil {
		t.Fatalf("ImportFile real PDF failed: %v", err)
	}
	if len(res.Salaries) != 1 {
		t.Fatalf("expected 1 salary record, got %d", len(res.Salaries))
	}
	if !approx(res.Salaries[0].GrossSalary17_1, 1800000) || !approx(res.Salaries[0].TDSDeducted, 250000) {
		t.Errorf("unexpected parsed PDF salary: %+v", res.Salaries[0])
	}
}

func TestParseIndianInvestmentsXLSX(t *testing.T) {
	tmp := t.TempDir()
	xlsxPath := filepath.Join(tmp, "zerodha_taxpnl.xlsx")

	f := excelize.NewFile()
	eqSheet := "Equity Tradewise Exits"
	_ = f.SetSheetName("Sheet1", eqSheet)
	_ = f.SetCellValue(eqSheet, "A1", "Tax P&L Report")
	eqHeaders := []string{"Symbol", "ISIN", "Entry Date", "Exit Date", "Quantity", "Buy Value", "Sell Value", "Profit"}
	for i, h := range eqHeaders {
		c, _ := excelize.CoordinatesToCellName(i+1, 4)
		_ = f.SetCellValue(eqSheet, c, h)
	}
	eqRow := []any{"INFY", "INE009A01021", "2024-01-10", "2024-08-20", 10, 15000.0, 18500.0, 3500.0}
	for i, v := range eqRow {
		c, _ := excelize.CoordinatesToCellName(i+1, 5)
		_ = f.SetCellValue(eqSheet, c, v)
	}

	mfSheet := "Mutual Funds"
	_, _ = f.NewSheet(mfSheet)
	mfHeaders := []string{"Scheme Name", "ISIN", "Purchase Date", "Redemption Date", "Units", "Purchase Value", "Redemption Value", "Realized Gain"}
	for i, h := range mfHeaders {
		c, _ := excelize.CoordinatesToCellName(i+1, 2)
		_ = f.SetCellValue(mfSheet, c, h)
	}
	mfRow := []any{"HDFC Liquid Fund Direct Growth", "INF179KB1HP9", "2023-06-01", "2024-09-01", 100, 45000.0, 48000.0, 3000.0}
	for i, v := range mfRow {
		c, _ := excelize.CoordinatesToCellName(i+1, 3)
		_ = f.SetCellValue(mfSheet, c, v)
	}

	if err := f.SaveAs(xlsxPath); err != nil {
		t.Fatalf("save xlsx: %v", err)
	}
	_ = f.Close()

	if !DetectIndianInvestmentsXLSX(xlsxPath) {
		t.Fatal("expected DetectIndianInvestmentsXLSX to return true")
	}
	cgs, _, warns, err := ParseIndianInvestmentsXLSX(xlsxPath)
	if err != nil {
		t.Fatalf("ParseIndianInvestmentsXLSX failed: %v", err)
	}
	if len(warns) != 0 {
		t.Errorf("unexpected warnings: %v", warns)
	}
	if len(cgs) != 2 {
		t.Fatalf("expected 2 CG rows, got %d: %+v", len(cgs), cgs)
	}
	if cgs[0].AssetType != "Indian Equity" || cgs[0].Broker != "Zerodha" {
		t.Errorf("unexpected equity row: %+v", cgs[0])
	}
	if cgs[1].AssetType != "Debt Mutual Fund" {
		t.Errorf("unexpected MF row asset type: %+v", cgs[1])
	}
}

func TestParseITRPrefillJSON(t *testing.T) {
	res, err := ImportFile(filepath.Join("..", "..", "testdata", "itr_prefill_sample.json"), "auto", "")
	if err != nil {
		t.Fatalf("ImportFile ITR pre-fill JSON failed: %v", err)
	}
	if len(res.Salaries) != 1 {
		t.Fatalf("expected 1 salary row, got %d: %+v", len(res.Salaries), res.Salaries)
	}
	sal := res.Salaries[0]
	if sal.EmployerTAN != "BLRA12345B" || sal.FinancialYear != "FY 2024-25" {
		t.Errorf("unexpected salary metadata: %+v", sal)
	}
	if !approx(sal.GrossSalary17_1, 2400000) || !approx(sal.Perquisites17_2, 350000) ||
		!approx(sal.ExemptionsSec10, 120000) || !approx(sal.StandardDeduction, 75000) ||
		!approx(sal.ProfessionalTax, 2400) || !approx(sal.ChapterVIADeductions, 150000) ||
		!approx(sal.TDSDeducted, 512000) {
		t.Errorf("unexpected salary amounts: %+v", sal)
	}

	// Expected OtherSources:
	// - SBI FD TDS (48000)
	// - Infosys Dividend TDS (12000)
	// - Savings Bank Interest from ScheduleOS (15000)
	// - Additional FD Interest excess (60000 - 48000 = 12000, NO double-count!)
	// - Dividend from ScheduleOS equals TDS (12000), so NO duplicate row!
	if len(res.OtherSources) != 4 {
		t.Fatalf("expected 4 OtherSources rows, got %d: %+v", len(res.OtherSources), res.OtherSources)
	}
	var sumGross, sumTDS float64
	for _, o := range res.OtherSources {
		sumGross += o.GrossAmountINR
		sumTDS += o.TDSDepositedINR
	}
	if !approx(sumGross, 87000) || !approx(sumTDS, 6000) {
		t.Errorf("ITR prefill OtherSources totals = (%.2f, %.2f), want (87000.00, 6000.00)", sumGross, sumTDS)
	}
}

func TestParseAISJSON_DedupTISAndEncrypted(t *testing.T) {
	// 1. Standard AIS JSON with overlapping SFT + TDS rows and tisDetails.
	res, err := ImportFile(filepath.Join("..", "..", "testdata", "ais_sample.json"), "auto", "")
	if err != nil {
		t.Fatalf("ImportFile AIS JSON failed: %v", err)
	}
	if len(res.Salaries) != 1 || !approx(res.Salaries[0].TDSDeducted, 512000) {
		t.Fatalf("unexpected AIS salary: %+v", res.Salaries)
	}
	// Expected deduplicated OtherSources: HDFC Savings (15000), SBI FD (48000 + 4800 TDS), Infosys Div (12000 + 1200 TDS).
	// tisDetails must NOT be added because detailed entries exist.
	if len(res.OtherSources) != 3 {
		t.Fatalf("expected 3 deduplicated OtherSources rows, got %d: %+v", len(res.OtherSources), res.OtherSources)
	}
	var sumGross, sumTDS float64
	for _, o := range res.OtherSources {
		sumGross += o.GrossAmountINR
		sumTDS += o.TDSDepositedINR
	}
	if !approx(sumGross, 75000) || !approx(sumTDS, 6000) {
		t.Errorf("AIS OtherSources totals = (%.2f, %.2f), want (75000.00, 6000.00)", sumGross, sumTDS)
	}

	// 2. Cross-source salary merge: Form 16 + AIS JSON for same TAN -> 1 reconciled row.
	mergedSal := MergeSalaryRecords([]model.SalaryRecord{
		{Source: "Form 16", EmployerTAN: "BLRA12345B", EmployerName: "Acme India Pvt. Ltd.", GrossSalary17_1: 2400000, Perquisites17_2: 350000, TDSDeducted: 512000},
		res.Salaries[0],
	})
	if len(mergedSal) != 1 || mergedSal[0].Source != "Form 16" {
		t.Fatalf("expected Form 16 + AIS JSON merged to 1 Form 16 row, got %+v", mergedSal)
	}

	// 3. TIS-only fallback.
	tmp := t.TempDir()
	tisPath := filepath.Join(tmp, "tis_only.json")
	if err := os.WriteFile(tisPath, []byte(`{"financialYear":"2024-25","tisDetails":[{"infoCat":"Interest from savings bank","derivedValue":9800}]}`), 0o644); err != nil {
		t.Fatalf("write tis json: %v", err)
	}
	tisRes, err := ImportFile(tisPath, "auto", "")
	if err != nil {
		t.Fatalf("TIS-only import failed: %v", err)
	}
	if len(tisRes.OtherSources) != 1 || !approx(tisRes.OtherSources[0].GrossAmountINR, 9800) {
		t.Fatalf("unexpected TIS fallback result: %+v", tisRes.OtherSources)
	}

	// 4. Encrypted AIS JSON returns clear error.
	encPath := filepath.Join(tmp, "ais_encrypted.json")
	if err := os.WriteFile(encPath, []byte(`{"encryptedData":"ABCDEF12345"}`), 0o644); err != nil {
		t.Fatalf("write encrypted json: %v", err)
	}
	if _, err := ImportFile(encPath, "auto", ""); err == nil {
		t.Fatal("expected clear error for encrypted AIS JSON")
	}
}

func TestParseForm26ASCaretText(t *testing.T) {
	res, err := ImportFile(filepath.Join("..", "..", "testdata", "form26as_traces_caret.txt"), "auto", "")
	if err != nil {
		t.Fatalf("ImportFile caret 26AS failed: %v", err)
	}
	// Expected: SBI 2 detail rows (24k+24k), HDFC summary row (15k), Infosys 194 (12k), PPFAS 194K (8k) = 5 rows.
	// Sec 192 (Acme) routed out of OtherSources!
	if len(res.OtherSources) != 5 {
		t.Fatalf("expected 5 OtherSources rows from caret 26AS, got %d: %+v", len(res.OtherSources), res.OtherSources)
	}
	var sumGross, sumTDS float64
	for _, o := range res.OtherSources {
		if o.SectionCode == "192" {
			t.Errorf("Sec 192 salary leaked into OtherSources: %+v", o)
		}
		sumGross += o.GrossAmountINR
		sumTDS += o.TDSDepositedINR
	}
	if !approx(sumGross, 83000) || !approx(sumTDS, 6800) {
		t.Errorf("caret 26AS totals = (%.2f, %.2f), want (83000.00, 6800.00)", sumGross, sumTDS)
	}
}

// buildMinimalPDF generates a valid single-page PDF with Helvetica text lines for pdftotext testing.
func buildMinimalPDF(lines []string) []byte {
	var stream bytes.Buffer
	stream.WriteString("BT\n/F1 11 Tf\n40 760 Td\n14 TL\n")
	for _, line := range lines {
		esc := bytes.NewBuffer(nil)
		for _, r := range line {
			if r == '\\' || r == '(' || r == ')' {
				esc.WriteByte('\\')
			}
			esc.WriteRune(r)
		}
		fmt.Fprintf(&stream, "(%s) Tj T*\n", esc.String())
	}
	stream.WriteString("ET\n")

	objects := []string{
		"1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n",
		"2 0 obj\n<< /Type /Pages /Kids [3 0 R] /Count 1 >>\nendobj\n",
		"3 0 obj\n<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>\nendobj\n",
		fmt.Sprintf("4 0 obj\n<< /Length %d >>\nstream\n%sendstream\nendobj\n", stream.Len(), stream.String()),
		"5 0 obj\n<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>\nendobj\n",
	}

	var pdf bytes.Buffer
	pdf.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objects)+1)
	for i, obj := range objects {
		offsets[i+1] = pdf.Len()
		pdf.WriteString(obj)
	}
	xrefOffset := pdf.Len()
	fmt.Fprintf(&pdf, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
	for i := 1; i <= len(objects); i++ {
		fmt.Fprintf(&pdf, "%010d 00000 n \n", offsets[i])
	}
	fmt.Fprintf(&pdf, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, xrefOffset)
	return pdf.Bytes()
}
