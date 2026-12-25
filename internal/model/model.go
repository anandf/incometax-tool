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

// Dividend represents a canonical foreign dividend distribution and optional withholding tax.
type Dividend struct {
	Date             time.Time
	Symbol           string
	EntityName       string
	Country          string
	GrossDividendUSD float64
	TaxWithheldUSD   float64
	NetDividendUSD   float64
	Notes            string
	Broker           string
}

// Holding represents a foreign asset position for Schedule FA (Table A3).
type Holding struct {
	Symbol               string
	EntityName           string
	EntityAddress        string
	Country              string
	NatureOfInterest     string
	AcquisitionDate      time.Time
	HasAcqDate           bool
	InitialValueUSD      float64
	PeakDate             time.Time
	HasPeakDate          bool
	PeakValueUSD         float64
	ClosingDate          time.Time
	HasClosingDate       bool
	ClosingValueUSD      float64
	GrossDividendsUSD    float64
	HasGrossDividends    bool
	GrossSaleProceedsUSD float64
	HasGrossSales        bool
}

// SalaryRecord represents INR salary details extracted from Form 16, Form 12BA, or Form 12B.
type SalaryRecord struct {
	Source                 string
	EmployerName           string
	EmployerTAN            string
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

// ImportResult holds normalized records imported from one or more broker exports or Indian tax documents.
type ImportResult struct {
	Broker             string
	Transactions       []Transaction
	Dividends          []Dividend
	Holdings           []Holding
	Salaries           []SalaryRecord
	OtherSources       []OtherSourceIncome
	IndianCapitalGains []IndianCapitalGain
	SkippedRows        int
	Warnings           []string
}
