package processor

import (
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/anandf/incometax-tool/internal/brokers"
	"github.com/anandf/incometax-tool/internal/config"
	"github.com/anandf/incometax-tool/internal/itrform"
	"github.com/anandf/incometax-tool/internal/itrjson"
	"github.com/anandf/incometax-tool/internal/sbirates"
	"github.com/anandf/incometax-tool/internal/taxdocs"
	"github.com/anandf/incometax-tool/internal/template"
	"github.com/xuri/excelize/v2"
)

func loadSampleStore(t *testing.T) *sbirates.Store {
	t.Helper()
	store, err := sbirates.LoadFromFile(filepath.Join("..", "..", "testdata", "sbi_usd_sample.csv"))
	if err != nil {
		t.Fatalf("load sample rates: %v", err)
	}
	return store
}

func assertNear(t *testing.T, label, gotStr string, want float64) {
	t.Helper()
	got, err := strconv.ParseFloat(strings.ReplaceAll(gotStr, ",", ""), 64)
	if err != nil {
		t.Fatalf("%s: cannot parse %q as float: %v", label, gotStr, err)
	}
	if math.Abs(got-want) > 0.02 {
		t.Fatalf("%s: got %.4f, want %.4f", label, got, want)
	}
}

func TestProcessTemplate_ExactDateWithFormulasAndSummaries(t *testing.T) {
	tmp := t.TempDir()
	inPath := filepath.Join(tmp, "in.xlsx")
	outPath := filepath.Join(tmp, "out.xlsx")

	if err := template.Generate(inPath); err != nil {
		t.Fatalf("Generate template failed: %v", err)
	}

	store := loadSampleStore(t)
	report, err := Process(Options{
		InputPath:  inPath,
		OutputPath: outPath,
		Store:      store,
		Mode:       sbirates.ModeExactDate,
		Config:     config.DefaultConfig(),
	})
	if err != nil {
		t.Fatalf("Process failed: %v", err)
	}
	if report.TransactionsCount != 4 || report.DividendsCount != 4 || report.HoldingsCount != 2 {
		t.Fatalf("unexpected counts: %+v", report)
	}
	if report.FallbacksCount == 0 {
		t.Fatal("expected at least 1 weekend fallback (2024-06-15 -> 2024-06-14)")
	}

	f, err := excelize.OpenFile(outPath)
	if err != nil {
		t.Fatalf("open output: %v", err)
	}
	defer func() { _ = f.Close() }()

	// Verify Transactions row 2 (2024-05-15, AAPL, 1897.20 USD, rate 82.70).
	// Columns: A..K original (11), L=TargetDate, M=SBIRateDate, N=Rate, O=GrossINR, P=FeesINR, Q=NetINR.
	rateStr, _ := f.GetCellValue("Transactions", "N2")
	assertNear(t, "Tx row 2 rate", rateStr, 82.70)
	grossINRFormula, _ := f.CalcCellValue("Transactions", "O2")
	assertNear(t, "Tx row 2 gross INR (formula)", grossINRFormula, 1897.20*82.70)

	// Verify Transactions row 3 (2024-06-15 Saturday -> falls back to 2024-06-14 rate 82.72).
	effDate, _ := f.GetCellValue("Transactions", "M3")
	if effDate != "2024-06-14" {
		t.Errorf("Tx row 3 fallback effective date = %q, want 2024-06-14", effDate)
	}
	rate3, _ := f.GetCellValue("Transactions", "N3")
	assertNear(t, "Tx row 3 rate", rate3, 82.72)

	// Verify Dividend Summary exists and has Grand Total.
	divRows, err := f.GetRows("Dividend Summary")
	if err != nil || len(divRows) < 10 {
		t.Fatalf("unexpected Dividend Summary rows: len=%d err=%v", len(divRows), err)
	}
	// Total Gross USD across 4 template dividends: 25 + 37.50 + 41.50 + 15 = 119.00.
	osGrandTotalUSD, _ := f.CalcCellValue("Dividend Summary", "D7")
	assertNear(t, "Schedule OS Grand Total Gross USD", osGrandTotalUSD, 119.00)

	// Verify Schedule FA Summary has AAPL row with auto-aggregated dividends & sale proceeds.
	faRows, err := f.GetRows("Schedule FA Summary")
	if err != nil || len(faRows) < 4 {
		t.Fatalf("unexpected Schedule FA Summary rows: len=%d err=%v", len(faRows), err)
	}
	// AAPL row is row 3: col H = Initial INR (1897.20 * 82.70), col O = Gross Div INR, col P = Gross Sale INR.
	initINR, _ := f.GetCellValue("Schedule FA Summary", "H3")
	assertNear(t, "Schedule FA AAPL Initial INR", initINR, 1897.20*82.70)
	// AAPL dividends: 25.00 @ 82.70 (2024-05-15) + 15.00 @ 85.60 (2025-03-20) = 2067.50 + 1284.00 = 3351.50.
	divINR, _ := f.GetCellValue("Schedule FA Summary", "O3")
	assertNear(t, "Schedule FA AAPL Gross Div INR", divINR, 25.00*82.70+15.00*85.60)
	// AAPL sale: 900.00 @ 83.58 (2024-11-15) = 75222.00.
	saleINR, _ := f.GetCellValue("Schedule FA Summary", "P3")
	assertNear(t, "Schedule FA AAPL Sale Proceeds INR", saleINR, 900.00*83.58)

	// Verify Rate Metadata tab exists.
	metaRows, err := f.GetRows("Rate Metadata")
	if err != nil || len(metaRows) < 15 {
		t.Fatalf("unexpected Rate Metadata rows: len=%d err=%v", len(metaRows), err)
	}

	// Verify ITR Overview tab exists and consolidates section metrics.
	ovRows, err := f.GetRows("ITR Overview")
	if err != nil || len(ovRows) < 8 {
		t.Fatalf("unexpected ITR Overview rows: len=%d err=%v", len(ovRows), err)
	}
}

