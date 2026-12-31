package itrjson

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/anandf/incometax-tool/internal/itrform"
	"github.com/anandf/incometax-tool/internal/sections"
)

func TestCurrentAYAndParseAY(t *testing.T) {
	// Dec 2026 -> AY 2026-27 (CY 2025 for Schedule FA).
	ayDec := CurrentAY(time.Date(2026, time.December, 24, 0, 0, 0, 0, time.UTC))
	if ayDec.StartYear != 2026 || ayDec.EndYear != 2027 || ayDec.Short() != "2026-27" || ayDec.CalendarYearForFA() != 2025 {
		t.Fatalf("unexpected Dec 2026 AY: %+v", ayDec)
	}
	// Feb 2027 -> still AY 2026-27.
	ayFeb := CurrentAY(time.Date(2027, time.February, 10, 0, 0, 0, 0, time.UTC))
	if ayFeb != ayDec {
		t.Fatalf("expected Feb 2027 AY == %+v, got %+v", ayDec, ayFeb)
	}
	// Apr 2027 -> rolls over to AY 2027-28.
	ayApr := CurrentAY(time.Date(2027, time.April, 1, 0, 0, 0, 0, time.UTC))
	if ayApr.StartYear != 2027 || ayApr.EndYear != 2028 {
		t.Fatalf("unexpected Apr 2027 AY: %+v", ayApr)
	}

	now := time.Date(2026, time.December, 24, 0, 0, 0, 0, time.UTC)
	cases := []string{"", "AY2026-2027", "AY 2026-27", "2026-27", "2026-2027", "2026"}
	for _, raw := range cases {
		got, err := ParseAY(raw, now)
		if err != nil {
			t.Errorf("ParseAY(%q) failed: %v", raw, err)
			continue
		}
		if got.StartYear != 2026 || got.EndYear != 2027 {
			t.Errorf("ParseAY(%q) = %+v, want 2026-27", raw, got)
		}
	}
	if _, err := ParseAY("2025-2028", now); err == nil {
		t.Error("expected error for invalid AY span 2025-2028")
	}
	if _, err := ParseAY("not-an-ay", now); err == nil {
		t.Error("expected error for non-numeric AY")
	}
}

func TestExportAndVerify_StandaloneAndPatched(t *testing.T) {
	tmp := t.TempDir()
	outPath := filepath.Join(tmp, "itr2_patched.json")
	basePath := filepath.Join("..", "..", "testdata", "itr_prefill_sample.json")
	ay := AssessmentYear{StartYear: 2025, EndYear: 2026}

	data := ExportData{
		Salaries: []sections.EnrichedSalary{{
			EmployerName:     "Acme India Pvt. Ltd.",
			EmployerTAN:      "BLRA12345B",
			Gross17_1:        2400000,
			Perquisites17_2:  350000,
			TotalGross:       2750000,
			ExemptionsSec10:  120000,
			StdDed16ia:       75000,
			ProfTax16iii:     2400,
			ChargeableSalary: 2552600,
			ChapterVIA:       150000,
			TDSDeducted:      512000,
		}},
		OtherSources: []sections.EnrichedOtherSource{
			{Category: "Savings Interest", PayerName: "HDFC", GrossINR: 15000},
			{Category: "Term Deposit / FD Interest", PayerName: "SBI", PayerTAN: "MUMS12345A", SectionCode: "194A", GrossINR: 48000, TDSDeductedINR: 4800, TDSDepositedINR: 4800},
		},
		Dividends: []sections.EnrichedDividend{
			{Date: time.Date(2024, 5, 15, 0, 0, 0, 0, time.UTC), BucketOrder: 1, Country: "United States", Symbol: "AAPL", GrossINR: 2067.50, TaxWithheldINR: 516.88},
			{Date: time.Date(2024, 9, 12, 0, 0, 0, 0, time.UTC), BucketOrder: 2, Country: "United States", Symbol: "MSFT", GrossINR: 3118.13, TaxWithheldINR: 779.95},
		},
		Holdings: []sections.EnrichedHolding{
			{
				Symbol: "AAPL", EntityName: "Apple Inc.", EntityAddress: "Cupertino, CA",
				Country: "United States", NatureOfInterest: "Direct (Equity Shares)",
				AcqDate: time.Date(2024, 5, 15, 0, 0, 0, 0, time.UTC), HasAcqDate: true,
				InitialINR: 156898.44, PeakINR: 160000, ClosingINR: 127383.65,
			},
		},
		IndianCGs: []sections.EnrichedIndianCG{
			{
				AssetType: "Indian Equity", SymbolOrScheme: "TCS", ISIN: "INE467B01029",
				Quantity: 5, BuyValueINR: 6000, EffectiveCostINR: 15500, SellValueINR: 22000,
				ExpensesINR: 30, FMV31Jan2018INR: 15500, GainINR: 6470,
				TaxCategory: "LTCG 112A", BudgetPeriod: "On/After 23-Jul-2024",
			},
		},
	}

	if err := Export(ExportOptions{OutputPath: outPath, BaseJSONPath: basePath, AY: ay}, data); err != nil {
		t.Fatalf("Export failed: %v", err)
	}

	res, err := Verify(VerifyOptions{JSONPath: outPath, AY: ay})
	if err != nil {
		t.Fatalf("Verify failed: %v", err)
	}
	if !res.Passed() {
		t.Fatalf("expected valid exported JSON to PASS, got findings: %+v", res.Findings)
	}
	// Expect Form 67 INFO reminder because foreign tax relief is claimed.
	hasForm67 := false
	for _, f := range res.Findings {
		if f.Severity == SeverityInfo && strings.Contains(f.Message, "Form 67") {
			hasForm67 = true
		}
	}
	if !hasForm67 {
		t.Error("expected Form 67 INFO reminder when FTC is claimed")
	}

	// Verify AY mismatch fails verification.
	wrongAY, err := Verify(VerifyOptions{JSONPath: outPath, AY: AssessmentYear{StartYear: 2026, EndYear: 2027}})
	if err != nil || wrongAY.Passed() {
		t.Fatalf("expected AY mismatch to FAIL verification, got passed=%v err=%v", wrongAY.Passed(), err)
	}
}

