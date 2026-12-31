package processor

import (
	"encoding/json"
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
	"github.com/anandf/incometax-tool/internal/model"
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

	// Verify Transactions sheet does NOT perform FX conversion (only FA and FSI convert USD->INR).
	txRows, err := f.GetRows("Transactions")
	if err != nil || len(txRows) < 5 {
		t.Fatalf("unexpected Transactions rows: len=%d err=%v", len(txRows), err)
	}
	if len(txRows[0]) != 11 {
		t.Errorf("expected Transactions to keep 11 columns without FX conversion, got %d: %v", len(txRows[0]), txRows[0])
	}

	// Verify Foreign source of Income (FSI) row 2 (2024-05-15, AAPL, 25.00 USD, rate 82.70).
	// Columns: A..N original (14), O=TargetDate, P=SBIRateDate, Q=Rate, R=GrossINR, S=TaxINR, T=NetINR.
	fsiSheet := config.DefaultConfig().DividendsSheet
	fsiRateStr, _ := f.GetCellValue(fsiSheet, "Q2")
	assertNear(t, "FSI row 2 rate", fsiRateStr, 82.70)
	fsiGrossINR, _ := f.CalcCellValue(fsiSheet, "R2")
	assertNear(t, "FSI row 2 gross INR (formula)", fsiGrossINR, 25.00*82.70)

	// Verify Foreign Assets (FA) row 3 (MSFT acquired 2024-06-15 Saturday -> falls back to 2024-06-14 rate 82.72).
	// Columns: A..S original (19), T=AcqRateDate, U=AcqTTRate, V=InitialINR.
	faSheet := config.DefaultConfig().HoldingsSheet
	effDate, _ := f.GetCellValue(faSheet, "T3")
	if effDate != "2024-06-14" {
		t.Errorf("FA row 3 fallback effective date = %q, want 2024-06-14", effDate)
	}
	rate3, _ := f.GetCellValue(faSheet, "U3")
	assertNear(t, "FA row 3 rate", rate3, 82.72)

	// Verify Dividend Summary exists and has Grand Total.
	divRows, err := f.GetRows("Dividend Summary")
	if err != nil || len(divRows) < 10 {
		t.Fatalf("unexpected Dividend Summary rows: len=%d err=%v", len(divRows), err)
	}
	// Total Gross USD across 4 template dividends: 25 + 37.50 + 41.50 + 15 = 119.00.
	osGrandTotalUSD, _ := f.CalcCellValue("Dividend Summary", "D7")
	assertNear(t, "Schedule OS Grand Total Gross USD", osGrandTotalUSD, 119.00)

	// Verify Schedule FA Summary has AAPL row with auto-aggregated dividends.
	faRows, err := f.GetRows("Schedule FA Summary")
	if err != nil || len(faRows) < 4 {
		t.Fatalf("unexpected Schedule FA Summary rows: len=%d err=%v", len(faRows), err)
	}
	// AAPL row is row 3: col H = Initial INR (1897.20 * 82.70), col O = Gross Div INR.
	initINR, _ := f.GetCellValue("Schedule FA Summary", "H3")
	assertNear(t, "Schedule FA AAPL Initial INR", initINR, 1897.20*82.70)
	// AAPL dividends: 25.00 @ 82.70 (2024-05-15) + 15.00 @ 85.60 (2025-03-20) = 2067.50 + 1284.00 = 3351.50.
	divINR, _ := f.GetCellValue("Schedule FA Summary", "O3")
	assertNear(t, "Schedule FA AAPL Gross Div INR", divINR, 25.00*82.70+15.00*85.60)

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

	// FSI row 2 (2024-05-15) in Rule 115 -> 2024-04-30 rate 82.65.
	// Columns: A..N original (14), O=TargetDate, P=SBIRateDate, Q=Rate, R=GrossINR, S=TaxINR, T=NetINR.
	fsiSheet := config.DefaultConfig().DividendsSheet
	targetDate, _ := f.GetCellValue(fsiSheet, "O2")
	if targetDate != "2024-04-30" {
		t.Errorf("Rule 115 FSI target date = %q, want 2024-04-30", targetDate)
	}
	rateStr, _ := f.GetCellValue(fsiSheet, "Q2")
	assertNear(t, "Rule 115 FSI row 2 rate", rateStr, 82.65)

	// ValuesOnly must store no formula on R2.
	formula, _ := f.GetCellFormula(fsiSheet, "R2")
	if formula != "" {
		t.Errorf("expected no formula with ValuesOnly=true, got %q", formula)
	}
	valR2, _ := f.GetCellValue(fsiSheet, "R2")
	assertNear(t, "Rule 115 FSI row 2 gross INR value", valR2, 25.00*82.65)

	// Foreign Assets (FA) still uses exact date (2024-05-15 -> 82.70) even under Rule 115.
	holdInitINR, _ := f.GetCellValue("Schedule FA Summary", "H3")
	assertNear(t, "Foreign Assets (FA) Initial INR (exact date under Rule 115)", holdInitINR, 1897.20*82.70)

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
	for _, wantSheet := range []string{"Transactions", "Foreign source of Income (FSI)", "Foreign Assets (FA)", "Dividend Summary", "Schedule FA Summary", "ITR Overview", "Rate Metadata"} {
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
	// Columns: A..S original (19), T=TotalGross, U=NetAfter10, V=TotalSec16, W=Chargeable.
	chgVal, _ := fINR.CalcCellValue("Salary", "W2")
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

	// Step 1: Convert Excel (FX + summaries).
	if _, err := Process(Options{
		InputPath:  tplIn,
		OutputPath: wbOut,
		Store:      loadSampleStore(t),
		Mode:       sbirates.ModeExactDate,
		Config:     config.DefaultConfig(),
	}); err != nil {
		t.Fatalf("Process failed: %v", err)
	}

	// Step 2: Export ITR-2 JSON offline from converted workbook (no FX store).
	expRep, err := ExportJSON(ExportOptions{
		InputPath:      wbOut,
		OutputJSONPath: jsonOut,
		BaseJSONPath:   filepath.Join("..", "..", "testdata", "itr_prefill_sample.json"),
		Config:         config.DefaultConfig(),
		AssessmentYear: ay,
	})
	if err != nil {
		t.Fatalf("ExportJSON failed: %v", err)
	}
	if expRep.OutputJSONPath != jsonOut {
		t.Fatalf("unexpected OutputJSONPath: %q", expRep.OutputJSONPath)
	}
	if expRep.TransactionsCount != 4 || expRep.DividendsCount != 4 || expRep.HoldingsCount != 2 ||
		expRep.SalaryCount != 1 || expRep.OtherSourcesCount != 2 || expRep.IndianCGCount != 3 {
		t.Fatalf("unexpected export counts: %+v", expRep)
	}

	// Step 3: Verify exported JSON against converted workbook.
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

func TestExportJSON_RequiresConvertedForeignSheetsAndSupportsINROnlyDirect(t *testing.T) {
	tmp := t.TempDir()
	ay := itrjson.AssessmentYear{StartYear: 2026, EndYear: 2027}

	// 1. Unconverted ITR-2 workbook with foreign sheets MUST fail ExportJSON cleanly.
	rawITR2 := filepath.Join(tmp, "raw_itr2.xlsx")
	if err := template.GenerateForForm(rawITR2, itrform.ITR2); err != nil {
		t.Fatalf("GenerateForForm ITR-2: %v", err)
	}
	_, err := ExportJSON(ExportOptions{
		InputPath:      rawITR2,
		OutputJSONPath: filepath.Join(tmp, "should_fail.json"),
		Config:         config.DefaultConfig(),
		AssessmentYear: ay,
	})
	if err == nil {
		t.Fatal("expected ExportJSON to fail on unconverted foreign workbook, got nil")
	}
	if !strings.Contains(err.Error(), "convert") {
		t.Errorf("expected error to mention running 'convert' first, got: %v", err)
	}

	// 2. Unconverted Dividends-only sheet MUST fail cleanly.
	rawDiv := filepath.Join(tmp, "raw_div.xlsx")
	fd := excelize.NewFile()
	_ = fd.SetSheetName("Sheet1", "Dividends")
	_ = fd.SetCellValue("Dividends", "A1", "Date")
	_ = fd.SetCellValue("Dividends", "B1", "Symbol")
	_ = fd.SetCellValue("Dividends", "C1", "Gross Dividend (USD)")
	_ = fd.SetCellValue("Dividends", "A2", "2024-05-15")
	_ = fd.SetCellValue("Dividends", "B2", "AAPL")
	_ = fd.SetCellValue("Dividends", "C2", 25.00)
	if err := fd.SaveAs(rawDiv); err != nil {
		t.Fatalf("save raw_div: %v", err)
	}
	_ = fd.Close()

	if _, err := ExportJSON(ExportOptions{
		InputPath:      rawDiv,
		OutputJSONPath: filepath.Join(tmp, "div_fail.json"),
		Config:         config.DefaultConfig(),
		AssessmentYear: ay,
	}); err == nil || !strings.Contains(err.Error(), "convert") {
		t.Fatalf("expected error mentioning convert for unconverted Dividends, got: %v", err)
	}

	// 3. Unconverted Holdings-only sheet MUST fail cleanly.
	rawHold := filepath.Join(tmp, "raw_hold.xlsx")
	fh := excelize.NewFile()
	_ = fh.SetSheetName("Sheet1", "Holdings")
	_ = fh.SetCellValue("Holdings", "A1", "Symbol")
	_ = fh.SetCellValue("Holdings", "B1", "Entity Name")
	_ = fh.SetCellValue("Holdings", "C1", "Date of Acquisition")
	_ = fh.SetCellValue("Holdings", "D1", "Initial Value (USD)")
	_ = fh.SetCellValue("Holdings", "A2", "AAPL")
	_ = fh.SetCellValue("Holdings", "B2", "Apple Inc.")
	_ = fh.SetCellValue("Holdings", "C2", "2024-05-15")
	_ = fh.SetCellValue("Holdings", "D2", 1000.00)
	if err := fh.SaveAs(rawHold); err != nil {
		t.Fatalf("save raw_hold: %v", err)
	}
	_ = fh.Close()

	if _, err := ExportJSON(ExportOptions{
		InputPath:      rawHold,
		OutputJSONPath: filepath.Join(tmp, "hold_fail.json"),
		Config:         config.DefaultConfig(),
		AssessmentYear: ay,
	}); err == nil || !strings.Contains(err.Error(), "convert") {
		t.Fatalf("expected error mentioning convert for unconverted Holdings, got: %v", err)
	}

	// 4. ValuesOnly + Rule 115 converted workbook exports cleanly and passes verify --workbook.
	convVal := filepath.Join(tmp, "conv_val.xlsx")
	jsonVal := filepath.Join(tmp, "itr2_val.json")
	if _, err := Process(Options{
		InputPath:    rawITR2,
		OutputPath:   convVal,
		Store:        loadSampleStore(t),
		Mode:         sbirates.ModeRule115,
		Config:       config.DefaultConfig(),
		CalendarYear: 2024,
		ValuesOnly:   true,
	}); err != nil {
		t.Fatalf("Process ValuesOnly Rule115: %v", err)
	}
	if _, err := ExportJSON(ExportOptions{
		InputPath:      convVal,
		OutputJSONPath: jsonVal,
		Config:         config.DefaultConfig(),
		CalendarYear:   2024,
		AssessmentYear: ay,
	}); err != nil {
		t.Fatalf("ExportJSON ValuesOnly: %v", err)
	}
	if ver, err := itrjson.Verify(itrjson.VerifyOptions{
		JSONPath:     jsonVal,
		AY:           ay,
		WorkbookPath: convVal,
	}); err != nil || !ver.Passed() {
		t.Fatalf("Verify ValuesOnly failed: %+v err=%v", ver, err)
	}

	// 5. INR-only workbook (ITR-1) can be exported directly without running convert.
	rawITR1 := filepath.Join(tmp, "raw_itr1.xlsx")
	jsonITR1 := filepath.Join(tmp, "raw_itr1.json")
	if err := template.GenerateForForm(rawITR1, itrform.ITR1); err != nil {
		t.Fatalf("GenerateForForm ITR-1: %v", err)
	}
	rep1, err := ExportJSON(ExportOptions{
		InputPath:      rawITR1,
		OutputJSONPath: jsonITR1,
		Config:         config.DefaultConfig(),
		AssessmentYear: ay,
		ITRForm:        itrform.ITR1,
	})
	if err != nil {
		t.Fatalf("direct ExportJSON on INR-only ITR-1 failed: %v", err)
	}
	if rep1.ITRForm != "ITR-1" || rep1.SalaryCount != 1 {
		t.Fatalf("unexpected direct ITR-1 export report: %+v", rep1)
	}
	if ver, err := itrjson.Verify(itrjson.VerifyOptions{
		JSONPath: jsonITR1,
		AY:       ay,
	}); err != nil || !ver.Passed() {
		t.Fatalf("Verify direct ITR-1 failed: %+v err=%v", ver, err)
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
		ITRForm: itrform.ITR1,
	})
	if err != nil {
		t.Fatalf("Process ITR-1: %v", err)
	}
	if rep1.ITRForm != "ITR-1" {
		t.Fatalf("expected ITR-1, got %q", rep1.ITRForm)
	}
	exp1, err := ExportJSON(ExportOptions{
		InputPath: out1, OutputJSONPath: json1, Config: config.DefaultConfig(),
		AssessmentYear: ay, ITRForm: itrform.ITR1,
	})
	if err != nil || exp1.ITRForm != "ITR-1" {
		t.Fatalf("ExportJSON ITR-1: rep=%+v err=%v", exp1, err)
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
		ITRForm: itrform.ITR4,
	})
	if err != nil {
		t.Fatalf("Process ITR-4: %v", err)
	}
	if rep4.PresumptiveCount != 2 || rep4.ITRForm != "ITR-4" {
		t.Fatalf("unexpected ITR-4 report: %+v", rep4)
	}
	exp4, err := ExportJSON(ExportOptions{
		InputPath: out4, OutputJSONPath: json4, Config: config.DefaultConfig(),
		AssessmentYear: ay, ITRForm: itrform.ITR4,
	})
	if err != nil || exp4.PresumptiveCount != 2 || exp4.ITRForm != "ITR-4" {
		t.Fatalf("ExportJSON ITR-4: rep=%+v err=%v", exp4, err)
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
		ITRForm: itrform.Auto,
	})
	if err != nil {
		t.Fatalf("Process ITR-3: %v", err)
	}
	if rep3.BusinessCount != 1 || rep3.ITRForm != "ITR-3" {
		t.Fatalf("expected auto-detected ITR-3 with 1 business row, got %+v", rep3)
	}
	exp3, err := ExportJSON(ExportOptions{
		InputPath: out3, OutputJSONPath: json3, Config: config.DefaultConfig(),
		AssessmentYear: ay, ITRForm: itrform.Auto,
	})
	if err != nil || exp3.BusinessCount != 1 || exp3.ITRForm != "ITR-3" {
		t.Fatalf("ExportJSON ITR-3: rep=%+v err=%v", exp3, err)
	}
	if v3, err := itrjson.Verify(itrjson.VerifyOptions{JSONPath: json3, AY: ay, WorkbookPath: out3}); err != nil || !v3.Passed() {
		t.Fatalf("Verify ITR-3 failed: %+v err=%v", v3, err)
	}

	// 4. Forcing --form ITR-1 on an ITR-3 workbook emits eligibility warning on both convert and export.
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
	expWarn, err := ExportJSON(ExportOptions{
		InputPath: warnOut, OutputJSONPath: filepath.Join(tmp, "warn.json"), Config: config.DefaultConfig(),
		AssessmentYear: ay, ITRForm: itrform.ITR1,
	})
	if err != nil {
		t.Fatalf("ExportJSON forced ITR-1: %v", err)
	}
	if len(expWarn.Warnings) == 0 {
		t.Fatal("expected eligibility warning on ExportJSON when forcing ITR-1 on ITR-3 workbook")
	}
}

