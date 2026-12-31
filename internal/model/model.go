package model

import "time"

// Transaction represents a canonical foreign equity transaction (buy, sell, RSU vest, ESPP, etc.).
type Transaction struct {
	Date           time.Time
	Type           string
	Symbol         string
	EntityName     string
	Country        string
	Quantity       float64
	PriceUSD       float64
	GrossAmountUSD float64
	FeesUSD        float64
	NetAmountUSD   float64
	Notes          string
	Broker         string
}

// Dividend represents a canonical foreign source income / dividend distribution and optional withholding tax.
type Dividend struct {
	Date               time.Time
	Symbol             string
	EntityName         string
	Country            string
	CountryCode        string
	TaxpayerID         string
	IncomeHead         string
	ArticleDTAA        string
	ReliefSection      string
	GrossDividendUSD   float64
	TaxWithheldUSD     float64
	NetDividendUSD     float64
	TaxPayableIndiaINR float64
	Notes              string
	Broker             string
}

// Holding represents a foreign asset position for Schedule FA (Table A1 / A3).
type Holding struct {
	Symbol               string
	EntityName           string
	EntityAddress        string
	ZipCode              string
	Country              string
	CountryCode          string
	NatureOfInterest     string
	OwnerStatus          string
	ForeignAccountNumber string
	AcquisitionDate      time.Time
	HasAcqDate           bool
	InitialValueUSD      float64
	PeakDate             time.Time
	HasPeakDate          bool
	PeakValueUSD         float64
	ClosingDate          time.Time
	HasClosingDate       bool
	ClosingValueUSD      float64
	GrossInterestUSD     float64
	HasGrossInterest     bool
	GrossDividendsUSD    float64
	HasGrossDividends    bool
	GrossSaleProceedsUSD float64
	HasGrossSales        bool
	Notes                string
}

// SalaryRecord represents INR salary details extracted from Form 16, Form 12BA, or Form 12B.
type SalaryRecord struct {
	Source                 string
	EmployerName           string
	EmployerTAN            string
	NatureOfEmployment     string
	EmployerAddress        string
	EmployerCity           string
	EmployerStateCode      string
	EmployerPinCode        string
	FinancialYear          string
	AssessmentYear         string
	GrossSalary17_1        float64
	Perquisites17_2        float64
	ProfitsInLieu17_3      float64
	ExemptionsSec10        float64
	StandardDeduction      float64
	EntertainmentAllowance float64
	ProfessionalTax        float64
	ChapterVIADeductions   float64
	TDSDeducted            float64
	Notes                  string
}

// HouseProperty represents an INR House Property entry for Schedule HP.
type HouseProperty struct {
	PropertyType       string // "S" (Self-occupied), "L" (Let out), "D" (Deemed let out)
	PropertyOwner      string // "SE", "MI", "SP", "OT"
	Address            string
	City               string
	StateCode          string
	CountryCode        string
	PinCode            string
	CoOwned            string // "YES" or "NO"
	OwnerSharePct      float64
	CoOwnerName        string
	CoOwnerPAN         string
	CoOwnerSharePct    float64
	TenantName         string
	TenantPAN          string
	GrossRentINR       float64
	UnrealizedRentINR  float64
	MunicipalTaxINR    float64
	LoanTakenFrom      string // "B" (Bank) or "I" (Institution)
	LenderName         string
	LoanAccountNo      string
	LoanDate           time.Time
	HasLoanDate        bool
	TotalLoanINR       float64
	OutstandingLoanINR float64
	Interest24bINR     float64
	ArrearsRentINR     float64
	Notes              string
}

// DeductionVIA represents an INR Chapter VI-A deduction entry for Schedule VI-A / 80D.
type DeductionVIA struct {
	Section        string // e.g. "80C", "80CCD(2)", "80D", "80TTA"
	SubCategory    string // e.g. "Self & Family", "Parents (Senior Citizen)"
	Description    string
	Identifier     string
	ClaimedINR     float64
	EligibleCapINR float64
	Notes          string
}

// ExemptIncome represents an INR Schedule EI (Exempt Income) entry.
type ExemptIncome struct {
	Category       string // "Interest", "Agricultural", "Other Exempt", "DTAA Exempt"
	Description    string
	GrossAmountINR float64
	ExpenditureINR float64
	CountryCode    string
	ArticleDTAA    string
	Notes          string
}

