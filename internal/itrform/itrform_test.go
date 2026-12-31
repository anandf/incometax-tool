package itrform

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

func TestRecommend_DecisionMatrix(t *testing.T) {
	cases := []struct {
		name string
		prof Profile
		want Form
	}{
		{"simple salary <= 50L -> ITR-1", Profile{ResidentialStatus: "ROR", TotalIncomeINR: 2500000, HousePropertiesCount: 1}, ITR1},
		{"salary + LTCG 112A = 1.2L -> ITR-1", Profile{ResidentialStatus: "ROR", TotalIncomeINR: 3000000, LTCG112AAmount: 120000}, ITR1},
		{"salary + LTCG 112A = 1.3L -> ITR-2", Profile{ResidentialStatus: "ROR", TotalIncomeINR: 3000000, LTCG112AAmount: 130000}, ITR2},
		{"STCG present -> ITR-2", Profile{ResidentialStatus: "ROR", TotalIncomeINR: 1500000, HasSTCGOrOtherCG: true}, ITR2},
		{"Foreign assets -> ITR-2", Profile{ResidentialStatus: "ROR", TotalIncomeINR: 2000000, HasForeignAssetsOrIncome: true}, ITR2},
		{"Income > 50L -> ITR-2", Profile{ResidentialStatus: "ROR", TotalIncomeINR: 5100000}, ITR2},
		{"NRI -> ITR-2", Profile{ResidentialStatus: "NRI", TotalIncomeINR: 1000000}, ITR2},
		{"Director -> ITR-2", Profile{ResidentialStatus: "ROR", TotalIncomeINR: 1000000, IsDirectorOrUnlistedEquity: true}, ITR2},
		{"Presumptive 44ADA <= 50L -> ITR-4", Profile{ResidentialStatus: "ROR", HasBusinessOrProfession: true, UsesPresumptiveScheme: true, TotalIncomeINR: 2000000}, ITR4},
		{"Presumptive + LTCG 112A = 1L -> ITR-4", Profile{ResidentialStatus: "ROR", HasBusinessOrProfession: true, UsesPresumptiveScheme: true, LTCG112AAmount: 100000, TotalIncomeINR: 2000000}, ITR4},
		{"Presumptive + Foreign Assets -> ITR-3", Profile{ResidentialStatus: "ROR", HasBusinessOrProfession: true, UsesPresumptiveScheme: true, HasForeignAssetsOrIncome: true, TotalIncomeINR: 2000000}, ITR3},
		{"Presumptive + Income > 50L -> ITR-3", Profile{ResidentialStatus: "ROR", HasBusinessOrProfession: true, UsesPresumptiveScheme: true, TotalIncomeINR: 5500000}, ITR3},
		{"Regular books -> ITR-3", Profile{ResidentialStatus: "ROR", HasBusinessOrProfession: true, HasRegularBooksOrFO: true, TotalIncomeINR: 1500000}, ITR3},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := Recommend(tc.prof)
			if rec.Form != tc.want {
				t.Errorf("Recommend() = %s, want %s (reasons: %v)", rec.Form, tc.want, rec.Reasons)
			}
		})
	}

	if w := ValidateSelection(ITR1, Recommend(Profile{HasForeignAssetsOrIncome: true})); len(w) == 0 {
		t.Error("expected warning when forcing ITR-1 with foreign assets")
	}
}

func TestRunWizard(t *testing.T) {
	cases := []struct {
		name  string
		input string
		want  Form
	}{
		{"ITR-1 defaults", "1\nn\nn\n1\n1\nn\nn\n", ITR1},
		{"ITR-2 foreign assets", "1\nn\ny\n1\n1\nn\nn\n", ITR2},
		{"ITR-4 presumptive", "1\ny\n1\nn\n1\n1\nn\nn\n", ITR4},
		{"ITR-3 regular books", "1\ny\n2\nn\n1\n1\nn\nn\n", ITR3},
		{"ITR-3 presumptive + foreign", "1\ny\n1\ny\n1\n1\nn\nn\n", ITR3},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			_, rec, err := RunWizard(strings.NewReader(tc.input), &out)
			if err != nil {
				t.Fatalf("RunWizard error: %v", err)
			}
			if rec.Form != tc.want {
				t.Errorf("wizard recommended %s, want %s (reasons: %v)", rec.Form, tc.want, rec.Reasons)
			}
		})
	}
}