func TestCapitalGains112AndVDA_INROnlyAndJSONRoundTrip(t *testing.T) {
	tmp := t.TempDir()
	inPath := filepath.Join(tmp, "cg112_vda_in.xlsx")
	outPath := filepath.Join(tmp, "cg112_vda_out.xlsx")
	jsonPath := filepath.Join(tmp, "cg112_vda.json")

	imp := &model.ImportResult{
		OtherAssetCapitalGains: []model.OtherAssetCapitalGain{
			{
				// Post-23-Jul-2024 Land/Building acquired pre-23-Jul-2024; Stamp Duty > 110% of Sale (Sec 50C triggers).
				AssetType:            "Land / Building",
				AssetDescription:     "3BHK Flat, Bengaluru",
				AcquisitionDate:      time.Date(2018, 5, 10, 0, 0, 0, 0, time.UTC),
				HasAcqDate:           true,
				SaleDate:             time.Date(2024, 11, 20, 0, 0, 0, 0, time.UTC),
				HasSaleDate:          true,
				SaleConsiderationINR: 12000000,
				StampDutyValueINR:    14000000,
				CostOfAcquisitionINR: 6500000,
				CostOfImprovementINR: 500000,
				TransferExpensesINR:  120000,
				ExemptionSection:     "54EC",
				ExemptionClaimedINR:  1000000,
				BuyerName:            "Rahul Verma",
				BuyerPAN:             "ABCDE1234F",
				PropertyAddress:      "Whitefield, Bengaluru",
			},
			{
				// Pre-23-Jul-2024 Land/Building; Stamp Duty within 10% safe harbour -> keeps 5,000,000.
				AssetType:            "Land / Building",
				AssetDescription:     "Plot, Mysuru",
				AcquisitionDate:      time.Date(2010, 6, 1, 0, 0, 0, 0, time.UTC),
				HasAcqDate:           true,
				SaleDate:             time.Date(2024, 6, 15, 0, 0, 0, 0, time.UTC),
				HasSaleDate:          true,
				SaleConsiderationINR: 5000000,
				StampDutyValueINR:    5200000,
				CostOfAcquisitionINR: 2000000,
				TransferExpensesINR:  50000,
			},
			{
				// STCG on Gold held <= 24 months.
				AssetType:            "Gold / Jewellery",
				AssetDescription:     "Gold Chain",
				AcquisitionDate:      time.Date(2023, 10, 1, 0, 0, 0, 0, time.UTC),
				HasAcqDate:           true,
				SaleDate:             time.Date(2024, 9, 10, 0, 0, 0, 0, time.UTC),
				HasSaleDate:          true,
				SaleConsiderationINR: 200000,
				CostOfAcquisitionINR: 150000,
			},
		},
		VDATransactions: []model.VDATransaction{
			{
				AssetName:            "BTC",
				AssetDescription:     "Bitcoin",
				ExchangeOrWallet:     "CoinDCX",
				Quantity:             0.05,
				AcquisitionDate:      time.Date(2023, 6, 15, 0, 0, 0, 0, time.UTC),
				HasAcqDate:           true,
				TransferDate:         time.Date(2024, 11, 10, 0, 0, 0, 0, time.UTC),
				HasTransferDate:      true,
				HeadOfIncome:         "Capital Gains",
				CostOfAcquisitionINR: 120000,
				SaleConsiderationINR: 325000,
				TDSDeducted194SINR:   3250,
			},
			{
				// Loss trade: disallowed u/s 115BBH(2)(b) -> Taxable VDA income = 0.
				AssetName:            "ETH",
				AssetDescription:     "Ethereum",
				ExchangeOrWallet:     "CoinDCX",
				Quantity:             0.5,
				AcquisitionDate:      time.Date(2024, 3, 10, 0, 0, 0, 0, time.UTC),
				HasAcqDate:           true,
				TransferDate:         time.Date(2024, 8, 25, 0, 0, 0, 0, time.UTC),
				HasTransferDate:      true,
				HeadOfIncome:         "Capital Gains",
				CostOfAcquisitionINR: 145000,
				SaleConsiderationINR: 115000,
				TDSDeducted194SINR:   1150,
			},
		},
	}

	if err := template.WriteImportedWorkbook(inPath, imp, false); err != nil {
		t.Fatalf("WriteImportedWorkbook failed: %v", err)
	}

	cfg := config.DefaultConfig()
	needsFX, err := NeedsFX([]string{inPath}, cfg, nil, "", "")
	if err != nil {
		t.Fatalf("NeedsFX failed: %v", err)
	}
	if needsFX {
		t.Fatal("expected NeedsFX=false for INR-only Sec 112 + VDA workbook")
	}

	rep, err := Process(Options{
		InputPath:  inPath,
		OutputPath: outPath,
		Store:      nil,
		Config:     cfg,
	})
	if err != nil {
		t.Fatalf("Process INR-only Sec 112 + VDA failed: %v", err)
	}
	if rep.OtherAssetCGCount != 3 || rep.VDACount != 2 || rep.ITRForm != "ITR-2" {
		t.Fatalf("unexpected report: %+v", rep)
	}

	f, err := excelize.OpenFile(outPath)
	if err != nil {
		t.Fatalf("open output: %v", err)
	}
	defer func() { _ = f.Close() }()

	// Sec 112 Sheet: A..P input (16 cols), Q=Days, R=EffFVC, S=IdxCost, T=GainNoIdx, U=GainIdx, V=TaxableGain, W=TaxCat, X=Period, Y=TaxOption.
	fvcRow2, _ := f.GetCellValue(cfg.OtherAssetsCGSheet, "R2")
	assertNear(t, "Sec 50C Effective FVC row 2", fvcRow2, 14000000)
	idxCostRow2, _ := f.GetCellValue(cfg.OtherAssetsCGSheet, "S2")
	assertNear(t, "CII Indexed Cost row 2 (6.5M*363/280 + 500k)", idxCostRow2, 8926785.71)
	taxGainRow2, _ := f.GetCellValue(cfg.OtherAssetsCGSheet, "V2")
	assertNear(t, "Taxable Gain row 2 (unindexed on/after 23-Jul-2024)", taxGainRow2, 5880000)
	catRow2, _ := f.GetCellValue(cfg.OtherAssetsCGSheet, "W2")
	if catRow2 != "LTCG 112" {
		t.Errorf("row 2 Tax Category = %q, want LTCG 112", catRow2)
	}

	// Row 3: pre-23-Jul-2024 property -> uses indexed cost (2M*363/167 = 4347305.39), taxable gain = 5M - 4347305.39 - 50k = 602694.61.
	fvcRow3, _ := f.GetCellValue(cfg.OtherAssetsCGSheet, "R3")
	assertNear(t, "Sec 50C safe harbour FVC row 3", fvcRow3, 5000000)
	taxGainRow3, _ := f.GetCellValue(cfg.OtherAssetsCGSheet, "V3")
	assertNear(t, "Pre-23-Jul-2024 indexed LTCG row 3", taxGainRow3, 602694.61)

	// Row 4: STCG Gold.
	catRow4, _ := f.GetCellValue(cfg.OtherAssetsCGSheet, "W4")
	if catRow4 != "STCG Slab" {
		t.Errorf("row 4 Tax Category = %q, want STCG Slab", catRow4)
	}

	// VDA Sheet: A..K input (11 cols), L=Days, M=RawGain, N=TaxableIncome, O=Tax30Pct.
	rawBTC, _ := f.CalcCellValue(cfg.VDASheet, "M2")
	assertNear(t, "BTC raw gain", rawBTC, 205000)
	taxIncBTC, _ := f.CalcCellValue(cfg.VDASheet, "N2")
	assertNear(t, "BTC taxable VDA income", taxIncBTC, 205000)
	tax30BTC, _ := f.CalcCellValue(cfg.VDASheet, "O2")
	assertNear(t, "BTC 30% tax", tax30BTC, 61500)

	rawETH, _ := f.CalcCellValue(cfg.VDASheet, "M3")
	assertNear(t, "ETH raw loss", rawETH, -30000)
	taxIncETH, _ := f.CalcCellValue(cfg.VDASheet, "N3")
	assertNear(t, "ETH taxable VDA income clamped at 0", taxIncETH, 0)

	if idx, _ := f.GetSheetIndex("Sec 112 CG Summary"); idx == -1 {
		t.Error("missing 'Sec 112 CG Summary' sheet")
	}
	if idx, _ := f.GetSheetIndex("VDA Summary"); idx == -1 {
		t.Error("missing 'VDA Summary' sheet")
	}

	// Export offline JSON & verify against workbook.
	ay := itrjson.AssessmentYear{StartYear: 2025, EndYear: 2026}
	expRep, err := ExportJSON(ExportOptions{
		InputPath:      outPath,
		OutputJSONPath: jsonPath,
		Config:         cfg,
		AssessmentYear: ay,
	})
	if err != nil {
		t.Fatalf("ExportJSON failed: %v", err)
	}
	if expRep.OtherAssetCGCount != 3 || expRep.VDACount != 2 || expRep.ITRForm != "ITR-2" {
		t.Fatalf("unexpected export report: %+v", expRep)
	}

	// Inspect JSON ScheduleVDA.TotIncCapGain == 205000 (loss not offset).
	rawJSON, err := os.ReadFile(jsonPath)
	if err != nil {
		t.Fatalf("read exported JSON: %v", err)
	}
	var parsed map[string]any
	if err := json.Unmarshal(rawJSON, &parsed); err != nil {
		t.Fatalf("unmarshal exported JSON: %v", err)
	}
	itr2 := parsed["ITR"].(map[string]any)["ITR2"].(map[string]any)
	schedVDA := itr2["ScheduleVDA"].(map[string]any)
	if got := schedVDA["TotIncCapGain"].(float64); got != 205000 {
		t.Errorf("ScheduleVDA.TotIncCapGain = %.0f, want 205000", got)
	}
	schedCG := itr2["ScheduleCGFor23"].(map[string]any)["LongTermCapGain23"].(map[string]any)
	if _, ok := schedCG["SaleofLandBuild"]; !ok {
		t.Error("expected SaleofLandBuild in ScheduleCGFor23.LongTermCapGain23")
	}

	ver, err := itrjson.Verify(itrjson.VerifyOptions{
		JSONPath:     jsonPath,
		AY:           ay,
		WorkbookPath: outPath,
	})
	if err != nil || !ver.Passed() || !ver.WorkbookVerified {
		t.Fatalf("Verify with workbook failed: passed=%v wb=%v findings=%+v err=%v", ver.Passed(), ver.WorkbookVerified, ver.Findings, err)
	}
}

