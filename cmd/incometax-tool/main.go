package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/anandf/incometax-tool/cmd"
	"github.com/anandf/incometax-tool/internal/brokers"
	"github.com/anandf/incometax-tool/internal/config"
	"github.com/anandf/incometax-tool/internal/itrform"
	"github.com/anandf/incometax-tool/internal/itrjson"
	"github.com/anandf/incometax-tool/internal/model"
	"github.com/anandf/incometax-tool/internal/processor"
	"github.com/anandf/incometax-tool/internal/sbirates"
	"github.com/anandf/incometax-tool/internal/sections"
	"github.com/anandf/incometax-tool/internal/taxdocs"
	"github.com/anandf/incometax-tool/internal/template"
)

type multiFlag []string

func (m *multiFlag) String() string { return strings.Join(*m, ",") }
func (m *multiFlag) Set(v string) error {
	for _, p := range strings.Split(v, ",") {
		if t := strings.TrimSpace(p); t != "" {
			*m = append(*m, t)
		}
	}
	return nil
}

func main() {
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(2)
	}

	sub := os.Args[1]
	args := os.Args[2:]

	var err error
	switch sub {
	case "template":
		err = runTemplate(args)
	case "wizard":
		err = runWizard(args)
	case "detect-form":
		err = runDetectForm(args)
	case "import":
		err = runImport(args)
	case "convert":
		err = runConvert(args)
	case "export":
		err = runExport(args)
	case "verify":
		err = runVerify(args)
	case "brokers":
		err = runBrokers()
	case "sections":
		err = runSections()
	case "download-rates":
		err = runDownloadRates(args)
	case "fetch-rates":
		err = runFetchRates(args)
	case "lookup":
		err = runLookup(args)
	case "form44":
		_, err = cmd.Dispatch(sub, args)
	case "-h", "--help", "help":
		printUsage()
		return
	default:
		var handled bool
		handled, err = cmd.Dispatch(sub, args)
		if !handled {
			fmt.Fprintf(os.Stderr, "Unknown command: %s\n\n", sub)
			printUsage()
			os.Exit(2)
		}
	}

	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func printUsage() {
	fmt.Println(`incometax-tool — Unified Indian Income Tax Excel tool (Foreign USD->INR via SBI TT rates + INR Salary, Form 26AS & Indian Capital Gains).

Usage:
  incometax-tool <command> [flags]

Commands:
  template      Generate a starter Excel workbook (default ITR-2; supports --form ITR-1..ITR-4 and --interactive)
  wizard        Interactive questionnaire to determine ITR-1..ITR-4 (optionally generate a tailored template)
  detect-form   Infer the appropriate ITR form (ITR-1..ITR-4) from JSON, Form 26AS, CSV, or Excel files
  import        Import ITR Pre-fill/AIS JSON, TRACES 26AS text, Form 16/12BA/12B/26AS PDF, Indian Equity/MF XLSX, or Foreign broker CSV/XLSX
  convert       Convert USD->INR via SBI TT rates and compute all Excel sections, summaries, and ITR Overview
  export        Export an ITR-1..ITR-4 JSON for portal upload from a converted (or INR-only) Excel workbook (offline, no FX lookup)
  verify        Offline verification of an ITR-1..ITR-4 JSON (AY rules, workbook reconciliation, optional CBDT schema)
  brokers       List supported foreign broker export adapters
  sections        List registered ITR workbook sections and currency mode
  download-rates  Download SBI TT Buying rates for the current (or specified) Financial Year to a CSV file
  fetch-rates     Download/refresh the cached historical SBI USD TT Buying rates CSV
  lookup          Look up the SBI TT Buying rate for a single date
  form44          Generate Form 44 (Rule 76 Foreign Tax Credit) Excel sheets & JSON from broker CSVs, 1042-S, or ITR workbooks

Run "incometax-tool <command> -h" for command-specific flags.`)
}

