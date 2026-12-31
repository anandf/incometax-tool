package sections

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/anandf/incometax-tool/internal/config"
	"github.com/anandf/incometax-tool/internal/sbirates"
	"github.com/xuri/excelize/v2"
)

// Section defines the pluggable contract for an Indian Income Tax workbook section.
// Each section corresponds to its own Excel input tab (e.g. Transactions, Dividends, Holdings,
// or future sections like Indian Equity LTCG/STCG, Savings/FD Interest).
type Section interface {
	// ID returns a stable lowercase kebab-case identifier (e.g. "foreign-dividends").
	ID() string
	// Name returns a human-readable section name shown in `incometax-tool sections` and ITR Overview.
	Name() string
	// InputSheet returns the Excel sheet name this section reads from / writes to.
	InputSheet(cfg config.Config) string
	// Order controls execution order (lower runs first; also controls template tab order).
	Order() int
	// RequiresFX reports whether this section converts foreign currency via SBI TT Buying rates.
	RequiresFX() bool
	// HasData reports whether the workbook contains data for this section.
	HasData(ctx *Context) bool
	// Process enriches the section's sheet and optionally generates summary tabs.
	Process(ctx *Context) (rows int, summaries []SummaryItem, err error)
	// WriteTemplate creates the styled starter sheet for this section in a new template workbook.
	WriteTemplate(f *excelize.File, cfg config.Config, s *Styles) error
}

// SummaryItem represents a single roll-up line contributed by a section to the ITR Overview tab.
type SummaryItem struct {
	Section  string
	Schedule string
	Metric   string
	Amount   float64
	Notes    string
}

// FallbackRecord logs a weekend/holiday SBI rate fallback adjustment.
type FallbackRecord struct {
	Sheet         string
	Row           int
	RequestedDate time.Time
	TargetDate    time.Time
	EffectiveDate time.Time
	FallbackDays  int
	Rate          float64
}

// EnrichedTx holds a processed foreign transaction shared across sections (e.g. Schedule FA).
type EnrichedTx struct {
	Date       time.Time
	Type       string
	Country    string
	Symbol     string
	EntityName string
	Quantity   float64
	GrossUSD   float64
	GrossINR   float64
	NetINR     float64
}

// EnrichedDividend holds a processed foreign source income / dividend entry shared across sections (e.g. Schedule FA / FSI).
type EnrichedDividend struct {
	Date               time.Time
	FY                 string
	BucketOrder        int
	BucketLabel        string
	Country            string
	CountryCode        string
	TaxpayerID         string
	IncomeHead         string
	ArticleDTAA        string
	ReliefSection      string
	Symbol             string
	EntityName         string
	GrossUSD           float64
	TaxWithheldUSD     float64
	GrossINR           float64
	TaxWithheldINR     float64
	NetINR             float64
	TaxPayableIndiaINR float64
}

// EnrichedHolding holds a processed foreign asset (Schedule FA) position.
type EnrichedHolding struct {
	Symbol               string
	EntityName           string
	EntityAddress        string
	ZipCode              string
	Country              string
	CountryCode          string
	NatureOfInterest     string
	OwnerStatus          string
	ForeignAccountNumber string
	AcqDate              time.Time
	HasAcqDate           bool
	InitialUSD           float64
	InitialINR           float64
	PeakDate             time.Time
	HasPeakDate          bool
	PeakUSD              float64
	PeakINR              float64
	ClosingDate          time.Time
	HasClosingDate       bool
	ClosingUSD           float64
	ClosingINR           float64
	GrossInterestUSD     float64
	HasGrossInterest     bool
	GrossDividendsUSD    float64
	HasGrossDividends    bool
	GrossSaleProceedsUSD float64
	HasGrossSales        bool
	DivRate              float64
	SaleRate             float64
	Notes                string
}

// EnrichedSalary holds a processed INR salary record for JSON export.
type EnrichedSalary struct {
	Source             string
	EmployerName       string
	EmployerTAN        string
	NatureOfEmployment string
	EmployerAddress    string
	EmployerCity       string
	EmployerStateCode  string
	EmployerPinCode    string
	FinancialYear      string
	Gross17_1          float64
	Perquisites17_2    float64
	Profits17_3        float64
	TotalGross         float64
	ExemptionsSec10    float64
	NetSalary          float64
	StdDed16ia         float64
	EntAllow16ii       float64
	ProfTax16iii       float64
	TotalSec16         float64
	ChargeableSalary   float64
	ChapterVIA         float64
	TDSDeducted        float64
}