func TestImportPrepopulatesEmptySheetsAndScheduleALAndFAOfflineRoundTrip(t *testing.T) {
	tmp := t.TempDir()
	rawPFPath := filepath.Join(tmp, "ABCPA1234F-Prefill-2026-test.json")
	inPath := filepath.Join(tmp, "imported.xlsx")
	outPath := filepath.Join(tmp, "computed.xlsx")
	jsonPath := filepath.Join(tmp, "itr2.json")

	rawJSON := `{
  "personalInfo": {
    "pan": "ABCPA1234F",
    "dob": "1990-01-15",
    "status": "I",
    "assesseeName": {"firstName": "JANE", "surNameOrOrgName": "DOE"},
    "filingStatus": {"residentialStatus": "RES"}
  },
  "verification": {"declaration": {"assesseeVerPAN": "ABCPA1234F", "assesseeVerName": "JANE DOE"}, "capacity": "S"},
  "form24q": {
    "salaries": {"salary": [{"nameOfEmployer": "Example Corp", "tanOfEmployer": "BLRE12345A", "salarys": {"salary": 6000000, "valueOfPerquisites": 500000}}]},
    "incomeDeductions": {"salary": 6000000, "perquisitesValue": 500000, "deductionUs16Ia": 75000}
  },
  "form26as": {
    "tdsOnSalaries": {"tdsOnSalary": [{"totalTDSSal": 1500000, "incChrgSal": 6425000, "employerOrDeductorOrCollectDetl": {"tan": "BLRE12345A", "employerOrDeductorOrCollecterName": "Example Corp"}}]},
    "incomeDeductionsOthersInc": [{"othSrcOthAmount": 12000, "othSrcNatureDesc": "SAV"}, {"othSrcOthAmount": 3000, "othSrcNatureDesc": "IFD"}, {"othSrcOthAmount": 500, "othSrcNatureDesc": "DIV"}]
  },
  "incDeductionsOthIncCPC": [{"itrAy": "2026", "othSrcOthAmount": 0, "othSrcNatureDesc": "TAX"}],
  "lastFiledITR": {
    "assetOutIndiaFlag": "YES",
    "scheduleAL": {
      "ImmovableDetails": [{"Description": "Apartment", "Amount": 7500000, "AddressAL": {"ResidenceName": "Sample Apt", "CityOrTownOrDistrict": "Bengaluru", "StateCode": "15", "PinCode": "560062"}}],
      "MovableAsset": {"CashInHand": 50000, "DepositsInBank": 1000000, "SharesAndSecurities": 1500000}
    },
    "scheduleFA": {
      "detailsForiegnBank": [{"countryCode": "2", "countryName": "UNITED STATES OF AMERICA", "bankname": "Fidelity", "addressOfBank": "Boston, MA", "zipCode": "02210", "foreignAccountNumber": "F12345", "ownerStatus": "OWNER", "accOpenDate": "2018-05-01"}],
      "dtlsForeignEquityDebtInterest": [{"countryCode": "2", "countryName": "UNITED STATES OF AMERICA", "nameOfEntity": "Example US Inc", "addressOfEntity": "New York, NY", "zipCode": "10001", "natureOfEntity": "Direct (Equity Shares)", "interestAcquiringDate": "2023-02-10", "initialValOfInvstmnt": 500000, "peakBalanceDuringPeriod": 550000}]
    }
  }
}`
	if err := os.WriteFile(rawPFPath, []byte(rawJSON), 0o644); err != nil {
		t.Fatalf("write raw prefill: %v", err)
	}

	imp, err := taxdocs.ImportFile(rawPFPath, "auto", "")
	if err != nil {
		t.Fatalf("ImportFile failed: %v", err)
	}
	if err := template.WriteImportedWorkbook(inPath, imp, false); err != nil {
		t.Fatalf("WriteImportedWorkbook failed: %v", err)
	}

	// Verify all 14 default ITR-2 sheets + Instructions are pre-populated, and sheets with no imported rows are header-only.
	cfg := config.DefaultConfig()
	fIn, err := excelize.OpenFile(inPath)
	if err != nil {
		t.Fatalf("open imported workbook: %v", err)
	}
	expectedSheets := []string{
		cfg.TransactionsSheet, cfg.DividendsSheet, cfg.HoldingsSheet,
		cfg.SalarySheet, cfg.HousePropertySheet, cfg.OtherSourcesSheet,
		cfg.IndianCGSheet, cfg.OtherAssetsCGSheet, cfg.VDASheet,
		cfg.DeductionsVIASheet, cfg.ExemptIncomeSheet, cfg.AssetsLiabilitiesSheet,
		cfg.CarryForwardLossSheet, cfg.TaxPaymentsSheet, "Instructions",
	}
	for _, sName := range expectedSheets {
		if idx, _ := fIn.GetSheetIndex(sName); idx == -1 {
			t.Errorf("expected default sheet %q to be pre-populated on import", sName)
		}
	}
	for _, emptySheet := range []string{
		cfg.TransactionsSheet, cfg.DividendsSheet, cfg.HousePropertySheet,
		cfg.IndianCGSheet, cfg.OtherAssetsCGSheet, cfg.VDASheet,
		cfg.DeductionsVIASheet, cfg.ExemptIncomeSheet, cfg.CarryForwardLossSheet, cfg.TaxPaymentsSheet,
	} {
		rows, _ := fIn.GetRows(emptySheet)
		if len(rows) != 1 {
			t.Errorf("expected empty default sheet %q to have header row only (1 row), got %d rows", emptySheet, len(rows))
		}
	}
	_ = fIn.Close()

	// Carried-over Holdings (blank USD) + empty Transactions/Dividends must NOT trigger FX fetch!
	needsFX, err := NeedsFX([]string{inPath}, cfg, nil, "", "")
	if err != nil {
		t.Fatalf("NeedsFX failed: %v", err)
	}
	if needsFX {
		t.Fatal("expected NeedsFX=false when foreign tabs are empty or have only carried-over metadata with blank USD")
	}

	// Convert offline with Store: nil must succeed cleanly!
	rep, err := Process(Options{
		InputPath:  inPath,
		OutputPath: outPath,
		Store:      nil,
		Config:     cfg,
	})
	if err != nil {
		t.Fatalf("Process with Store=nil failed: %v", err)
	}
	if rep.SalaryCount != 1 || rep.OtherSourcesCount != 3 || rep.HoldingsCount != 2 || rep.AssetsALCount != 4 || rep.ITRForm != "ITR-2" {
		t.Fatalf("unexpected report: %+v", rep)
	}

	// Export offline using raw prefill as --base-json & verify against workbook!
	ay := itrjson.AssessmentYear{StartYear: 2026, EndYear: 2027}
	expRep, err := ExportJSON(ExportOptions{
		InputPath:      outPath,
		OutputJSONPath: jsonPath,
		BaseJSONPath:   rawPFPath,
		Config:         cfg,
		AssessmentYear: ay,
	})
	if err != nil {
		t.Fatalf("ExportJSON failed: %v", err)
	}
	if expRep.AssetsALCount != 4 || expRep.HoldingsCount != 2 {
		t.Fatalf("unexpected export report: %+v", expRep)
	}

	rawOut, _ := os.ReadFile(jsonPath)
	var doc map[string]any
	_ = json.Unmarshal(rawOut, &doc)
	itr2 := doc["ITR"].(map[string]any)["ITR2"].(map[string]any)
	if _, ok := itr2["ScheduleAL"]; !ok {
		t.Error("expected ScheduleAL in exported ITR-2 JSON")
	}
	fa := itr2["ScheduleFA"].(map[string]any)
	bankArr, ok := fa["DetailsForiegnBank"].([]any)
	if !ok || len(bankArr) == 0 {
		t.Error("expected DetailsForiegnBank in ScheduleFA")
	} else {
		b0 := bankArr[0].(map[string]any)
		if b0["ForeignAccountNumber"] != "F12345" || b0["ZipCode"] != "02210" || b0["OwnerStatus"] != "OWNER" || b0["CountryCodeExcludingIndia"] != "2" {
			t.Errorf("expected JSON-aligned ScheduleFA bank fields preserved, got: %+v", b0)
		}
	}
	eqArr, ok := fa["DtlsForeignEquityDebtInterest"].([]any)
	if !ok || len(eqArr) == 0 {
		t.Error("expected DtlsForeignEquityDebtInterest in ScheduleFA")
	} else {
		e0 := eqArr[0].(map[string]any)
		if e0["ZipCode"] != "10001" || e0["CountryCodeExcludingIndia"] != "2" {
			t.Errorf("expected JSON-aligned ScheduleFA equity fields preserved, got: %+v", e0)
		}
	}

	// Verify against the OFFICIAL CBDT AY 2026-27 ITR-2 JSON Schema!
	schemaPath := filepath.Join("..", "..", "schemas", "2026-27", "ITR2_2026-27.json")
	ver, err := itrjson.Verify(itrjson.VerifyOptions{
		JSONPath:     jsonPath,
		AY:           ay,
		WorkbookPath: outPath,
		SchemaPath:   schemaPath,
	})
	if err != nil || !ver.Passed() || !ver.WorkbookVerified || ver.SchemaUsed != schemaPath {
		t.Fatalf("Verify against official CBDT AY 2026-27 schema failed: passed=%v wb=%v schema=%q findings=%+v err=%v",
			ver.Passed(), ver.WorkbookVerified, ver.SchemaUsed, ver.Findings, err)
	}
}