func TestProcessTemplate_Rule115AndValuesOnlyAndCYFilter(t *testing.T) {
	tmp := t.TempDir()
	inPath := filepath.Join(tmp, "in.xlsx")
	outPath := filepath.Join(tmp, "out_r115.xlsx")

	if err := template.Generate(inPath); err != nil {
		t.Fatalf("Generate template failed: %v", err)
	}

	store := loadSampleStore(t)
	_, err := Process(Options{
		InputPath:    inPath,
		OutputPath:   outPath,
		Store:        store,
		Mode:         sbirates.ModeRule115,
		Config:       config.DefaultConfig(),
		CalendarYear: 2024,
		ValuesOnly:   true,
	})
	if err != nil {
		t.Fatalf("Process Rule 115 failed: %v", err)
	}

	f, err := excelize.OpenFile(outPath)
	if err != nil {
		t.Fatalf("open output: %v", err)
	}
	defer func() { _ = f.Close() }()

	// Tx row 2 (2024-05-15) in Rule 115 -> 2024-04-30 rate 82.65.
	targetDate, _ := f.GetCellValue("Transactions", "L2")
	if targetDate != "2024-04-30" {
		t.Errorf("Rule 115 target date = %q, want 2024-04-30", targetDate)
	}
	rateStr, _ := f.GetCellValue("Transactions", "N2")
	assertNear(t, "Rule 115 Tx row 2 rate", rateStr, 82.65)

	// ValuesOnly must store no formula on O2.
	formula, _ := f.GetCellFormula("Transactions", "O2")
	if formula != "" {
		t.Errorf("expected no formula with ValuesOnly=true, got %q", formula)
	}
	valO2, _ := f.GetCellValue("Transactions", "O2")
	assertNear(t, "Rule 115 Tx row 2 gross INR value", valO2, 1897.20*82.65)

	// Holdings still uses exact date (2024-05-15 -> 82.70) even under Rule 115.
	holdInitINR, _ := f.GetCellValue("Schedule FA Summary", "H3")
	assertNear(t, "Holdings Initial INR (exact date under Rule 115)", holdInitINR, 1897.20*82.70)

	// CalendarYear 2024 filter excludes the 2025-03-20 AAPL dividend.
	// Only the 2024-05-15 AAPL dividend (25.00 @ Rule 115 rate 82.65) should be included.
	aaplDivINR, _ := f.GetCellValue("Schedule FA Summary", "O3")
	assertNear(t, "CY 2024 filtered AAPL div INR", aaplDivINR, 25.00*82.65)
}