func runTemplate(args []string) error {
	fs := flag.NewFlagSet("template", flag.ExitOnError)
	out := fs.String("o", "input_template.xlsx", "Output Excel template path")
	formRaw := fs.String("form", "ITR-2", "ITR form template to generate: ITR-1, ITR-2, ITR-3, ITR-4")
	interactive := fs.Bool("interactive", false, "Run interactive questionnaire to select the ITR form")
	if err := fs.Parse(args); err != nil {
		return err
	}
	form := itrform.ITR2
	if *interactive {
		_, rec, err := itrform.RunWizard(os.Stdin, os.Stdout)
		if err != nil {
			return err
		}
		form = rec.Form
	} else {
		parsed, err := itrform.ParseForm(*formRaw)
		if err != nil {
			return err
		}
		if parsed != itrform.Auto {
			form = parsed
		}
	}
	if err := template.GenerateForForm(*out, form); err != nil {
		return err
	}
	fmt.Printf("Created %s template workbook: %s\n", form.Title(), *out)
	return nil
}

func runWizard(args []string) error {
	fs := flag.NewFlagSet("wizard", flag.ExitOnError)
	out := fs.String("o", "", "Optional path to generate a tailored Excel template for the recommended form")
	if err := fs.Parse(args); err != nil {
		return err
	}
	_, rec, err := itrform.RunWizard(os.Stdin, os.Stdout)
	if err != nil {
		return err
	}
	if strings.TrimSpace(*out) != "" {
		if err := template.GenerateForForm(*out, rec.Form); err != nil {
			return err
		}
		fmt.Printf("\nCreated %s template workbook: %s\n", rec.Form.Title(), *out)
	}
	return nil
}

func runDetectForm(args []string) error {
	fs := flag.NewFlagSet("detect-form", flag.ExitOnError)
	var inputs multiFlag
	fs.Var(&inputs, "i", "Input file(s): Pre-fill JSON, AIS JSON, Form 26AS PDF/text, broker CSV, or Excel workbook (required)")
	pdfPassword := fs.String("pdf-password", "", "Password for encrypted PDF files")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if len(inputs) == 0 {
		fs.Usage()
		return fmt.Errorf("-i <file1[,file2,...]> is required")
	}
	rec, err := itrform.InferFromFiles(inputs, *pdfPassword)
	if err != nil {
		return err
	}
	fmt.Printf("Inferred Form: %s\n", rec.Form.Title())
	for _, reason := range rec.Reasons {
		fmt.Printf("  - %s\n", reason)
	}
	return nil
}

func runBrokers() error {
	list := brokers.List()
	fmt.Printf("%-16s %-28s %s\n", "BROKER", "ALIASES", "DESCRIPTION")
	fmt.Printf("%-16s %-28s %s\n", "------", "-------", "-----------")
	for _, b := range list {
		fmt.Printf("%-16s %-28s %s\n", b.Name(), strings.Join(b.Aliases(), ", "), b.DisplayName())
	}
	return nil
}

func runSections() error {
	cfg := config.DefaultConfig()
	list := sections.All()
	fmt.Printf("%-24s %-6s %-32s %-18s %s\n", "SECTION ID", "ORDER", "SHEET", "CURRENCY", "NAME")
	fmt.Printf("%-24s %-6s %-32s %-18s %s\n", "----------", "-----", "-----", "--------", "----")
	for _, s := range list {
		curr := "INR"
		if s.RequiresFX() {
			curr = "USD->INR (SBI TT)"
		} else if s.ID() == "foreign-transactions" {
			curr = "USD (no FX)"
		}
		fmt.Printf("%-24s %-6d %-32s %-18s %s\n", s.ID(), s.Order(), s.InputSheet(cfg), curr, s.Name())
	}
	return nil
}