// EnrichedHouseProperty holds a processed INR House Property entry for Schedule HP.
type EnrichedHouseProperty struct {
	PropertyType       string
	PropertyOwner      string
	Address            string
	City               string
	StateCode          string
	CountryCode        string
	PinCode            string
	CoOwned            string
	OwnerSharePct      float64
	CoOwnerName        string
	CoOwnerPAN         string
	CoOwnerSharePct    float64
	TenantName         string
	TenantPAN          string
	GrossRentINR       float64
	UnrealizedRentINR  float64
	MunicipalTaxINR    float64
	TotalUnrealTaxINR  float64
	BalanceALVINR      float64
	AnnualPropOwnedINR float64
	StdDed30PctINR     float64
	LoanTakenFrom      string
	LenderName         string
	LoanAccountNo      string
	LoanDate           time.Time
	HasLoanDate        bool
	TotalLoanINR       float64
	OutstandingLoanINR float64
	Interest24bINR     float64
	TotalDeductionsINR float64
	ArrearsRentINR     float64
	IncomeOfHPINR      float64
	Notes              string
}

// EnrichedDeductionVIA holds a processed INR Chapter VI-A deduction entry for Schedule VI-A / 80D.
type EnrichedDeductionVIA struct {
	Section        string
	SubCategory    string
	Description    string
	Identifier     string
	ClaimedINR     float64
	EligibleCapINR float64
	EligibleINR    float64
	Notes          string
}

// EnrichedExemptIncome holds a processed INR Schedule EI (Exempt Income) entry.
type EnrichedExemptIncome struct {
	Category       string
	Description    string
	GrossAmountINR float64
	ExpenditureINR float64
	NetAmountINR   float64
	CountryCode    string
	ArticleDTAA    string
	Notes          string
}

// EnrichedCarryForwardLoss holds a processed INR Schedule CFL entry for a prior Assessment Year.
type EnrichedCarryForwardLoss struct {
	AssessmentYear    string
	DateOfFiling      time.Time
	HasFilingDate     bool
	HousePropertyLoss float64
	STCGLoss          float64
	LTCGLoss          float64
	RaceHorseLoss     float64
	Notes             string
}

// EnrichedTaxPayment holds a processed INR Schedule IT (Advance Tax / Self-Assessment Tax) challan.
type EnrichedTaxPayment struct {
	PaymentType   string
	BSRCode       string
	DateOfDeposit time.Time
	HasDate       bool
	ChallanSerial string
	AmountINR     float64
	BankName      string
	Notes         string
}

// EnrichedOtherSource holds a processed INR income-from-other-sources entry for JSON export.
type EnrichedOtherSource struct {
	Source          string
	Category        string
	PayerName       string
	PayerTAN        string
	SectionCode     string
	Date            time.Time
	HasDate         bool
	GrossINR        float64
	TDSDeductedINR  float64
	TDSDepositedINR float64
}

// EnrichedIndianCG holds a processed INR Indian equity/mutual fund capital gain entry for JSON export.
type EnrichedIndianCG struct {
	AssetType        string
	SymbolOrScheme   string
	ISIN             string
	Quantity         float64
	BuyDate          time.Time
	HasBuyDate       bool
	SellDate         time.Time
	HasSellDate      bool
	BuyValueINR      float64
	EffectiveCostINR float64
	SellValueINR     float64
	ExpensesINR      float64
	FMV31Jan2018INR  float64
	GainINR          float64
	TaxCategory      string
	BudgetPeriod     string
	HoldingDays      int
}

// EnrichedOtherAssetCG holds a processed INR Section 112 (property/gold/other assets) capital gain entry.
type EnrichedOtherAssetCG struct {
	AssetType             string
	AssetDescription      string
	IsImmovableProperty   bool
	AcqDate               time.Time
	HasAcqDate            bool
	SaleDate              time.Time
	HasSaleDate           bool
	SaleConsiderationINR  float64
	StampDutyValueINR     float64
	EffectiveFVCINR       float64
	CostOfAcquisitionINR  float64
	CostOfImprovementINR  float64
	TransferExpensesINR   float64
	IndexedCostINR        float64
	ExemptionSection      string
	ExemptionClaimedINR   float64
	GainWithoutIndexINR   float64
	GainWithIndexINR      float64
	HasIndexedGain        bool
	TaxableGainINR        float64
	TaxCategory           string
	BudgetPeriod          string
	RecommendedTaxOption  string
	HoldingDays           int
	BuyerName             string
	BuyerPAN              string
	PropertyAddress       string
	Notes                 string
}

