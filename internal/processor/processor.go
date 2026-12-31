package processor

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/anandf/incometax-tool/internal/brokers"
	"github.com/anandf/incometax-tool/internal/config"
	"github.com/anandf/incometax-tool/internal/itrform"
	"github.com/anandf/incometax-tool/internal/sbirates"
	"github.com/anandf/incometax-tool/internal/sections"
	"github.com/anandf/incometax-tool/internal/template"
	"github.com/xuri/excelize/v2"
)

// Options configures workbook conversion.
type Options struct {
	InputPath     string
	InputPaths    []string
	OutputPath    string
	Store         *sbirates.Store // May be nil when no active section requires USD->INR FX conversion.
	Mode          sbirates.LookupMode
	Config        config.Config
	Broker        string
	SectionFilter []string
	GenericSheet  string
	DateCol       string
	USDCols       []string
	CalendarYear int
	ValuesOnly   bool
	ITRForm      itrform.Form
}

// Report summarizes what was processed.
type Report struct {
	Mode              string
	Broker            string
	ITRForm           string
	FormReasons       []string
	TransactionsCount int
	DividendsCount    int
	HoldingsCount     int
	SalaryCount       int
	HousePropertyCount int
	OtherSourcesCount int
	IndianCGCount     int
	OtherAssetCGCount int
	VDACount          int
	DeductionsVIACount int
	ExemptIncomeCount int
	AssetsALCount     int
	CFLCount          int
	TaxPaymentsCount  int
	PresumptiveCount  int
	BusinessCount     int
	GenericRowsCount  int
	FallbacksCount    int
	SkippedRows       int
	Warnings          []string
	SectionRows       map[string]int
	OutputPath        string
}

// NeedsFX checks whether converting the given input(s) will invoke any section requiring SBI TT rates.
func NeedsFX(inputPaths []string, cfg config.Config, sectionFilter []string, genericSheet, broker string) (bool, error) {
	if len(inputPaths) == 0 {
		return false, nil
	}
	if strings.TrimSpace(broker) != "" || strings.TrimSpace(genericSheet) != "" ||
		len(inputPaths) > 1 || strings.EqualFold(filepath.Ext(inputPaths[0]), ".csv") {
		return true, nil
	}
	f, err := excelize.OpenFile(inputPaths[0])
	if err != nil {
		return true, err
	}
	defer func() { _ = f.Close() }()

	filterSet := buildFilterSet(sectionFilter)
	hasAnySheet := false
	for _, sec := range sections.All() {
		if sheet := sections.FindSectionSheet(f, sec, cfg); sheet != "" {
			hasAnySheet = true
			if len(filterSet) > 0 && !filterSet[strings.ToLower(sec.ID())] {
				continue
			}
			if sec.RequiresFX() {
				if sec.ID() == "foreign-holdings" {
					if sections.HoldingsSheetNeedsFX(f, cfg) {
						return true, nil
					}
				} else if sections.SheetHasDataRows(f, sheet) {
					return true, nil
				}
			}
		}
	}
	if !hasAnySheet {
		// Unrecognized workbook falls back to broker auto-detect or generic USD->INR mode.
		return true, nil
	}
	return false, nil
}

func buildFilterSet(ids []string) map[string]bool {
	m := make(map[string]bool)
	for _, id := range ids {
		if t := strings.ToLower(strings.TrimSpace(id)); t != "" {
			m[t] = true
		}
	}
	return m
}

