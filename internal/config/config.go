package config

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

// Config defines sheet names and column header mappings for structured Excel inputs.
type Config struct {
	TransactionsSheet string           `json:"transactions_sheet"`
	TransactionsCols  TransactionsCols `json:"transactions_cols"`
	DividendsSheet    string           `json:"dividends_sheet"`
	DividendsCols     DividendsCols    `json:"dividends_cols"`
	HoldingsSheet     string           `json:"holdings_sheet"`
	HoldingsCols      HoldingsCols     `json:"holdings_cols"`

	SalarySheet       string           `json:"salary_sheet"`
	SalaryCols        SalaryCols       `json:"salary_cols"`
	OtherSourcesSheet string           `json:"other_sources_sheet"`
	OtherSourcesCols  OtherSourcesCols `json:"other_sources_cols"`
	IndianCGSheet     string           `json:"indian_cg_sheet"`
	IndianCGCols      IndianCGCols     `json:"indian_cg_cols"`
	PresumptiveSheet  string           `json:"presumptive_sheet"`
	PresumptiveCols   PresumptiveCols  `json:"presumptive_cols"`
	BusinessSheet     string           `json:"business_sheet"`
	BusinessCols      BusinessCols     `json:"business_cols"`
}

// TransactionsCols maps logical transaction fields to Excel column headers.
type TransactionsCols struct {
	Date           string `json:"date"`
	Type           string `json:"type"`
	Symbol         string `json:"symbol"`
	EntityName     string `json:"entity_name"`
	Country        string `json:"country"`
	Quantity       string `json:"quantity"`
	PriceUSD       string `json:"price_usd"`
	GrossAmountUSD string `json:"gross_amount_usd"`
	FeesUSD        string `json:"fees_usd"`
	NetAmountUSD   string `json:"net_amount_usd"`
	Notes          string `json:"notes"`
}

// DividendsCols maps logical dividend fields to Excel column headers.
type DividendsCols struct {
	Date             string `json:"date"`
	Symbol           string `json:"symbol"`
	EntityName       string `json:"entity_name"`
	Country          string `json:"country"`
	GrossDividendUSD string `json:"gross_dividend_usd"`
	TaxWithheldUSD   string `json:"tax_withheld_usd"`
	NetDividendUSD   string `json:"net_dividend_usd"`
	Notes            string `json:"notes"`
}

// HoldingsCols maps logical foreign holding (Schedule FA) fields to Excel column headers.
type HoldingsCols struct {
	Symbol               string `json:"symbol"`
	EntityName           string `json:"entity_name"`
	EntityAddress        string `json:"entity_address"`
	Country              string `json:"country"`
	NatureOfInterest     string `json:"nature_of_interest"`
	AcquisitionDate      string `json:"acquisition_date"`
	InitialValueUSD      string `json:"initial_value_usd"`
	PeakDate             string `json:"peak_date"`
	PeakValueUSD         string `json:"peak_value_usd"`
	ClosingDate          string `json:"closing_date"`
	ClosingValueUSD      string `json:"closing_value_usd"`
	GrossDividendsUSD    string `json:"gross_dividends_usd"`
	GrossSaleProceedsUSD string `json:"gross_sale_proceeds_usd"`
}

// SalaryCols maps logical INR Salary fields to Excel column headers.
type SalaryCols struct {
	Source                 string `json:"source"`
	EmployerName           string `json:"employer_name"`
	EmployerTAN            string `json:"employer_tan"`
	FinancialYear          string `json:"financial_year"`
	GrossSalary17_1        string `json:"gross_salary_17_1"`
	Perquisites17_2        string `json:"perquisites_17_2"`
	ProfitsInLieu17_3      string `json:"profits_in_lieu_17_3"`
	ExemptionsSec10        string `json:"exemptions_sec_10"`
	StandardDeduction      string `json:"standard_deduction"`
	EntertainmentAllowance string `json:"entertainment_allowance"`
	ProfessionalTax        string `json:"professional_tax"`
	ChapterVIADeductions   string `json:"chapter_via_deductions"`
	TDSDeducted            string `json:"tds_deducted"`
	Notes                  string `json:"notes"`
}