func TestProcessGenericSheet_SerialDateAndCustomConfig(t *testing.T) {
	tmp := t.TempDir()
	inPath := filepath.Join(tmp, "generic.xlsx")
	outPath := filepath.Join(tmp, "generic_out.xlsx")

	f := excelize.NewFile()
	sheet := "BrokerData"
	_ = f.SetSheetName("Sheet1", sheet)
	_ = f.SetCellValue(sheet, "A1", "Trade Date")
	_ = f.SetCellValue(sheet, "B1", "Amount ($)")
	_ = f.SetCellValue(sheet, "C1", "Fee (USD)")

	// Write native Excel serial date with ambiguous US display format mm-dd-yy to ensure raw serial wins.
	dt := time.Date(2025, 4, 15, 0, 0, 0, 0, time.UTC)
	fmtUS := "mm-dd-yy"
	st, _ := f.NewStyle(&excelize.Style{CustomNumFmt: &fmtUS})
	_ = f.SetCellValue(sheet, "A2", dt)
	_ = f.SetCellStyle(sheet, "A2", "A2", st)
	_ = f.SetCellValue(sheet, "B2", 100.00)
	_ = f.SetCellValue(sheet, "C2", 2.00)
	if err := f.SaveAs(inPath); err != nil {
		t.Fatalf("save generic input: %v", err)
	}
	_ = f.Close()

	store := loadSampleStore(t)
	report, err := Process(Options{
		InputPath:  inPath,
		OutputPath: outPath,
		Store:      store,
		Mode:       sbirates.ModeExactDate,
		Config:     config.DefaultConfig(),
	})
	if err != nil {
		t.Fatalf("generic Process failed: %v", err)
	}
	if report.GenericRowsCount != 1 {
		t.Fatalf("expected 1 generic row, got %d", report.GenericRowsCount)
	}

	out, err := excelize.OpenFile(outPath)
	if err != nil {
		t.Fatalf("open generic output: %v", err)
	}
	defer func() { _ = out.Close() }()

	// Auto-detected columns: D=Target, E=SBIDate, F=Rate, G=Amount ($) (INR), H=Fee (USD) (INR).
	rateStr, _ := out.GetCellValue(sheet, "F2")
	assertNear(t, "generic rate (2025-04-15)", rateStr, 85.15)
	amtINR, _ := out.CalcCellValue(sheet, "G2")
	assertNear(t, "generic amount INR", amtINR, 100.00*85.15)
	feeINR, _ := out.CalcCellValue(sheet, "H2")
	assertNear(t, "generic fee INR", feeINR, 2.00*85.15)

	// Verify custom JSON config override works on structured Dividends sheet.
	cfgPath := filepath.Join(tmp, "map.json")
	cfgJSON := `{"dividends_sheet":"MyDivs","dividends_cols":{"date":"Pay Date","gross_dividend_usd":"Gross ($)"}}`
	if err := os.WriteFile(cfgPath, []byte(cfgJSON), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}
	cfg, err := config.LoadConfig(cfgPath)
	if err != nil {
		t.Fatalf("LoadConfig failed: %v", err)
	}

	in2 := filepath.Join(tmp, "custom.xlsx")
	out2 := filepath.Join(tmp, "custom_out.xlsx")
	cf := excelize.NewFile()
	_ = cf.SetSheetName("Sheet1", "MyDivs")
	_ = cf.SetCellValue("MyDivs", "A1", "Pay Date")
	_ = cf.SetCellValue("MyDivs", "B1", "Gross ($)")
	_ = cf.SetCellValue("MyDivs", "A2", "2025-01-10")
	_ = cf.SetCellValue("MyDivs", "B2", 50.00)
	if err := cf.SaveAs(in2); err != nil {
		t.Fatalf("save custom input: %v", err)
	}
	_ = cf.Close()

	rep2, err := Process(Options{
		InputPath:  in2,
		OutputPath: out2,
		Store:      store,
		Mode:       sbirates.ModeExactDate,
		Config:     cfg,
	})
	if err != nil {
		t.Fatalf("custom config Process failed: %v", err)
	}
	if rep2.DividendsCount != 1 {
		t.Fatalf("expected 1 dividend row, got %d", rep2.DividendsCount)
	}
}