// Process reads the input workbook (or broker CSV/XLSX export(s)), converts USD Foreign Asset/Dividend
// sheets using SBI TT Buying rates, computes INR-native sections (Salary, Other Sources, Indian Capital Gains)
// directly without FX conversion, and emits ITR Overview & Rate Metadata sheets.
func Process(opts Options) (*Report, error) {
	if strings.TrimSpace(opts.OutputPath) == "" {
		return nil, fmt.Errorf("output path is required")
	}

	inputPaths := opts.InputPaths
	if len(inputPaths) == 0 && strings.TrimSpace(opts.InputPath) != "" {
		inputPaths = []string{opts.InputPath}
	}
	if len(inputPaths) == 0 {
		return nil, fmt.Errorf("input path is required")
	}

	report := &Report{
		Mode:        opts.Mode.String(),
		SectionRows: make(map[string]int),
		OutputPath:  opts.OutputPath,
	}

	workPath := inputPaths[0]
	var cleanupPath string
	defer func() {
		if cleanupPath != "" {
			_ = os.Remove(cleanupPath)
		}
	}()

	shouldImportBroker := strings.TrimSpace(opts.Broker) != "" ||
		len(inputPaths) > 1 ||
		strings.EqualFold(filepath.Ext(workPath), ".csv")

	if shouldImportBroker {
		imported, err := brokers.ImportFiles(inputPaths, opts.Broker)
		if err != nil {
			return nil, fmt.Errorf("import broker file(s): %w", err)
		}
		tmpFile, err := os.CreateTemp("", "incometax-tool-import-*.xlsx")
		if err != nil {
			return nil, fmt.Errorf("create temp workbook: %w", err)
		}
		cleanupPath = tmpFile.Name()
		_ = tmpFile.Close()

		if err := template.WriteImportedWorkbook(cleanupPath, imported, false); err != nil {
			return nil, err
		}
		workPath = cleanupPath
		report.Broker = imported.Broker
		report.SkippedRows = imported.SkippedRows
		report.Warnings = append(report.Warnings, imported.Warnings...)
	}

	f, err := excelize.OpenFile(workPath)
	if err != nil {
		return nil, fmt.Errorf("open input workbook %q: %w", workPath, err)
	}
	defer func() { _ = f.Close() }()

	hasAnySectionSheet := false
	for _, sec := range sections.All() {
		if sections.FindSectionSheet(f, sec, opts.Config) != "" {
			hasAnySectionSheet = true
			break
		}
	}

	if !hasAnySectionSheet && !shouldImportBroker && strings.TrimSpace(opts.GenericSheet) == "" {
		if tables, err := brokers.LoadTables(workPath); err == nil {
			if detected, err := brokers.Detect(tables); err == nil {
				_ = f.Close()
				imported, parseErr := detected.Parse(tables)
				if parseErr == nil {
					tmpFile, err := os.CreateTemp("", "incometax-tool-auto-*.xlsx")
					if err != nil {
						return nil, fmt.Errorf("create temp workbook: %w", err)
					}
					cleanupPath = tmpFile.Name()
					_ = tmpFile.Close()
					if err := template.WriteImportedWorkbook(cleanupPath, imported, false); err != nil {
						return nil, err
					}
					f, err = excelize.OpenFile(cleanupPath)
					if err != nil {
						return nil, err
					}
					defer func() { _ = f.Close() }()
					hasAnySectionSheet = true
					report.Broker = detected.Name()
					report.SkippedRows = imported.SkippedRows
					report.Warnings = append(report.Warnings, imported.Warnings...)
				} else {
					f, err = excelize.OpenFile(workPath)
					if err != nil {
						return nil, err
					}
					defer func() { _ = f.Close() }()
				}
			}
		}
	}

	styles, err := sections.CreateStyles(f)
	if err != nil {
		return nil, fmt.Errorf("create Excel styles: %w", err)
	}

	ctx := &sections.Context{
		File:         f,
		Store:        opts.Store,
		Mode:         opts.Mode,
		Config:       opts.Config,
		CalendarYear: opts.CalendarYear,
		ValuesOnly:   opts.ValuesOnly,
		Styles:       styles,
	}

	useGeneric := strings.TrimSpace(opts.GenericSheet) != "" || !hasAnySectionSheet
	if useGeneric {
		if opts.Store == nil {
			return nil, fmt.Errorf("rate store is required for USD-to-INR conversion")
		}
		targetSheet := opts.GenericSheet
		if strings.TrimSpace(targetSheet) == "" {
			list := f.GetSheetList()
			if len(list) == 0 {
				return nil, fmt.Errorf("input workbook has no sheets")
			}
			targetSheet = list[f.GetActiveSheetIndex()]
		} else {
			matched := sections.FindSheetName(f, targetSheet)
			if matched == "" {
				return nil, fmt.Errorf("sheet %q not found in workbook (available: %v)", targetSheet, f.GetSheetList())
			}
			targetSheet = matched
		}

		n, err := processGenericSheet(ctx, targetSheet, opts)
		if err != nil {
			return nil, err
		}
		report.GenericRowsCount = n
	} else {
		filterSet := buildFilterSet(opts.SectionFilter)

		var allSummaries []sections.SummaryItem
		for _, sec := range sections.All() {
			if len(filterSet) > 0 && !filterSet[strings.ToLower(sec.ID())] {
				continue
			}
			if !sec.HasData(ctx) {
				continue
			}
			if sec.RequiresFX() && ctx.Store == nil {
				if sec.ID() != "foreign-holdings" || sections.HoldingsSheetNeedsFX(ctx.File, ctx.Config) {
					return nil, fmt.Errorf("rate store is required for section %q (%s)", sec.ID(), sec.Name())
				}
			}
			count, items, err := sec.Process(ctx)
			if err != nil {
				return nil, fmt.Errorf("section %q: %w", sec.ID(), err)
			}
			report.SectionRows[sec.ID()] = count
			switch sec.ID() {
			case "foreign-transactions":
				report.TransactionsCount = count
			case "foreign-dividends":
				report.DividendsCount = count
			case "foreign-holdings":
				report.HoldingsCount = count
			case "salary":
				report.SalaryCount = count
			case "house-property":
				report.HousePropertyCount = count
			case "other-sources":
				report.OtherSourcesCount = count
			case "indian-capital-gains":
				report.IndianCGCount = count
			case "capital-gains-112":
				report.OtherAssetCGCount = count
			case "vda":
				report.VDACount = count
			case "deductions-via":
				report.DeductionsVIACount = count
			case "exempt-income":
				report.ExemptIncomeCount = count
			case "assets-liabilities":
				report.AssetsALCount = count
			case "carry-forward-losses":
				report.CFLCount = count
			case "tax-payments":
				report.TaxPaymentsCount = count
			case "presumptive-business":
				report.PresumptiveCount = count
			case "business-profession":
				report.BusinessCount = count
			}
			allSummaries = append(allSummaries, items...)
		}

		// Determine / validate ITR form (ITR-1..ITR-4) from processed data.
		rec := recommendFromContext(ctx)
		resolvedForm := rec.Form
		if opts.ITRForm != "" && opts.ITRForm != itrform.Auto {
			resolvedForm = opts.ITRForm
			report.Warnings = append(report.Warnings, itrform.ValidateSelection(opts.ITRForm, rec)...)
		}
		report.ITRForm = string(resolvedForm)
		report.FormReasons = rec.Reasons
		ctx.ITRForm = string(resolvedForm)
		ctx.FormReasons = rec.Reasons

		if len(allSummaries) > 0 {
			if err := sections.BuildOverviewSheet(ctx, allSummaries); err != nil {
				return nil, fmt.Errorf("build ITR Overview: %w", err)
			}
		}
	}

	report.FallbacksCount = len(ctx.Fallbacks)
	if err := buildMetadataSheet(f, opts, inputPaths, report, ctx.Fallbacks, styles); err != nil {
		return nil, fmt.Errorf("build Rate Metadata: %w", err)
	}

	if err := f.SaveAs(opts.OutputPath); err != nil {
		return nil, fmt.Errorf("save output workbook %q: %w", filepath.Clean(opts.OutputPath), err)
	}

	return report, nil
}