// EnrichedVDA holds a processed INR Virtual Digital Asset (Schedule VDA / Sec 115BBH) transfer entry.
type EnrichedVDA struct {
	AssetName            string
	AssetDescription     string
	ExchangeOrWallet     string
	Quantity             float64
	AcqDate              time.Time
	HasAcqDate           bool
	TransferDate         time.Time
	HasTransferDate      bool
	HeadOfIncome         string
	CostOfAcquisitionINR float64
	SaleConsiderationINR float64
	RawGainINR           float64
	TaxableIncomeINR     float64
	DisallowedLossINR    float64
	TaxAt30PctINR        float64
	TDSDeducted194SINR   float64
	HoldingDays          int
	Notes                string
}

// EnrichedAssetLiability holds a processed Schedule AL (Assets & Liabilities) entry for JSON export.
type EnrichedAssetLiability struct {
	Category        string
	AssetType       string
	Description     string
	Address         string
	City            string
	StateCode       string
	PinCode         string
	CostOrAmountINR float64
	Notes           string
}

// EnrichedPresumptive holds a processed ITR-4 Presumptive Business entry (Sec 44AD/44ADA/44AE).
type EnrichedPresumptive struct {
	Section          string
	BusinessName     string
	NatureOfBusiness string
	DigitalReceipts  float64
	CashReceipts     float64
	TotalTurnover    float64
	MinStatutory     float64
	DeclaredIncome   float64
	TDSDeducted      float64
	Notes            string
}

// EnrichedBusiness holds a processed ITR-3 Business & Profession entry (regular books / F&O).
type EnrichedBusiness struct {
	BusinessName     string
	NatureOfBusiness string
	GrossReceipts    float64
	DirectExpenses   float64
	OperatingExp     float64
	Depreciation     float64
	TotalExpenses    float64
	NetProfit        float64
	TDSDeducted      float64
	Notes            string
}

// Context carries shared workbook state, configuration, rates, and cross-section results.
type Context struct {
	File         *excelize.File
	Store        *sbirates.Store
	Mode         sbirates.LookupMode
	Config       config.Config
	CalendarYear int
	ValuesOnly   bool
	Styles       *Styles

	Transactions          []EnrichedTx
	Dividends             []EnrichedDividend
	Holdings              []EnrichedHolding
	Salaries              []EnrichedSalary
	HouseProperties       []EnrichedHouseProperty
	OtherSources          []EnrichedOtherSource
	IndianCGs             []EnrichedIndianCG
	OtherAssetCGs         []EnrichedOtherAssetCG
	VDAs                  []EnrichedVDA
	DeductionsVIA         []EnrichedDeductionVIA
	ExemptIncomes         []EnrichedExemptIncome
	AssetsLiabilities     []EnrichedAssetLiability
	CarryForwardLosses    []EnrichedCarryForwardLoss
	TaxPayments           []EnrichedTaxPayment
	PresumptiveBusinesses []EnrichedPresumptive
	Businesses            []EnrichedBusiness
	Fallbacks             []FallbackRecord
	ITRForm               string
	FormReasons           []string
}

// Styles holds shared Excel style IDs for consistent formatting across all sections and templates.
type Styles struct {
	Header     int
	Section    int
	Title      int
	Date       int
	Currency   int
	Rate       int
	Quantity   int
	TotalLabel int
	TotalCurr  int
	MetaKey    int
	NoteText   int
	Text       int
	BoldText   int
	IntCenter  int
	CenterDate int
}

var (
	regMu    sync.RWMutex
	registry = make(map[string]Section)
)

// Register adds a Section implementation to the global registry. Intended to be called from init().
func Register(sec Section) {
	regMu.Lock()
	defer regMu.Unlock()
	registry[strings.ToLower(sec.ID())] = sec
}

// All returns all registered sections sorted by Order(), then ID().
func All() []Section {
	regMu.RLock()
	defer regMu.RUnlock()
	out := make([]Section, 0, len(registry))
	for _, s := range registry {
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Order() != out[j].Order() {
			return out[i].Order() < out[j].Order()
		}
		return out[i].ID() < out[j].ID()
	})
	return out
}