func runImport(args []string) error {
	fs := flag.NewFlagSet("import", flag.ExitOnError)
	var inputs multiFlag
	fs.Var(&inputs, "i", "Input file(s): JSON (ITR pre-fill/AIS), PDF/TXT (Form 16/12BA/12B/26AS/TRACES text), CSV/XLSX (brokers or Indian Equity/MF) (required)")
	outPath := fs.String("o", "imported_input.xlsx", "Output Excel workbook path")
	docType := fs.String("type", "auto", "Document type: auto, broker, itr-prefill, ais, 26as-text, 26as, form16, form12ba, form12b, indian-cg")
	brokerName := fs.String("broker", "auto", "Foreign broker format when importing broker exports: auto, morgan-stanley, fidelity")
	pdfPassword := fs.String("pdf-password", "", "Password for encrypted Form 16 / Form 12BA / Form 26AS PDFs")
	appendExisting := fs.Bool("append", false, "Append imported rows to an existing output workbook instead of overwriting")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if len(inputs) == 0 {
		fs.Usage()
		return fmt.Errorf("-i <file1[,file2,...]> is required")
	}

	merged := &model.ImportResult{}
	var usedSources []string
	mode := strings.ToLower(strings.TrimSpace(*docType))
	if mode == "" {
		mode = "auto"
	}

	for _, path := range inputs {
		ext := strings.ToLower(filepath.Ext(path))
		var part *model.ImportResult
		var err error

		switch {
		case mode == "broker" || (mode == "auto" && ext == ".csv"):
			part, err = brokers.ImportFiles([]string{path}, *brokerName)
			if err == nil && part.Broker != "" {
				usedSources = append(usedSources, part.Broker)
			}
		case mode == "form16" || mode == "form12ba" || mode == "form12b" || mode == "26as" || mode == "26as-text" || mode == "traces-text" ||
			mode == "itr-prefill" || mode == "prefill" || mode == "itr-json" || mode == "ais" || mode == "tis" || mode == "ais-json" || mode == "indian-cg":
			part, err = taxdocs.ImportFile(path, mode, *pdfPassword)
			if err == nil {
				usedSources = append(usedSources, mode)
			}
		case mode == "auto" && ext == ".json":
			part, err = taxdocs.ImportFile(path, "auto", "")
			if err == nil {
				usedSources = append(usedSources, "json-taxdoc")
			}
		case mode == "auto" && (ext == ".pdf" || ext == ".txt"):
			part, err = taxdocs.ImportFile(path, "auto", *pdfPassword)
			if err == nil {
				usedSources = append(usedSources, "text/pdf-taxdoc")
			}
		case mode == "auto" && (ext == ".xlsx" || ext == ".xlsm"):
			if taxdocs.DetectIndianInvestmentsXLSX(path) {
				part, err = taxdocs.ImportFile(path, "indian-cg", "")
				if err == nil {
					usedSources = append(usedSources, "indian-cg")
				}
			} else {
				part, err = brokers.ImportFiles([]string{path}, *brokerName)
				if err == nil && part.Broker != "" {
					usedSources = append(usedSources, part.Broker)
				}
			}
		default:
			return fmt.Errorf("cannot determine importer for %q with --type %q", path, mode)
		}

		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}

		merged.Transactions = append(merged.Transactions, part.Transactions...)
		merged.Dividends = append(merged.Dividends, part.Dividends...)
		merged.Holdings = append(merged.Holdings, part.Holdings...)
		merged.Salaries = append(merged.Salaries, part.Salaries...)
		merged.HouseProperties = append(merged.HouseProperties, part.HouseProperties...)
		merged.OtherSources = append(merged.OtherSources, part.OtherSources...)
		merged.IndianCapitalGains = append(merged.IndianCapitalGains, part.IndianCapitalGains...)
		merged.OtherAssetCapitalGains = append(merged.OtherAssetCapitalGains, part.OtherAssetCapitalGains...)
		merged.VDATransactions = append(merged.VDATransactions, part.VDATransactions...)
		merged.DeductionsVIA = append(merged.DeductionsVIA, part.DeductionsVIA...)
		merged.ExemptIncomes = append(merged.ExemptIncomes, part.ExemptIncomes...)
		merged.AssetsLiabilities = append(merged.AssetsLiabilities, part.AssetsLiabilities...)
		merged.CarryForwardLosses = append(merged.CarryForwardLosses, part.CarryForwardLosses...)
		merged.TaxPayments = append(merged.TaxPayments, part.TaxPayments...)
		merged.SkippedRows += part.SkippedRows
		merged.Warnings = append(merged.Warnings, part.Warnings...)
	}

	if len(merged.Salaries) > 1 {
		merged.Salaries = taxdocs.MergeSalaryRecords(merged.Salaries)
	}
	merged.Broker = strings.Join(uniqueStrings(usedSources), ", ")

	if err := template.WriteImportedWorkbook(*outPath, merged, *appendExisting); err != nil {
		return err
	}

	action := "Wrote"
	if *appendExisting {
		action = "Appended to"
	}
	fmt.Printf("%s %s\n", action, *outPath)
	fmt.Printf("  Sources:             %s\n", merged.Broker)
	fmt.Printf("  Foreign (USD):       Transactions: %d | Foreign source of Income (FSI): %d | Foreign Assets (FA): %d\n",
		len(merged.Transactions), len(merged.Dividends), len(merged.Holdings))
	fmt.Printf("  Indian (INR):        Salary: %d | House Property: %d | Other Sources: %d | Capital Gains: %d | VI-A: %d | Assets (AL): %d | Tax Payments: %d\n",
		len(merged.Salaries), len(merged.HouseProperties), len(merged.OtherSources), len(merged.IndianCapitalGains),
		len(merged.DeductionsVIA), len(merged.AssetsLiabilities), len(merged.TaxPayments))
	fmt.Printf("  Skipped rows:        %d\n", merged.SkippedRows)
	for _, w := range merged.Warnings {
		fmt.Fprintf(os.Stderr, "  warning: %s\n", w)
	}
	return nil
}