// OtherSourcesCols maps logical INR Income from Other Sources fields to Excel column headers.
type OtherSourcesCols struct {
	Source          string `json:"source"`
	Category        string `json:"category"`
	PayerName       string `json:"payer_name"`
	PayerTAN        string `json:"payer_tan"`
	SectionCode     string `json:"section_code"`
	Date            string `json:"date"`
	GrossAmountINR  string `json:"gross_amount_inr"`
	TDSDeductedINR  string `json:"tds_deducted_inr"`
	TDSDepositedINR string `json:"tds_deposited_inr"`
	Notes           string `json:"notes"`
}

// IndianCGCols maps logical INR Indian Capital Gains fields to Excel column headers.
type IndianCGCols struct {
	AssetType       string `json:"asset_type"`
	SymbolOrScheme  string `json:"symbol_or_scheme"`
	ISIN            string `json:"isin"`
	Quantity        string `json:"quantity"`
	BuyDate         string `json:"buy_date"`
	SellDate        string `json:"sell_date"`
	BuyValueINR     string `json:"buy_value_inr"`
	SellValueINR    string `json:"sell_value_inr"`
	ExpensesINR     string `json:"expenses_inr"`
	FMV31Jan2018INR string `json:"fmv_31_jan_2018_inr"`
	RealizedGainINR string `json:"realized_gain_inr"`
	GainType        string `json:"gain_type"`
	Broker          string `json:"broker"`
	Notes           string `json:"notes"`
}

// PresumptiveCols maps logical ITR-4 Presumptive Business (Sec 44AD/44ADA/44AE) fields.
type PresumptiveCols struct {
	Section           string `json:"section"`
	BusinessName      string `json:"business_name"`
	NatureOfBusiness  string `json:"nature_of_business"`
	DigitalReceipts   string `json:"digital_receipts"`
	CashReceipts      string `json:"cash_receipts"`
	DeclaredIncomeINR string `json:"declared_income_inr"`
	TDSDeductedINR    string `json:"tds_deducted_inr"`
	Notes             string `json:"notes"`
}

// BusinessCols maps logical ITR-3 Business & Profession (regular books / F&O) fields.
type BusinessCols struct {
	BusinessName      string `json:"business_name"`
	NatureOfBusiness  string `json:"nature_of_business"`
	GrossReceiptsINR  string `json:"gross_receipts_inr"`
	DirectExpensesINR string `json:"direct_expenses_inr"`
	OperatingExpINR   string `json:"operating_expenses_inr"`
	DepreciationINR   string `json:"depreciation_inr"`
	TDSDeductedINR    string `json:"tds_deducted_inr"`
	Notes             string `json:"notes"`
}