func TestVerify_CatchesBuiltInErrors(t *testing.T) {
	tmp := t.TempDir()
	badJSON := `{
  "ITR": {
    "ITR2": {
      "Form_ITR2": { "AssessmentYear": "2026" },
      "PartA_GEN1": { "PAN": "INVALIDPAN" },
      "ScheduleS": {
        "Salaries": [{ "TANofEmployer": "BADTAN", "Salarys": { "GrossSalary": 1000, "Salary": 500, "ValueOfPerquisites": 0, "ProfitsinLieuOfSalary": 0 } }],
        "TotalGrossSalary": 1000
      },
      "ScheduleOS": {
        "IncOthThanOwnRaceHorse": {
          "DividendGross": 5000,
          "DividendIncDt": { "UpTo15Of6": 100, "UpTo15Of9": 0, "UpTo15Of12": 0, "UpTo15Of3": 0, "UpTo31Of3": 0 }
        }
      },
      "ScheduleFA": {
        "DetailsOfEquityAndDebtInterest": [{
          "CountryNameExcludingIndia": "2",
          "NameOfEntity": "Apple Inc.",
          "AddressOfEntity": "Cupertino",
          "InterestAcqDate": "2026-06-01",
          "InitialValOfInvstmnt": 100,
          "PeakBalanceDuringPeriod": 50,
          "ClosingBalance": 200
        }]
      },
      "ScheduleFSI": {
        "ScheduleFSIDtls": [{ "TaxPaidOutsideIndia": 100, "TaxReliefOutsideIndia": 250 }]
      },
      "ScheduleTR1": { "TotalTaxRelief": 500 },
      "Schedule112A": {
        "Schedule112ADtls": [{ "ISINCode": "BADISIN", "FullValueConsd": 1000, "TotalDeductions": 400, "Balance": 999 }]
      }
    }
  }
}`
	badPath := filepath.Join(tmp, "bad.json")
	if err := os.WriteFile(badPath, []byte(badJSON), 0o644); err != nil {
		t.Fatalf("write bad.json: %v", err)
	}

	res, err := Verify(VerifyOptions{JSONPath: badPath, AY: AssessmentYear{StartYear: 2026, EndYear: 2027}})
	if err != nil {
		t.Fatalf("Verify error: %v", err)
	}
	if res.Passed() {
		t.Fatal("expected bad.json to FAIL verification")
	}
	// Expect errors for: PAN, TAN, GrossSalary mismatch, Dividend bucket mismatch, future FA acq date,
	// FSI relief > paid, TR1 != FSI, bad ISIN, Balance mismatch (>= 9 errors) + warning for Peak < Closing.
	if res.Count(SeverityError) < 9 {
		t.Errorf("expected at least 9 ERROR findings, got %d: %+v", res.Count(SeverityError), res.Findings)
	}
	if res.Count(SeverityWarning) < 1 {
		t.Errorf("expected Peak < Closing WARNING, got %+v", res.Findings)
	}
}