func runConvert(args []string) error {
	fs := flag.NewFlagSet("convert", flag.ExitOnError)
	var inputs multiFlag
	fs.Var(&inputs, "i", "Input Excel workbook or foreign broker CSV/XLSX file(s) — repeatable or comma-separated (required)")
	outPath := fs.String("o", "", "Output Excel workbook path (default: <input>_inr.xlsx)")
	rule115 := fs.Bool("rule115", false, "Use ITR Rule 115 (last day of preceding month) for Foreign source of Income (FSI) and generic sheet")
	ratesFile := fs.String("rates-file", "", "Path to local SBI USD rates CSV file (offline mode)")
	ratesURL := fs.String("rates-url", "", "Override URL for downloading SBI USD rates CSV")
	cacheDir := fs.String("cache-dir", "", "Override directory for cached SBI rates CSV")
	refreshRates := fs.Bool("refresh-rates", false, "Force refresh of cached SBI rates CSV")
	cfgPath := fs.String("config", "", "Path to JSON config file mapping custom sheet names and column headers")
	brokerName := fs.String("broker", "", "Force/auto-detect foreign broker export import (e.g. auto, morgan-stanley, fidelity)")
	sectionsRaw := fs.String("sections", "", "Comma-separated section IDs to run (default: all active sections)")
	genericSheet := fs.String("sheet", "", "Convert a single arbitrary sheet in generic USD-to-INR mode")
	dateCol := fs.String("date-col", "", "Date column header for generic mode (auto-detected if omitted)")
	usdColsRaw := fs.String("usd-cols", "", "Comma-separated USD column headers for generic mode (auto-detected if omitted)")
	calYear := fs.Int("cy", 0, "Filter Schedule FA Summary dividends/sale proceeds to this calendar year (0 = all years)")
	valuesOnly := fs.Bool("values-only", false, "Write static rounded values instead of Excel formulas")
	formRaw := fs.String("form", "auto", "ITR form: auto, ITR-1, ITR-2, ITR-3, ITR-4")
	interactive := fs.Bool("interactive", false, "Run interactive questionnaire to select the ITR form")

	if err := fs.Parse(args); err != nil {
		return err
	}
	if len(inputs) == 0 {
		fs.Usage()
		return fmt.Errorf("-i <input.xlsx|broker.csv> is required")
	}

	resolvedOut := strings.TrimSpace(*outPath)
	if resolvedOut == "" {
		first := inputs[0]
		ext := filepath.Ext(first)
		base := strings.TrimSuffix(first, ext)
		resolvedOut = base + "_inr.xlsx"
	}

	cfg, err := config.LoadConfig(*cfgPath)
	if err != nil {
		return err
	}

	var sectionFilter []string
	if strings.TrimSpace(*sectionsRaw) != "" {
		for _, p := range strings.Split(*sectionsRaw, ",") {
			if t := strings.TrimSpace(p); t != "" {
				sectionFilter = append(sectionFilter, t)
			}
		}
	}

	// Only load/fetch SBI TT rates when an active section actually needs USD->INR conversion
	// (or when the user explicitly supplied --rates-file).
	needsFX, err := processor.NeedsFX(inputs, cfg, sectionFilter, *genericSheet, *brokerName)
	if err != nil {
		return err
	}

	var store *sbirates.Store
	if needsFX || strings.TrimSpace(*ratesFile) != "" {
		store, err = sbirates.LoadOrFetch(sbirates.FetchOptions{
			RatesFile: *ratesFile,
			RatesURL:  *ratesURL,
			CacheDir:  *cacheDir,
			Refresh:   *refreshRates,
			WarnFunc: func(msg string) {
				fmt.Fprintln(os.Stderr, msg)
			},
		})
		if err != nil {
			return err
		}
	}

	mode := sbirates.ModeExactDate
	if *rule115 {
		mode = sbirates.ModeRule115
	}

	var usdCols []string
	if strings.TrimSpace(*usdColsRaw) != "" {
		for _, p := range strings.Split(*usdColsRaw, ",") {
			if t := strings.TrimSpace(p); t != "" {
				usdCols = append(usdCols, t)
			}
		}
	}

	var chosenForm itrform.Form
	if *interactive {
		_, rec, err := itrform.RunWizard(os.Stdin, os.Stdout)
		if err != nil {
			return err
		}
		chosenForm = rec.Form
	} else {
		chosenForm, err = itrform.ParseForm(*formRaw)
		if err != nil {
			return err
		}
	}

	report, err := processor.Process(processor.Options{
		InputPaths:    inputs,
		OutputPath:    resolvedOut,
		Store:         store,
		Mode:          mode,
		Config:        cfg,
		Broker:        *brokerName,
		SectionFilter: sectionFilter,
		GenericSheet:  *genericSheet,
		DateCol:       *dateCol,
		USDCols:       usdCols,
		CalendarYear:  *calYear,
		ValuesOnly:    *valuesOnly,
		ITRForm:       chosenForm,
	})
	if err != nil {
		return err
	}

	fmt.Printf("Converted %s -> %s\n", strings.Join(inputs, ", "), report.OutputPath)
	if report.ITRForm != "" {
		fmt.Printf("  ITR Form:            %s\n", report.ITRForm)
	}
	if report.Broker != "" {
		fmt.Printf("  Broker:              %s (skipped %d non-trade/disclaimer row(s))\n", report.Broker, report.SkippedRows)
	}
	if store != nil {
		fmt.Printf("  FX Mode:             %s\n", report.Mode)
		fmt.Printf("  Rates source:        %s (%d rates, %s to %s)\n",
			store.Source, store.Count(),
			store.MinDate.Format("2006-01-02"), store.MaxDate.Format("2006-01-02"))
	} else {
		fmt.Printf("  FX Mode:             Not required (INR-only workbook)\n")
	}
	if report.GenericRowsCount > 0 {
		fmt.Printf("  Generic rows:        %d\n", report.GenericRowsCount)
	} else {
		fmt.Printf("  Foreign (USD->INR):  Foreign source of Income (FSI): %d | Foreign Assets (FA): %d | Transactions (no FX): %d\n",
			report.DividendsCount, report.HoldingsCount, report.TransactionsCount)
		fmt.Printf("  Indian (INR):        Salary: %d | HP: %d | Other Sources: %d | CG 111A/112A: %d | CG 112: %d | VDA: %d | VI-A: %d | EI: %d | AL: %d | CFL: %d | IT: %d\n",
			report.SalaryCount, report.HousePropertyCount, report.OtherSourcesCount, report.IndianCGCount, report.OtherAssetCGCount,
			report.VDACount, report.DeductionsVIACount, report.ExemptIncomeCount, report.AssetsALCount, report.CFLCount, report.TaxPaymentsCount)
		if report.PresumptiveCount > 0 || report.BusinessCount > 0 {
			fmt.Printf("  Business (INR):      Presumptive (44AD/ADA): %d | Regular Books: %d\n",
				report.PresumptiveCount, report.BusinessCount)
		}
	}
	if store != nil {
		fmt.Printf("  Fallbacks:           %d weekend/holiday adjustment(s) (see 'Rate Metadata' tab)\n", report.FallbacksCount)
	}
	for _, w := range report.Warnings {
		fmt.Fprintf(os.Stderr, "  warning: %s\n", w)
	}
	return nil
}

