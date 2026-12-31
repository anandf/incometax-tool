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
	HousePropertySheet string          `json:"house_property_sheet"`
	HousePropertyCols  HousePropertyCols `json:"house_property_cols"`
	OtherSourcesSheet string           `json:"other_sources_sheet"`
	OtherSourcesCols  OtherSourcesCols `json:"other_sources_cols"`
	IndianCGSheet      string            `json:"indian_cg_sheet"`
	IndianCGCols       IndianCGCols      `json:"indian_cg_cols"`
	OtherAssetsCGSheet string            `json:"other_assets_cg_sheet"`
	OtherAssetsCGCols  OtherAssetsCGCols `json:"other_assets_cg_cols"`
	VDASheet               string                `json:"vda_sheet"`
	VDACols                VDACols               `json:"vda_cols"`
	DeductionsVIASheet     string                `json:"deductions_via_sheet"`
	DeductionsVIACols      DeductionsVIACols     `json:"deductions_via_cols"`
	ExemptIncomeSheet      string                `json:"exempt_income_sheet"`
	ExemptIncomeCols       ExemptIncomeCols      `json:"exempt_income_cols"`
	AssetsLiabilitiesSheet string                `json:"assets_liabilities_sheet"`
	AssetsLiabilitiesCols  AssetsLiabilitiesCols `json:"assets_liabilities_cols"`
	CarryForwardLossSheet  string                `json:"carry_forward_loss_sheet"`
	CarryForwardLossCols   CarryForwardLossCols  `json:"carry_forward_loss_cols"`
	TaxPaymentsSheet       string                `json:"tax_payments_sheet"`
	TaxPaymentsCols        TaxPaymentsCols       `json:"tax_payments_cols"`
	PresumptiveSheet       string                `json:"presumptive_sheet"`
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

// DividendsCols maps logical Foreign source of Income (FSI) fields to Excel column headers.
type DividendsCols struct {
	Date               string `json:"date"`
	Symbol             string `json:"symbol"`
	EntityName         string `json:"entity_name"`
	Country            string `json:"country"`
	CountryCode        string `json:"country_code"`
	TaxpayerID         string `json:"taxpayer_id"`
	IncomeHead         string `json:"income_head"`
	ArticleDTAA        string `json:"article_dtaa"`
	ReliefSection      string `json:"relief_section"`
	GrossDividendUSD   string `json:"gross_dividend_usd"`
	TaxWithheldUSD     string `json:"tax_withheld_usd"`
	NetDividendUSD     string `json:"net_dividend_usd"`
	TaxPayableIndiaINR string `json:"tax_payable_india_inr"`
	Notes              string `json:"notes"`
}

// HoldingsCols maps logical Foreign Assets (FA) fields to Excel column headers.
type HoldingsCols struct {
	Symbol               string `json:"symbol"`
	EntityName           string `json:"entity_name"`
	EntityAddress        string `json:"entity_address"`
	ZipCode              string `json:"zip_code"`
	Country              string `json:"country"`
	CountryCode          string `json:"country_code"`
	NatureOfInterest     string `json:"nature_of_interest"`
	OwnerStatus          string `json:"owner_status"`
	ForeignAccountNumber string `json:"foreign_account_number"`
	AcquisitionDate      string `json:"acquisition_date"`
	InitialValueUSD      string `json:"initial_value_usd"`
	PeakDate             string `json:"peak_date"`
	PeakValueUSD         string `json:"peak_value_usd"`
	ClosingDate          string `json:"closing_date"`
	ClosingValueUSD      string `json:"closing_value_usd"`
	GrossInterestUSD     string `json:"gross_interest_usd"`
	GrossDividendsUSD    string `json:"gross_dividends_usd"`
	GrossSaleProceedsUSD string `json:"gross_sale_proceeds_usd"`
	Notes                string `json:"notes"`
}