// Get looks up a registered section by ID (case-insensitive).
func Get(id string) (Section, bool) {
	regMu.RLock()
	defer regMu.RUnlock()
	sec, ok := registry[strings.ToLower(strings.TrimSpace(id))]
	return sec, ok
}

// CreateStyles registers the standard palette of Excel styles on f.
func CreateStyles(f *excelize.File) (*Styles, error) {
	s := &Styles{}
	var err error

	s.Header, err = f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Color: "#FFFFFF", Size: 10},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"#1F4E79"}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center", WrapText: true},
		Border: []excelize.Border{
			{Type: "bottom", Color: "#0F2C4C", Style: 2},
		},
	})
	if err != nil {
		return nil, err
	}

	s.Section, err = f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Color: "#1F4E79", Size: 11},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"#D9E1F2"}, Pattern: 1},
		Alignment: &excelize.Alignment{Vertical: "center"},
	})
	if err != nil {
		return nil, err
	}

	s.Title, err = f.NewStyle(&excelize.Style{
		Font: &excelize.Font{Bold: true, Color: "#1F4E79", Size: 13},
	})
	if err != nil {
		return nil, err
	}

	dateFmt := "yyyy-mm-dd"
	s.Date, err = f.NewStyle(&excelize.Style{
		CustomNumFmt: &dateFmt,
		Alignment:    &excelize.Alignment{Horizontal: "center"},
	})
	if err != nil {
		return nil, err
	}
	s.CenterDate = s.Date

	currFmt := "#,##0.00"
	s.Currency, err = f.NewStyle(&excelize.Style{
		CustomNumFmt: &currFmt,
		Alignment:    &excelize.Alignment{Horizontal: "right"},
	})
	if err != nil {
		return nil, err
	}

	rateFmt := "0.0000"
	s.Rate, err = f.NewStyle(&excelize.Style{
		CustomNumFmt: &rateFmt,
		Alignment:    &excelize.Alignment{Horizontal: "right"},
	})
	if err != nil {
		return nil, err
	}

	qtyFmt := "#,##0.####"
	s.Quantity, err = f.NewStyle(&excelize.Style{
		CustomNumFmt: &qtyFmt,
		Alignment:    &excelize.Alignment{Horizontal: "right"},
	})
	if err != nil {
		return nil, err
	}

	s.TotalLabel, err = f.NewStyle(&excelize.Style{
		Font: &excelize.Font{Bold: true},
		Fill: excelize.Fill{Type: "pattern", Color: []string{"#F2F2F2"}, Pattern: 1},
		Border: []excelize.Border{
			{Type: "top", Color: "#404040", Style: 1},
			{Type: "bottom", Color: "#404040", Style: 6},
		},
	})
	if err != nil {
		return nil, err
	}

	s.TotalCurr, err = f.NewStyle(&excelize.Style{
		Font:         &excelize.Font{Bold: true},
		Fill:         excelize.Fill{Type: "pattern", Color: []string{"#F2F2F2"}, Pattern: 1},
		CustomNumFmt: &currFmt,
		Alignment:    &excelize.Alignment{Horizontal: "right"},
		Border: []excelize.Border{
			{Type: "top", Color: "#404040", Style: 1},
			{Type: "bottom", Color: "#404040", Style: 6},
		},
	})
	if err != nil {
		return nil, err
	}

	s.MetaKey, err = f.NewStyle(&excelize.Style{
		Font: &excelize.Font{Bold: true},
	})
	if err != nil {
		return nil, err
	}

	s.NoteText, err = f.NewStyle(&excelize.Style{
		Font: &excelize.Font{Italic: true, Color: "#595959"},
	})
	if err != nil {
		return nil, err
	}

	s.Text, err = f.NewStyle(&excelize.Style{
		Alignment: &excelize.Alignment{Vertical: "center", WrapText: true},
	})
	if err != nil {
		return nil, err
	}

	s.BoldText, err = f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true},
		Alignment: &excelize.Alignment{Vertical: "center"},
	})
	if err != nil {
		return nil, err
	}

	s.IntCenter, err = f.NewStyle(&excelize.Style{
		Alignment: &excelize.Alignment{Horizontal: "center"},
	})
	if err != nil {
		return nil, err
	}

	return s, nil
}