func runExport(args []string) error {
	fs := flag.NewFlagSet("export", flag.ExitOnError)
	inPath := fs.String("i", "", "Input Excel workbook (.xlsx) — must be converted via 'convert' if foreign USD sheets are present (required)")
	outJSON := fs.String("o", "", "Output ITR-1..ITR-4 JSON path (default: <input>.json)")
	baseJSON := fs.String("base-json", "", "Base portal Pre-filled JSON to patch")
	ayRaw := fs.String("ay", "", "Assessment Year (e.g. AY2026-2027); defaults to current AY")
	formRaw := fs.String("form", "auto", "ITR form: auto, ITR-1, ITR-2, ITR-3, ITR-4")
	interactive := fs.Bool("interactive", false, "Run interactive questionnaire to select the ITR form")
	calYear := fs.Int("cy", 0, "Filter Schedule FA dividends/sale proceeds to this calendar year (0 = all years)")
	sectionsRaw := fs.String("sections", "", "Comma-separated section IDs to include (default: all active sections)")
	cfgPath := fs.String("config", "", "Path to JSON config file mapping custom sheet names and column headers")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*inPath) == "" {
		fs.Usage()
		return fmt.Errorf("-i <computed.xlsx> is required")
	}

	resolvedOut := strings.TrimSpace(*outJSON)
	if resolvedOut == "" {
		ext := filepath.Ext(*inPath)
		resolvedOut = strings.TrimSuffix(*inPath, ext) + ".json"
	}

	cfg, err := config.LoadConfig(*cfgPath)
	if err != nil {
		return err
	}

	var sectionFilter []string
	if strings.TrimSpace(*sectionsRaw) != "" {
		for _, p := range strings.Split(*sectionsRaw, ",") {
			if t := strings.TrimSpace(p); t != "" {
				sectionFilter = append(sectionFilter, t)
			}
		}
	}

	ay, err := itrjson.ParseAY(*ayRaw, time.Now())
	if err != nil {
		return err
	}

	var chosenForm itrform.Form
	if *interactive {
		_, rec, err := itrform.RunWizard(os.Stdin, os.Stdout)
		if err != nil {
			return err
		}
		chosenForm = rec.Form
	} else {
		chosenForm, err = itrform.ParseForm(*formRaw)
		if err != nil {
			return err
		}
	}

	report, err := processor.ExportJSON(processor.ExportOptions{
		InputPath:      *inPath,
		OutputJSONPath: resolvedOut,
		BaseJSONPath:   *baseJSON,
		Config:         cfg,
		SectionFilter:  sectionFilter,
		CalendarYear:   *calYear,
		AssessmentYear: ay,
		ITRForm:        chosenForm,
	})
	if err != nil {
		return err
	}

	fmt.Printf("Exported %s -> %s (%s, %s)\n", report.InputPath, report.OutputJSONPath, report.ITRForm, report.AssessmentYear)
	fmt.Printf("  Foreign (INR):       Transactions: %d | Foreign source of Income (FSI): %d | Foreign Assets (FA): %d\n",
		report.TransactionsCount, report.DividendsCount, report.HoldingsCount)
	fmt.Printf("  Indian (INR):        Salary: %d | HP: %d | Other Sources: %d | CG 111A/112A: %d | CG 112: %d | VDA: %d | VI-A: %d | EI: %d | AL: %d | CFL: %d | IT: %d\n",
		report.SalaryCount, report.HousePropertyCount, report.OtherSourcesCount, report.IndianCGCount, report.OtherAssetCGCount, report.VDACount, report.DeductionsVIACount, report.ExemptIncomeCount, report.AssetsALCount, report.CFLCount, report.TaxPaymentsCount)
	if report.PresumptiveCount > 0 || report.BusinessCount > 0 {
		fmt.Printf("  Business (INR):      Presumptive (44AD/ADA): %d | Regular Books: %d\n",
			report.PresumptiveCount, report.BusinessCount)
	}
	for _, w := range report.Warnings {
		fmt.Fprintf(os.Stderr, "  warning: %s\n", w)
	}
	return nil
}

