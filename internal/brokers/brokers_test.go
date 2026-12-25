package brokers

import (
	"math"
	"path/filepath"
	"testing"

	"github.com/xuri/excelize/v2"
)

func almostEqual(a, b float64) bool {
	return math.Abs(a-b) < 0.011
}

func TestRegistryAndAliases(t *testing.T) {
	list := List()
	if len(list) < 2 {
		t.Fatalf("expected at least 2 registered brokers, got %d", len(list))
	}

	cases := map[string]string{
		"morgan-stanley": "morgan-stanley",
		"ms":             "morgan-stanley",
		"shareworks":     "morgan-stanley",
		"stockplan":      "morgan-stanley",
		"fidelity":       "fidelity",
		"fid":            "fidelity",
		"netbenefits":    "fidelity",
	}
	for input, want := range cases {
		b, err := Get(input)
		if err != nil {
			t.Errorf("Get(%q) failed: %v", input, err)
			continue
		}
		if b.Name() != want {
			t.Errorf("Get(%q) = %q, want %q", input, b.Name(), want)
		}
	}

	if _, err := Get("nonexistent"); err == nil {
		t.Fatal("expected error for unknown broker")
	}
}

func TestDetect_MorganStanleyAndFidelity(t *testing.T) {
	msTables, err := LoadTables(filepath.Join("..", "..", "testdata", "morgan_stanley_activity.csv"))
	if err != nil {
		t.Fatalf("load MS activity: %v", err)
	}
	b, err := Detect(msTables)
	if err != nil || b.Name() != "morgan-stanley" {
		t.Fatalf("Detect MS activity = %v, err=%v", b, err)
	}

	msRelTables, err := LoadTables(filepath.Join("..", "..", "testdata", "morgan_stanley_releases.csv"))
	if err != nil {
		t.Fatalf("load MS releases: %v", err)
	}
	b, err = Detect(msRelTables)
	if err != nil || b.Name() != "morgan-stanley" {
		t.Fatalf("Detect MS releases = %v, err=%v", b, err)
	}

	fidTables, err := LoadTables(filepath.Join("..", "..", "testdata", "fidelity_history.csv"))
	if err != nil {
		t.Fatalf("load Fidelity history: %v", err)
	}
	b, err = Detect(fidTables)
	if err != nil || b.Name() != "fidelity" {
		t.Fatalf("Detect Fidelity history = %v, err=%v", b, err)
	}
}

func TestParse_MorganStanleyActivityAndReleases(t *testing.T) {
	res, err := ImportFiles([]string{filepath.Join("..", "..", "testdata", "morgan_stanley_activity.csv")}, "auto")
	if err != nil {
		t.Fatalf("ImportFiles MS activity failed: %v", err)
	}
	if res.Broker != "morgan-stanley" {
		t.Fatalf("broker = %q, want morgan-stanley", res.Broker)
	}
	if len(res.Transactions) != 2 {
		t.Fatalf("expected 2 transactions (RSU VEST + SELL), got %d: %+v", len(res.Transactions), res.Transactions)
	}
	if res.Transactions[0].Type != "RSU VEST" || !almostEqual(res.Transactions[0].GrossAmountUSD, 1897.20) {
		t.Errorf("unexpected tx[0]: %+v", res.Transactions[0])
	}
	if res.Transactions[1].Type != "SELL" || !almostEqual(res.Transactions[1].Quantity, 4) || !almostEqual(res.Transactions[1].NetAmountUSD, 897.75) {
		t.Errorf("unexpected tx[1]: %+v", res.Transactions[1])
	}
	if res.SkippedRows != 1 {
		t.Errorf("expected 1 skipped row (Wire Transfer), got %d", res.SkippedRows)
	}
	if len(res.Dividends) != 2 {
		t.Fatalf("expected 2 dividends, got %d: %+v", len(res.Dividends), res.Dividends)
	}
	// First dividend has inline tax withheld ($6.25).
	if !almostEqual(res.Dividends[0].TaxWithheldUSD, 6.25) || !almostEqual(res.Dividends[0].NetDividendUSD, 18.75) {
		t.Errorf("unexpected div[0]: %+v", res.Dividends[0])
	}
	// Second dividend must have paired the separate Withholding Tax row ($7.50).
	if !almostEqual(res.Dividends[1].GrossDividendUSD, 30.00) || !almostEqual(res.Dividends[1].TaxWithheldUSD, 7.50) || !almostEqual(res.Dividends[1].NetDividendUSD, 22.50) {
		t.Errorf("unexpected div[1] (tax pairing): %+v", res.Dividends[1])
	}
	if len(res.Warnings) != 0 {
		t.Errorf("unexpected warnings: %v", res.Warnings)
	}

	// Dedicated Releases report.
	rel, err := ImportFiles([]string{filepath.Join("..", "..", "testdata", "morgan_stanley_releases.csv")}, "ms")
	if err != nil {
		t.Fatalf("ImportFiles MS releases failed: %v", err)
	}
	if len(rel.Transactions) != 2 {
		t.Fatalf("expected 2 release transactions, got %d", len(rel.Transactions))
	}
	if !almostEqual(rel.Transactions[0].Quantity, 5) || !almostEqual(rel.Transactions[0].GrossAmountUSD, 2212.85) {
		t.Errorf("unexpected release[0]: %+v", rel.Transactions[0])
	}
}