// BuildOverviewSheet creates the cross-section "ITR Overview" summary tab.
func BuildOverviewSheet(ctx *Context, items []SummaryItem) error {
	const sheet = "ITR Overview"
	if err := RecreateSheet(ctx.File, sheet); err != nil {
		return err
	}
	f := ctx.File
	s := ctx.Styles

	_ = f.SetCellValue(sheet, "A1", "ITR Overview — Consolidated Section Summary")
	_ = f.SetCellStyle(sheet, "A1", "E1", s.Title)
	_ = f.SetRowHeight(sheet, 1, 26)

	if ctx.ITRForm != "" {
		meta := fmt.Sprintf("ITR Form: %s", ctx.ITRForm)
		if len(ctx.FormReasons) > 0 {
			meta += "  |  " + strings.Join(ctx.FormReasons, "; ")
		}
		_ = f.SetCellValue(sheet, "A2", meta)
		_ = f.SetCellStyle(sheet, "A2", "E2", s.NoteText)
	}

	headers := []string{"Section", "ITR Schedule", "Metric", "Amount (INR)", "Notes"}
	for i, h := range headers {
		_ = f.SetCellValue(sheet, CellName(i+1, 3), h)
	}
	_ = f.SetCellStyle(sheet, "A3", CellName(len(headers), 3), s.Header)
	_ = f.SetRowHeight(sheet, 3, 24)

	row := 4
	for _, it := range items {
		_ = f.SetCellValue(sheet, CellName(1, row), it.Section)
		_ = f.SetCellValue(sheet, CellName(2, row), it.Schedule)
		_ = f.SetCellValue(sheet, CellName(3, row), it.Metric)
		_ = f.SetCellValue(sheet, CellName(4, row), Round2(it.Amount))
		_ = f.SetCellValue(sheet, CellName(5, row), it.Notes)
		_ = f.SetCellStyle(sheet, CellName(4, row), CellName(4, row), s.Currency)
		_ = f.SetCellStyle(sheet, CellName(5, row), CellName(5, row), s.NoteText)
		row++
	}

	row++
	_ = f.SetCellValue(sheet, CellName(1, row), "Note: Figures are consolidated from each active section tab. Verify against broker statements and Form 26AS / AIS before filing.")
	_ = f.SetCellStyle(sheet, CellName(1, row), CellName(1, row), s.NoteText)

	ApplyColWidths(f, sheet, 1, []float64{24, 22, 34, 18, 42})
	return nil
}

// WriteHeaderRow writes a styled header row on row 1 of sheet.
func WriteHeaderRow(f *excelize.File, sheet string, headers []string, styleID int) error {
	for i, h := range headers {
		cell := CellName(i+1, 1)
		if err := f.SetCellValue(sheet, cell, h); err != nil {
			return err
		}
	}
	endCell := CellName(len(headers), 1)
	if err := f.SetCellStyle(sheet, "A1", endCell, styleID); err != nil {
		return err
	}
	return f.SetRowHeight(sheet, 1, 26)
}

// WriteINRCell writes either a rounded Excel formula (=ROUND(usd*rate,2)) or static numeric value.
func WriteINRCell(f *excelize.File, sheet, inrCell string, usdColIdx, excelRow int, rateCell string, inrVal float64, valuesOnly bool) {
	if valuesOnly || usdColIdx < 0 {
		_ = f.SetCellValue(sheet, inrCell, inrVal)
		return
	}
	usdCell := CellName(usdColIdx+1, excelRow)
	_ = f.SetCellFormula(sheet, inrCell, fmt.Sprintf("ROUND(%s*%s,2)", usdCell, rateCell))
}

// WriteTotalCell writes either a SUM formula or static total value.
func WriteTotalCell(f *excelize.File, sheet string, colNum, startRow, endRow, totalRow int, totalVal float64, enabled, valuesOnly bool, styleID int) {
	if !enabled || colNum <= 0 || endRow < startRow {
		return
	}
	cell := CellName(colNum, totalRow)
	if valuesOnly {
		_ = f.SetCellValue(sheet, cell, totalVal)
	} else {
		_ = f.SetCellFormula(sheet, cell, fmt.Sprintf("SUM(%s:%s)", CellName(colNum, startRow), CellName(colNum, endRow)))
	}
	_ = f.SetCellStyle(sheet, cell, cell, styleID)
}