func TestProcessBrokerExportsAndAppend(t *testing.T) {
	tmp := t.TempDir()
	store := loadSampleStore(t)

	// 1. Direct CSV conversion for Morgan Stanley activity.
	msOut := filepath.Join(tmp, "ms_out.xlsx")
	msRep, err := Process(Options{
		InputPath:  filepath.Join("..", "..", "testdata", "morgan_stanley_activity.csv"),
		OutputPath: msOut,
		Store:      store,
		Mode:       sbirates.ModeExactDate,
		Config:     config.DefaultConfig(),
	})
	if err != nil {
		t.Fatalf("direct MS convert failed: %v", err)
	}
	if msRep.Broker != "morgan-stanley" || msRep.TransactionsCount != 2 || msRep.DividendsCount != 2 {
		t.Fatalf("unexpected MS report: %+v", msRep)
	}
	fMS, err := excelize.OpenFile(msOut)
	if err != nil {
		t.Fatalf("open MS output: %v", err)
	}
	for _, wantSheet := range []string{"Transactions", "Dividends", "Dividend Summary", "Schedule FA Summary", "ITR Overview", "Rate Metadata"} {
		if idx, err := fMS.GetSheetIndex(wantSheet); err != nil || idx == -1 {
			t.Errorf("MS output missing expected sheet %q", wantSheet)
		}
	}
	_ = fMS.Close()

	// 2. Direct CSV conversion for Fidelity history in Rule 115 mode.
	fidOut := filepath.Join(tmp, "fid_out.xlsx")
	fidRep, err := Process(Options{
		InputPath:  filepath.Join("..", "..", "testdata", "fidelity_history.csv"),
		OutputPath: fidOut,
		Store:      store,
		Mode:       sbirates.ModeRule115,
		Config:     config.DefaultConfig(),
	})
	if err != nil {
		t.Fatalf("direct Fidelity convert failed: %v", err)
	}
	if fidRep.Broker != "fidelity" || fidRep.TransactionsCount != 2 || fidRep.DividendsCount != 2 {
		t.Fatalf("unexpected Fidelity report: %+v", fidRep)
	}

	// 3. Import Morgan Stanley -> append Fidelity -> convert combined workbook.
	combinedIn := filepath.Join(tmp, "combined_in.xlsx")
	msImp, err := brokers.ImportFiles([]string{filepath.Join("..", "..", "testdata", "morgan_stanley_activity.csv")}, "auto")
	if err != nil {
		t.Fatalf("import MS: %v", err)
	}
	if err := template.WriteImportedWorkbook(combinedIn, msImp, false); err != nil {
		t.Fatalf("write MS workbook: %v", err)
	}
	fidImp, err := brokers.ImportFiles([]string{filepath.Join("..", "..", "testdata", "fidelity_history.csv")}, "auto")
	if err != nil {
		t.Fatalf("import Fidelity: %v", err)
	}
	if err := template.WriteImportedWorkbook(combinedIn, fidImp, true); err != nil {
		t.Fatalf("append Fidelity workbook: %v", err)
	}

	combinedOut := filepath.Join(tmp, "combined_out.xlsx")
	combRep, err := Process(Options{
		InputPath:  combinedIn,
		OutputPath: combinedOut,
		Store:      store,
		Mode:       sbirates.ModeExactDate,
		Config:     config.DefaultConfig(),
	})
	if err != nil {
		t.Fatalf("combined convert failed: %v", err)
	}
	if combRep.TransactionsCount != 4 || combRep.DividendsCount != 4 {
		t.Fatalf("expected 4 tx and 4 div after append, got %+v", combRep)
	}

	// 4. Section filter runs only foreign-dividends when requested.
	filteredOut := filepath.Join(tmp, "filtered_out.xlsx")
	filtRep, err := Process(Options{
		InputPath:     combinedIn,
		OutputPath:    filteredOut,
		Store:         store,
		Mode:          sbirates.ModeExactDate,
		Config:        config.DefaultConfig(),
		SectionFilter: []string{"foreign-dividends"},
	})
	if err != nil {
		t.Fatalf("section-filtered convert failed: %v", err)
	}
	if filtRep.TransactionsCount != 0 || filtRep.DividendsCount != 4 {
		t.Fatalf("expected only dividends processed with section filter, got %+v", filtRep)
	}
}