func processGenericSheet(ctx *sections.Context, sheet string, opts Options) (int, error) {
	f := ctx.File
	s := ctx.Styles
	rows, err := f.GetRows(sheet)
	if err != nil {
		return 0, err
	}
	if len(rows) == 0 {
		return 0, fmt.Errorf("sheet %q is empty", sheet)
	}

	header := rows[0]
	idxMap := sections.BuildHeaderIndex(header)

	dateCol := -1
	if strings.TrimSpace(opts.DateCol) != "" {
		dateCol = sections.FindCol(idxMap, opts.DateCol)
		if dateCol == -1 {
			return 0, fmt.Errorf("date column %q not found in sheet %q", opts.DateCol, sheet)
		}
	} else {
		dateCol = sections.FindCol(idxMap, "Date")
		if dateCol == -1 {
			for i, h := range header {
				if strings.Contains(strings.ToLower(h), "date") {
					dateCol = i
					break
				}
			}
		}
		if dateCol == -1 {
			return 0, fmt.Errorf("could not auto-detect a Date column in sheet %q; specify --date-col", sheet)
		}
	}

	var usdColIdxs []int
	if len(opts.USDCols) > 0 {
		for _, want := range opts.USDCols {
			idx := sections.FindCol(idxMap, want)
			if idx == -1 {
				return 0, fmt.Errorf("USD column %q not found in sheet %q", want, sheet)
			}
			usdColIdxs = append(usdColIdxs, idx)
		}
	} else {
		for i, h := range header {
			upper := strings.ToUpper(h)
			if strings.Contains(upper, "USD") || strings.Contains(h, "$") {
				usdColIdxs = append(usdColIdxs, i)
			}
		}
		if len(usdColIdxs) == 0 {
			return 0, fmt.Errorf("no USD columns auto-detected in sheet %q; specify --usd-cols", sheet)
		}
	}

	baseCols := len(header)
	outHeaders := []string{"Rate Target Date", "SBI Rate Date", "SBI TT Buy Rate"}
	for _, idx := range usdColIdxs {
		outHeaders = append(outHeaders, fmt.Sprintf("%s (INR)", strings.TrimSpace(header[idx])))
	}
	for i, h := range outHeaders {
		_ = f.SetCellValue(sheet, sections.CellName(baseCols+i+1, 1), h)
	}
	_ = f.SetCellStyle(sheet, sections.CellName(baseCols+1, 1), sections.CellName(baseCols+len(outHeaders), 1), s.Header)
	_ = f.SetRowHeight(sheet, 1, 26)

	totalsUSD := make([]float64, len(usdColIdxs))
	totalsINR := make([]float64, len(usdColIdxs))
	count := 0
	lastDataRow := 1

	for rIdx := 1; rIdx < len(rows); rIdx++ {
		row := rows[rIdx]
		if sections.IsEmptyRow(row) {
			continue
		}
		excelRow := rIdx + 1
		rawDate := sections.GetCell(row, dateCol)
		if strings.TrimSpace(rawDate) == "" {
			continue
		}
		dt, err := sections.ParseExcelDate(f, sheet, sections.CellName(dateCol+1, excelRow), rawDate)
		if err != nil {
			return 0, fmt.Errorf("row %d: %w", excelRow, err)
		}
		res, err := ctx.Store.Lookup(dt, ctx.Mode)
		if err != nil {
			return 0, fmt.Errorf("row %d: %w", excelRow, err)
		}
		if res.FallbackDays > 0 {
			ctx.Fallbacks = append(ctx.Fallbacks, sections.FallbackRecord{
				Sheet: sheet, Row: excelRow, RequestedDate: res.RequestedDate,
				TargetDate: res.TargetDate, EffectiveDate: res.EffectiveDate,
				FallbackDays: res.FallbackDays, Rate: res.Rate,
			})
		}

		targetCell := sections.CellName(baseCols+1, excelRow)
		effCell := sections.CellName(baseCols+2, excelRow)
		rateCell := sections.CellName(baseCols+3, excelRow)
		_ = f.SetCellValue(sheet, targetCell, res.TargetDate)
		_ = f.SetCellValue(sheet, effCell, res.EffectiveDate)
		_ = f.SetCellValue(sheet, rateCell, res.Rate)
		_ = f.SetCellStyle(sheet, targetCell, effCell, s.Date)
		_ = f.SetCellStyle(sheet, rateCell, rateCell, s.Rate)

		for j, usdIdx := range usdColIdxs {
			usdVal, _, err := sections.ParseAmount(sections.GetCell(row, usdIdx))
			if err != nil {
				return 0, fmt.Errorf("row %d col %q: %w", excelRow, header[usdIdx], err)
			}
			inrVal := sections.Round2(usdVal * res.Rate)
			inrCell := sections.CellName(baseCols+4+j, excelRow)
			sections.WriteINRCell(f, sheet, inrCell, usdIdx, excelRow, rateCell, inrVal, ctx.ValuesOnly)
			_ = f.SetCellStyle(sheet, inrCell, inrCell, s.Currency)
			totalsUSD[j] += usdVal
			totalsINR[j] += inrVal
		}
		count++
		lastDataRow = excelRow
	}

	if count > 0 {
		totalRow := lastDataRow + 1
		_ = f.SetCellValue(sheet, sections.CellName(1, totalRow), "Total")
		_ = f.SetCellStyle(sheet, sections.CellName(1, totalRow), sections.CellName(baseCols+len(outHeaders), totalRow), s.TotalLabel)
		for j, usdIdx := range usdColIdxs {
			sections.WriteTotalCell(f, sheet, usdIdx+1, 2, lastDataRow, totalRow, sections.Round2(totalsUSD[j]), true, ctx.ValuesOnly, s.TotalCurr)
			sections.WriteTotalCell(f, sheet, baseCols+4+j, 2, lastDataRow, totalRow, sections.Round2(totalsINR[j]), true, ctx.ValuesOnly, s.TotalCurr)
		}
	}

	widths := make([]float64, 0, len(outHeaders))
	widths = append(widths, 16, 14, 15)
	for range usdColIdxs {
		widths = append(widths, 20)
	}
	sections.ApplyColWidths(f, sheet, baseCols+1, widths)
	_ = sections.FreezeHeader(f, sheet)
	return count, nil
}