func TestValidateAgainstSchema(t *testing.T) {
	schema := `{
  "$defs": {
    "tan": { "type": "string", "pattern": "^[A-Z]{4}[0-9]{5}[A-Z]$" }
  },
  "type": "object",
  "required": ["ITR"],
  "properties": {
    "ITR": {
      "type": "object",
      "required": ["ITR2"],
      "properties": {
        "ITR2": {
          "type": "object",
          "required": ["Form_ITR2"],
          "properties": {
            "Form_ITR2": {
              "type": "object",
              "required": ["FormName", "AssessmentYear"],
              "properties": {
                "FormName": { "enum": ["ITR-2"] },
                "AssessmentYear": { "type": "string", "pattern": "^20[0-9]{2}$" }
              }
            },
            "EmployerTAN": { "$ref": "#/$defs/tan" }
          }
        }
      }
    }
  }
}`
	goodDoc := `{"ITR":{"ITR2":{"Form_ITR2":{"FormName":"ITR-2","AssessmentYear":"2026"},"EmployerTAN":"BLRA12345B"}}}`
	findings, err := ValidateAgainstSchema([]byte(goodDoc), []byte(schema))
	if err != nil || len(findings) != 0 {
		t.Fatalf("expected valid doc to pass schema, got findings=%+v err=%v", findings, err)
	}

	badDoc := `{"ITR":{"ITR2":{"Form_ITR2":{"FormName":"ITR-1"},"EmployerTAN":"BAD"}}}`
	findings, err = ValidateAgainstSchema([]byte(badDoc), []byte(schema))
	if err != nil {
		t.Fatalf("schema validate err: %v", err)
	}
	if len(findings) < 3 {
		t.Fatalf("expected >= 3 schema errors (missing AssessmentYear, bad enum, bad $ref TAN), got %+v", findings)
	}

	// Ensure Export output parses cleanly as generic JSON object.
	var obj map[string]any
	if err := json.Unmarshal([]byte(goodDoc), &obj); err != nil {
		t.Fatalf("unmarshal sanity check: %v", err)
	}
}