func TestProcessINROnlyAndFullCombinedWorkbook(t *testing.T) {
	tmp := t.TempDir()

	// 1. Import Form 16 + Form 12BA + Form 26AS into INR-only workbook.
	inrIn := filepath.Join(tmp, "inr_in.xlsx")
	docs, err := taxdocs.ImportFiles([]string{
		filepath.Join("..", "..", "testdata", "form16_sample.txt"),
		filepath.Join("..", "..", "testdata", "form12ba_sample.txt"),
		filepath.Join("..", "..", "testdata", "form26as_sample.txt"),
	}, "auto", "")
	if err != nil {
		t.Fatalf("import taxdocs failed: %v", err)
	}
	if err := template.WriteImportedWorkbook(inrIn, docs, false); err != nil {
		t.Fatalf("write INR workbook: %v", err)
	}

	// Verify NeedsFX returns false for INR-only workbook.
	needsFX, err := NeedsFX([]string{inrIn}, config.DefaultConfig(), nil, "", "")
	if err != nil {
		t.Fatalf("NeedsFX error: %v", err)
	}
	if needsFX {
		t.Fatal("expected NeedsFX=false for INR-only workbook")
	}

	// Convert INR-only workbook with Store=nil!
	inrOut := filepath.Join(tmp, "inr_out.xlsx")
	inrRep, err := Process(Options{
		InputPath:  inrIn,
		OutputPath: inrOut,
		Store:      nil,
		Config:     config.DefaultConfig(),
	})
	if err != nil {
		t.Fatalf("INR-only Process with Store=nil failed: %v", err)
	}
	if inrRep.SalaryCount != 1 || inrRep.OtherSourcesCount != 5 {
		t.Fatalf("unexpected INR counts: %+v", inrRep)
	}

	fINR, err := excelize.OpenFile(inrOut)
	if err != nil {
		t.Fatalf("open INR output: %v", err)
	}
	// Chargeable Salary: (24,00,000 + 3,50,000 - 1,20,000) - (75,000 + 2,400) = 25,52,600.
	chgVal, _ := fINR.CalcCellValue("Salary", "R2")
	assertNear(t, "Salary chargeable income", chgVal, 2552600.00)
	if idx, _ := fINR.GetSheetIndex("Other Sources Summary"); idx == -1 {
		t.Error("missing 'Other Sources Summary' sheet")
	}
	if idx, _ := fINR.GetSheetIndex("ITR Overview"); idx == -1 {
		t.Error("missing 'ITR Overview' sheet")
	}
	_ = fINR.Close()

	// 2. Test Indian Capital Gains via full template (pre-2018 Sec 112A grandfathering + Budget 2024 split).
	tplIn := filepath.Join(tmp, "full_tpl.xlsx")
	if err := template.Generate(tplIn); err != nil {
		t.Fatalf("Generate full template failed: %v", err)
	}
	fullOut := filepath.Join(tmp, "full_out.xlsx")
	fullRep, err := Process(Options{
		InputPath:  tplIn,
		OutputPath: fullOut,
		Store:      loadSampleStore(t),
		Mode:       sbirates.ModeExactDate,
		Config:     config.DefaultConfig(),
	})
	if err != nil {
		t.Fatalf("full combined workbook Process failed: %v", err)
	}
	if fullRep.TransactionsCount != 4 || fullRep.DividendsCount != 4 || fullRep.HoldingsCount != 2 ||
		fullRep.SalaryCount != 1 || fullRep.OtherSourcesCount != 2 || fullRep.IndianCGCount != 3 {
		t.Fatalf("unexpected full workbook counts: %+v", fullRep)
	}

	fFull, err := excelize.OpenFile(fullOut)
	if err != nil {
		t.Fatalf("open full output: %v", err)
	}
	defer func() { _ = fFull.Close() }()

	// TCS row 3: bought 2017-06-01 for 6000, FMV 31-Jan-2018 = 15500, sold 22000, exp 30.
	// Grandfathered cost = max(6000, min(15500, 22000)) = 15500; gain = 22000 - 15500 - 30 = 6470.
	// Columns: A..N original (14), O=Days, P=EffCost, Q=Gain, R=TaxCat, S=BudgetPeriod.
	effCost, _ := fFull.GetCellValue("Indian Capital Gains", "P3")
	assertNear(t, "TCS grandfathered effective cost", effCost, 15500.00)
	tcsGain, _ := fFull.GetCellValue("Indian Capital Gains", "Q3")
	assertNear(t, "TCS grandfathered gain", tcsGain, 6470.00)
	tcsCat, _ := fFull.GetCellValue("Indian Capital Gains", "R3")
	if tcsCat != "LTCG 112A" {
		t.Errorf("TCS tax category = %q, want LTCG 112A", tcsCat)
	}
	tcsPeriod, _ := fFull.GetCellValue("Indian Capital Gains", "S3")
	if tcsPeriod != "On/After 23-Jul-2024" {
		t.Errorf("TCS budget period = %q, want On/After 23-Jul-2024", tcsPeriod)
	}
	// PPF row 4 sold 2024-06-15 -> Before 23-Jul-2024.
	mfPeriod, _ := fFull.GetCellValue("Indian Capital Gains", "S4")
	if mfPeriod != "Before 23-Jul-2024" {
		t.Errorf("MF budget period = %q, want Before 23-Jul-2024", mfPeriod)
	}
	if idx, _ := fFull.GetSheetIndex("Capital Gains Summary"); idx == -1 {
		t.Error("missing 'Capital Gains Summary' sheet")
	}
}

