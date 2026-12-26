package cmd

import (
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"
)

func TestTTBRStoreLoadAndLookup(t *testing.T) {
	dir := t.TempDir()

	// sbi-fx-ratekeeper format with timestamp, duplicate day (latest wins), and 0 holiday entry.
	rkCSV := strings.Join([]string{
		"DATE,PDF FILE,TT BUY,TT SELL,BILL BUY,BILL SELL,FOREX TRAVEL CARD BUY,FOREX TRAVEL CARD SELL,CN BUY,CN SELL",
		"2024-02-29 10:30,https://example.com/2024-02-29.pdf,82.45,83.30,0,0,0,0,0,0",
		"2026-03-30 10:30,https://example.com/2026-03-30.pdf,85.10,85.95,0,0,0,0,0,0",
		"2026-03-30 14:00,https://example.com/2026-03-30-rev.pdf,85.25,86.10,0,0,0,0,0,0",
		"2026-03-31 10:30,https://example.com/2026-03-31.pdf,0,0,0,0,0,0,0,0",
		"2026-05-29 10:30,https://example.com/2026-05-29.pdf,85.80,86.65,0,0,0,0,0,0",
		"2026-12-31 10:30,https://example.com/2026-12-31.pdf,86.40,87.25,0,0,0,0,0,0",
	}, "\n")
	rkPath := filepath.Join(dir, "SBI_REFERENCE_RATES_USD.csv")
	if err := os.WriteFile(rkPath, []byte(rkCSV), 0o644); err != nil {
		t.Fatal(err)
	}

	// Simple format with UTF-8 BOM and explicit currency column.
	simpleCSV := "\uFEFFdate,currency,tt_buy\n2026-05-29,EUR,92.50\n"
	simplePath := filepath.Join(dir, "simple_rates.csv")
	if err := os.WriteFile(simplePath, []byte(simpleCSV), 0o644); err != nil {
		t.Fatal(err)
	}

	store := NewTTBRStore()
	n1, err := store.LoadCSV(rkPath, "")
	if err != nil || n1 != 5 {
		t.Fatalf("LoadCSV(rk) = (%d, %v), want (5, nil)", n1, err)
	}
	n2, err := store.LoadCSV(simplePath, "")
	if err != nil || n2 != 1 {
		t.Fatalf("LoadCSV(simple) = (%d, %v), want (1, nil)", n2, err)
	}

	// Leap year: Mar 2024 -> 29 Feb 2024.
	lk, err := store.LookupPrecedingMonthEnd("USD", time.Date(2024, time.March, 15, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("leap year lookup failed: %v", err)
	}
	if lk.TargetDate.Format("2006-01-02") != "2024-02-29" || lk.EffectiveDate.Format("2006-01-02") != "2024-02-29" || lk.Rate != 82.45 {
		t.Fatalf("unexpected leap year lookup: %+v", lk)
	}

	// Holiday fallback + duplicate-day latest wins: Apr 2026 -> target 2026-03-31 (rate 0 skipped) -> effective 2026-03-30 @ 85.25.
	lk, err = store.LookupPrecedingMonthEnd("USD", time.Date(2026, time.April, 10, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("holiday fallback lookup failed: %v", err)
	}
	if lk.TargetDate.Format("2006-01-02") != "2026-03-31" || lk.EffectiveDate.Format("2006-01-02") != "2026-03-30" || lk.Rate != 85.25 || !strings.Contains(lk.SourcePDF, "rev.pdf") {
		t.Fatalf("unexpected holiday fallback lookup: %+v", lk)
	}

	// Year boundary: Jan 2027 -> Dec 2026.
	lk, err = store.LookupPrecedingMonthEnd("USD", time.Date(2027, time.January, 5, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("year boundary lookup failed: %v", err)
	}
	if lk.TargetDate.Format("2006-01-02") != "2026-12-31" || lk.EffectiveDate.Format("2006-01-02") != "2026-12-31" || lk.Rate != 86.40 {
		t.Fatalf("unexpected year boundary lookup: %+v", lk)
	}

	// Weekend fallback for EUR: Jun 2026 -> target 2026-05-31 -> effective 2026-05-29 @ 92.50.
	lk, err = store.LookupPrecedingMonthEnd("EUR", time.Date(2026, time.June, 15, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("EUR lookup failed: %v", err)
	}
	if lk.EffectiveDate.Format("2006-01-02") != "2026-05-29" || lk.Rate != 92.50 {
		t.Fatalf("unexpected EUR lookup: %+v", lk)
	}

	// INR short-circuit returns 1.0.
	lk, err = store.LookupPrecedingMonthEnd("INR", time.Date(2026, time.June, 15, 0, 0, 0, 0, time.UTC))
	if err != nil || lk.Rate != 1.0 {
		t.Fatalf("expected INR rate 1.0, got (%+v, %v)", lk, err)
	}

	// Missing rate (>15 days stale or before first date) returns error.
	if _, err := store.LookupPrecedingMonthEnd("USD", time.Date(2026, time.August, 15, 0, 0, 0, 0, time.UTC)); err == nil {
		t.Fatalf("expected error for stale rate before 2026-07-31")
	}
	if _, err := store.LookupPrecedingMonthEnd("GBP", time.Date(2026, time.June, 15, 0, 0, 0, 0, time.UTC)); err == nil {
		t.Fatalf("expected error for missing currency GBP")
	}
}

func TestFetchSBIHistoricalRates(t *testing.T) {
	dir := t.TempDir()
	sample := "DATE,PDF FILE,TT BUY\n2026-05-29 10:30,https://example.com/2026-05-29.pdf,85.75\n2026-06-30 10:30,https://example.com/2026-06-30.pdf,86.10\n"

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/SBI_REFERENCE_RATES_USD.csv":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(sample))
		case "/bad.csv":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("col1,col2\nfoo,bar\n"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	dest := filepath.Join(dir, "fetched_usd.csv")
	n, err := FetchSBIHistoricalRates(srv.URL+"/SBI_REFERENCE_RATES_%s.csv", "usd", dest, srv.Client())
	if err != nil || n != 2 {
		t.Fatalf("FetchSBIHistoricalRates failed: got (%d, %v), want (2, nil)", n, err)
	}
	if !FileExists(dest) {
		t.Fatalf("expected fetched CSV at %q", dest)
	}

	// Non-200 HTTP status should fail cleanly.
	if _, err := FetchSBIHistoricalRates(srv.URL+"/SBI_REFERENCE_RATES_%s.csv", "EUR", filepath.Join(dir, "eur.csv"), srv.Client()); err == nil {
		t.Fatalf("expected error on 404 response")
	}
	// Invalid CSV body should fail without creating dest file.
	badDest := filepath.Join(dir, "bad.csv")
	if _, err := FetchSBIHistoricalRates(srv.URL+"/bad.csv", "USD", badDest, srv.Client()); err == nil {
		t.Fatalf("expected error on invalid CSV body")
	}
	if FileExists(badDest) {
		t.Fatalf("expected invalid fetch not to write %q", badDest)
	}
}

func TestForm44Parsers(t *testing.T) {
	dir := t.TempDir()

	// 1. E*TRADE CSV with dividend + NRA tax pairing + unpaired withholding warning + US MM/DD/YYYY dates.
	etradeCSV := strings.Join([]string{
		"E*TRADE Account Activity",
		"TransactionDate,TransactionType,SecurityType,Symbol,Quantity,Amount,Price,Commission,Description",
		"06/15/2026,Dividend,EQ,AAPL,0,$200.00,$0.00,$0.00,APPLE INC CASH DIV",
		"06/15/2026,Tax Withholding,EQ,AAPL,0,($50.00),$0.00,$0.00,NRA TAX WITHHELD",
		"07/20/2026,Tax Withholding,EQ,ORPH,0,-$12.50,$0.00,$0.00,NRA TAX WITHHELD",
	}, "\n")
	etradePath := filepath.Join(dir, "etrade.csv")
	if err := os.WriteFile(etradePath, []byte(etradeCSV), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := ParseForm44Input(etradePath, "auto", "USD")
	if err != nil {
		t.Fatalf("ParseForm44Input(etrade) failed: %v", err)
	}
	if len(res.Income) != 2 {
		t.Fatalf("expected 2 E*TRADE events (1 paired + 1 unpaired), got %d: %+v", len(res.Income), res.Income)
	}
	if res.Income[0].Symbol != "AAPL" || res.Income[0].Date.Format("2006-01-02") != "2026-06-15" || res.Income[0].GrossIncomeFC != 200 || res.Income[0].TaxWithheldFC != 50 || res.Income[0].DTAAArticle != "Article 10(2)(b)" || res.Income[0].DTAARate != 25 {
		t.Fatalf("unexpected paired E*TRADE event: %+v", res.Income[0])
	}
	if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "ORPH") {
		t.Fatalf("expected unpaired withholding warning for ORPH, got %v", res.Warnings)
	}

	// 2. Fidelity CSV
	fidelityCSV := strings.Join([]string{
		"Run Date,Action,Symbol,Security Description,Amount ($)",
		"06/15/2026,DIVIDEND RECEIVED,MSFT,MICROSOFT CORP,100.00",
		"06/15/2026,NON-RESIDENT TAX,MSFT,MICROSOFT CORP,-25.00",
	}, "\n")
	fidPath := filepath.Join(dir, "fidelity.csv")
	if err := os.WriteFile(fidPath, []byte(fidelityCSV), 0o644); err != nil {
		t.Fatal(err)
	}
	fidRes, err := ParseForm44Input(fidPath, "auto", "USD")
	if err != nil || len(fidRes.Income) != 1 || fidRes.Income[0].GrossIncomeFC != 100 || fidRes.Income[0].TaxWithheldFC != 25 {
		t.Fatalf("unexpected Fidelity parse result: %+v (err=%v)", fidRes, err)
	}

	// 3. Schwab CSV (with "as of" date, dividend + NRA tax adj pairing, and LTCG sale via proceeds - basis)
	schwabCSV := strings.Join([]string{
		"Date,Action,Symbol,Description,Quantity,Price,Fees & Comm,Amount,Proceeds,Cost Basis,Term",
		"09/10/2026 as of 09/09/2026,Cash Dividend,GOOG,ALPHABET INC,,,,,0,0,",
		"09/10/2026,Cash Dividend,GOOG,ALPHABET INC,0,0,0,$120.00,,,",
		"09/10/2026,NRA Tax Adj,GOOG,NON-RESIDENT ALIEN TAX,0,0,0,($30.00),,,",
		"10/15/2026,Sell,GOOG,ALPHABET INC,10,$180.00,$0.00,$1800.00,$1800.00,$1200.00,Long Term",
	}, "\n")
	schwabPath := filepath.Join(dir, "schwab.csv")
	if err := os.WriteFile(schwabPath, []byte(schwabCSV), 0o644); err != nil {
		t.Fatal(err)
	}
	schRes, err := ParseForm44Input(schwabPath, "auto", "USD")
	if err != nil || len(schRes.Income) != 2 {
		t.Fatalf("unexpected Schwab parse result: %+v (err=%v)", schRes, err)
	}
	if schRes.Income[0].GrossIncomeFC != 120 || schRes.Income[0].TaxWithheldFC != 30 {
		t.Fatalf("unexpected Schwab paired dividend: %+v", schRes.Income[0])
	}
	if schRes.Income[1].HeadOfIncome != HeadCapitalGainsLT || schRes.Income[1].GrossIncomeFC != 600 {
		t.Fatalf("unexpected Schwab LTCG sale: %+v", schRes.Income[1])
	}

	// 4. Morgan Stanley CSV (dividend + release + sale)
	msCSV := strings.Join([]string{
		"Activity Date,Activity Type,Symbol,Gross Amount,Tax Withheld,Net Amount,Description",
		"06/20/2026,Dividend,META,$80.00,$20.00,$60.00,Cash Dividend",
		"08/15/2026,Release,META,$5000.00,$1000.00,$4000.00,RSU Vest Release",
	}, "\n")
	msPath := filepath.Join(dir, "ms.csv")
	if err := os.WriteFile(msPath, []byte(msCSV), 0o644); err != nil {
		t.Fatal(err)
	}
	msRes, err := ParseForm44Input(msPath, "auto", "USD")
	if err != nil || len(msRes.Income) != 2 {
		t.Fatalf("unexpected Morgan Stanley parse result: %+v (err=%v)", msRes, err)
	}
	if msRes.Income[0].HeadOfIncome != HeadOtherSources || msRes.Income[0].TaxWithheldFC != 20 {
		t.Fatalf("unexpected MS dividend: %+v", msRes.Income[0])
	}
	if msRes.Income[1].HeadOfIncome != HeadSalaries || msRes.Income[1].GrossIncomeFC != 5000 || msRes.Income[1].TaxWithheldFC != 1000 {
		t.Fatalf("unexpected MS RSU vest: %+v", msRes.Income[1])
	}

	// 5. Form 1042-S CSV
	s1042CSV := strings.Join([]string{
		"Tax Year,Income Code,Gross Income,Tax Rate,Federal Tax Withheld,Withholding Agent",
		"2026,06,400.00,30.00,120.00,MORGAN STANLEY",
	}, "\n")
	s1042Path := filepath.Join(dir, "1042s.csv")
	if err := os.WriteFile(s1042Path, []byte(s1042CSV), 0o644); err != nil {
		t.Fatal(err)
	}
	sRes, err := ParseForm44Input(s1042Path, "auto", "USD")
	if err != nil || len(sRes.Income) != 1 {
		t.Fatalf("unexpected 1042-S parse result: %+v (err=%v)", sRes, err)
	}
	if sRes.Income[0].IncomeNature != "Dividend" || sRes.Income[0].GrossIncomeFC != 400 || sRes.Income[0].TaxWithheldFC != 120 || sRes.Income[0].DTAARate != 25 {
		t.Fatalf("unexpected 1042-S event: %+v", sRes.Income[0])
	}

	// 6. Deduplication across overlapping exports
	combined := append([]ForeignIncomeEvent{}, fidRes.Income...)
	combined = append(combined, fidRes.Income...)
	deduped, skipped := dedupeIncomeEvents(combined)
	if len(deduped) != 1 || skipped != 1 {
		t.Fatalf("expected 1 deduped event and 1 skipped, got (%d, %d)", len(deduped), skipped)
	}
}

func TestForm44Calculation(t *testing.T) {
	store := NewTTBRStore()
	_, err := store.loadReader(strings.NewReader(strings.Join([]string{
		"DATE,PDF FILE,TT BUY",
		"2026-05-29 10:30,may.pdf,85.00",
		"2026-07-31 10:30,jul.pdf,86.00",
		"2026-08-31 10:30,aug.pdf,87.00",
	}, "\n")), "USD")
	if err != nil {
		t.Fatal(err)
	}

	income := []ForeignIncomeEvent{
		// Over-withheld at 30% vs 25% DTAA cap -> eligible tax capped at $25 = ₹2,125.00; Indian tax at 20% = ₹1,700.00 -> FTC = min(2125, 1700) = ₹1,700.00
		{
			Date:          time.Date(2026, time.June, 15, 0, 0, 0, 0, time.UTC),
			Country:       "United States of America (US)",
			CountryCode:   "US",
			Currency:      "USD",
			HeadOfIncome:  HeadOtherSources,
			IncomeNature:  "Dividend",
			Symbol:        "AAPL",
			GrossIncomeFC: 100.0,
			TaxWithheldFC: 30.0,
			DTAAArticle:   "Article 10(2)(b)",
			DTAARate:      25.0,
			ReliefSection: "DTAA (Rule 76 / Treaty)",
			SourceRef:     "div-over",
		},
		// LTCG with override rate 13% -> Gross ₹87,000.00, Tax paid ₹8,700.00, Indian tax ₹11,310.00 -> FTC = min(8700, 11310) = ₹8,700.00
		{
			Date:          time.Date(2026, time.September, 20, 0, 0, 0, 0, time.UTC),
			Country:       "United States of America (US)",
			CountryCode:   "US",
			Currency:      "USD",
			HeadOfIncome:  HeadCapitalGainsLT,
			IncomeNature:  "Capital Gain - Stock Sale",
			Symbol:        "MSFT",
			GrossIncomeFC: 1000.0,
			TaxWithheldFC: 100.0,
			DTAAArticle:   "Article 13",
			ReliefSection: "DTAA (Rule 76 / Treaty)",
			SourceRef:     "ltcg-sale",
		},
		// Out-of-year event (should be skipped when IncludeOutOfYear is false)
		{
			Date:          time.Date(2026, time.March, 10, 0, 0, 0, 0, time.UTC),
			Country:       "United States of America (US)",
			CountryCode:   "US",
			Currency:      "USD",
			HeadOfIncome:  HeadOtherSources,
			IncomeNature:  "Dividend",
			GrossIncomeFC: 50.0,
			TaxWithheldFC: 12.5,
			SourceRef:     "prior-ty",
		},
	}

	refunds := []ForeignTaxRefundEvent{
		{
			RefundDate:            time.Date(2026, time.August, 10, 0, 0, 0, 0, time.UTC),
			Country:               "United States of America (US)",
			CountryCode:           "US",
			Currency:              "USD",
			OriginalTaxYear:       "2024-25",
			Reason:                "Revision of foreign tax return",
			RefundAmountFC:        50.0,
			FTCPortionFC:          40.0,
			OriginalFTCClaimedINR: 3320.0,
			SourceRef:             "irs-refund",
		},
	}

	rep, err := CalculateForm44(income, refunds, store, Form44CalcConfig{
		TaxYear: "2026-27",
		Profile: Form44Profile{
			Name:               "Test User",
			PAN:                "ABCDE1234F",
			TotalIndianTax:     600000,
			TotalTaxableIncome: 3000000, // 20% effective rate
			HeadTaxRates: map[string]float64{
				HeadCapitalGainsLT: 13.0,
			},
		},
		EnforceDTAACap:   true,
		IncludeOutOfYear: false,
	})
	if err != nil {
		t.Fatalf("CalculateForm44 failed: %v", err)
	}

	if rep.AssessmentYear != "2027-28" {
		t.Fatalf("expected AY 2027-28, got %q", rep.AssessmentYear)
	}
	if len(rep.PartB) != 2 || len(rep.AuditTrail) != 2 || len(rep.PartC) != 1 {
		t.Fatalf("unexpected row counts: PartB=%d Audit=%d PartC=%d", len(rep.PartB), len(rep.AuditTrail), len(rep.PartC))
	}

	// Verify LTCG row (sorted before Other Sources alphabetically)
	ltcg := rep.PartB[0]
	if ltcg.HeadOfIncome != HeadCapitalGainsLT || ltcg.GrossIncomeINR != 87000 || ltcg.TaxPaidINR != 8700 || ltcg.IndianTaxPayableINR != 11310 || ltcg.FTCClaimedINR != 8700 {
		t.Fatalf("unexpected LTCG Part B row: %+v", ltcg)
	}
	// Verify Dividend row (DTAA capped + Indian tax lower than eligible tax)
	div := rep.PartB[1]
	if div.HeadOfIncome != HeadOtherSources || div.GrossIncomeINR != 8500 || div.TaxPaidINR != 2550 || div.EligibleForeignTaxINR != 2125 || div.IndianTaxPayableINR != 1700 || div.FTCClaimedINR != 1700 {
		t.Fatalf("unexpected Dividend Part B row: %+v", div)
	}
	// Verify Part C refund converted at Jul 31 TTBR (86.00)
	ref := rep.PartC[0]
	if ref.RefundAmountINR != 4300 || ref.FTCPortionINR != 3440 || ref.TTBRRate != 86.0 {
		t.Fatalf("unexpected Part C refund row: %+v", ref)
	}
	// Verify totals
	if math.Abs(rep.Totals.TotalFTCClaimedINR-10400) > 0.01 {
		t.Fatalf("expected TotalFTCClaimedINR 10400, got %.2f", rep.Totals.TotalFTCClaimedINR)
	}
	// Expect warnings for both DTAA over-withholding and skipped out-of-year row.
	if len(rep.Warnings) != 2 {
		t.Fatalf("expected 2 warnings, got %d: %v", len(rep.Warnings), rep.Warnings)
	}
}

func TestRunForm44EndToEndAndTemplateRoundTrip(t *testing.T) {
	dir := t.TempDir()
	tmplPath := filepath.Join(dir, "form44_input.xlsx")
	ratesPath := filepath.Join(dir, "SBI_REFERENCE_RATES_USD.csv")
	outXLSX := filepath.Join(dir, "form44_out.xlsx")
	outJSON := filepath.Join(dir, "form44_out.json")

	// 1. Generate starter XLSX template.
	if err := RunForm44([]string{"--init-template", tmplPath}); err != nil {
		t.Fatalf("RunForm44 --init-template failed: %v", err)
	}
	if !FileExists(tmplPath) {
		t.Fatalf("template file not created at %q", tmplPath)
	}

	// 2. Write matching SBI TTBR CSV for template sample dates (Jun, Aug, Sep 2026).
	ratesCSV := strings.Join([]string{
		"DATE,PDF FILE,TT BUY",
		"2026-05-29 10:30,https://example.com/2026-05-29.pdf,85.00",
		"2026-07-31 10:30,https://example.com/2026-07-31.pdf,86.00",
		"2026-08-31 10:30,https://example.com/2026-08-31.pdf,87.00",
	}, "\n")
	if err := os.WriteFile(ratesPath, []byte(ratesCSV), 0o644); err != nil {
		t.Fatal(err)
	}

	// 3. Run Form 44 prefill generation on the template workbook.
	if err := RunForm44([]string{
		"--tax-year", "2026-27",
		"--rates", ratesPath,
		"-o", outXLSX,
		"--json-out", outJSON,
		tmplPath,
	}); err != nil {
		t.Fatalf("RunForm44 failed: %v", err)
	}

	// 4. Inspect generated Excel workbook (sheets, formulas, numeric values).
	f, err := excelize.OpenFile(outXLSX)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sheets := f.GetSheetList()
	for _, want := range []string{form44SheetPartA, form44SheetPartB, form44SheetPartC, form44SheetAudit} {
		found := false
		for _, s := range sheets {
			if s == want {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("missing expected sheet %q in %v", want, sheets)
		}
	}

	formula, err := f.GetCellFormula(form44SheetPartB, "O2")
	if err != nil || formula != "MIN(L2,N2)" {
		t.Fatalf("expected Part B O2 formula MIN(L2,N2), got %q (err=%v)", formula, err)
	}
	sumFormula, err := f.GetCellFormula(form44SheetPartB, "O4")
	if err != nil || sumFormula != "SUM(O2:O3)" {
		t.Fatalf("expected Part B O4 formula SUM(O2:O3), got %q (err=%v)", sumFormula, err)
	}
	partCSumFormula, err := f.GetCellFormula(form44SheetPartC, "K3")
	if err != nil || partCSumFormula != "SUM(K2:K2)" {
		t.Fatalf("expected Part C K3 formula SUM(K2:K2), got %q (err=%v)", partCSumFormula, err)
	}

	// 5. Inspect generated JSON matches expected calculations.
	rawJSON, err := os.ReadFile(outJSON)
	if err != nil {
		t.Fatal(err)
	}
	var report Form44Report
	if err := json.Unmarshal(rawJSON, &report); err != nil {
		t.Fatalf("invalid Form 44 JSON: %v", err)
	}
	if report.SchemaVersion != "form44-prefill-v1" || report.TaxYear != "2026-27" || report.AssessmentYear != "2027-28" {
		t.Fatalf("unexpected JSON metadata: %+v", report)
	}
	if len(report.PartB) != 2 || len(report.PartC) != 1 || len(report.AuditTrail) != 2 {
		t.Fatalf("unexpected JSON counts: PartB=%d PartC=%d Audit=%d", len(report.PartB), len(report.PartC), len(report.AuditTrail))
	}
	if report.Totals.TotalPartCRefundINR != 8600 {
		t.Fatalf("expected TotalPartCRefundINR 8600, got %.2f", report.Totals.TotalPartCRefundINR)
	}
	// Sample dividend: $200 * 85 = ₹17,000, tax $50 * 85 = ₹4,250, Indian tax at 28.3333% (850k/3000k) = ₹4,816.67 -> FTC = ₹4,250.
	if math.Abs(report.Totals.TotalFTCClaimedINR-4250) > 0.01 {
		t.Fatalf("expected TotalFTCClaimedINR 4250, got %.2f", report.Totals.TotalFTCClaimedINR)
	}
}

func TestForm44_RepoFixtures_FidelityAndMorganStanley(t *testing.T) {
	fidRes, err := ParseForm44Input("../testdata/fidelity_history.csv", "auto", "USD")
	if err != nil {
		t.Fatalf("ParseForm44Input(fidelity_history.csv) failed: %v", err)
	}
	if len(fidRes.Warnings) != 0 {
		t.Fatalf("expected 0 warnings pairing Fidelity lag tax row, got %v", fidRes.Warnings)
	}
	if len(fidRes.Income) != 2 {
		t.Fatalf("expected 2 Fidelity dividend events, got %d: %+v", len(fidRes.Income), fidRes.Income)
	}
	if fidRes.Income[0].GrossIncomeFC != 37.50 || fidRes.Income[0].TaxWithheldFC != 9.38 {
		t.Fatalf("expected Fidelity 09/12 dividend 37.50 / 9.38 (paired from 09/13), got %+v", fidRes.Income[0])
	}
	if fidRes.Income[1].GrossIncomeFC != 41.50 || fidRes.Income[1].TaxWithheldFC != 10.38 {
		t.Fatalf("expected Fidelity 12/12 dividend 41.50 / 10.38, got %+v", fidRes.Income[1])
	}

	msRes, err := ParseForm44Input("../testdata/morgan_stanley_activity.csv", "auto", "USD")
	if err != nil {
		t.Fatalf("ParseForm44Input(morgan_stanley_activity.csv) failed: %v", err)
	}
	if len(msRes.Warnings) != 0 {
		t.Fatalf("expected 0 Morgan Stanley warnings, got %v", msRes.Warnings)
	}
	var msDivs, msVests []ForeignIncomeEvent
	for _, ev := range msRes.Income {
		if ev.IncomeNature == "Dividend" {
			msDivs = append(msDivs, ev)
		} else if ev.HeadOfIncome == HeadSalaries {
			msVests = append(msVests, ev)
		}
	}
	if len(msDivs) != 2 || msDivs[0].GrossIncomeFC != 25 || msDivs[0].TaxWithheldFC != 6.25 || msDivs[1].GrossIncomeFC != 30 || msDivs[1].TaxWithheldFC != 7.50 {
		t.Fatalf("unexpected Morgan Stanley dividends: %+v", msDivs)
	}
	if len(msVests) != 1 || msVests[0].GrossIncomeFC != 1897.20 {
		t.Fatalf("unexpected Morgan Stanley RSU vests: %+v", msVests)
	}

	relRes, err := ParseForm44Input("../testdata/morgan_stanley_releases.csv", "auto", "USD")
	if err != nil {
		t.Fatalf("ParseForm44Input(morgan_stanley_releases.csv) failed: %v", err)
	}
	if len(relRes.Income) != 2 || relRes.Income[0].HeadOfIncome != HeadSalaries || relRes.Income[0].GrossIncomeFC != 2212.85 || relRes.Income[1].GrossIncomeFC != 1256.85 {
		t.Fatalf("unexpected Morgan Stanley releases: %+v", relRes.Income)
	}

	// Calculate Form 44 for TY 2024-25 using repository sample SBI TTBR CSV.
	store := NewTTBRStore()
	if _, err := store.LoadCSV("../testdata/sbi_usd_sample.csv", "USD"); err != nil {
		t.Fatalf("LoadCSV sbi_usd_sample.csv failed: %v", err)
	}
	var all []ForeignIncomeEvent
	all = append(all, fidRes.Income...)
	all = append(all, msRes.Income...)
	all = append(all, relRes.Income...)
	deduped, _ := dedupeIncomeEvents(all)

	rep, err := CalculateForm44(deduped, nil, store, Form44CalcConfig{
		TaxYear: "2024-25",
		Profile: Form44Profile{
			IndianTaxRate: 30.0,
		},
		EnforceDTAACap: true,
	})
	if err != nil {
		t.Fatalf("CalculateForm44 failed: %v", err)
	}
	// 4 dividends total:
	//   2024-09-12: 37.50+25.00 = 62.50 (tax 9.38+6.25 = 15.63) @ Aug 30 TTBR 83.02
	//   2024-12-12: 41.50+30.00 = 71.50 (tax 10.38+7.50 = 17.88) @ Nov 29 TTBR 83.62
	wantDivTaxINR := math.Round(9.38*83.02*100)/100 + math.Round(6.25*83.02*100)/100 +
		math.Round(10.38*83.62*100)/100 + math.Round(7.50*83.62*100)/100
	if math.Abs(rep.Totals.TotalForeignTaxPaidINR-wantDivTaxINR) > 0.02 {
		t.Fatalf("TotalForeignTaxPaidINR = %.2f, want %.2f", rep.Totals.TotalForeignTaxPaidINR, wantDivTaxINR)
	}
	if math.Abs(rep.Totals.TotalFTCClaimedINR-wantDivTaxINR) > 0.02 {
		t.Fatalf("TotalFTCClaimedINR = %.2f, want %.2f", rep.Totals.TotalFTCClaimedINR, wantDivTaxINR)
	}
}

func TestForm44_IncometaxToolWorkbookAndEmbedSheets(t *testing.T) {
	dir := t.TempDir()
	wbPath := filepath.Join(dir, "itr_workbook.xlsx")

	f := excelize.NewFile()
	_ = f.SetSheetName(f.GetSheetName(0), "Transactions")
	_ = f.SetSheetRow("Transactions", "A1", &[]string{"Date", "Type", "Symbol", "Entity Name", "Country", "Quantity", "Price (USD)", "Gross Amount (USD)", "Fees (USD)", "Net Amount (USD)", "Notes"})
	_ = f.SetSheetRow("Transactions", "A2", &[]any{"2024-05-15", "RSU VEST", "AAPL", "Apple Inc.", "United States", 10, 189.72, 1897.20, 0, 1897.20, "Q2 vest"})
	_ = f.SetSheetRow("Transactions", "A3", &[]any{"2024-06-15", "BUY", "MSFT", "Microsoft", "United States", 5, 442.57, 2212.85, 1.5, 2214.35, "Cash buy"})

	_, _ = f.NewSheet("Dividends")
	_ = f.SetSheetRow("Dividends", "A1", &[]string{"Date", "Symbol", "Entity Name", "Country", "Gross Dividend (USD)", "Tax Withheld (USD)", "Net Dividend (USD)", "Notes"})
	// Blank tax cell -> auto 25% ($25.00).
	_ = f.SetSheetRow("Dividends", "A2", &[]any{"2024-09-12", "AAPL", "Apple Inc.", "United States", 100.00, "", "", "Auto 25%"})
	// Explicit tax cell -> preserved ($10.00).
	_ = f.SetSheetRow("Dividends", "A3", &[]any{"2024-12-12", "MSFT", "Microsoft", "United States", 80.00, 10.00, 70.00, "Explicit tax"})
	// Total row -> skipped.
	_ = f.SetSheetRow("Dividends", "A4", &[]any{"Total", "", "", "", 180.00, 35.00, 145.00, ""})

	_, _ = f.NewSheet("Salary")
	_ = f.SetSheetRow("Salary", "A1", &[]string{"Employer Name", "Gross Salary 17(1) (INR)"})
	_ = f.SetSheetRow("Salary", "A2", &[]any{"Acme India Pvt. Ltd.", 2400000})

	if err := f.SaveAs(wbPath); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()

	if err := RunForm44([]string{
		"--workbook", wbPath,
		"--tax-year", "2024-25",
		"--rates", "../testdata/sbi_usd_sample.csv",
		"--indian-tax-rate", "30",
		"--json-out", "none",
	}); err != nil {
		t.Fatalf("RunForm44 --workbook failed: %v", err)
	}

	out, err := excelize.OpenFile(wbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()

	wantSheets := []string{
		"Transactions", "Dividends", "Salary",
		form44EmbedPartA, form44EmbedPartB, form44EmbedPartC, form44EmbedAudit,
	}
	gotSheets := out.GetSheetList()
	for _, want := range wantSheets {
		found := false
		for _, s := range gotSheets {
			if s == want {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("missing sheet %q in %v", want, gotSheets)
		}
	}

	// Verify formulas on embedded Part B FTC sheet.
	formula, err := out.GetCellFormula(form44EmbedPartB, "O2")
	if err != nil || formula != "MIN(L2,N2)" {
		t.Fatalf("expected O2 formula MIN(L2,N2), got %q (err=%v)", formula, err)
	}
	sumFormula, err := out.GetCellFormula(form44EmbedPartB, "O4")
	if err != nil || sumFormula != "SUM(O2:O3)" {
		t.Fatalf("expected O4 formula SUM(O2:O3), got %q (err=%v)", sumFormula, err)
	}

	// Row 2 = Income from Other Sources (dividends: $100 @ 83.02 + $80 @ 83.62; tax: $25 @ 83.02 + $10 @ 83.62).
	// Row 3 = Salaries (RSU vest: $1897.20 @ 82.65).
	wantDivGrossINR := math.Round(100*83.02*100)/100 + math.Round(80*83.62*100)/100
	wantDivTaxINR := math.Round(25*83.02*100)/100 + math.Round(10*83.62*100)/100
	grossStr, _ := out.GetCellValue(form44EmbedPartB, "I2", excelize.Options{RawCellValue: true})
	taxStr, _ := out.GetCellValue(form44EmbedPartB, "K2", excelize.Options{RawCellValue: true})
	if !strings.Contains(grossStr, "14991.6") {
		t.Fatalf("unexpected dividend gross INR in I2: got %q, want %.2f", grossStr, wantDivGrossINR)
	}
	if !strings.Contains(taxStr, "2911.7") {
		t.Fatalf("unexpected dividend tax INR in K2: got %q, want %.2f", taxStr, wantDivTaxINR)
	}
}