// DefaultConfig returns the standard sheet names and column headers.
func DefaultConfig() Config {
	return Config{
		TransactionsSheet: "Transactions",
		TransactionsCols: TransactionsCols{
			Date:           "Date",
			Type:           "Type",
			Symbol:         "Symbol",
			EntityName:     "Entity Name",
			Country:        "Country",
			Quantity:       "Quantity",
			PriceUSD:       "Price (USD)",
			GrossAmountUSD: "Gross Amount (USD)",
			FeesUSD:        "Fees (USD)",
			NetAmountUSD:   "Net Amount (USD)",
			Notes:          "Notes",
		},
		DividendsSheet: "Dividends",
		DividendsCols: DividendsCols{
			Date:             "Date",
			Symbol:           "Symbol",
			EntityName:       "Entity Name",
			Country:          "Country",
			GrossDividendUSD: "Gross Dividend (USD)",
			TaxWithheldUSD:   "Tax Withheld (USD)",
			NetDividendUSD:   "Net Dividend (USD)",
			Notes:            "Notes",
		},
		HoldingsSheet: "Holdings",
		HoldingsCols: HoldingsCols{
			Symbol:               "Symbol",
			EntityName:           "Entity Name",
			EntityAddress:        "Entity Address",
			Country:              "Country",
			NatureOfInterest:     "Nature of Interest",
			AcquisitionDate:      "Date of Acquisition",
			InitialValueUSD:      "Initial Value (USD)",
			PeakDate:             "Peak Date",
			PeakValueUSD:         "Peak Value (USD)",
			ClosingDate:          "Closing Date",
			ClosingValueUSD:      "Closing Value (USD)",
			GrossDividendsUSD:    "Gross Dividends Paid (USD)",
			GrossSaleProceedsUSD: "Gross Sale Proceeds (USD)",
		},
		SalarySheet: "Salary",
		SalaryCols: SalaryCols{
			Source:                 "Source",
			EmployerName:           "Employer Name",
			EmployerTAN:            "Employer TAN",
			FinancialYear:          "Financial Year",
			GrossSalary17_1:        "Gross Salary 17(1) (INR)",
			Perquisites17_2:        "Perquisites 17(2) (INR)",
			ProfitsInLieu17_3:      "Profits in Lieu 17(3) (INR)",
			ExemptionsSec10:        "Exemptions Sec 10 (INR)",
			StandardDeduction:      "Standard Deduction 16(ia) (INR)",
			EntertainmentAllowance: "Entertainment Allow. 16(ii) (INR)",
			ProfessionalTax:        "Professional Tax 16(iii) (INR)",
			ChapterVIADeductions:   "Chapter VI-A Deductions (INR)",
			TDSDeducted:            "TDS Deducted 192 (INR)",
			Notes:                  "Notes",
		},
		OtherSourcesSheet: "Other Sources",
		OtherSourcesCols: OtherSourcesCols{
			Source:          "Source",
			Category:        "Category",
			PayerName:       "Payer / Bank Name",
			PayerTAN:        "Payer TAN",
			SectionCode:     "Section",
			Date:            "Date",
			GrossAmountINR:  "Gross Amount (INR)",
			TDSDeductedINR:  "TDS Deducted (INR)",
			TDSDepositedINR: "TDS Deposited (INR)",
			Notes:           "Notes",
		},
		IndianCGSheet: "Indian Capital Gains",
		IndianCGCols: IndianCGCols{
			AssetType:       "Asset Type",
			SymbolOrScheme:  "Symbol / Scheme Name",
			ISIN:            "ISIN",
			Quantity:        "Quantity",
			BuyDate:         "Buy Date",
			SellDate:        "Sell Date",
			BuyValueINR:     "Buy Value (INR)",
			SellValueINR:    "Sell Value (INR)",
			ExpensesINR:     "Expenses (INR)",
			FMV31Jan2018INR: "FMV 31-Jan-2018 (INR)",
			RealizedGainINR: "Realized Gain/Loss (INR)",
			GainType:        "Gain Type",
			Broker:          "Broker",
			Notes:           "Notes",
		},
		PresumptiveSheet: "Presumptive Business",
		PresumptiveCols: PresumptiveCols{
			Section:           "Section",
			BusinessName:      "Business / Profession Name",
			NatureOfBusiness:  "Nature of Business",
			DigitalReceipts:   "Digital Receipts (INR)",
			CashReceipts:      "Cash / Non-Digital Receipts (INR)",
			DeclaredIncomeINR: "Declared Presumptive Income (INR)",
			TDSDeductedINR:    "TDS Deducted (INR)",
			Notes:             "Notes",
		},
		BusinessSheet: "Business & Profession",
		BusinessCols: BusinessCols{
			BusinessName:      "Business / Profession Name",
			NatureOfBusiness:  "Nature of Business",
			GrossReceiptsINR:  "Gross Receipts / Turnover (INR)",
			DirectExpensesINR: "Direct Expenses (INR)",
			OperatingExpINR:   "Operating Expenses (INR)",
			DepreciationINR:   "Depreciation (INR)",
			TDSDeductedINR:    "TDS Deducted (INR)",
			Notes:             "Notes",
		},
	}
}