func TestExportAndVerify_ITR1_ITR3_ITR4(t *testing.T) {
	tmp := t.TempDir()
	ay := AssessmentYear{StartYear: 2026, EndYear: 2027}

	// 1. Valid ITR-1 (with LTCG 112A <= 1.25L).
	p1 := filepath.Join(tmp, "itr1.json")
	err := Export(ExportOptions{OutputPath: p1, Form: itrform.ITR1, AY: ay}, ExportData{
		Salaries:     []sections.EnrichedSalary{{EmployerName: "Acme", EmployerTAN: "BLRA12345B", Gross17_1: 2000000, TotalGross: 2000000, StdDed16ia: 75000, ChargeableSalary: 1925000, TDSDeducted: 200000}},
		OtherSources: []sections.EnrichedOtherSource{{Category: "Savings Interest", PayerName: "HDFC", GrossINR: 12000}},
		IndianCGs:    []sections.EnrichedIndianCG{{TaxCategory: "LTCG 112A", SellValueINR: 200000, EffectiveCostINR: 100000, GainINR: 100000}},
	})
	if err != nil {
		t.Fatalf("Export ITR-1 failed: %v", err)
	}
	v1, err := Verify(VerifyOptions{JSONPath: p1, Form: itrform.ITR1, AY: ay})
	if err != nil || !v1.Passed() || v1.Form != itrform.ITR1 {
		t.Fatalf("Verify ITR-1 failed: form=%s passed=%v findings=%+v err=%v", v1.Form, v1.Passed(), v1.Findings, err)
	}

	// Mismatched --form ITR-2 must fail.
	vMismatch, err := Verify(VerifyOptions{JSONPath: p1, Form: itrform.ITR2, AY: ay})
	if err != nil || vMismatch.Passed() {
		t.Fatalf("expected form mismatch to FAIL, got passed=%v err=%v", vMismatch.Passed(), err)
	}

	// 2. Invalid ITR-1 (> 50L, LTCG 112A > 1.25L, ScheduleFA present).
	bad1 := filepath.Join(tmp, "bad_itr1.json")
	bad1JSON := `{"ITR":{"ITR1":{"Form_ITR1":{"AssessmentYear":"2026"},"IncomeDeductions":{"TotalIncome":6000000},"LTCG112A":{"LongCapGain112A":200000},"ScheduleFA":{}}}}`
	_ = os.WriteFile(bad1, []byte(bad1JSON), 0o644)
	vb1, _ := Verify(VerifyOptions{JSONPath: bad1, AY: ay})
	if vb1.Count(SeverityError) < 3 {
		t.Errorf("expected >= 3 errors for invalid ITR-1, got %+v", vb1.Findings)
	}

	// 3. Valid ITR-4 (Sec 44ADA 50%).
	p4 := filepath.Join(tmp, "itr4.json")
	err = Export(ExportOptions{OutputPath: p4, Form: itrform.ITR4, AY: ay}, ExportData{
		PresumptiveBusinesses: []sections.EnrichedPresumptive{{
			Section: "44ADA", BusinessName: "Tech Consult", DigitalReceipts: 1200000, TotalTurnover: 1200000, DeclaredIncome: 600000,
		}},
	})
	if err != nil {
		t.Fatalf("Export ITR-4 failed: %v", err)
	}
	v4, err := Verify(VerifyOptions{JSONPath: p4, AY: ay})
	if err != nil || !v4.Passed() || v4.Form != itrform.ITR4 {
		t.Fatalf("Verify ITR-4 failed: form=%s passed=%v findings=%+v err=%v", v4.Form, v4.Passed(), v4.Findings, err)
	}

	// Invalid ITR-4 (44ADA declared income below 50% floor).
	bad4 := filepath.Join(tmp, "bad_itr4.json")
	bad4JSON := `{"ITR":{"ITR4":{"Form_ITR4":{"AssessmentYear":"2026"},"IncomeDeductions":{"TotalIncome":300000},"ScheduleBP":{"PersumptiveInc44ADA":{"GrsReceipt":1000000,"TotPersumptiveInc44ADA":300000}}}}}`
	_ = os.WriteFile(bad4, []byte(bad4JSON), 0o644)
	vb4, _ := Verify(VerifyOptions{JSONPath: bad4, AY: ay})
	if vb4.Passed() {
		t.Error("expected ITR-4 with 44ADA < 50% to FAIL")
	}

	// 4. Valid ITR-3 (regular books P&L).
	p3 := filepath.Join(tmp, "itr3.json")
	err = Export(ExportOptions{OutputPath: p3, Form: itrform.ITR3, AY: ay}, ExportData{
		Businesses: []sections.EnrichedBusiness{{
			BusinessName: "Prop Firm", GrossReceipts: 3500000, TotalExpenses: 870000, NetProfit: 2630000,
		}},
	})
	if err != nil {
		t.Fatalf("Export ITR-3 failed: %v", err)
	}
	v3, err := Verify(VerifyOptions{JSONPath: p3, AY: ay})
	if err != nil || !v3.Passed() || v3.Form != itrform.ITR3 {
		t.Fatalf("Verify ITR-3 failed: form=%s passed=%v findings=%+v err=%v", v3.Form, v3.Passed(), v3.Findings, err)
	}
}