// CarryForwardLoss represents an INR Schedule CFL entry for a prior Assessment Year.
type CarryForwardLoss struct {
	AssessmentYear    string // e.g. "2025-26"
	DateOfFiling      time.Time
	HasFilingDate     bool
	HousePropertyLoss float64
	STCGLoss          float64
	LTCGLoss          float64
	RaceHorseLoss     float64
	Notes             string
}

// TaxPayment represents an INR Schedule IT (Advance Tax / Self-Assessment Tax) challan.
type TaxPayment struct {
	PaymentType   string // "Advance Tax" or "Self-Assessment Tax"
	BSRCode       string
	DateOfDeposit time.Time
	HasDate       bool
	ChallanSerial string
	AmountINR     float64
	BankName      string
	Notes         string
}

// OtherSourceIncome represents INR income from savings interest, term deposits/FDs, Indian dividends, etc.
type OtherSourceIncome struct {
	Source          string
	Category        string
	PayerName       string
	PayerTAN        string
	SectionCode     string
	TransactionDate time.Time
	HasDate         bool
	GrossAmountINR  float64
	TDSDeductedINR  float64
	TDSDepositedINR float64
	Notes           string
}

// IndianCapitalGain represents an INR capital gain transaction for Indian equities or mutual funds.
type IndianCapitalGain struct {
	AssetType       string
	SymbolOrScheme  string
	ISIN            string
	Quantity        float64
	BuyDate         time.Time
	HasBuyDate      bool
	SellDate        time.Time
	HasSellDate     bool
	BuyValueINR     float64
	SellValueINR    float64
	ExpensesINR     float64
	FMV31Jan2018INR float64
	RealizedGainINR float64
	HasRealizedGain bool
	GainType        string
	Broker          string
	Notes           string
}

// OtherAssetCapitalGain represents an INR capital gain transaction u/s 112 (real estate, land/building, gold, unlisted shares).
type OtherAssetCapitalGain struct {
	AssetType            string
	AssetDescription     string
	AcquisitionDate      time.Time
	HasAcqDate           bool
	SaleDate             time.Time
	HasSaleDate          bool
	SaleConsiderationINR float64
	StampDutyValueINR    float64
	CostOfAcquisitionINR float64
	CostOfImprovementINR float64
	TransferExpensesINR  float64
	IndexedCostINR       float64
	HasIndexedCost       bool
	ExemptionSection     string
	ExemptionClaimedINR  float64
	BuyerName            string
	BuyerPAN             string
	PropertyAddress      string
	Notes                string
}

// VDATransaction represents a Virtual Digital Asset (crypto/NFT) transfer taxable u/s 115BBH (Schedule VDA).
type VDATransaction struct {
	AssetName            string
	AssetDescription     string
	ExchangeOrWallet     string
	Quantity             float64
	AcquisitionDate      time.Time
	HasAcqDate           bool
	TransferDate         time.Time
	HasTransferDate      bool
	HeadOfIncome         string
	CostOfAcquisitionINR float64
	SaleConsiderationINR float64
	TDSDeducted194SINR   float64
	Notes                string
}

// AssetLiability represents an INR Immovable Asset, Movable Asset, or Liability entry for Schedule AL.
type AssetLiability struct {
	Category        string // "Immovable Asset", "Movable Asset", or "Liability"
	AssetType       string // e.g. "Land and Building", "Apartment", "Cash in Hand", "Deposits in Bank"
	Description     string
	Address         string
	City            string
	StateCode       string
	PinCode         string
	CostOrAmountINR float64
	Notes           string
}

// ImportResult holds normalized records imported from one or more broker exports or Indian tax documents.
type ImportResult struct {
	Broker                 string
	Transactions           []Transaction
	Dividends              []Dividend
	Holdings               []Holding
	Salaries               []SalaryRecord
	HouseProperties        []HouseProperty
	OtherSources           []OtherSourceIncome
	IndianCapitalGains     []IndianCapitalGain
	OtherAssetCapitalGains []OtherAssetCapitalGain
	VDATransactions        []VDATransaction
	DeductionsVIA          []DeductionVIA
	ExemptIncomes          []ExemptIncome
	AssetsLiabilities      []AssetLiability
	CarryForwardLosses     []CarryForwardLoss
	TaxPayments            []TaxPayment
	SkippedRows            int
	Warnings               []string
}