func TestFXConversionRestrictedToForeignAssetsAndFSIOnly(t *testing.T) {
	tmp := t.TempDir()
	txOnlyPath := filepath.Join(tmp, "tx_only.xlsx")
	txOutPath := filepath.Join(tmp, "tx_only_out.xlsx")

	imp := &model.ImportResult{
		Transactions: []model.Transaction{
			{
				Date:           time.Date(2024, 5, 15, 0, 0, 0, 0, time.UTC),
				Type:           "BUY",
				Symbol:         "AAPL",
				EntityName:     "Apple Inc.",
				Country:        "United States",
				Quantity:       10,
				PriceUSD:       189.72,
				GrossAmountUSD: 1897.20,
				NetAmountUSD:   1897.20,
			},
		},
	}
	if err := template.WriteImportedWorkbook(txOnlyPath, imp, false); err != nil {
		t.Fatalf("WriteImportedWorkbook failed: %v", err)
	}

	cfg := config.DefaultConfig()
	// Transactions-only workbook must NOT require SBI TT FX conversion!
	needsFX, err := NeedsFX([]string{txOnlyPath}, cfg, nil, "", "")
	if err != nil {
		t.Fatalf("NeedsFX failed: %v", err)
	}
	if needsFX {
		t.Fatal("expected NeedsFX=false for workbook with only Transactions (FX must apply only to FA and FSI)")
	}

	// Process with Store: nil must succeed and must NOT append INR/rate columns to Transactions.
	rep, err := Process(Options{
		InputPath:  txOnlyPath,
		OutputPath: txOutPath,
		Store:      nil,
		Config:     cfg,
	})
	if err != nil {
		t.Fatalf("Process Transactions-only with Store=nil failed: %v", err)
	}
	if rep.TransactionsCount != 1 {
		t.Fatalf("expected TransactionsCount=1, got %+v", rep)
	}

	f, err := excelize.OpenFile(txOutPath)
	if err != nil {
		t.Fatalf("open tx_only_out: %v", err)
	}
	defer func() { _ = f.Close() }()
	rows, _ := f.GetRows("Transactions")
	for _, h := range rows[0] {
		if strings.Contains(h, "SBI TT") || strings.Contains(h, "(INR)") {
			t.Errorf("Transactions sheet must not have FX conversion column %q", h)
		}
	}
}