func TestVerify_ScheduleVDAAndSec112Errors(t *testing.T) {
	tmp := t.TempDir()
	ay := AssessmentYear{StartYear: 2026, EndYear: 2027}

	// 1. ScheduleVDA in ITR-1 must fail eligibility check.
	itr1VDA := filepath.Join(tmp, "itr1_vda.json")
	_ = os.WriteFile(itr1VDA, []byte(`{"ITR":{"ITR1":{"Form_ITR1":{"AssessmentYear":"2026"},"ScheduleVDA":{"TotalVDAIncome":1000}}}}`), 0o644)
	v1, err := Verify(VerifyOptions{JSONPath: itr1VDA, AY: ay})
	if err != nil || v1.Passed() {
		t.Fatalf("expected ITR-1 with ScheduleVDA to FAIL, got passed=%v err=%v", v1.Passed(), err)
	}

	// 2. ITR-2 with negative VDA income (loss set-off), transfer < acquisition date, and invalid BuyerPAN.
	badVDA112 := filepath.Join(tmp, "bad_vda_112.json")
	badJSON := `{
  "ITR": {
    "ITR2": {
      "Form_ITR2": { "AssessmentYear": "2026" },
      "ScheduleCGFor23": {
        "LongTermCapGain23": {
          "SaleOfOtherAssets112Post23Jul": 500000,
          "TotalLTCG": 500000,
          "SaleofLandBuild": {
            "SaleofLandBuildDtls": [{
              "DateOfAcquisition": "2024-10-01",
              "DateOfSale": "2024-05-01",
              "BuyerPAN": "BADPAN"
            }]
          }
        }
      },
      "ScheduleVDA": {
        "VDAIncomeDtls": [{
          "DateOfAcquisition": "2024-11-01",
          "DateOfTransfer": "2024-06-01",
          "CostOfAcquisition": 150000,
          "ConsiderationRec": 100000,
          "IncomeUnderVDA": -50000
        }],
        "TotalVDAIncome": 999
      }
    }
  }
}`
	_ = os.WriteFile(badVDA112, []byte(badJSON), 0o644)
	v2, err := Verify(VerifyOptions{JSONPath: badVDA112, AY: ay})
	if err != nil {
		t.Fatalf("Verify error: %v", err)
	}
	if v2.Passed() || v2.Count(SeverityError) < 5 {
		t.Fatalf("expected >= 5 ERROR findings (BuyerPAN, sale<acq, transfer<acq, negative VDA income, TotalVDAIncome mismatch), got %d: %+v", v2.Count(SeverityError), v2.Findings)
	}
}

func TestExportWithRawPortalPrefillAsBaseJSON(t *testing.T) {
	tmp := t.TempDir()
	rawBasePath := filepath.Join(tmp, "raw_prefill.json")
	outPath := filepath.Join(tmp, "itr2_from_raw.json")
	rawBase := `{
  "personalInfo": {
    "pan": "ABCDE1234F",
    "dob": "1990-01-15",
    "status": "I",
    "assesseeName": {"firstName": "JANE", "surNameOrOrgName": "DOE"},
    "filingStatus": {"residentialStatus": "RES"}
  },
  "verification": {
    "declaration": {"assesseeVerPAN": "ABCDE1234F", "assesseeVerName": "JANE DOE"},
    "capacity": "S"
  },
  "bankAccountDtls": [{"addtnlBankDetails": [{"bankName": "HDFC BANK", "ifsccode": "HDFC0001234"}]}],
  "form26as": {
    "taxPayments": {"taxPayment": [{"bsrCode": "0510022", "dateDep": "2026-07-20", "srlNoOfChaln": 12345, "amt": 25000}]}
  }
}`
	if err := os.WriteFile(rawBasePath, []byte(rawBase), 0o644); err != nil {
		t.Fatalf("write raw base: %v", err)
	}

	ay := AssessmentYear{StartYear: 2026, EndYear: 2027}
	if err := Export(ExportOptions{
		OutputPath:   outPath,
		BaseJSONPath: rawBasePath,
		Form:         itrform.ITR2,
		AY:           ay,
	}, ExportData{
		Salaries: []sections.EnrichedSalary{{
			EmployerName: "Acme India", EmployerTAN: "BLRA12345B",
			Gross17_1: 2400000, TotalGross: 2400000, StdDed16ia: 75000, ChargeableSalary: 2325000, TDSDeducted: 400000,
		}},
	}); err != nil {
		t.Fatalf("Export with raw portal prefill failed: %v", err)
	}

	rawOut, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("read out: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(rawOut, &doc); err != nil {
		t.Fatalf("unmarshal out: %v", err)
	}
	if _, hasTopPersonal := doc["personalInfo"]; hasTopPersonal {
		t.Error("raw top-level personalInfo should be mapped into ITR.ITR2.PartA_GEN1, not left at root")
	}
	itr2 := doc["ITR"].(map[string]any)["ITR2"].(map[string]any)
	if _, ok := itr2["PartA_GEN1"]; !ok {
		t.Error("expected PartA_GEN1 mapped from raw portal prefill")
	}
	if _, ok := itr2["Verification"]; !ok {
		t.Error("expected Verification mapped from raw portal prefill")
	}
	if _, ok := itr2["ScheduleIT"]; !ok {
		t.Error("expected ScheduleIT mapped from form26as.taxPayments")
	}

	ver, err := Verify(VerifyOptions{JSONPath: outPath, AY: ay})
	if err != nil || !ver.Passed() {
		t.Fatalf("Verify failed: passed=%v findings=%+v err=%v", ver.Passed(), ver.Findings, err)
	}
	for _, f := range ver.Findings {
		if strings.Contains(f.Path, "PartA_GEN1") || strings.Contains(f.Path, "Verification") {
			t.Errorf("unexpected warning/error on mapped PartA_GEN1/Verification: %+v", f)
		}
	}
}