// LoadConfig reads a JSON configuration file and merges any non-empty fields onto DefaultConfig.
func LoadConfig(path string) (Config, error) {
	cfg := DefaultConfig()
	if strings.TrimSpace(path) == "" {
		return cfg, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return cfg, fmt.Errorf("read config %q: %w", path, err)
	}
	var override Config
	if err := json.Unmarshal(data, &override); err != nil {
		return cfg, fmt.Errorf("parse config %q: %w", path, err)
	}
	mergeConfig(&cfg, override)
	return cfg, nil
}

// NormalizeHeader lowercases, trims, and collapses internal whitespace for resilient matching.
func NormalizeHeader(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(s), " "))
}

func mergeConfig(dst *Config, src Config) {
	setIfNotEmpty(&dst.TransactionsSheet, src.TransactionsSheet)
	setIfNotEmpty(&dst.TransactionsCols.Date, src.TransactionsCols.Date)
	setIfNotEmpty(&dst.TransactionsCols.Type, src.TransactionsCols.Type)
	setIfNotEmpty(&dst.TransactionsCols.Symbol, src.TransactionsCols.Symbol)
	setIfNotEmpty(&dst.TransactionsCols.EntityName, src.TransactionsCols.EntityName)
	setIfNotEmpty(&dst.TransactionsCols.Country, src.TransactionsCols.Country)
	setIfNotEmpty(&dst.TransactionsCols.Quantity, src.TransactionsCols.Quantity)
	setIfNotEmpty(&dst.TransactionsCols.PriceUSD, src.TransactionsCols.PriceUSD)
	setIfNotEmpty(&dst.TransactionsCols.GrossAmountUSD, src.TransactionsCols.GrossAmountUSD)
	setIfNotEmpty(&dst.TransactionsCols.FeesUSD, src.TransactionsCols.FeesUSD)
	setIfNotEmpty(&dst.TransactionsCols.NetAmountUSD, src.TransactionsCols.NetAmountUSD)
	setIfNotEmpty(&dst.TransactionsCols.Notes, src.TransactionsCols.Notes)

	setIfNotEmpty(&dst.DividendsSheet, src.DividendsSheet)
	setIfNotEmpty(&dst.DividendsCols.Date, src.DividendsCols.Date)
	setIfNotEmpty(&dst.DividendsCols.Symbol, src.DividendsCols.Symbol)
	setIfNotEmpty(&dst.DividendsCols.EntityName, src.DividendsCols.EntityName)
	setIfNotEmpty(&dst.DividendsCols.Country, src.DividendsCols.Country)
	setIfNotEmpty(&dst.DividendsCols.GrossDividendUSD, src.DividendsCols.GrossDividendUSD)
	setIfNotEmpty(&dst.DividendsCols.TaxWithheldUSD, src.DividendsCols.TaxWithheldUSD)
	setIfNotEmpty(&dst.DividendsCols.NetDividendUSD, src.DividendsCols.NetDividendUSD)
	setIfNotEmpty(&dst.DividendsCols.Notes, src.DividendsCols.Notes)

	setIfNotEmpty(&dst.HoldingsSheet, src.HoldingsSheet)
	setIfNotEmpty(&dst.HoldingsCols.Symbol, src.HoldingsCols.Symbol)
	setIfNotEmpty(&dst.HoldingsCols.EntityName, src.HoldingsCols.EntityName)
	setIfNotEmpty(&dst.HoldingsCols.EntityAddress, src.HoldingsCols.EntityAddress)
	setIfNotEmpty(&dst.HoldingsCols.Country, src.HoldingsCols.Country)
	setIfNotEmpty(&dst.HoldingsCols.NatureOfInterest, src.HoldingsCols.NatureOfInterest)
	setIfNotEmpty(&dst.HoldingsCols.AcquisitionDate, src.HoldingsCols.AcquisitionDate)
	setIfNotEmpty(&dst.HoldingsCols.InitialValueUSD, src.HoldingsCols.InitialValueUSD)
	setIfNotEmpty(&dst.HoldingsCols.PeakDate, src.HoldingsCols.PeakDate)
	setIfNotEmpty(&dst.HoldingsCols.PeakValueUSD, src.HoldingsCols.PeakValueUSD)
	setIfNotEmpty(&dst.HoldingsCols.ClosingDate, src.HoldingsCols.ClosingDate)
	setIfNotEmpty(&dst.HoldingsCols.ClosingValueUSD, src.HoldingsCols.ClosingValueUSD)
	setIfNotEmpty(&dst.HoldingsCols.GrossDividendsUSD, src.HoldingsCols.GrossDividendsUSD)
	setIfNotEmpty(&dst.HoldingsCols.GrossSaleProceedsUSD, src.HoldingsCols.GrossSaleProceedsUSD)

	setIfNotEmpty(&dst.SalarySheet, src.SalarySheet)
	setIfNotEmpty(&dst.SalaryCols.Source, src.SalaryCols.Source)
	setIfNotEmpty(&dst.SalaryCols.EmployerName, src.SalaryCols.EmployerName)
	setIfNotEmpty(&dst.SalaryCols.EmployerTAN, src.SalaryCols.EmployerTAN)
	setIfNotEmpty(&dst.SalaryCols.FinancialYear, src.SalaryCols.FinancialYear)
	setIfNotEmpty(&dst.SalaryCols.GrossSalary17_1, src.SalaryCols.GrossSalary17_1)
	setIfNotEmpty(&dst.SalaryCols.Perquisites17_2, src.SalaryCols.Perquisites17_2)
	setIfNotEmpty(&dst.SalaryCols.ProfitsInLieu17_3, src.SalaryCols.ProfitsInLieu17_3)
	setIfNotEmpty(&dst.SalaryCols.ExemptionsSec10, src.SalaryCols.ExemptionsSec10)
	setIfNotEmpty(&dst.SalaryCols.StandardDeduction, src.SalaryCols.StandardDeduction)
	setIfNotEmpty(&dst.SalaryCols.EntertainmentAllowance, src.SalaryCols.EntertainmentAllowance)
	setIfNotEmpty(&dst.SalaryCols.ProfessionalTax, src.SalaryCols.ProfessionalTax)
	setIfNotEmpty(&dst.SalaryCols.ChapterVIADeductions, src.SalaryCols.ChapterVIADeductions)
	setIfNotEmpty(&dst.SalaryCols.TDSDeducted, src.SalaryCols.TDSDeducted)
	setIfNotEmpty(&dst.SalaryCols.Notes, src.SalaryCols.Notes)

	setIfNotEmpty(&dst.OtherSourcesSheet, src.OtherSourcesSheet)
	setIfNotEmpty(&dst.OtherSourcesCols.Source, src.OtherSourcesCols.Source)
	setIfNotEmpty(&dst.OtherSourcesCols.Category, src.OtherSourcesCols.Category)
	setIfNotEmpty(&dst.OtherSourcesCols.PayerName, src.OtherSourcesCols.PayerName)
	setIfNotEmpty(&dst.OtherSourcesCols.PayerTAN, src.OtherSourcesCols.PayerTAN)
	setIfNotEmpty(&dst.OtherSourcesCols.SectionCode, src.OtherSourcesCols.SectionCode)
	setIfNotEmpty(&dst.OtherSourcesCols.Date, src.OtherSourcesCols.Date)
	setIfNotEmpty(&dst.OtherSourcesCols.GrossAmountINR, src.OtherSourcesCols.GrossAmountINR)
	setIfNotEmpty(&dst.OtherSourcesCols.TDSDeductedINR, src.OtherSourcesCols.TDSDeductedINR)
	setIfNotEmpty(&dst.OtherSourcesCols.TDSDepositedINR, src.OtherSourcesCols.TDSDepositedINR)
	setIfNotEmpty(&dst.OtherSourcesCols.Notes, src.OtherSourcesCols.Notes)

	setIfNotEmpty(&dst.IndianCGSheet, src.IndianCGSheet)
	setIfNotEmpty(&dst.IndianCGCols.AssetType, src.IndianCGCols.AssetType)
	setIfNotEmpty(&dst.IndianCGCols.SymbolOrScheme, src.IndianCGCols.SymbolOrScheme)
	setIfNotEmpty(&dst.IndianCGCols.ISIN, src.IndianCGCols.ISIN)
	setIfNotEmpty(&dst.IndianCGCols.Quantity, src.IndianCGCols.Quantity)
	setIfNotEmpty(&dst.IndianCGCols.BuyDate, src.IndianCGCols.BuyDate)
	setIfNotEmpty(&dst.IndianCGCols.SellDate, src.IndianCGCols.SellDate)
	setIfNotEmpty(&dst.IndianCGCols.BuyValueINR, src.IndianCGCols.BuyValueINR)
	setIfNotEmpty(&dst.IndianCGCols.SellValueINR, src.IndianCGCols.SellValueINR)
	setIfNotEmpty(&dst.IndianCGCols.ExpensesINR, src.IndianCGCols.ExpensesINR)
	setIfNotEmpty(&dst.IndianCGCols.FMV31Jan2018INR, src.IndianCGCols.FMV31Jan2018INR)
	setIfNotEmpty(&dst.IndianCGCols.RealizedGainINR, src.IndianCGCols.RealizedGainINR)
	setIfNotEmpty(&dst.IndianCGCols.GainType, src.IndianCGCols.GainType)
	setIfNotEmpty(&dst.IndianCGCols.Broker, src.IndianCGCols.Broker)
	setIfNotEmpty(&dst.IndianCGCols.Notes, src.IndianCGCols.Notes)

	setIfNotEmpty(&dst.PresumptiveSheet, src.PresumptiveSheet)
	setIfNotEmpty(&dst.PresumptiveCols.Section, src.PresumptiveCols.Section)
	setIfNotEmpty(&dst.PresumptiveCols.BusinessName, src.PresumptiveCols.BusinessName)
	setIfNotEmpty(&dst.PresumptiveCols.NatureOfBusiness, src.PresumptiveCols.NatureOfBusiness)
	setIfNotEmpty(&dst.PresumptiveCols.DigitalReceipts, src.PresumptiveCols.DigitalReceipts)
	setIfNotEmpty(&dst.PresumptiveCols.CashReceipts, src.PresumptiveCols.CashReceipts)
	setIfNotEmpty(&dst.PresumptiveCols.DeclaredIncomeINR, src.PresumptiveCols.DeclaredIncomeINR)
	setIfNotEmpty(&dst.PresumptiveCols.TDSDeductedINR, src.PresumptiveCols.TDSDeductedINR)
	setIfNotEmpty(&dst.PresumptiveCols.Notes, src.PresumptiveCols.Notes)

	setIfNotEmpty(&dst.BusinessSheet, src.BusinessSheet)
	setIfNotEmpty(&dst.BusinessCols.BusinessName, src.BusinessCols.BusinessName)
	setIfNotEmpty(&dst.BusinessCols.NatureOfBusiness, src.BusinessCols.NatureOfBusiness)
	setIfNotEmpty(&dst.BusinessCols.GrossReceiptsINR, src.BusinessCols.GrossReceiptsINR)
	setIfNotEmpty(&dst.BusinessCols.DirectExpensesINR, src.BusinessCols.DirectExpensesINR)
	setIfNotEmpty(&dst.BusinessCols.OperatingExpINR, src.BusinessCols.OperatingExpINR)
	setIfNotEmpty(&dst.BusinessCols.DepreciationINR, src.BusinessCols.DepreciationINR)
	setIfNotEmpty(&dst.BusinessCols.TDSDeductedINR, src.BusinessCols.TDSDeductedINR)
	setIfNotEmpty(&dst.BusinessCols.Notes, src.BusinessCols.Notes)
}

func setIfNotEmpty(dst *string, val string) {
	if strings.TrimSpace(val) != "" {
		*dst = strings.TrimSpace(val)
	}
}