func TestITR2_AllSchedulesConformToOfficialCBDTSchemaAY2026_27(t *testing.T) {
	tmp := t.TempDir()
	basePath := filepath.Join(tmp, "ABCPA1234F-Prefill-2026.json")
	inPath := filepath.Join(tmp, "all_schedules_in.xlsx")
	outPath := filepath.Join(tmp, "all_schedules_out.xlsx")
	jsonPath := filepath.Join(tmp, "all_schedules_itr2.json")

	rawPrefill := `{
  "personalInfo": {
    "pan": "ABCPA1234F",
    "dob": "1990-05-20",
    "status": "I",
    "aadhaarCardNo": "MzM4MjIwOTA2MjMy",
    "assesseeName": {"firstName": "ANAND", "middleName": "K", "surNameOrOrgName": "SHARMA"},
    "address": {
      "residenceNo": "42",
      "residenceName": "Green Villa",
      "roadOrStreet": "MG Road",
      "localityOrArea": "Indiranagar",
      "cityOrTownOrDistrict": "Bengaluru",
      "stateCode": "15",
      "countryCode": "91",
      "pinCode": 560038,
      "countryCodeMobile": 91,
      "mobileNo": 9876543210,
      "emailAddress": "anand@example.com"
    }
  },
  "bankAccountDtls": [
    {
      "ifscCode": "HDFC0000123",
      "bankName": "HDFC BANK",
      "bankAccountNo": "50100123456789",
      "accountType": "SB",
      "useForRefund": "true"
    }
  ],
  "verification": {
    "declaration": {
      "assesseeVerPAN": "ABCPA1234F",
      "assesseeVerName": "ANAND SHARMA",
      "fatherName": "RAJESH SHARMA"
    },
    "capacity": "S",
    "place": "Bengaluru"
  }
}`
	if err := os.WriteFile(basePath, []byte(rawPrefill), 0o644); err != nil {
		t.Fatalf("write base prefill: %v", err)
	}

	imp := &model.ImportResult{
		Transactions: []model.Transaction{
			{
				Date: time.Date(2024, 5, 15, 0, 0, 0, 0, time.UTC), Type: "BUY",
				Symbol: "AAPL", EntityName: "Apple Inc.", Country: "United States",
				Quantity: 10, PriceUSD: 189.72, GrossAmountUSD: 1897.20, NetAmountUSD: 1897.20,
			},
		},
		Dividends: []model.Dividend{
			{
				Date: time.Date(2024, 5, 16, 0, 0, 0, 0, time.UTC),
				Symbol: "AAPL", EntityName: "Apple Inc.", Country: "United States", CountryCode: "2",
				IncomeHead: "OS", ArticleDTAA: "10", TaxpayerID: "US123456",
				ReliefSection: "90", GrossDividendUSD: 120.00, TaxWithheldUSD: 30.00, NetDividendUSD: 90.00,
			},
		},
		Holdings: []model.Holding{
			{
				Country: "United States", CountryCode: "2",
				EntityName: "Apple Inc.", EntityAddress: "One Apple Park Way, Cupertino, CA", ZipCode: "95014",
				Symbol: "AAPL", NatureOfInterest: "Direct (Equity Shares)",
				AcquisitionDate: time.Date(2024, 5, 15, 0, 0, 0, 0, time.UTC), HasAcqDate: true,
				InitialValueUSD: 1897.20, PeakDate: time.Date(2024, 9, 10, 0, 0, 0, 0, time.UTC), HasPeakDate: true,
				PeakValueUSD: 2300.00, ClosingDate: time.Date(2024, 12, 31, 0, 0, 0, 0, time.UTC), HasClosingDate: true,
				ClosingValueUSD: 2250.00, GrossDividendsUSD: 120.00, HasGrossDividends: true,
			},
			{
				Country: "United States", CountryCode: "2",
				EntityName: "Fidelity Brokerage", EntityAddress: "245 Summer St, Boston, MA", ZipCode: "02210",
				ForeignAccountNumber: "Z12345678", OwnerStatus: "OWNER",
				AcquisitionDate: time.Date(2024, 5, 15, 0, 0, 0, 0, time.UTC), HasAcqDate: true,
				InitialValueUSD: 1000.00, PeakDate: time.Date(2024, 9, 10, 0, 0, 0, 0, time.UTC), HasPeakDate: true,
				PeakValueUSD: 1500.00, ClosingDate: time.Date(2024, 12, 31, 0, 0, 0, 0, time.UTC), HasClosingDate: true,
				ClosingValueUSD: 1200.00, GrossInterestUSD: 25.00, HasGrossInterest: true,
			},
		},
		Salaries: []model.SalaryRecord{
			{
				EmployerName: "Acme India Pvt Ltd", EmployerTAN: "BLRA12345B",
				NatureOfEmployment: "OTH", EmployerAddress: "Outer Ring Road",
				EmployerCity: "Bengaluru", EmployerStateCode: "15", EmployerPinCode: "560103",
				GrossSalary17_1: 6000000, Perquisites17_2: 500000, ProfitsInLieu17_3: 0,
				ExemptionsSec10: 0, StandardDeduction: 75000, EntertainmentAllowance: 0, ProfessionalTax: 2400,
				TDSDeducted: 1500000,
			},
		},
		HouseProperties: []model.HouseProperty{
			{
				PropertyType: "L", PropertyOwner: "SE", OwnerSharePct: 100, CoOwned: "NO",
				Address: "101 Residency Rd", City: "Bengaluru", StateCode: "15", CountryCode: "91", PinCode: "560025",
				TenantName: "Ravi Kumar", TenantPAN: "BCDEF1234G",
				GrossRentINR: 360000, MunicipalTaxINR: 12000, Interest24bINR: 150000,
				LoanTakenFrom: "B", LenderName: "SBI", LoanAccountNo: "HL123456",
				LoanDate: time.Date(2021, 6, 1, 0, 0, 0, 0, time.UTC), HasLoanDate: true,
				TotalLoanINR: 5000000, OutstandingLoanINR: 3800000,
			},
			{
				PropertyType: "S", PropertyOwner: "SE", OwnerSharePct: 50, CoOwned: "YES",
				CoOwnerName: "Meera Sharma", CoOwnerPAN: "DEFPA5678K", CoOwnerSharePct: 50,
				Address: "42 Green Villa", City: "Bengaluru", StateCode: "15", CountryCode: "91", PinCode: "560038",
				Interest24bINR: 180000,
			},
		},
		OtherSources: []model.OtherSourceIncome{
			{Category: "Savings Bank Interest", PayerName: "HDFC Bank", PayerTAN: "BLRH12345C", SectionCode: "194A", GrossAmountINR: 18500},
			{Category: "Term Deposit / FD Interest", PayerName: "SBI", PayerTAN: "BLRS12345D", SectionCode: "194A", GrossAmountINR: 65000, TDSDeductedINR: 6500, TDSDepositedINR: 6500},
			{Category: "Indian Dividend", PayerName: "Infosys Ltd", PayerTAN: "BLRI12345E", SectionCode: "194", TransactionDate: time.Date(2025, 10, 15, 0, 0, 0, 0, time.UTC), HasDate: true, GrossAmountINR: 12000, TDSDeductedINR: 1200, TDSDepositedINR: 1200},
		},
		IndianCapitalGains: []model.IndianCapitalGain{
			{
				AssetType: "Listed Equity", ISIN: "INE009A01021", SymbolOrScheme: "Infosys Ltd",
				Quantity: 100, BuyDate: time.Date(2022, 4, 10, 0, 0, 0, 0, time.UTC), HasBuyDate: true,
				SellDate: time.Date(2025, 8, 12, 0, 0, 0, 0, time.UTC), HasSellDate: true,
				BuyValueINR: 140000, SellValueINR: 195000, ExpensesINR: 500,
			},
			{
				AssetType: "Listed Equity", ISIN: "INE467B01029", SymbolOrScheme: "TCS Ltd",
				Quantity: 20, BuyDate: time.Date(2025, 1, 10, 0, 0, 0, 0, time.UTC), HasBuyDate: true,
				SellDate: time.Date(2025, 9, 15, 0, 0, 0, 0, time.UTC), HasSellDate: true,
				BuyValueINR: 70000, SellValueINR: 82000, ExpensesINR: 200,
			},
			{
				AssetType: "Debt MF", SymbolOrScheme: "HDFC Corporate Bond Fund",
				Quantity: 1000, BuyDate: time.Date(2024, 5, 1, 0, 0, 0, 0, time.UTC), HasBuyDate: true,
				SellDate: time.Date(2025, 11, 1, 0, 0, 0, 0, time.UTC), HasSellDate: true,
				BuyValueINR: 50000, SellValueINR: 56000,
			},
		},
		OtherAssetCapitalGains: []model.OtherAssetCapitalGain{
			{
				AssetType: "Immovable Property (Land / Building)", AssetDescription: "Plot in Mysore",
				AcquisitionDate: time.Date(2019, 7, 1, 0, 0, 0, 0, time.UTC), HasAcqDate: true,
				SaleDate: time.Date(2025, 10, 1, 0, 0, 0, 0, time.UTC), HasSaleDate: true,
				SaleConsiderationINR: 4500000, StampDutyValueINR: 4500000,
				CostOfAcquisitionINR: 2500000, CostOfImprovementINR: 100000, TransferExpensesINR: 50000,
				BuyerName: "Suresh Rao", BuyerPAN: "CDEFG5678H",
			},
			{
				AssetType: "Gold / Jewellery", AssetDescription: "Sovereign Gold",
				AcquisitionDate: time.Date(2020, 4, 1, 0, 0, 0, 0, time.UTC), HasAcqDate: true,
				SaleDate: time.Date(2025, 11, 1, 0, 0, 0, 0, time.UTC), HasSaleDate: true,
				SaleConsiderationINR: 350000, CostOfAcquisitionINR: 210000, TransferExpensesINR: 2000,
			},
		},
		VDATransactions: []model.VDATransaction{
			{
				AssetName: "Bitcoin (BTC)", ExchangeOrWallet: "CoinDCX", Quantity: 0.05,
				AcquisitionDate: time.Date(2024, 6, 1, 0, 0, 0, 0, time.UTC), HasAcqDate: true,
				TransferDate: time.Date(2025, 8, 15, 0, 0, 0, 0, time.UTC), HasTransferDate: true,
				CostOfAcquisitionINR: 250000, SaleConsiderationINR: 340000,
			},
		},
		DeductionsVIA: []model.DeductionVIA{
			{Section: "80C", Description: "PPF & ELSS", ClaimedINR: 150000},
			{Section: "80CCD(2)", Description: "Employer NPS", ClaimedINR: 120000},
			{Section: "80D", SubCategory: "Self & Family", Description: "Health Insurance", ClaimedINR: 25000},
			{Section: "80TTA", Description: "Savings Interest", ClaimedINR: 10000},
		},
		ExemptIncomes: []model.ExemptIncome{
			{Category: "Interest", Description: "PPF Interest", GrossAmountINR: 48000},
			{Category: "Agricultural", Description: "Farm Lease", GrossAmountINR: 50000, ExpenditureINR: 15000},
			{Category: "DTAA Exempt", Description: "Treaty Exempt Income", GrossAmountINR: 20000, CountryCode: "2", ArticleDTAA: "20"},
		},
		AssetsLiabilities: []model.AssetLiability{
			{Category: "Immovable Asset", AssetType: "Apartment", Description: "Primary Residence", Address: "Flat 42-B, Green Villa Prestige Enclave Tower 3, Outer Ring Main Road, Indiranagar Stage 2", City: "Bengaluru", StateCode: "15", PinCode: "560038", CostOrAmountINR: 9000000},
			{Category: "Movable Asset", AssetType: "Deposits in Bank", Description: "Savings & FDs", CostOrAmountINR: 2500000},
			{Category: "Movable Asset", AssetType: "Shares and Securities", Description: "Indian Demat Portfolio", CostOrAmountINR: 4200000},
			{Category: "Movable Asset", AssetType: "Cash in Hand", Description: "Cash", CostOrAmountINR: 35000},
			{Category: "Liability", AssetType: "Home Loan", Description: "Home Loan Outstanding", CostOrAmountINR: 3800000},
		},
		CarryForwardLosses: []model.CarryForwardLoss{
			{AssessmentYear: "2024-25", DateOfFiling: time.Date(2024, 7, 20, 0, 0, 0, 0, time.UTC), HasFilingDate: true, HousePropertyLoss: 80000, STCGLoss: 45000, LTCGLoss: 12000},
		},
		TaxPayments: []model.TaxPayment{
			{BSRCode: "0510308", DateOfDeposit: time.Date(2025, 12, 14, 0, 0, 0, 0, time.UTC), HasDate: true, ChallanSerial: "12345", AmountINR: 100000, PaymentType: "Advance Tax"},
			{BSRCode: "0510308", DateOfDeposit: time.Date(2026, 6, 20, 0, 0, 0, 0, time.UTC), HasDate: true, ChallanSerial: "54321", AmountINR: 50000, PaymentType: "Self-Assessment Tax"},
		},
	}

	if err := template.WriteImportedWorkbook(inPath, imp, false); err != nil {
		t.Fatalf("WriteImportedWorkbook failed: %v", err)
	}

	store, err := sbirates.LoadFromFile("../../testdata/sbi_usd_sample.csv")
	if err != nil {
		t.Fatalf("LoadFromFile SBI rates failed: %v", err)
	}
	cfg := config.DefaultConfig()
	rep, err := Process(Options{
		InputPath:  inPath,
		OutputPath: outPath,
		Store:      store,
		Config:     cfg,
	})
	if err != nil {
		t.Fatalf("Process failed: %v", err)
	}
	if rep.HousePropertyCount != 2 || rep.DeductionsVIACount != 4 || rep.ExemptIncomeCount != 3 || rep.CFLCount != 1 || rep.TaxPaymentsCount != 2 {
		t.Fatalf("unexpected counts for new schedules: %+v", rep)
	}

	ay := itrjson.AssessmentYear{StartYear: 2026, EndYear: 2027}
	_, err = ExportJSON(ExportOptions{
		InputPath:      outPath,
		OutputJSONPath: jsonPath,
		BaseJSONPath:   basePath,
		Config:         cfg,
		AssessmentYear: ay,
	})
	if err != nil {
		t.Fatalf("ExportJSON failed: %v", err)
	}

	schemaPath := filepath.Join("..", "..", "schemas", "2026-27", "ITR2_2026-27.json")
	ver, err := itrjson.Verify(itrjson.VerifyOptions{
		JSONPath:     jsonPath,
		AY:           ay,
		WorkbookPath: outPath,
		SchemaPath:   schemaPath,
	})
	if err != nil {
		t.Fatalf("Verify error: %v", err)
	}
	if !ver.Passed() || !ver.WorkbookVerified || ver.SchemaUsed != schemaPath {
		for _, f := range ver.Findings {
			t.Errorf("[%s] %s (%s): %s", f.Severity, f.Section, f.Path, f.Message)
		}
		t.Fatalf("Official CBDT AY 2026-27 schema / workbook verification failed (passed=%v wb=%v schema=%q)",
			ver.Passed(), ver.WorkbookVerified, ver.SchemaUsed)
	}
}