func TestProcessStructuredJSONAndCaret26ASWithForeign(t *testing.T) {
	tmp := t.TempDir()
	wbIn := filepath.Join(tmp, "structured_in.xlsx")
	wbOut := filepath.Join(tmp, "structured_out.xlsx")

	docs, err := taxdocs.ImportFiles([]string{
		filepath.Join("..", "..", "testdata", "itr_prefill_sample.json"),
		filepath.Join("..", "..", "testdata", "ais_sample.json"),
		filepath.Join("..", "..", "testdata", "form26as_traces_caret.txt"),
	}, "auto", "")
	if err != nil {
		t.Fatalf("import structured docs failed: %v", err)
	}
	if err := template.WriteImportedWorkbook(wbIn, docs, false); err != nil {
		t.Fatalf("write structured workbook: %v", err)
	}

	msImp, err := brokers.ImportFiles([]string{filepath.Join("..", "..", "testdata", "morgan_stanley_activity.csv")}, "auto")
	if err != nil {
		t.Fatalf("import MS failed: %v", err)
	}
	if err := template.WriteImportedWorkbook(wbIn, msImp, true); err != nil {
		t.Fatalf("append MS workbook: %v", err)
	}

	rep, err := Process(Options{
		InputPath:  wbIn,
		OutputPath: wbOut,
		Store:      loadSampleStore(t),
		Mode:       sbirates.ModeExactDate,
		Config:     config.DefaultConfig(),
	})
	if err != nil {
		t.Fatalf("process structured+foreign workbook failed: %v", err)
	}
	if rep.SalaryCount != 1 || rep.OtherSourcesCount != 12 || rep.TransactionsCount != 2 || rep.DividendsCount != 2 {
		t.Fatalf("unexpected combined counts: %+v", rep)
	}
}

func TestEndToEndJSONExportAndVerifyWithWorkbook(t *testing.T) {
	tmp := t.TempDir()
	tplIn := filepath.Join(tmp, "tpl.xlsx")
	wbOut := filepath.Join(tmp, "out.xlsx")
	jsonOut := filepath.Join(tmp, "itr2.json")

	if err := template.Generate(tplIn); err != nil {
		t.Fatalf("Generate template failed: %v", err)
	}
	ay := itrjson.AssessmentYear{StartYear: 2025, EndYear: 2026}
	rep, err := Process(Options{
		InputPath:      tplIn,
		OutputPath:     wbOut,
		Store:          loadSampleStore(t),
		Mode:           sbirates.ModeExactDate,
		Config:         config.DefaultConfig(),
		OutputJSONPath: jsonOut,
		BaseJSONPath:   filepath.Join("..", "..", "testdata", "itr_prefill_sample.json"),
		AssessmentYear: ay,
	})
	if err != nil {
		t.Fatalf("Process with JSON export failed: %v", err)
	}
	if rep.OutputJSONPath != jsonOut {
		t.Fatalf("unexpected OutputJSONPath: %q", rep.OutputJSONPath)
	}

	ver, err := itrjson.Verify(itrjson.VerifyOptions{
		JSONPath:     jsonOut,
		AY:           ay,
		WorkbookPath: wbOut,
	})
	if err != nil {
		t.Fatalf("Verify failed: %v", err)
	}
	if !ver.WorkbookVerified {
		t.Fatal("expected WorkbookVerified=true")
	}
	if !ver.Passed() {
		t.Fatalf("expected exported ITR-2 JSON to pass offline verify with workbook, got: %+v", ver.Findings)
	}
}

