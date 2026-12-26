package cmd

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/anandf/incometax-tool/internal/sbirates"
)

type csvMultiFlag []string

func (m *csvMultiFlag) String() string { return strings.Join(*m, ",") }
func (m *csvMultiFlag) Set(v string) error {
	for _, p := range strings.Split(v, ",") {
		if t := strings.TrimSpace(p); t != "" {
			*m = append(*m, t)
		}
	}
	return nil
}

// parseInterleavedFlags parses flags positioned before or after positional arguments using stdlib flag.
func parseInterleavedFlags(fs *flag.FlagSet, args []string) ([]string, error) {
	type boolFlag interface {
		IsBoolFlag() bool
	}
	var flagArgs, posArgs []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			posArgs = append(posArgs, args[i+1:]...)
			break
		}
		if strings.HasPrefix(a, "-") && a != "-" {
			name := strings.TrimLeft(a, "-")
			if eq := strings.IndexByte(name, '='); eq >= 0 {
				flagArgs = append(flagArgs, a)
				continue
			}
			fl := fs.Lookup(name)
			if fl != nil {
				if bf, ok := fl.Value.(boolFlag); ok && bf.IsBoolFlag() {
					flagArgs = append(flagArgs, a)
					continue
				}
				flagArgs = append(flagArgs, a)
				if i+1 < len(args) {
					i++
					flagArgs = append(flagArgs, args[i])
				}
				continue
			}
			flagArgs = append(flagArgs, a)
			continue
		}
		posArgs = append(posArgs, a)
	}
	if err := fs.Parse(flagArgs); err != nil {
		return nil, err
	}
	return posArgs, nil
}

func loadProfileJSON(path string) (Form44Profile, error) {
	var prof Form44Profile
	data, err := os.ReadFile(path)
	if err != nil {
		return prof, fmt.Errorf("read profile JSON '%s': %w", path, err)
	}
	if err := json.Unmarshal(data, &prof); err != nil {
		return prof, fmt.Errorf("parse profile JSON '%s': %w", path, err)
	}
	return prof, nil
}