// SalaryCols maps logical INR Salary fields to Excel column headers.
type SalaryCols struct {
	Source                 string `json:"source"`
	EmployerName           string `json:"employer_name"`
	EmployerTAN            string `json:"employer_tan"`
	NatureOfEmployment     string `json:"nature_of_employment"`
	EmployerAddress        string `json:"employer_address"`
	EmployerCity           string `json:"employer_city"`
	EmployerStateCode      string `json:"employer_state_code"`
	EmployerPinCode        string `json:"employer_pin_code"`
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

// HousePropertyCols maps logical INR House Property (Schedule HP) fields to Excel column headers.
type HousePropertyCols struct {
	PropertyType       string `json:"property_type"`
	PropertyOwner      string `json:"property_owner"`
	Address            string `json:"address"`
	City               string `json:"city"`
	StateCode          string `json:"state_code"`
	CountryCode        string `json:"country_code"`
	PinCode            string `json:"pin_code"`
	CoOwned            string `json:"co_owned"`
	OwnerSharePct      string `json:"owner_share_pct"`
	CoOwnerName        string `json:"co_owner_name"`
	CoOwnerPAN         string `json:"co_owner_pan"`
	CoOwnerSharePct    string `json:"co_owner_share_pct"`
	TenantName         string `json:"tenant_name"`
	TenantPAN          string `json:"tenant_pan"`
	GrossRentINR       string `json:"gross_rent_inr"`
	UnrealizedRentINR  string `json:"unrealized_rent_inr"`
	MunicipalTaxINR    string `json:"municipal_tax_inr"`
	LoanTakenFrom      string `json:"loan_taken_from"`
	LenderName         string `json:"lender_name"`
	LoanAccountNo      string `json:"loan_account_no"`
	LoanDate           string `json:"loan_date"`
	TotalLoanINR       string `json:"total_loan_inr"`
	OutstandingLoanINR string `json:"outstanding_loan_inr"`
	Interest24bINR     string `json:"interest_24b_inr"`
	ArrearsRentINR     string `json:"arrears_rent_inr"`
	Notes              string `json:"notes"`
}

// DeductionsVIACols maps logical INR Chapter VI-A Deductions (Schedule VI-A / 80D) fields to Excel column headers.
type DeductionsVIACols struct {
	Section        string `json:"section"`
	SubCategory    string `json:"sub_category"`
	Description    string `json:"description"`
	Identifier     string `json:"identifier"`
	ClaimedINR     string `json:"claimed_inr"`
	EligibleCapINR string `json:"eligible_cap_inr"`
	Notes          string `json:"notes"`
}

// ExemptIncomeCols maps logical INR Schedule EI (Exempt Income) fields to Excel column headers.
type ExemptIncomeCols struct {
	Category       string `json:"category"`
	Description    string `json:"description"`
	GrossAmountINR string `json:"gross_amount_inr"`
	ExpenditureINR string `json:"expenditure_inr"`
	CountryCode    string `json:"country_code"`
	ArticleDTAA    string `json:"article_dtaa"`
	Notes          string `json:"notes"`
}

// CarryForwardLossCols maps logical INR Schedule CFL (Carry Forward Losses) fields to Excel column headers.
type CarryForwardLossCols struct {
	AssessmentYear    string `json:"assessment_year"`
	DateOfFiling      string `json:"date_of_filing"`
	HousePropertyLoss string `json:"house_property_loss"`
	STCGLoss          string `json:"stcg_loss"`
	LTCGLoss          string `json:"ltcg_loss"`
	RaceHorseLoss     string `json:"race_horse_loss"`
	Notes             string `json:"notes"`
}

// TaxPaymentsCols maps logical INR Schedule IT (Advance Tax & Self-Assessment Tax) fields to Excel column headers.
type TaxPaymentsCols struct {
	PaymentType   string `json:"payment_type"`
	BSRCode       string `json:"bsr_code"`
	DateOfDeposit string `json:"date_of_deposit"`
	ChallanSerial string `json:"challan_serial"`
	AmountINR     string `json:"amount_inr"`
	BankName      string `json:"bank_name"`
	Notes         string `json:"notes"`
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

// IndianCGCols maps logical INR Indian Capital Gains (Equity & MF - Sec 111A/112A) fields to Excel column headers.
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

// OtherAssetsCGCols maps logical INR Capital Gains u/s 112 (Real Estate / Property / Gold / Unlisted Assets) fields.
type OtherAssetsCGCols struct {
	AssetType            string `json:"asset_type"`
	AssetDescription     string `json:"asset_description"`
	AcquisitionDate      string `json:"acquisition_date"`
	SaleDate             string `json:"sale_date"`
	SaleConsiderationINR string `json:"sale_consideration_inr"`
	StampDutyValueINR    string `json:"stamp_duty_value_inr"`
	CostOfAcquisitionINR string `json:"cost_of_acquisition_inr"`
	CostOfImprovementINR string `json:"cost_of_improvement_inr"`
	TransferExpensesINR  string `json:"transfer_expenses_inr"`
	IndexedCostINR       string `json:"indexed_cost_inr"`
	ExemptionSection     string `json:"exemption_section"`
	ExemptionClaimedINR  string `json:"exemption_claimed_inr"`
	BuyerName            string `json:"buyer_name"`
	BuyerPAN             string `json:"buyer_pan"`
	PropertyAddress      string `json:"property_address"`
	Notes                string `json:"notes"`
}

// VDACols maps logical INR Virtual Digital Assets (Schedule VDA / Sec 115BBH) fields.
type VDACols struct {
	AssetName            string `json:"asset_name"`
	AssetDescription     string `json:"asset_description"`
	ExchangeOrWallet     string `json:"exchange_or_wallet"`
	Quantity             string `json:"quantity"`
	AcquisitionDate      string `json:"acquisition_date"`
	TransferDate         string `json:"transfer_date"`
	HeadOfIncome         string `json:"head_of_income"`
	CostOfAcquisitionINR string `json:"cost_of_acquisition_inr"`
	SaleConsiderationINR string `json:"sale_consideration_inr"`
	TDSDeducted194SINR   string `json:"tds_deducted_194s_inr"`
	Notes                string `json:"notes"`
}

// AssetsLiabilitiesCols maps logical INR Schedule AL (Assets & Liabilities at end of year) fields.
type AssetsLiabilitiesCols struct {
	Category        string `json:"category"`
	AssetType       string `json:"asset_type"`
	Description     string `json:"description"`
	Address         string `json:"address"`
	City            string `json:"city"`
	StateCode       string `json:"state_code"`
	PinCode         string `json:"pin_code"`
	CostOrAmountINR string `json:"cost_or_amount_inr"`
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
		DividendsSheet: "Foreign source of Income (FSI)",
		DividendsCols: DividendsCols{
			Date:               "Date",
			Symbol:             "Symbol",
			EntityName:         "Entity Name",
			Country:            "Country",
			CountryCode:        "Country Code",
			TaxpayerID:         "Taxpayer ID (TIN)",
			IncomeHead:         "Income Head",
			ArticleDTAA:        "DTAA Article",
			ReliefSection:      "Relief Section",
			GrossDividendUSD:   "Gross Dividend (USD)",
			TaxWithheldUSD:     "Tax Withheld (USD)",
			NetDividendUSD:     "Net Dividend (USD)",
			TaxPayableIndiaINR: "Tax Payable in India (INR)",
			Notes:              "Notes",
		},
		HoldingsSheet: "Foreign Assets (FA)",
		HoldingsCols: HoldingsCols{
			Symbol:               "Symbol",
			EntityName:           "Entity Name",
			EntityAddress:        "Entity Address",
			ZipCode:              "ZIP Code",
			Country:              "Country",
			CountryCode:          "Country Code",
			NatureOfInterest:     "Nature of Interest",
			OwnerStatus:          "Owner Status",
			ForeignAccountNumber: "Foreign Account Number",
			AcquisitionDate:      "Date of Acquisition",
			InitialValueUSD:      "Initial Value (USD)",
			PeakDate:             "Peak Date",
			PeakValueUSD:         "Peak Value (USD)",
			ClosingDate:          "Closing Date",
			ClosingValueUSD:      "Closing Value (USD)",
			GrossInterestUSD:     "Gross Interest Accrued (USD)",
			GrossDividendsUSD:    "Gross Dividends Paid (USD)",
			GrossSaleProceedsUSD: "Gross Sale Proceeds (USD)",
			Notes:                "Notes",
		},
		SalarySheet: "Salary",
		SalaryCols: SalaryCols{
			Source:                 "Source",
			EmployerName:           "Employer Name",
			EmployerTAN:            "Employer TAN",
			NatureOfEmployment:     "Nature of Employment",
			EmployerAddress:        "Employer Address",
			EmployerCity:           "Employer City",
			EmployerStateCode:      "Employer State Code",
			EmployerPinCode:        "Employer PIN Code",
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
		HousePropertySheet: "House Property",
		HousePropertyCols: HousePropertyCols{
			PropertyType:       "Property Type (S/L/D)",
			PropertyOwner:      "Owner (SE/MI/SP/OT)",
			Address:            "Property Address",
			City:               "City",
			StateCode:          "State Code",
			CountryCode:        "Country Code",
			PinCode:            "PIN Code",
			CoOwned:            "Co-Owned (YES/NO)",
			OwnerSharePct:      "Assessee Share (%)",
			CoOwnerName:        "Co-Owner Name",
			CoOwnerPAN:         "Co-Owner PAN",
			CoOwnerSharePct:    "Co-Owner Share (%)",
			TenantName:         "Tenant Name",
			TenantPAN:          "Tenant PAN",
			GrossRentINR:       "Gross Rent (INR)",
			UnrealizedRentINR:  "Unrealized Rent (INR)",
			MunicipalTaxINR:    "Municipal Tax (INR)",
			LoanTakenFrom:      "Loan From (B/I)",
			LenderName:         "Lender / Bank Name",
			LoanAccountNo:      "Loan Account No",
			LoanDate:           "Loan Sanction Date",
			TotalLoanINR:       "Total Loan (INR)",
			OutstandingLoanINR: "Outstanding Loan (INR)",
			Interest24bINR:     "Interest u/s 24(b) (INR)",
			ArrearsRentINR:     "Arrears Rent Received (INR)",
			Notes:              "Notes",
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
		OtherAssetsCGSheet: "Property & Other CG (112)",
		OtherAssetsCGCols: OtherAssetsCGCols{
			AssetType:            "Asset Type",
			AssetDescription:     "Asset Description",
			AcquisitionDate:      "Date of Acquisition",
			SaleDate:             "Date of Sale",
			SaleConsiderationINR: "Sale Consideration (INR)",
			StampDutyValueINR:    "Stamp Duty Value (INR)",
			CostOfAcquisitionINR: "Cost of Acquisition (INR)",
			CostOfImprovementINR: "Cost of Improvement (INR)",
			TransferExpensesINR:  "Transfer Expenses (INR)",
			IndexedCostINR:       "Indexed Cost (INR)",
			ExemptionSection:     "Exemption Section",
			ExemptionClaimedINR:  "Exemption Claimed (INR)",
			BuyerName:            "Buyer Name",
			BuyerPAN:             "Buyer PAN",
			PropertyAddress:      "Property Address",
			Notes:                "Notes",
		},
		VDASheet: "VDA (Crypto & NFTs)",
		VDACols: VDACols{
			AssetName:            "Asset / Token",
			AssetDescription:     "Asset Description",
			ExchangeOrWallet:     "Exchange / Wallet",
			Quantity:             "Quantity",
			AcquisitionDate:      "Date of Acquisition",
			TransferDate:         "Date of Transfer",
			HeadOfIncome:         "Head of Income",
			CostOfAcquisitionINR: "Cost of Acquisition (INR)",
			SaleConsiderationINR: "Sale Consideration (INR)",
			TDSDeducted194SINR:   "TDS Deducted 194S (INR)",
			Notes:                "Notes",
		},
		DeductionsVIASheet: "Chapter VI-A Deductions",
		DeductionsVIACols: DeductionsVIACols{
			Section:        "Section",
			SubCategory:    "Sub-Category / Flag",
			Description:    "Description",
			Identifier:     "Policy / PRAN / Loan ID",
			ClaimedINR:     "Amount Claimed (INR)",
			EligibleCapINR: "Statutory Cap (INR)",
			Notes:          "Notes",
		},
		ExemptIncomeSheet: "Exempt Income (EI)",
		ExemptIncomeCols: ExemptIncomeCols{
			Category:       "Category",
			Description:    "Description",
			GrossAmountINR: "Gross Amount (INR)",
			ExpenditureINR: "Expenditure (INR)",
			CountryCode:    "Country Code",
			ArticleDTAA:    "DTAA Article",
			Notes:          "Notes",
		},
		AssetsLiabilitiesSheet: "Assets & Liabilities (AL)",
		AssetsLiabilitiesCols: AssetsLiabilitiesCols{
			Category:        "Category",
			AssetType:       "Asset / Liability Type",
			Description:     "Description",
			Address:         "Address",
			City:            "City",
			StateCode:       "State Code",
			PinCode:         "PIN Code",
			CostOrAmountINR: "Cost / Amount (INR)",
			Notes:           "Notes",
		},
		CarryForwardLossSheet: "Carry Forward Losses (CFL)",
		CarryForwardLossCols: CarryForwardLossCols{
			AssessmentYear:    "Assessment Year",
			DateOfFiling:      "Date of Filing",
			HousePropertyLoss: "House Property Loss (INR)",
			STCGLoss:          "STCG Loss (INR)",
			LTCGLoss:          "LTCG Loss (INR)",
			RaceHorseLoss:     "Race Horse Loss (INR)",
			Notes:             "Notes",
		},
		TaxPaymentsSheet: "Tax Payments (IT)",
		TaxPaymentsCols: TaxPaymentsCols{
			PaymentType:   "Payment Type",
			BSRCode:       "BSR Code",
			DateOfDeposit: "Date of Deposit",
			ChallanSerial: "Challan Serial No",
			AmountINR:     "Amount (INR)",
			BankName:      "Bank Name",
			Notes:         "Notes",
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
	setIfNotEmpty(&dst.DividendsCols.CountryCode, src.DividendsCols.CountryCode)
	setIfNotEmpty(&dst.DividendsCols.TaxpayerID, src.DividendsCols.TaxpayerID)
	setIfNotEmpty(&dst.DividendsCols.IncomeHead, src.DividendsCols.IncomeHead)
	setIfNotEmpty(&dst.DividendsCols.ArticleDTAA, src.DividendsCols.ArticleDTAA)
	setIfNotEmpty(&dst.DividendsCols.ReliefSection, src.DividendsCols.ReliefSection)
	setIfNotEmpty(&dst.DividendsCols.GrossDividendUSD, src.DividendsCols.GrossDividendUSD)
	setIfNotEmpty(&dst.DividendsCols.TaxWithheldUSD, src.DividendsCols.TaxWithheldUSD)
	setIfNotEmpty(&dst.DividendsCols.NetDividendUSD, src.DividendsCols.NetDividendUSD)
	setIfNotEmpty(&dst.DividendsCols.TaxPayableIndiaINR, src.DividendsCols.TaxPayableIndiaINR)
	setIfNotEmpty(&dst.DividendsCols.Notes, src.DividendsCols.Notes)

	setIfNotEmpty(&dst.HoldingsSheet, src.HoldingsSheet)
	setIfNotEmpty(&dst.HoldingsCols.Symbol, src.HoldingsCols.Symbol)
	setIfNotEmpty(&dst.HoldingsCols.EntityName, src.HoldingsCols.EntityName)
	setIfNotEmpty(&dst.HoldingsCols.EntityAddress, src.HoldingsCols.EntityAddress)
	setIfNotEmpty(&dst.HoldingsCols.ZipCode, src.HoldingsCols.ZipCode)
	setIfNotEmpty(&dst.HoldingsCols.Country, src.HoldingsCols.Country)
	setIfNotEmpty(&dst.HoldingsCols.CountryCode, src.HoldingsCols.CountryCode)
	setIfNotEmpty(&dst.HoldingsCols.NatureOfInterest, src.HoldingsCols.NatureOfInterest)
	setIfNotEmpty(&dst.HoldingsCols.OwnerStatus, src.HoldingsCols.OwnerStatus)
	setIfNotEmpty(&dst.HoldingsCols.ForeignAccountNumber, src.HoldingsCols.ForeignAccountNumber)
	setIfNotEmpty(&dst.HoldingsCols.AcquisitionDate, src.HoldingsCols.AcquisitionDate)
	setIfNotEmpty(&dst.HoldingsCols.InitialValueUSD, src.HoldingsCols.InitialValueUSD)
	setIfNotEmpty(&dst.HoldingsCols.PeakDate, src.HoldingsCols.PeakDate)
	setIfNotEmpty(&dst.HoldingsCols.PeakValueUSD, src.HoldingsCols.PeakValueUSD)
	setIfNotEmpty(&dst.HoldingsCols.ClosingDate, src.HoldingsCols.ClosingDate)
	setIfNotEmpty(&dst.HoldingsCols.ClosingValueUSD, src.HoldingsCols.ClosingValueUSD)
	setIfNotEmpty(&dst.HoldingsCols.GrossInterestUSD, src.HoldingsCols.GrossInterestUSD)
	setIfNotEmpty(&dst.HoldingsCols.GrossDividendsUSD, src.HoldingsCols.GrossDividendsUSD)
	setIfNotEmpty(&dst.HoldingsCols.GrossSaleProceedsUSD, src.HoldingsCols.GrossSaleProceedsUSD)
	setIfNotEmpty(&dst.HoldingsCols.Notes, src.HoldingsCols.Notes)

	setIfNotEmpty(&dst.SalarySheet, src.SalarySheet)
	setIfNotEmpty(&dst.SalaryCols.Source, src.SalaryCols.Source)
	setIfNotEmpty(&dst.SalaryCols.EmployerName, src.SalaryCols.EmployerName)
	setIfNotEmpty(&dst.SalaryCols.EmployerTAN, src.SalaryCols.EmployerTAN)
	setIfNotEmpty(&dst.SalaryCols.NatureOfEmployment, src.SalaryCols.NatureOfEmployment)
	setIfNotEmpty(&dst.SalaryCols.EmployerAddress, src.SalaryCols.EmployerAddress)
	setIfNotEmpty(&dst.SalaryCols.EmployerCity, src.SalaryCols.EmployerCity)
	setIfNotEmpty(&dst.SalaryCols.EmployerStateCode, src.SalaryCols.EmployerStateCode)
	setIfNotEmpty(&dst.SalaryCols.EmployerPinCode, src.SalaryCols.EmployerPinCode)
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

	setIfNotEmpty(&dst.OtherAssetsCGSheet, src.OtherAssetsCGSheet)
	setIfNotEmpty(&dst.OtherAssetsCGCols.AssetType, src.OtherAssetsCGCols.AssetType)
	setIfNotEmpty(&dst.OtherAssetsCGCols.AssetDescription, src.OtherAssetsCGCols.AssetDescription)
	setIfNotEmpty(&dst.OtherAssetsCGCols.AcquisitionDate, src.OtherAssetsCGCols.AcquisitionDate)
	setIfNotEmpty(&dst.OtherAssetsCGCols.SaleDate, src.OtherAssetsCGCols.SaleDate)
	setIfNotEmpty(&dst.OtherAssetsCGCols.SaleConsiderationINR, src.OtherAssetsCGCols.SaleConsiderationINR)
	setIfNotEmpty(&dst.OtherAssetsCGCols.StampDutyValueINR, src.OtherAssetsCGCols.StampDutyValueINR)
	setIfNotEmpty(&dst.OtherAssetsCGCols.CostOfAcquisitionINR, src.OtherAssetsCGCols.CostOfAcquisitionINR)
	setIfNotEmpty(&dst.OtherAssetsCGCols.CostOfImprovementINR, src.OtherAssetsCGCols.CostOfImprovementINR)
	setIfNotEmpty(&dst.OtherAssetsCGCols.TransferExpensesINR, src.OtherAssetsCGCols.TransferExpensesINR)
	setIfNotEmpty(&dst.OtherAssetsCGCols.IndexedCostINR, src.OtherAssetsCGCols.IndexedCostINR)
	setIfNotEmpty(&dst.OtherAssetsCGCols.ExemptionSection, src.OtherAssetsCGCols.ExemptionSection)
	setIfNotEmpty(&dst.OtherAssetsCGCols.ExemptionClaimedINR, src.OtherAssetsCGCols.ExemptionClaimedINR)
	setIfNotEmpty(&dst.OtherAssetsCGCols.BuyerName, src.OtherAssetsCGCols.BuyerName)
	setIfNotEmpty(&dst.OtherAssetsCGCols.BuyerPAN, src.OtherAssetsCGCols.BuyerPAN)
	setIfNotEmpty(&dst.OtherAssetsCGCols.PropertyAddress, src.OtherAssetsCGCols.PropertyAddress)
	setIfNotEmpty(&dst.OtherAssetsCGCols.Notes, src.OtherAssetsCGCols.Notes)

	setIfNotEmpty(&dst.VDASheet, src.VDASheet)
	setIfNotEmpty(&dst.VDACols.AssetName, src.VDACols.AssetName)
	setIfNotEmpty(&dst.VDACols.AssetDescription, src.VDACols.AssetDescription)
	setIfNotEmpty(&dst.VDACols.ExchangeOrWallet, src.VDACols.ExchangeOrWallet)
	setIfNotEmpty(&dst.VDACols.Quantity, src.VDACols.Quantity)
	setIfNotEmpty(&dst.VDACols.AcquisitionDate, src.VDACols.AcquisitionDate)
	setIfNotEmpty(&dst.VDACols.TransferDate, src.VDACols.TransferDate)
	setIfNotEmpty(&dst.VDACols.HeadOfIncome, src.VDACols.HeadOfIncome)
	setIfNotEmpty(&dst.VDACols.CostOfAcquisitionINR, src.VDACols.CostOfAcquisitionINR)
	setIfNotEmpty(&dst.VDACols.SaleConsiderationINR, src.VDACols.SaleConsiderationINR)
	setIfNotEmpty(&dst.VDACols.TDSDeducted194SINR, src.VDACols.TDSDeducted194SINR)
	setIfNotEmpty(&dst.VDACols.Notes, src.VDACols.Notes)

	setIfNotEmpty(&dst.HousePropertySheet, src.HousePropertySheet)
	setIfNotEmpty(&dst.HousePropertyCols.PropertyType, src.HousePropertyCols.PropertyType)
	setIfNotEmpty(&dst.HousePropertyCols.PropertyOwner, src.HousePropertyCols.PropertyOwner)
	setIfNotEmpty(&dst.HousePropertyCols.Address, src.HousePropertyCols.Address)
	setIfNotEmpty(&dst.HousePropertyCols.City, src.HousePropertyCols.City)
	setIfNotEmpty(&dst.HousePropertyCols.StateCode, src.HousePropertyCols.StateCode)
	setIfNotEmpty(&dst.HousePropertyCols.CountryCode, src.HousePropertyCols.CountryCode)
	setIfNotEmpty(&dst.HousePropertyCols.PinCode, src.HousePropertyCols.PinCode)
	setIfNotEmpty(&dst.HousePropertyCols.CoOwned, src.HousePropertyCols.CoOwned)
	setIfNotEmpty(&dst.HousePropertyCols.OwnerSharePct, src.HousePropertyCols.OwnerSharePct)
	setIfNotEmpty(&dst.HousePropertyCols.CoOwnerName, src.HousePropertyCols.CoOwnerName)
	setIfNotEmpty(&dst.HousePropertyCols.CoOwnerPAN, src.HousePropertyCols.CoOwnerPAN)
	setIfNotEmpty(&dst.HousePropertyCols.CoOwnerSharePct, src.HousePropertyCols.CoOwnerSharePct)
	setIfNotEmpty(&dst.HousePropertyCols.TenantName, src.HousePropertyCols.TenantName)
	setIfNotEmpty(&dst.HousePropertyCols.TenantPAN, src.HousePropertyCols.TenantPAN)
	setIfNotEmpty(&dst.HousePropertyCols.GrossRentINR, src.HousePropertyCols.GrossRentINR)
	setIfNotEmpty(&dst.HousePropertyCols.UnrealizedRentINR, src.HousePropertyCols.UnrealizedRentINR)
	setIfNotEmpty(&dst.HousePropertyCols.MunicipalTaxINR, src.HousePropertyCols.MunicipalTaxINR)
	setIfNotEmpty(&dst.HousePropertyCols.LoanTakenFrom, src.HousePropertyCols.LoanTakenFrom)
	setIfNotEmpty(&dst.HousePropertyCols.LenderName, src.HousePropertyCols.LenderName)
	setIfNotEmpty(&dst.HousePropertyCols.LoanAccountNo, src.HousePropertyCols.LoanAccountNo)
	setIfNotEmpty(&dst.HousePropertyCols.LoanDate, src.HousePropertyCols.LoanDate)
	setIfNotEmpty(&dst.HousePropertyCols.TotalLoanINR, src.HousePropertyCols.TotalLoanINR)
	setIfNotEmpty(&dst.HousePropertyCols.OutstandingLoanINR, src.HousePropertyCols.OutstandingLoanINR)
	setIfNotEmpty(&dst.HousePropertyCols.Interest24bINR, src.HousePropertyCols.Interest24bINR)
	setIfNotEmpty(&dst.HousePropertyCols.ArrearsRentINR, src.HousePropertyCols.ArrearsRentINR)
	setIfNotEmpty(&dst.HousePropertyCols.Notes, src.HousePropertyCols.Notes)

	setIfNotEmpty(&dst.DeductionsVIASheet, src.DeductionsVIASheet)
	setIfNotEmpty(&dst.DeductionsVIACols.Section, src.DeductionsVIACols.Section)
	setIfNotEmpty(&dst.DeductionsVIACols.SubCategory, src.DeductionsVIACols.SubCategory)
	setIfNotEmpty(&dst.DeductionsVIACols.Description, src.DeductionsVIACols.Description)
	setIfNotEmpty(&dst.DeductionsVIACols.Identifier, src.DeductionsVIACols.Identifier)
	setIfNotEmpty(&dst.DeductionsVIACols.ClaimedINR, src.DeductionsVIACols.ClaimedINR)
	setIfNotEmpty(&dst.DeductionsVIACols.EligibleCapINR, src.DeductionsVIACols.EligibleCapINR)
	setIfNotEmpty(&dst.DeductionsVIACols.Notes, src.DeductionsVIACols.Notes)

	setIfNotEmpty(&dst.ExemptIncomeSheet, src.ExemptIncomeSheet)
	setIfNotEmpty(&dst.ExemptIncomeCols.Category, src.ExemptIncomeCols.Category)
	setIfNotEmpty(&dst.ExemptIncomeCols.Description, src.ExemptIncomeCols.Description)
	setIfNotEmpty(&dst.ExemptIncomeCols.GrossAmountINR, src.ExemptIncomeCols.GrossAmountINR)
	setIfNotEmpty(&dst.ExemptIncomeCols.ExpenditureINR, src.ExemptIncomeCols.ExpenditureINR)
	setIfNotEmpty(&dst.ExemptIncomeCols.CountryCode, src.ExemptIncomeCols.CountryCode)
	setIfNotEmpty(&dst.ExemptIncomeCols.ArticleDTAA, src.ExemptIncomeCols.ArticleDTAA)
	setIfNotEmpty(&dst.ExemptIncomeCols.Notes, src.ExemptIncomeCols.Notes)

	setIfNotEmpty(&dst.CarryForwardLossSheet, src.CarryForwardLossSheet)
	setIfNotEmpty(&dst.CarryForwardLossCols.AssessmentYear, src.CarryForwardLossCols.AssessmentYear)
	setIfNotEmpty(&dst.CarryForwardLossCols.DateOfFiling, src.CarryForwardLossCols.DateOfFiling)
	setIfNotEmpty(&dst.CarryForwardLossCols.HousePropertyLoss, src.CarryForwardLossCols.HousePropertyLoss)
	setIfNotEmpty(&dst.CarryForwardLossCols.STCGLoss, src.CarryForwardLossCols.STCGLoss)
	setIfNotEmpty(&dst.CarryForwardLossCols.LTCGLoss, src.CarryForwardLossCols.LTCGLoss)
	setIfNotEmpty(&dst.CarryForwardLossCols.RaceHorseLoss, src.CarryForwardLossCols.RaceHorseLoss)
	setIfNotEmpty(&dst.CarryForwardLossCols.Notes, src.CarryForwardLossCols.Notes)

	setIfNotEmpty(&dst.TaxPaymentsSheet, src.TaxPaymentsSheet)
	setIfNotEmpty(&dst.TaxPaymentsCols.PaymentType, src.TaxPaymentsCols.PaymentType)
	setIfNotEmpty(&dst.TaxPaymentsCols.BSRCode, src.TaxPaymentsCols.BSRCode)
	setIfNotEmpty(&dst.TaxPaymentsCols.DateOfDeposit, src.TaxPaymentsCols.DateOfDeposit)
	setIfNotEmpty(&dst.TaxPaymentsCols.ChallanSerial, src.TaxPaymentsCols.ChallanSerial)
	setIfNotEmpty(&dst.TaxPaymentsCols.AmountINR, src.TaxPaymentsCols.AmountINR)
	setIfNotEmpty(&dst.TaxPaymentsCols.BankName, src.TaxPaymentsCols.BankName)
	setIfNotEmpty(&dst.TaxPaymentsCols.Notes, src.TaxPaymentsCols.Notes)

	setIfNotEmpty(&dst.AssetsLiabilitiesSheet, src.AssetsLiabilitiesSheet)
	setIfNotEmpty(&dst.AssetsLiabilitiesCols.Category, src.AssetsLiabilitiesCols.Category)
	setIfNotEmpty(&dst.AssetsLiabilitiesCols.AssetType, src.AssetsLiabilitiesCols.AssetType)
	setIfNotEmpty(&dst.AssetsLiabilitiesCols.Description, src.AssetsLiabilitiesCols.Description)
	setIfNotEmpty(&dst.AssetsLiabilitiesCols.Address, src.AssetsLiabilitiesCols.Address)
	setIfNotEmpty(&dst.AssetsLiabilitiesCols.City, src.AssetsLiabilitiesCols.City)
	setIfNotEmpty(&dst.AssetsLiabilitiesCols.StateCode, src.AssetsLiabilitiesCols.StateCode)
	setIfNotEmpty(&dst.AssetsLiabilitiesCols.PinCode, src.AssetsLiabilitiesCols.PinCode)
	setIfNotEmpty(&dst.AssetsLiabilitiesCols.CostOrAmountINR, src.AssetsLiabilitiesCols.CostOrAmountINR)
	setIfNotEmpty(&dst.AssetsLiabilitiesCols.Notes, src.AssetsLiabilitiesCols.Notes)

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