func TestSchemaDraft04ConstraintsAndAutoDiscovery(t *testing.T) {
	// 1. Draft-04 exclusiveMinimum/exclusiveMaximum, multipleOf, and numeric pattern.
	schemaJSON := `{
		"type": "object",
		"required": ["score", "step", "pin"],
		"additionalProperties": false,
		"properties": {
			"score": {"type": "number", "minimum": 0, "exclusiveMinimum": true, "maximum": 100, "exclusiveMaximum": true},
			"step": {"type": "integer", "multipleOf": 5},
			"pin": {"type": "integer", "pattern": "^[1-9][0-9]{5}$"}
		}
	}`
	okDoc := []byte(`{"score": 50, "step": 15, "pin": 560038}`)
	if errs, err := ValidateAgainstSchema(okDoc, []byte(schemaJSON)); err != nil || len(errs) != 0 {
		t.Errorf("expected valid doc to pass, got err=%v findings=%+v", err, errs)
	}
	badDoc := []byte(`{"score": 0, "step": 7, "pin": 12345}`)
	errs, err := ValidateAgainstSchema(badDoc, []byte(schemaJSON))
	if err != nil {
		t.Fatalf("ValidateAgainstSchema error: %v", err)
	}
	if len(errs) < 3 {
		t.Errorf("expected >= 3 Draft-04 validation errors (exclusiveMinimum, multipleOf, numeric pattern), got %+v", errs)
	}

	// 2. Repo/CWD schema auto-discovery: schemas/<AY>/<ITRKey>_<AY>.json
	tmp := t.TempDir()
	schemaDir := filepath.Join(tmp, "schemas", "2026-27")
	if err := os.MkdirAll(schemaDir, 0o755); err != nil {
		t.Fatalf("mkdir schemas: %v", err)
	}
	minSchema := `{"type":"object","required":["ITR"],"properties":{"ITR":{"type":"object","required":["ITR2"],"properties":{"ITR2":{"type":"object","required":["MustExist"]}}}}}`
	schemaFile := filepath.Join(schemaDir, "ITR2_2026-27.json")
	if err := os.WriteFile(schemaFile, []byte(minSchema), 0o644); err != nil {
		t.Fatalf("write schema: %v", err)
	}
	itrPath := filepath.Join(tmp, "draft_itr2.json")
	if err := os.WriteFile(itrPath, []byte(`{"ITR":{"ITR2":{"Form_ITR2":{"AssessmentYear":"2026"}}}}`), 0o644); err != nil {
		t.Fatalf("write draft itr2: %v", err)
	}

	origWD, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	if err := os.Chdir(tmp); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	defer func() { _ = os.Chdir(origWD) }()

	ay := AssessmentYear{StartYear: 2026, EndYear: 2027}
	ver, err := Verify(VerifyOptions{JSONPath: itrPath, AY: ay})
	if err != nil {
		t.Fatalf("Verify error: %v", err)
	}
	if ver.SchemaUsed == "" || ver.Passed() {
		t.Fatalf("expected auto-discovered schema to be used and fail missing MustExist, got schema=%q passed=%v findings=%+v",
			ver.SchemaUsed, ver.Passed(), ver.Findings)
	}

	// DisableBundledSchema must skip auto-discovery.
	verSkip, err := Verify(VerifyOptions{JSONPath: itrPath, AY: ay, DisableBundledSchema: true})
	if err != nil {
		t.Fatalf("Verify DisableBundledSchema error: %v", err)
	}
	if verSkip.SchemaUsed != "" {
		t.Errorf("expected empty SchemaUsed when DisableBundledSchema=true, got %q", verSkip.SchemaUsed)
	}
}