func RunForm44(args []string) error {
	fs := flag.NewFlagSet("form44", flag.ContinueOnError)

	defaultTY := sbirates.CurrentFY(time.Now()).Short()
	taxYear := fs.String("tax-year", defaultTY, "Indian Tax Year in YYYY-YY format (e.g. 2026-27 for AY 2027-28)")
	format := fs.String("format", "auto", "Input format: auto, generic, etrade, fidelity, schwab, morganstanley, 1042s")
	ratesFile := fs.String("rates", "", "Path to local SBI TTBR CSV file (sbi-fx-ratekeeper or simple date[,currency],tt_buy format)")
	fetchRates := fs.Bool("fetch-rates", false, "Fetch/update historical SBI TTBR rates CSV before running (or fetch-only if no input files given)")
	ratesURL := fs.String("rates-url", defaultSBITTBRURLTemplate, "URL template for --fetch-rates (%s is replaced with uppercase currency)")
	currency := fs.String("currency", "USD", "Default foreign currency code (e.g. USD, EUR, GBP)")
	refundsFile := fs.String("refunds", "", "Optional CSV/XLSX path for Part C foreign tax refund disclosures (Rule 76(14))")
	profileFile := fs.String("profile", "", "Optional JSON file with Part A taxpayer profile and Indian tax rates")

	var inputFlag csvMultiFlag
	fs.Var(&inputFlag, "i", "Input file(s) — comma-separated or repeatable (merged with positional args)")
	workbookPath := fs.String("workbook", "", "Existing .xlsx ITR workbook to embed Form 44 sheets into (and read foreign income from if no other inputs are given)")
	appendMode := fs.Bool("append", false, "Append/update Form 44 sheets inside existing -o .xlsx workbook instead of overwriting")

	pan := fs.String("pan", "", "Taxpayer PAN for Part A")
	name := fs.String("name", "", "Taxpayer name for Part A")
	resStatus := fs.String("residential-status", "Resident", "Residential status for Part A")
	email := fs.String("email", "", "Email for Part A")
	mobile := fs.String("mobile", "", "Mobile number for Part A")

	indianTaxRate := fs.Float64("indian-tax-rate", 0, "Effective Indian tax rate (%) for slab-taxed foreign income")
	totalIndianTax := fs.Float64("total-indian-tax", 0, "Total Indian tax payable incl. surcharge & cess (used to derive effective rate)")
	totalTaxableIncome := fs.Float64("total-taxable-income", 0, "Total taxable income in INR (used with --total-indian-tax to derive effective rate)")
	ltcgRate := fs.Float64("ltcg-rate", 0, "Override Indian tax rate (%) for Long-Term Capital Gains")
	stcgRate := fs.Float64("stcg-rate", 0, "Override Indian tax rate (%) for Short-Term Capital Gains")

	dtaaCap := fs.Bool("dtaa-cap", true, "Cap eligible FTC at the applicable DTAA treaty rate and warn on excess withholding")
	includeOutOfYear := fs.Bool("include-out-of-year", false, "Include events outside --tax-year instead of skipping with warnings")

	var outputFile string
	fs.StringVar(&outputFile, "output", "", "Output .xlsx path (defaults to form44_prefill_<tax-year>.xlsx)")
	fs.StringVar(&outputFile, "o", "", "Output .xlsx path (shorthand for --output)")
	jsonOut := fs.String("json-out", "", "Output .json path (defaults to <output-stem>.json; pass 'none' to disable)")
	initTemplate := fs.String("init-template", "", "Create a starter .xlsx or .csv template at the given path and exit")

	fs.Usage = func() {
		fmt.Printf("Usage: %s form44 [options] [input-file ...]\n\n", os.Args[0])
		fmt.Println("Generates a Form 44 (Rule 76, Income-tax Rules, 2026) prefill Excel & JSON package for Foreign Tax Credit (Part B) and Foreign Tax Refunds (Part C).")
		fmt.Println("\nOptions:")
		fs.PrintDefaults()
	}

	posArgs, err := parseInterleavedFlags(fs, args)
	if err != nil {
		return err
	}
	changed := make(map[string]bool)
	fs.Visit(func(fl *flag.Flag) {
		changed[fl.Name] = true
	})

	// 1. Starter template generation mode
	if *initTemplate != "" {
		if err := WriteForm44Template(*initTemplate); err != nil {
			return fmt.Errorf("create Form 44 template '%s': %w", *initTemplate, err)
		}
		fmt.Printf("Created Form 44 starter template at '%s'.\n", *initTemplate)
		return nil
	}

	var inputFiles []string
	inputFiles = append(inputFiles, inputFlag...)
	inputFiles = append(inputFiles, posArgs...)
	wbPath := strings.TrimSpace(*workbookPath)
	if wbPath != "" {
		if !FileExists(wbPath) {
			return fmt.Errorf("workbook file '%s' does not exist", wbPath)
		}
		if len(inputFiles) == 0 && strings.TrimSpace(*refundsFile) == "" {
			inputFiles = append(inputFiles, wbPath)
		}
	}

	defCCY := strings.ToUpper(strings.TrimSpace(*currency))
	if defCCY == "" {
		defCCY = "USD"
	}

	// 2. Optional SBI TTBR fetch mode
	ratesPath := strings.TrimSpace(*ratesFile)
	if *fetchRates {
		if ratesPath == "" {
			ratesPath = fmt.Sprintf("sbi_ttbr_%s.csv", strings.ToLower(defCCY))
		}
		n, err := FetchSBIHistoricalRates(*ratesURL, defCCY, ratesPath, nil)
		if err != nil {
			return err
		}
		fmt.Printf("Fetched and saved %d SBI TTBR rate entries for %s to '%s'.\n", n, defCCY, ratesPath)
		if len(inputFiles) == 0 && strings.TrimSpace(*refundsFile) == "" {
			return nil
		}
	}

	if len(inputFiles) == 0 && strings.TrimSpace(*refundsFile) == "" {
		fs.Usage()
		return fmt.Errorf("provide at least one input file (or use --workbook / --init-template / --fetch-rates)")
	}

	// Validate tax year early.
	if _, _, _, err := ParseTaxYearBounds(*taxYear); err != nil {
		return err
	}

	// Validate input file existence.
	for _, p := range inputFiles {
		if !FileExists(p) {
			return fmt.Errorf("input file '%s' does not exist", p)
		}
	}
	if *refundsFile != "" && !FileExists(*refundsFile) {
		return fmt.Errorf("refunds file '%s' does not exist", *refundsFile)
	}

	// 3. Load profile (JSON -> XLSX Profile sheet -> explicit CLI flags override)
	var profile Form44Profile
	if *profileFile != "" {
		if !FileExists(*profileFile) {
			return fmt.Errorf("profile file '%s' does not exist", *profileFile)
		}
		p, err := loadProfileJSON(*profileFile)
		if err != nil {
			return err
		}
		profile = p
	} else {
		for _, p := range inputFiles {
			if xlsxProf, found, err := LoadProfileFromXLSX(p); err == nil && found {
				profile = xlsxProf
				break
			}
		}
	}
	if profile.HeadTaxRates == nil {
		profile.HeadTaxRates = make(map[string]float64)
	}
	if changed["name"] {
		profile.Name = *name
	}
	if changed["pan"] {
		profile.PAN = strings.ToUpper(*pan)
	}
	if changed["residential-status"] || profile.ResidentialStatus == "" {
		profile.ResidentialStatus = *resStatus
	}
	if changed["email"] {
		profile.Email = *email
	}
	if changed["mobile"] {
		profile.Mobile = *mobile
	}
	if changed["indian-tax-rate"] {
		profile.IndianTaxRate = *indianTaxRate
	}
	if changed["total-indian-tax"] {
		profile.TotalIndianTax = *totalIndianTax
	}
	if changed["total-taxable-income"] {
		profile.TotalTaxableIncome = *totalTaxableIncome
	}
	if changed["ltcg-rate"] && *ltcgRate > 0 {
		profile.HeadTaxRates[HeadCapitalGainsLT] = *ltcgRate
	}
	if changed["stcg-rate"] && *stcgRate > 0 {
		profile.HeadTaxRates[HeadCapitalGainsST] = *stcgRate
	}

	// 4. Parse all input files (Part B + any embedded Part C) and optional --refunds
	var allIncome []ForeignIncomeEvent
	var allRefunds []ForeignTaxRefundEvent
	var parseWarnings []string

	for _, p := range inputFiles {
		res, err := ParseForm44Input(p, *format, defCCY)
		if err != nil {
			return fmt.Errorf("parse '%s': %w", p, err)
		}
		allIncome = append(allIncome, res.Income...)
		allRefunds = append(allRefunds, res.Refunds...)
		parseWarnings = append(parseWarnings, res.Warnings...)
	}
	if *refundsFile != "" {
		refs, warns, err := ParseForm44Refunds(*refundsFile, defCCY)
		if err != nil {
			return fmt.Errorf("parse refunds '%s': %w", *refundsFile, err)
		}
		allRefunds = append(allRefunds, refs...)
		parseWarnings = append(parseWarnings, warns...)
	}

	dedupedIncome, dupSkipped := dedupeIncomeEvents(allIncome)
	if dupSkipped > 0 {
		parseWarnings = append(parseWarnings, fmt.Sprintf("Skipped %d duplicate income event(s) across input files", dupSkipped))
	}

	// 5. Load SBI TTBR rates (required unless all events are in INR)
	needsFX := false
	for _, ev := range dedupedIncome {
		if strings.ToUpper(ev.Currency) != "INR" {
			needsFX = true
			break
		}
	}
	if !needsFX {
		for _, r := range allRefunds {
			if strings.ToUpper(r.Currency) != "INR" {
				needsFX = true
				break
			}
		}
	}

	rateStore := NewTTBRStore()
	if ratesPath == "" && needsFX {
		if dir, err := sbirates.DefaultCacheDir(); err == nil {
			cand := filepath.Join(dir, fmt.Sprintf("SBI_REFERENCE_RATES_%s.csv", defCCY))
			if FileExists(cand) {
				ratesPath = cand
			}
		}
	}
	if ratesPath != "" {
		if !FileExists(ratesPath) {
			return fmt.Errorf("SBI TTBR rates file '%s' does not exist (use --fetch-rates to download)", ratesPath)
		}
		loaded, err := rateStore.LoadCSV(ratesPath, defCCY)
		if err != nil {
			return err
		}
		fmt.Printf("Loaded %d SBI TTBR entries from '%s'.\n", loaded, ratesPath)
	} else if needsFX {
		return fmt.Errorf("--rates is required for foreign-currency events (or pass --fetch-rates to download SBI TTBR rates)")
	}

	// 6. Compute Form 44 report
	report, err := CalculateForm44(dedupedIncome, allRefunds, rateStore, Form44CalcConfig{
		TaxYear:          *taxYear,
		Profile:          profile,
		EnforceDTAACap:   *dtaaCap,
		IncludeOutOfYear: *includeOutOfYear,
	})
	if err != nil {
		return err
	}
	report.Warnings = append(parseWarnings, report.Warnings...)

	// 7. Determine output paths & write Excel + JSON
	outXLSX := strings.TrimSpace(outputFile)
	switch {
	case wbPath != "" && outXLSX == "":
		outXLSX = wbPath
		if err := AppendForm44SheetsToWorkbook(wbPath, report); err != nil {
			return fmt.Errorf("update workbook '%s' with Form 44 sheets: %w", wbPath, err)
		}
	case wbPath != "":
		if err := WriteForm44IntoWorkbook(wbPath, outXLSX, report); err != nil {
			return fmt.Errorf("write workbook '%s' with Form 44 sheets: %w", outXLSX, err)
		}
	case *appendMode && outXLSX != "" && FileExists(outXLSX):
		if err := AppendForm44SheetsToWorkbook(outXLSX, report); err != nil {
			return fmt.Errorf("append Form 44 sheets to '%s': %w", outXLSX, err)
		}
	default:
		if outXLSX == "" {
			outXLSX = fmt.Sprintf("form44_prefill_%s.xlsx", *taxYear)
		}
		if err := WriteForm44Workbook(report, outXLSX); err != nil {
			return fmt.Errorf("write Excel output '%s': %w", outXLSX, err)
		}
	}

	outJSON := strings.TrimSpace(*jsonOut)
	wroteJSON := false
	if !strings.EqualFold(outJSON, "none") {
		if outJSON == "" {
			ext := filepath.Ext(outXLSX)
			outJSON = strings.TrimSuffix(outXLSX, ext) + ".json"
		}
		if err := WriteForm44JSON(report, outJSON); err != nil {
			return fmt.Errorf("write JSON output '%s': %w", outJSON, err)
		}
		wroteJSON = true
	}

	fmt.Printf("Form 44 prefill generated for TY %s (AY %s)!\n", report.TaxYear, report.AssessmentYear)
	fmt.Printf("  Part B Groups: %d (%d events) | Foreign Income: ₹%.2f | Foreign Tax Paid: ₹%.2f | FTC Claimed: ₹%.2f\n",
		len(report.PartB), len(report.AuditTrail),
		report.Totals.TotalForeignIncomeINR,
		report.Totals.TotalForeignTaxPaidINR,
		report.Totals.TotalFTCClaimedINR)
	fmt.Printf("  Part C Refunds: %d | Refund Total: ₹%.2f | FTC Portion: ₹%.2f | Warnings: %d\n",
		len(report.PartC), report.Totals.TotalPartCRefundINR, report.Totals.TotalPartCFTCPortionINR, len(report.Warnings))
	if wroteJSON {
		fmt.Printf("  Saved: '%s' and '%s'.\n", outXLSX, outJSON)
	} else {
		fmt.Printf("  Saved: '%s'.\n", outXLSX)
	}
	return nil
}