func runVerify(args []string) error {
	fs := flag.NewFlagSet("verify", flag.ExitOnError)
	inPath := fs.String("i", "", "Path to ITR-1..ITR-4 JSON file to verify (required)")
	formRaw := fs.String("form", "auto", "Expected ITR form: auto, ITR-1, ITR-2, ITR-3, ITR-4")
	ayRaw := fs.String("ay", "", "Assessment Year (e.g. AY2026-2027); defaults to current AY based on today's date")
	wbPath := fs.String("workbook", "", "Optional computed Excel workbook (.xlsx) to reconcile totals against")
	schemaPath := fs.String("schema", "", "Optional official CBDT ITR JSON Schema file for strict offline validation")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*inPath) == "" {
		fs.Usage()
		return fmt.Errorf("-i <itr.json> is required")
	}

	form, err := itrform.ParseForm(*formRaw)
	if err != nil {
		return err
	}
	ay, err := itrjson.ParseAY(*ayRaw, time.Now())
	if err != nil {
		return err
	}

	res, err := itrjson.Verify(itrjson.VerifyOptions{
		JSONPath:     *inPath,
		Form:         form,
		AY:           ay,
		WorkbookPath: *wbPath,
		SchemaPath:   *schemaPath,
	})
	if err != nil {
		return err
	}

	fmt.Printf("Offline verification: %s (%s, %s)\n", res.JSONPath, res.Form, res.AY.Display())
	if res.WorkbookVerified {
		fmt.Printf("  Workbook check:  reconciled with %s\n", *wbPath)
	}
	if res.SchemaUsed != "" {
		fmt.Printf("  Schema check:    %s\n", res.SchemaUsed)
	}
	for _, f := range res.Findings {
		fmt.Printf("  [%-7s] %-14s %s — %s\n", f.Severity, f.Section, f.Path, f.Message)
	}
	errs := res.Count(itrjson.SeverityError)
	warns := res.Count(itrjson.SeverityWarning)
	infos := res.Count(itrjson.SeverityInfo)
	if res.Passed() {
		fmt.Printf("Result: PASS (%d error(s), %d warning(s), %d info)\n", errs, warns, infos)
		return nil
	}
	fmt.Printf("Result: FAIL (%d error(s), %d warning(s), %d info)\n", errs, warns, infos)
	return fmt.Errorf("verification failed with %d error(s)", errs)
}

