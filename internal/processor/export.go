package processor

import (
	"fmt"
	"strings"
	"time"

	"github.com/anandf/incometax-tool/internal/config"
	"github.com/anandf/incometax-tool/internal/itrform"
	"github.com/anandf/incometax-tool/internal/itrjson"
	"github.com/anandf/incometax-tool/internal/sections"
	"github.com/xuri/excelize/v2"
)

// ExportOptions configures offline ITR-1..ITR-4 JSON generation from an Excel workbook.
type ExportOptions struct {
	InputPath      string
	OutputJSONPath string
	BaseJSONPath   string
	Config         config.Config
	SectionFilter  []string
	CalendarYear   int
	AssessmentYear itrjson.AssessmentYear
	ITRForm        itrform.Form
}

// ExportReport summarizes an offline ITR JSON export.
type ExportReport struct {
	InputPath         string
	OutputJSONPath    string
	ITRForm           string
	FormReasons       []string
	AssessmentYear    string
	TransactionsCount int
	DividendsCount    int
	HoldingsCount     int
	SalaryCount        int
	HousePropertyCount int
	OtherSourcesCount  int
	IndianCGCount      int
	OtherAssetCGCount  int
	VDACount           int
	DeductionsVIACount int
	ExemptIncomeCount  int
	AssetsALCount      int
	CFLCount           int
	TaxPaymentsCount   int
	PresumptiveCount   int
	BusinessCount     int
	SectionRows       map[string]int
	Warnings          []string
}

// ExportJSON reads a converted Excel workbook (or an INR-only workbook) without touching
// SBI FX rates and generates an ITR-1..ITR-4 JSON file suitable for portal upload.
// Foreign USD sheets must already have been FX-converted via Process / `incometax-tool convert`.
func ExportJSON(opts ExportOptions) (*ExportReport, error) {
	if strings.TrimSpace(opts.InputPath) == "" {
		return nil, fmt.Errorf("input workbook path is required")
	}
	if strings.TrimSpace(opts.OutputJSONPath) == "" {
		return nil, fmt.Errorf("output JSON path is required")
	}

	f, err := excelize.OpenFile(opts.InputPath)
	if err != nil {
		return nil, fmt.Errorf("open input workbook %q: %w", opts.InputPath, err)
	}
	defer func() { _ = f.Close() }()

	ctx, counts, err := sections.ReadForExport(f, opts.Config, opts.SectionFilter)
	if err != nil {
		return nil, err
	}

	totalRows := 0
	for _, n := range counts {
		totalRows += n
	}
	if totalRows == 0 && strings.TrimSpace(opts.BaseJSONPath) == "" {
		return nil, fmt.Errorf("workbook %q contains no recognized ITR section data to export", opts.InputPath)
	}

	rec := recommendFromContext(ctx)
	resolvedForm := rec.Form
	var warnings []string
	if opts.ITRForm != "" && opts.ITRForm != itrform.Auto {
		resolvedForm = opts.ITRForm
		warnings = append(warnings, itrform.ValidateSelection(opts.ITRForm, rec)...)
	}

	ay := opts.AssessmentYear
	if ay.IsZero() {
		ay = itrjson.CurrentAY(time.Now())
	}

	if err := itrjson.Export(itrjson.ExportOptions{
		OutputPath:   opts.OutputJSONPath,
		BaseJSONPath: opts.BaseJSONPath,
		Form:         resolvedForm,
		AY:           ay,
		CalendarYear: opts.CalendarYear,
	}, itrjson.ExportData{
		Transactions:          ctx.Transactions,
		Dividends:             ctx.Dividends,
		Holdings:              ctx.Holdings,
		Salaries:              ctx.Salaries,
		HouseProperties:       ctx.HouseProperties,
		OtherSources:          ctx.OtherSources,
		IndianCGs:             ctx.IndianCGs,
		OtherAssetCGs:         ctx.OtherAssetCGs,
		VDAs:                  ctx.VDAs,
		DeductionsVIA:         ctx.DeductionsVIA,
		ExemptIncomes:         ctx.ExemptIncomes,
		AssetsLiabilities:     ctx.AssetsLiabilities,
		CarryForwardLosses:    ctx.CarryForwardLosses,
		TaxPayments:           ctx.TaxPayments,
		PresumptiveBusinesses: ctx.PresumptiveBusinesses,
		Businesses:            ctx.Businesses,
	}); err != nil {
		return nil, fmt.Errorf("export %s JSON: %w", resolvedForm, err)
	}

	return &ExportReport{
		InputPath:         opts.InputPath,
		OutputJSONPath:    opts.OutputJSONPath,
		ITRForm:           string(resolvedForm),
		FormReasons:       rec.Reasons,
		AssessmentYear:    ay.Display(),
		TransactionsCount: counts["foreign-transactions"],
		DividendsCount:    counts["foreign-dividends"],
		HoldingsCount:     counts["foreign-holdings"],
		SalaryCount:        counts["salary"],
		HousePropertyCount: counts["house-property"],
		OtherSourcesCount:  counts["other-sources"],
		IndianCGCount:      counts["indian-capital-gains"],
		OtherAssetCGCount:  counts["capital-gains-112"],
		VDACount:           counts["vda"],
		DeductionsVIACount: counts["deductions-via"],
		ExemptIncomeCount:  counts["exempt-income"],
		AssetsALCount:      counts["assets-liabilities"],
		CFLCount:           counts["carry-forward-losses"],
		TaxPaymentsCount:   counts["tax-payments"],
		PresumptiveCount:  counts["presumptive-business"],
		BusinessCount:     counts["business-profession"],
		SectionRows:       counts,
		Warnings:          warnings,
	}, nil
}