// ParseExcelDate handles unambiguous strings, native Excel serial dates, and ambiguous slash/dash formats.
func ParseExcelDate(f *excelize.File, sheet, cellRef, formatted string) (time.Time, error) {
	s := strings.TrimSpace(formatted)
	unambiguous := []string{
		"2006-01-02",
		"2006/01/02",
		"2006-01-02 15:04:05",
		"2006-01-02 15:04",
		"02-Jan-2006",
		"2-Jan-2006",
		"02-Jan-06",
		"Jan 2, 2006",
		"January 2, 2006",
	}
	for _, layout := range unambiguous {
		if t, err := time.Parse(layout, s); err == nil {
			return NormalizeUTCDate(t), nil
		}
	}

	if raw, err := f.GetCellValue(sheet, cellRef, excelize.Options{RawCellValue: true}); err == nil {
		raw = strings.TrimSpace(raw)
		if serial, err := strconv.ParseFloat(raw, 64); err == nil && serial >= 1 && serial <= 100000 {
			if t, err := excelize.ExcelDateToTime(serial, false); err == nil {
				return NormalizeUTCDate(t), nil
			}
		}
	}

	ambiguous := []string{
		"02-01-2006",
		"02/01/2006",
		"01/02/2006",
		"01-02-06",
	}
	for _, layout := range ambiguous {
		if t, err := time.Parse(layout, s); err == nil {
			return NormalizeUTCDate(t), nil
		}
	}

	return time.Time{}, fmt.Errorf("cannot parse date %q in cell %s", formatted, cellRef)
}

// NormalizeUTCDate strips time-of-day and normalizes to UTC midnight.
func NormalizeUTCDate(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

// ParseAmount parses currency strings stripping $, commas, USD, and accounting parentheses.
func ParseAmount(raw string) (float64, bool, error) {
	s := strings.TrimSpace(raw)
	if s == "" || s == "-" {
		return 0, false, nil
	}
	neg := false
	if strings.HasPrefix(s, "(") && strings.HasSuffix(s, ")") {
		neg = true
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	s = strings.ReplaceAll(s, ",", "")
	s = strings.ReplaceAll(s, "$", "")
	s = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(strings.ToUpper(s), "USD"), "USD"))
	if s == "" {
		return 0, false, nil
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, false, fmt.Errorf("invalid amount %q: %w", raw, err)
	}
	if neg {
		v = -v
	}
	return v, true, nil
}

// IndianFinancialYear formats a date as "FY YYYY-YY" (Apr 1 - Mar 31).
func IndianFinancialYear(d time.Time) string {
	startYear := d.Year()
	if d.Month() < time.April {
		startYear--
	}
	return fmt.Sprintf("FY %d-%02d", startYear, (startYear+1)%100)
}

// AdvanceTaxPeriod maps a date to one of the 5 Indian Income Tax advance tax buckets.
func AdvanceTaxPeriod(d time.Time) (int, string) {
	m, day := d.Month(), d.Day()
	switch {
	case m >= time.April && (m < time.June || (m == time.June && day <= 15)):
		return 1, "Up to 15 Jun"
	case (m == time.June && day >= 16) || m == time.July || m == time.August || (m == time.September && day <= 15):
		return 2, "16 Jun - 15 Sep"
	case (m == time.September && day >= 16) || m == time.October || m == time.November || (m == time.December && day <= 15):
		return 3, "16 Sep - 15 Dec"
	case (m == time.December && day >= 16) || m == time.January || m == time.February || (m == time.March && day <= 15):
		return 4, "16 Dec - 15 Mar"
	default:
		return 5, "16 Mar - 31 Mar"
	}
}

// FindSheetName returns the actual sheet name matching target case-insensitively, or "".
func FindSheetName(f *excelize.File, target string) string {
	norm := config.NormalizeHeader(target)
	for _, name := range f.GetSheetList() {
		if config.NormalizeHeader(name) == norm {
			return name
		}
	}
	return ""
}

// FindDividendsSheet locates the Foreign source of Income (FSI) sheet, falling back to the legacy
// "Dividends" sheet name when the default sheet name is configured.
func FindDividendsSheet(f *excelize.File, cfg config.Config) string {
	if s := FindSheetName(f, cfg.DividendsSheet); s != "" {
		return s
	}
	if config.NormalizeHeader(cfg.DividendsSheet) == config.NormalizeHeader(config.DefaultConfig().DividendsSheet) {
		return FindSheetName(f, "Dividends")
	}
	return ""
}