func buildMetadataSheet(f *excelize.File, opts Options, inputPaths []string, report *Report, fallbacks []sections.FallbackRecord, s *sections.Styles) error {
	const sheet = "Rate Metadata"
	if err := sections.RecreateSheet(f, sheet); err != nil {
		return err
	}

	_ = f.SetCellValue(sheet, "A1", "ITR Conversion Metadata & SBI TT Rate Audit")
	_ = f.SetCellStyle(sheet, "A1", "B1", s.Title)

	rateSource := "Not required (INR-only workbook)"
	dateRange := "N/A"
	totalRates := 0
	if opts.Store != nil {
		rateSource = opts.Store.Source
		dateRange = fmt.Sprintf("%s to %s", opts.Store.MinDate.Format("2006-01-02"), opts.Store.MaxDate.Format("2006-01-02"))
		totalRates = opts.Store.Count()
	}

	metaRows := [][2]any{
		{"Generated At", time.Now().Format(time.RFC3339)},
		{"Input Source(s)", strings.Join(inputPaths, ", ")},
		{"ITR Form", defaultStr(report.ITRForm, "N/A")},
		{"Broker Adapter", defaultStr(report.Broker, "Native Excel template / sheet")},
		{"Lookup Mode (Foreign Assets & FSI only)", report.Mode},
		{"Rate Source", rateSource},
		{"Dataset Date Range", dateRange},
		{"Total Rates Loaded", totalRates},
		{"Foreign Transactions Processed (No FX)", report.TransactionsCount},
		{"Foreign source of Income (FSI) Processed", report.DividendsCount},
		{"Foreign Assets (FA) Processed", report.HoldingsCount},
		{"Salary Records Processed (INR)", report.SalaryCount},
		{"House Properties Processed (INR)", report.HousePropertyCount},
		{"Other Sources Processed (INR)", report.OtherSourcesCount},
		{"Indian Capital Gains Processed (INR)", report.IndianCGCount},
		{"Sec 112 Property & Other CG Processed (INR)", report.OtherAssetCGCount},
		{"Virtual Digital Assets (VDA) Processed (INR)", report.VDACount},
		{"Chapter VI-A Deductions Processed (INR)", report.DeductionsVIACount},
		{"Exempt Income (Schedule EI) Processed (INR)", report.ExemptIncomeCount},
		{"Assets & Liabilities (Schedule AL) Processed (INR)", report.AssetsALCount},
		{"Carry Forward Losses (Schedule CFL) Processed (INR)", report.CFLCount},
		{"Tax Payments (Schedule IT) Processed (INR)", report.TaxPaymentsCount},
		{"Presumptive Business Processed (INR)", report.PresumptiveCount},
		{"Regular Business Processed (INR)", report.BusinessCount},
		{"Generic Sheet Rows Processed", report.GenericRowsCount},
		{"Imported Rows Skipped", report.SkippedRows},
		{"Fallback Adjustments", len(fallbacks)},
		{"Formula Mode", map[bool]string{true: "Values only (--values-only)", false: "Excel formulas"}[opts.ValuesOnly]},
	}

	row := 3
	for _, mr := range metaRows {
		_ = f.SetCellValue(sheet, sections.CellName(1, row), mr[0])
		_ = f.SetCellValue(sheet, sections.CellName(2, row), mr[1])
		_ = f.SetCellStyle(sheet, sections.CellName(1, row), sections.CellName(1, row), s.MetaKey)
		row++
	}

	if len(report.Warnings) > 0 {
		row++
		_ = f.SetCellValue(sheet, sections.CellName(1, row), "Import Warnings")
		_ = f.SetCellStyle(sheet, sections.CellName(1, row), sections.CellName(7, row), s.Section)
		row++
		for _, w := range report.Warnings {
			_ = f.SetCellValue(sheet, sections.CellName(1, row), w)
			_ = f.SetCellStyle(sheet, sections.CellName(1, row), sections.CellName(1, row), s.NoteText)
			row++
		}
	}

	if opts.Store != nil {
		row += 2
		_ = f.SetCellValue(sheet, sections.CellName(1, row), "Weekend / Holiday Fallback Audit Log (Foreign Assets & FSI)")
		_ = f.SetCellStyle(sheet, sections.CellName(1, row), sections.CellName(7, row), s.Section)
		_ = f.SetRowHeight(sheet, row, 24)
		row++

		fbHeaders := []string{"Sheet", "Row", "Transaction Date", "Target Date", "Effective SBI Date", "Fallback Days", "TT Buy Rate"}
		for i, h := range fbHeaders {
			_ = f.SetCellValue(sheet, sections.CellName(i+1, row), h)
		}
		_ = f.SetCellStyle(sheet, sections.CellName(1, row), sections.CellName(len(fbHeaders), row), s.Header)
		row++

		if len(fallbacks) == 0 {
			_ = f.SetCellValue(sheet, sections.CellName(1, row), "None — every target date had an exact published SBI rate.")
		} else {
			for _, fb := range fallbacks {
				_ = f.SetCellValue(sheet, sections.CellName(1, row), fb.Sheet)
				_ = f.SetCellValue(sheet, sections.CellName(2, row), fb.Row)
				_ = f.SetCellValue(sheet, sections.CellName(3, row), fb.RequestedDate)
				_ = f.SetCellValue(sheet, sections.CellName(4, row), fb.TargetDate)
				_ = f.SetCellValue(sheet, sections.CellName(5, row), fb.EffectiveDate)
				_ = f.SetCellValue(sheet, sections.CellName(6, row), fb.FallbackDays)
				_ = f.SetCellValue(sheet, sections.CellName(7, row), fb.Rate)
				_ = f.SetCellStyle(sheet, sections.CellName(2, row), sections.CellName(2, row), s.IntCenter)
				_ = f.SetCellStyle(sheet, sections.CellName(3, row), sections.CellName(5, row), s.CenterDate)
				_ = f.SetCellStyle(sheet, sections.CellName(6, row), sections.CellName(6, row), s.IntCenter)
				_ = f.SetCellStyle(sheet, sections.CellName(7, row), sections.CellName(7, row), s.Rate)
				row++
			}
		}
	}

	sections.ApplyColWidths(f, sheet, 1, []float64{34, 14, 18, 16, 18, 14, 14})
	return nil
}