func TestForeignDividends_AutoTax25AndNet75(t *testing.T) {
	tmp := t.TempDir()
	inPath := filepath.Join(tmp, "div_auto.xlsx")
	outFormula := filepath.Join(tmp, "div_auto_formula.xlsx")
	outValues := filepath.Join(tmp, "div_auto_values.xlsx")

	f := excelize.NewFile()
	_ = f.SetSheetName("Sheet1", "Dividends")
	headers := []string{"Date", "Symbol", "Entity Name", "Country", "Gross Dividend (USD)", "Tax Withheld (USD)", "Net Dividend (USD)", "Notes"}
	for i, h := range headers {
		c, _ := excelize.CoordinatesToCellName(i+1, 1)
		_ = f.SetCellValue("Dividends", c, h)
	}
	// Row 2: blank Tax and blank Net -> auto 25% tax (25.00), 75% net (75.00).
	_ = f.SetCellValue("Dividends", "A2", "2024-05-15")
	_ = f.SetCellValue("Dividends", "B2", "AAPL")
	_ = f.SetCellValue("Dividends", "C2", "Apple Inc.")
	_ = f.SetCellValue("Dividends", "D2", "United States")
	_ = f.SetCellValue("Dividends", "E2", 100.00)
	// Row 3: explicit Tax = 0, blank Net -> preserve 0, Net = 100.00.
	_ = f.SetCellValue("Dividends", "A3", "2024-05-15")
	_ = f.SetCellValue("Dividends", "B3", "EXEMPT")
	_ = f.SetCellValue("Dividends", "C3", "Exempt Corp")
	_ = f.SetCellValue("Dividends", "D3", "United States")
	_ = f.SetCellValue("Dividends", "E3", 100.00)
	_ = f.SetCellValue("Dividends", "F3", 0.00)
	// Row 4: explicit Tax = 15.00, blank Net -> preserve 15.00, Net = 85.00.
	_ = f.SetCellValue("Dividends", "A4", "2024-05-15")
	_ = f.SetCellValue("Dividends", "B4", "TREATY")
	_ = f.SetCellValue("Dividends", "C4", "Treaty Corp")
	_ = f.SetCellValue("Dividends", "D4", "United Kingdom")
	_ = f.SetCellValue("Dividends", "E4", 100.00)
	_ = f.SetCellValue("Dividends", "F4", 15.00)
	if err := f.SaveAs(inPath); err != nil {
		t.Fatalf("save div_auto input: %v", err)
	}
	_ = f.Close()

	store := loadSampleStore(t) // 2024-05-15 -> 82.70

	// 1. Formula mode.
	if _, err := Process(Options{
		InputPath:  inPath,
		OutputPath: outFormula,
		Store:      store,
		Mode:       sbirates.ModeExactDate,
		Config:     config.DefaultConfig(),
	}); err != nil {
		t.Fatalf("formula mode Process failed: %v", err)
	}
	ff, err := excelize.OpenFile(outFormula)
	if err != nil {
		t.Fatalf("open formula output: %v", err)
	}
	defer func() { _ = ff.Close() }()

	if fm, _ := ff.GetCellFormula("Dividends", "F2"); fm != "ROUND(E2*0.25,2)" {
		t.Errorf("F2 formula = %q, want ROUND(E2*0.25,2)", fm)
	}
	if fm, _ := ff.GetCellFormula("Dividends", "G2"); fm != "ROUND(E2-F2,2)" {
		t.Errorf("G2 formula = %q, want ROUND(E2-F2,2)", fm)
	}
	f2, _ := ff.CalcCellValue("Dividends", "F2")
	g2, _ := ff.CalcCellValue("Dividends", "G2")
	assertNear(t, "row 2 auto tax USD", f2, 25.00)
	assertNear(t, "row 2 auto net USD", g2, 75.00)
	// INR columns: I=TargetDate, J=SBIDate, K=Rate (82.70), L=GrossINR, M=TaxINR, N=NetINR.
	m2, _ := ff.CalcCellValue("Dividends", "M2")
	n2, _ := ff.CalcCellValue("Dividends", "N2")
	assertNear(t, "row 2 auto tax INR", m2, 25.00*82.70)
	assertNear(t, "row 2 auto net INR", n2, 75.00*82.70)

	// Row 3: explicit 0 preserved.
	f3, _ := ff.GetCellValue("Dividends", "F3")
	g3, _ := ff.CalcCellValue("Dividends", "G3")
	assertNear(t, "row 3 explicit zero tax USD", f3, 0.00)
	assertNear(t, "row 3 net USD", g3, 100.00)

	// Row 4: explicit 15 preserved.
	f4, _ := ff.GetCellValue("Dividends", "F4")
	g4, _ := ff.CalcCellValue("Dividends", "G4")
	assertNear(t, "row 4 explicit 15 tax USD", f4, 15.00)
	assertNear(t, "row 4 net USD", g4, 85.00)

	// 2. ValuesOnly mode.
	if _, err := Process(Options{
		InputPath:  inPath,
		OutputPath: outValues,
		Store:      store,
		Mode:       sbirates.ModeExactDate,
		Config:     config.DefaultConfig(),
		ValuesOnly: true,
	}); err != nil {
		t.Fatalf("values-only Process failed: %v", err)
	}
	fv, err := excelize.OpenFile(outValues)
	if err != nil {
		t.Fatalf("open values output: %v", err)
	}
	defer func() { _ = fv.Close() }()

	if fm, _ := fv.GetCellFormula("Dividends", "F2"); fm != "" {
		t.Errorf("expected no formula in ValuesOnly mode, got %q", fm)
	}
	vf2, _ := fv.GetCellValue("Dividends", "F2")
	vg2, _ := fv.GetCellValue("Dividends", "G2")
	assertNear(t, "values-only row 2 tax USD", vf2, 25.00)
	assertNear(t, "values-only row 2 net USD", vg2, 75.00)
}