func TestInferFromFiles(t *testing.T) {
	// 1. Morgan Stanley CSV -> ITR-2.
	recMS, err := InferFromFiles([]string{filepath.Join("..", "..", "testdata", "morgan_stanley_activity.csv")}, "")
	if err != nil || recMS.Form != ITR2 {
		t.Fatalf("Infer MS = %+v, err=%v", recMS, err)
	}

	// 2. Form 26AS caret with Sec 194J -> ITR-4.
	tmp := t.TempDir()
	p26J := filepath.Join(tmp, "26as_194j.txt")
	contentJ := `TRACES^Annual Tax Statement^Form 26AS
Financial Year^2024-25^Assessment Year^2025-26
PART A - Details of Tax Deducted at Source
Sr. No.^Name of Deductor^TAN of Deductor^Total Amount Paid / Credited^Total Tax Deducted^Total TDS Deposited
1^Client Corp^BLRC12345A^1200000.00^120000.00^120000.00
^1^194J^31-Mar-2025^F^15-Apr-2025^1200000.00^120000.00^120000.00
PART B - Details of Tax Collected at Source
`
	if err := os.WriteFile(p26J, []byte(contentJ), 0o644); err != nil {
		t.Fatalf("write 26as_194j: %v", err)
	}
	recJ, err := InferFromFiles([]string{p26J}, "")
	if err != nil || recJ.Form != ITR4 {
		t.Fatalf("Infer 26AS 194J = %+v, err=%v", recJ, err)
	}

	// 3. Form 26AS caret with Sec 192 salary > 50L -> ITR-2.
	p26Sal := filepath.Join(tmp, "26as_high_sal.txt")
	contentSal := `TRACES^Annual Tax Statement^Form 26AS
Financial Year^2024-25^Assessment Year^2025-26
PART A - Details of Tax Deducted at Source
Sr. No.^Name of Deductor^TAN of Deductor^Total Amount Paid / Credited^Total Tax Deducted^Total TDS Deposited
1^BigTech India^BLRB12345A^6500000.00^1800000.00^1800000.00
^1^192^31-Mar-2025^F^15-Apr-2025^6500000.00^1800000.00^1800000.00
PART B - Details of Tax Collected at Source
`
	if err := os.WriteFile(p26Sal, []byte(contentSal), 0o644); err != nil {
		t.Fatalf("write 26as_high_sal: %v", err)
	}
	recSal, err := InferFromFiles([]string{p26Sal}, "")
	if err != nil || recSal.Form != ITR2 {
		t.Fatalf("Infer 26AS high salary = %+v, err=%v", recSal, err)
	}

	// 4. Plain Pre-fill JSON (salary < 50L, no FA/CG/BP) -> ITR-1.
	recPF, err := InferFromFiles([]string{filepath.Join("..", "..", "testdata", "itr_prefill_sample.json")}, "")
	if err != nil || recPF.Form != ITR1 {
		t.Fatalf("Infer prefill = %+v, err=%v", recPF, err)
	}

	// 5. Excel workbook with Section 112 Property sheet -> ITR-2.
	p112 := filepath.Join(tmp, "sec112.xlsx")
	f112 := excelize.NewFile()
	_ = f112.SetSheetName("Sheet1", "Property & Other CG (112)")
	_ = f112.SetCellValue("Property & Other CG (112)", "A1", "Asset Type")
	_ = f112.SetCellValue("Property & Other CG (112)", "B1", "Asset Description")
	_ = f112.SetCellValue("Property & Other CG (112)", "C1", "Sale Consideration (INR)")
	_ = f112.SetCellValue("Property & Other CG (112)", "D1", "Cost of Acquisition (INR)")
	_ = f112.SetCellValue("Property & Other CG (112)", "A2", "Land / Building")
	_ = f112.SetCellValue("Property & Other CG (112)", "B2", "Flat")
	_ = f112.SetCellValue("Property & Other CG (112)", "C2", 5000000)
	_ = f112.SetCellValue("Property & Other CG (112)", "D2", 3000000)
	_ = f112.SaveAs(p112)
	_ = f112.Close()
	rec112, err := InferFromFiles([]string{p112}, "")
	if err != nil || rec112.Form != ITR2 {
		t.Fatalf("Infer Sec 112 XLSX = %+v, err=%v", rec112, err)
	}

	// 6. Excel workbook with VDA sheet (Capital Gains -> ITR-2; Business Income -> ITR-3).
	pVDA2 := filepath.Join(tmp, "vda_cg.xlsx")
	fVDA2 := excelize.NewFile()
	_ = fVDA2.SetSheetName("Sheet1", "VDA (Crypto & NFTs)")
	_ = fVDA2.SetCellValue("VDA (Crypto & NFTs)", "A1", "Asset / Token")
	_ = fVDA2.SetCellValue("VDA (Crypto & NFTs)", "B1", "Head of Income")
	_ = fVDA2.SetCellValue("VDA (Crypto & NFTs)", "C1", "Cost of Acquisition (INR)")
	_ = fVDA2.SetCellValue("VDA (Crypto & NFTs)", "D1", "Sale Consideration (INR)")
	_ = fVDA2.SetCellValue("VDA (Crypto & NFTs)", "A2", "BTC")
	_ = fVDA2.SetCellValue("VDA (Crypto & NFTs)", "B2", "Capital Gains")
	_ = fVDA2.SetCellValue("VDA (Crypto & NFTs)", "C2", 100000)
	_ = fVDA2.SetCellValue("VDA (Crypto & NFTs)", "D2", 250000)
	_ = fVDA2.SaveAs(pVDA2)
	_ = fVDA2.Close()
	recVDA2, err := InferFromFiles([]string{pVDA2}, "")
	if err != nil || recVDA2.Form != ITR2 {
		t.Fatalf("Infer VDA Capital Gains XLSX = %+v, err=%v", recVDA2, err)
	}

	pVDA3 := filepath.Join(tmp, "vda_biz.xlsx")
	fVDA3 := excelize.NewFile()
	_ = fVDA3.SetSheetName("Sheet1", "VDA (Crypto & NFTs)")
	_ = fVDA3.SetCellValue("VDA (Crypto & NFTs)", "A1", "Asset / Token")
	_ = fVDA3.SetCellValue("VDA (Crypto & NFTs)", "B1", "Head of Income")
	_ = fVDA3.SetCellValue("VDA (Crypto & NFTs)", "A2", "BTC")
	_ = fVDA3.SetCellValue("VDA (Crypto & NFTs)", "B2", "Business Income")
	_ = fVDA3.SaveAs(pVDA3)
	_ = fVDA3.Close()
	recVDA3, err := InferFromFiles([]string{pVDA3}, "")
	if err != nil || recVDA3.Form != ITR3 {
		t.Fatalf("Infer VDA Business Income XLSX = %+v, err=%v", recVDA3, err)
	}

	// 7. Raw CBDT portal Pre-fill JSON (high salary + foreign assets in lastFiledITR) -> ITR-2.
	pRawPF := filepath.Join(tmp, "raw_portal_prefill.json")
	rawPF := `{
  "personalInfo": {"pan": "ABCDE1234F", "filingStatus": {"residentialStatus": "RES"}},
  "form24q": {"salaries": {"salary": [{"nameOfEmployer": "Acme", "tanOfEmployer": "BLRA12345A", "salarys": {"salary": 6000000, "valueOfPerquisites": 500000}}]}},
  "lastFiledITR": {"assetOutIndiaFlag": "YES", "scheduleHP": {"propertyDetails": [{"ifLetOut": "L"}, {"ifLetOut": "S"}]}}
}`
	if err := os.WriteFile(pRawPF, []byte(rawPF), 0o644); err != nil {
		t.Fatalf("write raw portal prefill: %v", err)
	}
	recRawPF, err := InferFromFiles([]string{pRawPF}, "")
	if err != nil || recRawPF.Form != ITR2 {
		t.Fatalf("Infer raw portal prefill = %+v, err=%v", recRawPF, err)
	}
}