func defaultStr(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}

func recommendFromContext(ctx *sections.Context) itrform.Recommendation {
	var p itrform.Profile
	if len(ctx.Transactions) > 0 || len(ctx.Dividends) > 0 || len(ctx.Holdings) > 0 {
		p.HasForeignAssetsOrIncome = true
	}
	if len(ctx.PresumptiveBusinesses) > 0 {
		p.HasBusinessOrProfession = true
		p.UsesPresumptiveScheme = true
	}
	if len(ctx.Businesses) > 0 {
		p.HasBusinessOrProfession = true
		p.HasRegularBooksOrFO = true
	}
	if len(ctx.HouseProperties) > 0 {
		p.HousePropertiesCount = len(ctx.HouseProperties)
	}
	var totalInc float64
	for _, s := range ctx.Salaries {
		totalInc += s.ChargeableSalary
	}
	for _, hp := range ctx.HouseProperties {
		totalInc += hp.IncomeOfHPINR
	}
	for _, o := range ctx.OtherSources {
		totalInc += o.GrossINR
	}
	for _, d := range ctx.Dividends {
		totalInc += d.GrossINR
	}
	for _, pb := range ctx.PresumptiveBusinesses {
		totalInc += pb.DeclaredIncome
	}
	for _, b := range ctx.Businesses {
		totalInc += b.NetProfit
	}
	for _, cg := range ctx.IndianCGs {
		if cg.TaxCategory == "LTCG 112A" {
			p.LTCG112AAmount += cg.GainINR
		} else if cg.GainINR != 0 {
			p.HasSTCGOrOtherCG = true
		}
		totalInc += cg.GainINR
	}
	for _, cg112 := range ctx.OtherAssetCGs {
		p.HasSTCGOrOtherCG = true
		totalInc += cg112.TaxableGainINR
	}
	for _, v := range ctx.VDAs {
		p.HasSTCGOrOtherCG = true
		if strings.Contains(strings.ToLower(v.HeadOfIncome), "business") {
			p.HasBusinessOrProfession = true
			p.HasRegularBooksOrFO = true
		}
		totalInc += v.TaxableIncomeINR
	}
	p.TotalIncomeINR = totalInc
	return itrform.Recommend(p)
}