// FindHoldingsSheet locates the Foreign Assets (FA) sheet, falling back to the legacy
// "Holdings" sheet name when the default sheet name is configured.
func FindHoldingsSheet(f *excelize.File, cfg config.Config) string {
	if s := FindSheetName(f, cfg.HoldingsSheet); s != "" {
		return s
	}
	if config.NormalizeHeader(cfg.HoldingsSheet) == config.NormalizeHeader(config.DefaultConfig().HoldingsSheet) {
		return FindSheetName(f, "Holdings")
	}
	return ""
}

// FindSectionSheet locates a section's input sheet in f, honoring legacy sheet name aliases for FA and FSI.
func FindSectionSheet(f *excelize.File, sec Section, cfg config.Config) string {
	switch strings.ToLower(sec.ID()) {
	case "foreign-dividends":
		return FindDividendsSheet(f, cfg)
	case "foreign-holdings":
		return FindHoldingsSheet(f, cfg)
	default:
		return FindSheetName(f, sec.InputSheet(cfg))
	}
}

// SheetHasDataRows reports whether sheetName exists in f and contains at least one non-empty,
// non-"Total" data row below row 1.
func SheetHasDataRows(f *excelize.File, sheetName string) bool {
	actual := FindSheetName(f, sheetName)
	if actual == "" {
		return false
	}
	rows, err := f.GetRows(actual)
	if err != nil || len(rows) <= 1 {
		return false
	}
	for i := 1; i < len(rows); i++ {
		if !IsEmptyRow(rows[i]) && !strings.EqualFold(strings.TrimSpace(GetCell(rows[i], 0)), "Total") {
			return true
		}
	}
	return false
}

// BuildHeaderIndex maps normalized header strings to column indices.
func BuildHeaderIndex(header []string) map[string]int {
	m := make(map[string]int, len(header))
	for i, h := range header {
		norm := config.NormalizeHeader(h)
		if norm != "" {
			if _, exists := m[norm]; !exists {
				m[norm] = i
			}
		}
	}
	return m
}

// FindCol returns the index of name in idxMap, or -1 if absent.
func FindCol(idxMap map[string]int, name string) int {
	if strings.TrimSpace(name) == "" {
		return -1
	}
	if idx, ok := idxMap[config.NormalizeHeader(name)]; ok {
		return idx
	}
	return -1
}

// GetCell safely returns row[idx] or "".
func GetCell(row []string, idx int) string {
	if idx < 0 || idx >= len(row) {
		return ""
	}
	return row[idx]
}

// IsEmptyRow returns true when every cell in row is blank.
func IsEmptyRow(row []string) bool {
	for _, c := range row {
		if strings.TrimSpace(c) != "" {
			return false
		}
	}
	return true
}

// CellName converts 1-indexed (col, row) coordinates to an Excel cell reference.
func CellName(col, row int) string {
	name, err := excelize.CoordinatesToCellName(col, row)
	if err != nil {
		panic(err)
	}
	return name
}

// Round2 rounds v to 2 decimal places.
func Round2(v float64) float64 {
	return math.Round(v*100) / 100
}

// DefaultStr returns s if non-empty, else fallback.
func DefaultStr(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}

// RecreateSheet deletes sheet if it exists, then creates a fresh one.
func RecreateSheet(f *excelize.File, sheet string) error {
	if idx, err := f.GetSheetIndex(sheet); err == nil && idx != -1 {
		if err := f.DeleteSheet(sheet); err != nil {
			return err
		}
	}
	_, err := f.NewSheet(sheet)
	return err
}

// ApplyColWidths sets column widths starting at 1-indexed startCol.
func ApplyColWidths(f *excelize.File, sheet string, startCol int, widths []float64) {
	for i, w := range widths {
		col, _ := excelize.ColumnNumberToName(startCol + i)
		_ = f.SetColWidth(sheet, col, col, w)
	}
}

// FreezeHeader freezes row 1 on sheet.
func FreezeHeader(f *excelize.File, sheet string) error {
	return f.SetPanes(sheet, &excelize.Panes{
		Freeze:      true,
		Split:       false,
		XSplit:      0,
		YSplit:      1,
		TopLeftCell: "A2",
		ActivePane:  "bottomLeft",
	})
}

// MustDate parses YYYY-MM-DD or panics (for static template fixtures).
func MustDate(s string) time.Time {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		panic(err)
	}
	return t
}