func runDownloadRates(args []string) error {
	fs := flag.NewFlagSet("download-rates", flag.ExitOnError)
	outPath := fs.String("o", "", "Output CSV file path (default: sbi_ttbr_<CCY>_<FY>.csv)")
	fyRaw := fs.String("fy", "", "Indian Financial Year (e.g. FY2026-27, 2026-27); defaults to current FY")
	currency := fs.String("currency", "USD", "3-letter currency code (e.g. USD, EUR, GBP)")
	includePriorMonth := fs.Bool("include-prior-month", false, "Include preceding March (for Rule 115 / April 1 fallback lookups)")
	ratesFile := fs.String("rates-file", "", "Optional local SBI rates CSV file to filter offline instead of downloading")
	ratesURL := fs.String("rates-url", "", "Override download URL for SBI rates CSV")
	cacheDir := fs.String("cache-dir", "", "Override directory for cached SBI rates CSV")
	useCache := fs.Bool("use-cache", false, "Reuse fresh (<24h) cached CSV instead of forcing a fresh download")
	if err := fs.Parse(args); err != nil {
		return err
	}

	fy, err := sbirates.ParseFY(*fyRaw, time.Now())
	if err != nil {
		return err
	}
	ccy, defaultURL, err := sbirates.RatesURLForCurrency(*currency)
	if err != nil {
		return err
	}
	resolvedURL := strings.TrimSpace(*ratesURL)
	if resolvedURL == "" {
		resolvedURL = defaultURL
	}

	startDate := fy.StartDate()
	endDate := fy.EndDate()
	if *includePriorMonth {
		startDate = startDate.AddDate(0, -1, 0)
	}

	resolvedOut := strings.TrimSpace(*outPath)
	if resolvedOut == "" {
		resolvedOut = fmt.Sprintf("sbi_ttbr_%s_%s.csv", ccy, fy.Slug())
	}

	store, err := sbirates.LoadOrFetch(sbirates.FetchOptions{
		RatesFile: *ratesFile,
		RatesURL:  resolvedURL,
		CacheDir:  *cacheDir,
		Refresh:   !*useCache,
		WarnFunc: func(msg string) {
			fmt.Fprintln(os.Stderr, msg)
		},
	})
	if err != nil {
		return err
	}

	count, err := store.ExportCSVFile(resolvedOut, startDate, endDate)
	if err != nil {
		return err
	}
	entries := store.EntriesInRange(startDate, endDate)

	fmt.Printf("Saved %d SBI %s TT Buying rates for %s -> %s\n", count, ccy, fy.Display(), resolvedOut)
	fmt.Printf("  Requested range: %s to %s\n", startDate.Format("2006-01-02"), endDate.Format("2006-01-02"))
	if len(entries) > 0 {
		fmt.Printf("  Exported range:  %s to %s\n", entries[0].Date.Format("2006-01-02"), entries[len(entries)-1].Date.Format("2006-01-02"))
	}
	fmt.Printf("  Source:          %s\n", store.Source)
	return nil
}