func TestForms_ITR1_ITR3_ITR4_RoundTripAndEligibilityWarning(t *testing.T) {
	tmp := t.TempDir()
	ay := itrjson.AssessmentYear{StartYear: 2026, EndYear: 2027}

	// 1. ITR-1 INR-only (Store=nil).
	in1 := filepath.Join(tmp, "itr1_in.xlsx")
	out1 := filepath.Join(tmp, "itr1_out.xlsx")
	json1 := filepath.Join(tmp, "itr1.json")
	if err := template.GenerateForForm(in1, itrform.ITR1); err != nil {
		t.Fatalf("GenerateForForm ITR-1: %v", err)
	}
	rep1, err := Process(Options{
		InputPath: in1, OutputPath: out1, Store: nil, Config: config.DefaultConfig(),
		OutputJSONPath: json1, AssessmentYear: ay, ITRForm: itrform.ITR1,
	})
	if err != nil {
		t.Fatalf("Process ITR-1: %v", err)
	}
	if rep1.ITRForm != "ITR-1" {
		t.Fatalf("expected ITR-1, got %q", rep1.ITRForm)
	}
	if v1, err := itrjson.Verify(itrjson.VerifyOptions{JSONPath: json1, AY: ay, WorkbookPath: out1}); err != nil || !v1.Passed() {
		t.Fatalf("Verify ITR-1 failed: %+v err=%v", v1, err)
	}

	// 2. ITR-4 INR-only auto-detected from Presumptive Business sheet.
	in4 := filepath.Join(tmp, "itr4_in.xlsx")
	out4 := filepath.Join(tmp, "itr4_out.xlsx")
	json4 := filepath.Join(tmp, "itr4.json")
	if err := template.GenerateForForm(in4, itrform.ITR4); err != nil {
		t.Fatalf("GenerateForForm ITR-4: %v", err)
	}
	rep4, err := Process(Options{
		InputPath: in4, OutputPath: out4, Store: nil, Config: config.DefaultConfig(),
		OutputJSONPath: json4, AssessmentYear: ay, ITRForm: itrform.ITR4,
	})
	if err != nil {
		t.Fatalf("Process ITR-4: %v", err)
	}
	if rep4.PresumptiveCount != 2 || rep4.ITRForm != "ITR-4" {
		t.Fatalf("unexpected ITR-4 report: %+v", rep4)
	}
	if v4, err := itrjson.Verify(itrjson.VerifyOptions{JSONPath: json4, AY: ay, WorkbookPath: out4}); err != nil || !v4.Passed() {
		t.Fatalf("Verify ITR-4 failed: %+v err=%v", v4, err)
	}

	// 3. ITR-3 with Foreign USD + Regular Business books (auto-detected as ITR-3).
	in3 := filepath.Join(tmp, "itr3_in.xlsx")
	out3 := filepath.Join(tmp, "itr3_out.xlsx")
	json3 := filepath.Join(tmp, "itr3.json")
	if err := template.GenerateForForm(in3, itrform.ITR3); err != nil {
		t.Fatalf("GenerateForForm ITR-3: %v", err)
	}
	rep3, err := Process(Options{
		InputPath: in3, OutputPath: out3, Store: loadSampleStore(t), Config: config.DefaultConfig(),
		OutputJSONPath: json3, AssessmentYear: ay, ITRForm: itrform.Auto,
	})
	if err != nil {
		t.Fatalf("Process ITR-3: %v", err)
	}
	if rep3.BusinessCount != 1 || rep3.ITRForm != "ITR-3" {
		t.Fatalf("expected auto-detected ITR-3 with 1 business row, got %+v", rep3)
	}
	if v3, err := itrjson.Verify(itrjson.VerifyOptions{JSONPath: json3, AY: ay, WorkbookPath: out3}); err != nil || !v3.Passed() {
		t.Fatalf("Verify ITR-3 failed: %+v err=%v", v3, err)
	}

	// 4. Forcing --form ITR-1 on an ITR-3 workbook emits eligibility warning.
	warnOut := filepath.Join(tmp, "warn_out.xlsx")
	repWarn, err := Process(Options{
		InputPath: in3, OutputPath: warnOut, Store: loadSampleStore(t), Config: config.DefaultConfig(),
		ITRForm: itrform.ITR1,
	})
	if err != nil {
		t.Fatalf("Process forced ITR-1: %v", err)
	}
	if len(repWarn.Warnings) == 0 {
		t.Fatal("expected eligibility warning when forcing ITR-1 on workbook with foreign assets & business")
	}
}