func TestParse_MorganStanleyXLSX(t *testing.T) {
	tmp := t.TempDir()
	xlsxPath := filepath.Join(tmp, "ms_releases.xlsx")

	f := excelize.NewFile()
	sheet := "Releases"
	_ = f.SetSheetName("Sheet1", sheet)
	_ = f.SetCellValue(sheet, "A1", "Shareworks Releases Report")
	headers := []string{"Vest Date", "Plan", "Symbol", "Company", "Net Shares", "FMV", "Gross Value"}
	for i, h := range headers {
		c, _ := excelize.CoordinatesToCellName(i+1, 3)
		_ = f.SetCellValue(sheet, c, h)
	}
	vals := []any{"2024-06-14", "RSU-2023", "MSFT", "Microsoft Corporation", 5, 442.57, 2212.85}
	for i, v := range vals {
		c, _ := excelize.CoordinatesToCellName(i+1, 4)
		_ = f.SetCellValue(sheet, c, v)
	}
	if err := f.SaveAs(xlsxPath); err != nil {
		t.Fatalf("save xlsx: %v", err)
	}
	_ = f.Close()

	res, err := ImportFiles([]string{xlsxPath}, "auto")
	if err != nil {
		t.Fatalf("ImportFiles XLSX failed: %v", err)
	}
	if res.Broker != "morgan-stanley" || len(res.Transactions) != 1 {
		t.Fatalf("unexpected XLSX import result: %+v", res)
	}
	if !almostEqual(res.Transactions[0].GrossAmountUSD, 2212.85) {
		t.Errorf("unexpected gross: %v", res.Transactions[0].GrossAmountUSD)
	}
}

func TestParse_FidelityHistoryAndMultiFileMerge(t *testing.T) {
	res, err := ImportFiles([]string{filepath.Join("..", "..", "testdata", "fidelity_history.csv")}, "auto")
	if err != nil {
		t.Fatalf("ImportFiles Fidelity failed: %v", err)
	}
	if res.Broker != "fidelity" {
		t.Fatalf("broker = %q, want fidelity", res.Broker)
	}
	if len(res.Transactions) != 2 {
		t.Fatalf("expected 2 transactions (BUY + SELL), got %d: %+v", len(res.Transactions), res.Transactions)
	}
	// BUY: 2 * 442.57 = 885.14
	if res.Transactions[0].Type != "BUY" || !almostEqual(res.Transactions[0].GrossAmountUSD, 885.14) {
		t.Errorf("unexpected Fidelity tx[0]: %+v", res.Transactions[0])
	}
	// SELL: negative qty -> +1, commission 0.50 + fees 0.02 = 0.52, net = 418.43
	if res.Transactions[1].Type != "SELL" || !almostEqual(res.Transactions[1].Quantity, 1) || !almostEqual(res.Transactions[1].FeesUSD, 0.52) || !almostEqual(res.Transactions[1].NetAmountUSD, 418.43) {
		t.Errorf("unexpected Fidelity tx[1]: %+v", res.Transactions[1])
	}
	if len(res.Dividends) != 2 {
		t.Fatalf("expected 2 dividends, got %d: %+v", len(res.Dividends), res.Dividends)
	}
	// First dividend (09/12) pairs with FOREIGN TAX PAID on 09/13 (+1 day).
	if !almostEqual(res.Dividends[0].GrossDividendUSD, 37.50) || !almostEqual(res.Dividends[0].TaxWithheldUSD, 9.38) || !almostEqual(res.Dividends[0].NetDividendUSD, 28.12) {
		t.Errorf("unexpected Fidelity div[0]: %+v", res.Dividends[0])
	}
	// Second dividend (12/12) pairs with NON-RESIDENT TAX on 12/12.
	if !almostEqual(res.Dividends[1].GrossDividendUSD, 41.50) || !almostEqual(res.Dividends[1].TaxWithheldUSD, 10.38) || !almostEqual(res.Dividends[1].NetDividendUSD, 31.12) {
		t.Errorf("unexpected Fidelity div[1]: %+v", res.Dividends[1])
	}
	// Skipped: SPAXX sweep (1) + EFT (1) + footer disclaimers (2) = 4.
	if res.SkippedRows != 4 {
		t.Errorf("expected 4 skipped rows, got %d", res.SkippedRows)
	}
	if len(res.Warnings) != 0 {
		t.Errorf("unexpected warnings: %v", res.Warnings)
	}

	// Multi-file merge (Morgan Stanley releases + Fidelity history) sorted chronologically.
	merged, err := ImportFiles([]string{
		filepath.Join("..", "..", "testdata", "morgan_stanley_releases.csv"),
		filepath.Join("..", "..", "testdata", "fidelity_history.csv"),
	}, "auto")
	if err != nil {
		t.Fatalf("multi-file merge failed: %v", err)
	}
	if len(merged.Transactions) != 4 {
		t.Fatalf("expected 4 merged transactions, got %d", len(merged.Transactions))
	}
	for i := 1; i < len(merged.Transactions); i++ {
		if merged.Transactions[i].Date.Before(merged.Transactions[i-1].Date) {
			t.Errorf("merged transactions not sorted chronologically at index %d", i)
		}
	}
	if len(merged.Dividends) != 2 {
		t.Fatalf("expected 2 merged dividends, got %d", len(merged.Dividends))
	}
}