func runFetchRates(args []string) error {
	fs := flag.NewFlagSet("fetch-rates", flag.ExitOnError)
	ratesURL := fs.String("rates-url", "", "Override URL for downloading SBI USD rates CSV")
	cacheDir := fs.String("cache-dir", "", "Override directory for cached SBI rates CSV")
	if err := fs.Parse(args); err != nil {
		return err
	}

	store, err := sbirates.LoadOrFetch(sbirates.FetchOptions{
		RatesURL: *ratesURL,
		CacheDir: *cacheDir,
		Refresh:  true,
		WarnFunc: func(msg string) {
			fmt.Fprintln(os.Stderr, msg)
		},
	})
	if err != nil {
		return err
	}
	latestDate, latestRate, _ := store.Latest()
	fmt.Printf("Fetched SBI USD TT Buying rates from %s\n", store.Source)
	fmt.Printf("  Count:      %d daily entries\n", store.Count())
	fmt.Printf("  Date range: %s to %s\n", store.MinDate.Format("2006-01-02"), store.MaxDate.Format("2006-01-02"))
	fmt.Printf("  Latest:     %s -> %.4f INR/USD\n", latestDate.Format("2006-01-02"), latestRate)
	return nil
}

func runLookup(args []string) error {
	fs := flag.NewFlagSet("lookup", flag.ExitOnError)
	dateStr := fs.String("date", "", "Transaction date in YYYY-MM-DD format (required)")
	rule115 := fs.Bool("rule115", false, "Use ITR Rule 115 (last day of preceding month)")
	ratesFile := fs.String("rates-file", "", "Path to local SBI USD rates CSV file (offline mode)")
	ratesURL := fs.String("rates-url", "", "Override URL for downloading SBI USD rates CSV")
	cacheDir := fs.String("cache-dir", "", "Override directory for cached SBI rates CSV")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*dateStr) == "" {
		fs.Usage()
		return fmt.Errorf("--date YYYY-MM-DD is required")
	}
	dt, err := time.Parse("2006-01-02", strings.TrimSpace(*dateStr))
	if err != nil {
		return fmt.Errorf("invalid --date %q (expected YYYY-MM-DD): %w", *dateStr, err)
	}

	store, err := sbirates.LoadOrFetch(sbirates.FetchOptions{
		RatesFile: *ratesFile,
		RatesURL:  *ratesURL,
		CacheDir:  *cacheDir,
		WarnFunc: func(msg string) {
			fmt.Fprintln(os.Stderr, msg)
		},
	})
	if err != nil {
		return err
	}

	mode := sbirates.ModeExactDate
	if *rule115 {
		mode = sbirates.ModeRule115
	}
	res, err := store.Lookup(dt, mode)
	if err != nil {
		return err
	}

	fmt.Printf("Transaction date: %s\n", res.RequestedDate.Format("2006-01-02"))
	fmt.Printf("Lookup mode:      %s\n", mode.String())
	fmt.Printf("Target date:      %s\n", res.TargetDate.Format("2006-01-02"))
	fmt.Printf("Effective date:   %s", res.EffectiveDate.Format("2006-01-02"))
	if res.FallbackDays > 0 {
		fmt.Printf(" (fallback: %d day(s) earlier)", res.FallbackDays)
	}
	fmt.Printf("\nSBI TT Buy rate:  %.4f INR/USD\n", res.Rate)
	return nil
}

func uniqueStrings(in []string) []string {
	seen := make(map[string]bool)
	var out []string
	for _, s := range in {
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}
