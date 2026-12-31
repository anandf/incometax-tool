package template

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/anandf/incometax-tool/internal/config"
	"github.com/anandf/incometax-tool/internal/itrform"
	"github.com/anandf/incometax-tool/internal/model"
	"github.com/anandf/incometax-tool/internal/sections"
	"github.com/xuri/excelize/v2"
)

// Generate creates a starter Excel workbook containing the standard ITR-2 sections plus Instructions.
func Generate(outputPath string) error {
	return GenerateForForm(outputPath, itrform.ITR2)
}

// SectionIDsForForm returns the ordered section IDs appropriate for the given ITR form.
func SectionIDsForForm(form itrform.Form) []string {
	switch form {
	case itrform.ITR1:
		return []string{"salary", "other-sources", "indian-capital-gains"}
	case itrform.ITR3:
		return []string{
			"foreign-transactions", "foreign-dividends", "foreign-holdings",
			"salary", "house-property", "other-sources",
			"indian-capital-gains", "capital-gains-112", "vda",
			"deductions-via", "exempt-income", "assets-liabilities",
			"carry-forward-losses", "tax-payments", "business-profession",
		}
	case itrform.ITR4:
		return []string{"salary", "other-sources", "presumptive-business", "indian-capital-gains"}
	default: // ITR-2
		return []string{
			"foreign-transactions", "foreign-dividends", "foreign-holdings",
			"salary", "house-property", "other-sources",
			"indian-capital-gains", "capital-gains-112", "vda",
			"deductions-via", "exempt-income", "assets-liabilities",
			"carry-forward-losses", "tax-payments",
		}
	}
}

// GenerateForForm creates a starter Excel workbook tailored to form (ITR-1 through ITR-4).
func GenerateForForm(outputPath string, form itrform.Form) error {
	if form == "" || form == itrform.Auto {
		form = itrform.ITR2
	}
	f := excelize.NewFile()
	defer func() { _ = f.Close() }()

	cfg := config.DefaultConfig()
	styles, err := sections.CreateStyles(f)
	if err != nil {
		return err
	}

	var selected []sections.Section
	for _, id := range SectionIDsForForm(form) {
		if sec, ok := sections.Get(id); ok {
			selected = append(selected, sec)
		}
	}
	if len(selected) == 0 {
		return fmt.Errorf("no ITR sections registered for %s", form)
	}

	firstSheet := selected[0].InputSheet(cfg)
	if err := f.SetSheetName("Sheet1", firstSheet); err != nil {
		return fmt.Errorf("rename default sheet: %w", err)
	}

	for _, sec := range selected {
		if err := sec.WriteTemplate(f, cfg, styles); err != nil {
			return fmt.Errorf("write template for section %q: %w", sec.ID(), err)
		}
	}

	if err := buildInstructionsSheet(f, cfg, styles); err != nil {
		return err
	}

	if idx, err := f.GetSheetIndex(firstSheet); err == nil {
		f.SetActiveSheet(idx)
	}

	if err := f.SaveAs(outputPath); err != nil {
		return fmt.Errorf("save template %q: %w", filepath.Clean(outputPath), err)
	}
	return nil
}

// WriteImportedWorkbook writes canonical imported records (Foreign brokers, Salary, Other Sources,
// Indian Capital Gains) to outputPath. When appendExisting is true and outputPath already exists,
// rows are appended below existing data in each sheet.
func WriteImportedWorkbook(outputPath string, data *model.ImportResult, appendExisting bool) error {
	if data == nil {
		return fmt.Errorf("import result is nil")
	}
	cfg := config.DefaultConfig()

	var f *excelize.File
	var existing bool
	if appendExisting {
		if _, err := os.Stat(outputPath); err == nil {
			f, err = excelize.OpenFile(outputPath)
			if err != nil {
				return fmt.Errorf("open existing workbook %q: %w", outputPath, err)
			}
			existing = true
		}
	}
	if f == nil {
		f = excelize.NewFile()
	}
	defer func() { _ = f.Close() }()

	styles, err := sections.CreateStyles(f)
	if err != nil {
		return err
	}

	firstUsed := ""
	firstPopulated := ""
	useSheet := func(name string, headers []string, widths []float64, hasRows bool) (int, error) {
		actual := sections.FindSheetName(f, name)
		if actual == "" {
			if !existing && firstUsed == "" {
				if err := f.SetSheetName("Sheet1", name); err != nil {
					return 0, err
				}
			} else {
				if _, err := f.NewSheet(name); err != nil {
					return 0, err
				}
			}
			actual = name
			if err := sections.WriteHeaderRow(f, actual, headers, styles.Header); err != nil {
				return 0, err
			}
			sections.ApplyColWidths(f, actual, 1, widths)
			_ = sections.FreezeHeader(f, actual)
		}
		if firstUsed == "" {
			firstUsed = actual
		}
		if hasRows && firstPopulated == "" {
			firstPopulated = actual
		}
		rows, err := f.GetRows(actual)
		if err != nil {
			return 0, err
		}
		startRow := len(rows) + 1
		if startRow < 2 {
			startRow = 2
		}
		return startRow, nil
	}

	// 1. Transactions (always pre-populated as a styled sheet, empty if no rows).
	{
		c := cfg.TransactionsCols
		headers := []string{
			c.Date, c.Type, c.Symbol, c.EntityName, c.Country,
			c.Quantity, c.PriceUSD, c.GrossAmountUSD, c.FeesUSD, c.NetAmountUSD, c.Notes,
		}
		widths := []float64{14, 12, 10, 24, 16, 12, 14, 18, 12, 18, 36}
		r, err := useSheet(cfg.TransactionsSheet, headers, widths, len(data.Transactions) > 0)
		if err != nil {
			return err
		}
		sheet := sections.FindSheetName(f, cfg.TransactionsSheet)
		for _, tx := range data.Transactions {
			notes := tx.Notes
			if tx.Broker != "" {
				if notes != "" {
					notes = fmt.Sprintf("[%s] %s", tx.Broker, notes)
				} else {
					notes = fmt.Sprintf("[%s]", tx.Broker)
				}
			}
			vals := []any{
				tx.Date, tx.Type, tx.Symbol, tx.EntityName, tx.Country,
				tx.Quantity, tx.PriceUSD, tx.GrossAmountUSD, tx.FeesUSD, tx.NetAmountUSD, notes,
			}
			for j, v := range vals {
				cell := sections.CellName(j+1, r)
				_ = f.SetCellValue(sheet, cell, v)
				switch j {
				case 0:
					_ = f.SetCellStyle(sheet, cell, cell, styles.Date)
				case 5:
					_ = f.SetCellStyle(sheet, cell, cell, styles.Quantity)
				case 6, 7, 8, 9:
					_ = f.SetCellStyle(sheet, cell, cell, styles.Currency)
				}
			}
			r++
		}
	}

	// 2. Foreign source of Income (FSI).
	{
		c := cfg.DividendsCols
		headers := []string{
			c.Date, c.Symbol, c.EntityName, c.Country, c.CountryCode, c.TaxpayerID, c.IncomeHead, c.ArticleDTAA, c.ReliefSection,
			c.GrossDividendUSD, c.TaxWithheldUSD, c.NetDividendUSD, c.TaxPayableIndiaINR, c.Notes,
		}
		widths := []float64{14, 10, 24, 16, 14, 18, 14, 16, 14, 20, 18, 18, 22, 36}
		r, err := useSheet(cfg.DividendsSheet, headers, widths, len(data.Dividends) > 0)
		if err != nil {
			return err
		}
		sheet := sections.FindSheetName(f, cfg.DividendsSheet)
		for _, dv := range data.Dividends {
			notes := dv.Notes
			if dv.Broker != "" {
				if notes != "" {
					notes = fmt.Sprintf("[%s] %s", dv.Broker, notes)
				} else {
					notes = fmt.Sprintf("[%s]", dv.Broker)
				}
			}
			incHead := dv.IncomeHead
			if incHead == "" {
				incHead = "OS"
			}
			dtaa := dv.ArticleDTAA
			if dtaa == "" {
				dtaa = "Article 10(2)"
			}
			relSec := dv.ReliefSection
			if relSec == "" {
				relSec = "90"
			}
			vals := []any{
				dv.Date, dv.Symbol, dv.EntityName, dv.Country, dv.CountryCode, dv.TaxpayerID, incHead, dtaa, relSec,
				dv.GrossDividendUSD, dv.TaxWithheldUSD, dv.NetDividendUSD, dv.TaxPayableIndiaINR, notes,
			}
			for j, v := range vals {
				cell := sections.CellName(j+1, r)
				_ = f.SetCellValue(sheet, cell, v)
				switch j {
				case 0:
					_ = f.SetCellStyle(sheet, cell, cell, styles.Date)
				case 9, 10, 11, 12:
					_ = f.SetCellStyle(sheet, cell, cell, styles.Currency)
				}
			}
			r++
		}
	}

	// 3. Foreign Assets (FA).
	{
		c := cfg.HoldingsCols
		headers := []string{
			c.Symbol, c.EntityName, c.EntityAddress, c.ZipCode, c.Country, c.CountryCode,
			c.NatureOfInterest, c.OwnerStatus, c.ForeignAccountNumber,
			c.AcquisitionDate, c.InitialValueUSD, c.PeakDate, c.PeakValueUSD,
			c.ClosingDate, c.ClosingValueUSD, c.GrossInterestUSD, c.GrossDividendsUSD, c.GrossSaleProceedsUSD, c.Notes,
		}
		widths := []float64{12, 24, 34, 12, 16, 14, 28, 14, 24, 18, 18, 14, 16, 14, 18, 22, 22, 24, 44}
		r, err := useSheet(cfg.HoldingsSheet, headers, widths, len(data.Holdings) > 0)
		if err != nil {
			return err
		}
		sheet := sections.FindSheetName(f, cfg.HoldingsSheet)
		for _, h := range data.Holdings {
			_ = f.SetCellValue(sheet, sections.CellName(1, r), h.Symbol)
			_ = f.SetCellValue(sheet, sections.CellName(2, r), h.EntityName)
			_ = f.SetCellValue(sheet, sections.CellName(3, r), h.EntityAddress)
			_ = f.SetCellValue(sheet, sections.CellName(4, r), h.ZipCode)
			_ = f.SetCellValue(sheet, sections.CellName(5, r), h.Country)
			_ = f.SetCellValue(sheet, sections.CellName(6, r), h.CountryCode)
			_ = f.SetCellValue(sheet, sections.CellName(7, r), h.NatureOfInterest)
			_ = f.SetCellValue(sheet, sections.CellName(8, r), h.OwnerStatus)
			_ = f.SetCellValue(sheet, sections.CellName(9, r), h.ForeignAccountNumber)
			if h.HasAcqDate {
				c := sections.CellName(10, r)
				_ = f.SetCellValue(sheet, c, h.AcquisitionDate)
				_ = f.SetCellStyle(sheet, c, c, styles.Date)
			}
			if h.InitialValueUSD != 0 {
				cInit := sections.CellName(11, r)
				_ = f.SetCellValue(sheet, cInit, h.InitialValueUSD)
				_ = f.SetCellStyle(sheet, cInit, cInit, styles.Currency)
			}
			if h.HasPeakDate {
				c := sections.CellName(12, r)
				_ = f.SetCellValue(sheet, c, h.PeakDate)
				_ = f.SetCellStyle(sheet, c, c, styles.Date)
			}
			if h.PeakValueUSD != 0 {
				cPeak := sections.CellName(13, r)
				_ = f.SetCellValue(sheet, cPeak, h.PeakValueUSD)
				_ = f.SetCellStyle(sheet, cPeak, cPeak, styles.Currency)
			}
			if h.HasClosingDate {
				c := sections.CellName(14, r)
				_ = f.SetCellValue(sheet, c, h.ClosingDate)
				_ = f.SetCellStyle(sheet, c, c, styles.Date)
			}
			if h.ClosingValueUSD != 0 {
				cClose := sections.CellName(15, r)
				_ = f.SetCellValue(sheet, cClose, h.ClosingValueUSD)
				_ = f.SetCellStyle(sheet, cClose, cClose, styles.Currency)
			}
			if h.HasGrossInterest {
				c := sections.CellName(16, r)
				_ = f.SetCellValue(sheet, c, h.GrossInterestUSD)
				_ = f.SetCellStyle(sheet, c, c, styles.Currency)
			}
			if h.HasGrossDividends {
				c := sections.CellName(17, r)
				_ = f.SetCellValue(sheet, c, h.GrossDividendsUSD)
				_ = f.SetCellStyle(sheet, c, c, styles.Currency)
			}
			if h.HasGrossSales {
				c := sections.CellName(18, r)
				_ = f.SetCellValue(sheet, c, h.GrossSaleProceedsUSD)
				_ = f.SetCellStyle(sheet, c, c, styles.Currency)
			}
			if h.Notes != "" {
				_ = f.SetCellValue(sheet, sections.CellName(19, r), h.Notes)
			}
			r++
		}
	}

	// 4. Salary.
	{
		c := cfg.SalaryCols
		headers := []string{
			c.Source, c.EmployerName, c.EmployerTAN, c.NatureOfEmployment,
			c.EmployerAddress, c.EmployerCity, c.EmployerStateCode, c.EmployerPinCode, c.FinancialYear,
			c.GrossSalary17_1, c.Perquisites17_2, c.ProfitsInLieu17_3,
			c.ExemptionsSec10, c.StandardDeduction, c.EntertainmentAllowance,
			c.ProfessionalTax, c.ChapterVIADeductions, c.TDSDeducted, c.Notes,
		}
		widths := []float64{12, 24, 14, 16, 28, 16, 14, 14, 14, 22, 20, 22, 20, 26, 26, 22, 24, 22, 40}
		r, err := useSheet(cfg.SalarySheet, headers, widths, len(data.Salaries) > 0)
		if err != nil {
			return err
		}
		sheet := sections.FindSheetName(f, cfg.SalarySheet)
		for _, sal := range data.Salaries {
			nat := sal.NatureOfEmployment
			if nat == "" {
				nat = "OTH"
			}
			vals := []any{
				sal.Source, sal.EmployerName, sal.EmployerTAN, nat,
				sal.EmployerAddress, sal.EmployerCity, sal.EmployerStateCode, sal.EmployerPinCode, sal.FinancialYear,
				sal.GrossSalary17_1, sal.Perquisites17_2, sal.ProfitsInLieu17_3,
				sal.ExemptionsSec10, sal.StandardDeduction, sal.EntertainmentAllowance,
				sal.ProfessionalTax, sal.ChapterVIADeductions, sal.TDSDeducted, sal.Notes,
			}
			for j, v := range vals {
				cell := sections.CellName(j+1, r)
				_ = f.SetCellValue(sheet, cell, v)
				if j >= 9 && j <= 17 {
					_ = f.SetCellStyle(sheet, cell, cell, styles.Currency)
				}
			}
			r++
		}
	}

	// 4b. House Property (Schedule HP).
	{
		c := cfg.HousePropertyCols
		headers := []string{
			c.PropertyType, c.PropertyOwner, c.Address, c.City, c.StateCode, c.CountryCode, c.PinCode,
			c.CoOwned, c.OwnerSharePct, c.CoOwnerName, c.CoOwnerPAN, c.CoOwnerSharePct,
			c.TenantName, c.TenantPAN, c.GrossRentINR, c.UnrealizedRentINR, c.MunicipalTaxINR,
			c.LoanTakenFrom, c.LenderName, c.LoanAccountNo, c.LoanDate, c.TotalLoanINR, c.OutstandingLoanINR,
			c.Interest24bINR, c.ArrearsRentINR, c.Notes,
		}
		widths := []float64{18, 16, 34, 16, 12, 12, 12, 16, 16, 20, 14, 16, 20, 14, 18, 18, 18, 14, 24, 18, 16, 18, 20, 20, 20, 40}
		r, err := useSheet(cfg.HousePropertySheet, headers, widths, len(data.HouseProperties) > 0)
		if err != nil {
			return err
		}
		sheet := sections.FindSheetName(f, cfg.HousePropertySheet)
		for _, hp := range data.HouseProperties {
			_ = f.SetCellValue(sheet, sections.CellName(1, r), hp.PropertyType)
			_ = f.SetCellValue(sheet, sections.CellName(2, r), hp.PropertyOwner)
			_ = f.SetCellValue(sheet, sections.CellName(3, r), hp.Address)
			_ = f.SetCellValue(sheet, sections.CellName(4, r), hp.City)
			_ = f.SetCellValue(sheet, sections.CellName(5, r), hp.StateCode)
			_ = f.SetCellValue(sheet, sections.CellName(6, r), hp.CountryCode)
			_ = f.SetCellValue(sheet, sections.CellName(7, r), hp.PinCode)
			_ = f.SetCellValue(sheet, sections.CellName(8, r), hp.CoOwned)
			_ = f.SetCellValue(sheet, sections.CellName(9, r), hp.OwnerSharePct)
			_ = f.SetCellValue(sheet, sections.CellName(10, r), hp.CoOwnerName)
			_ = f.SetCellValue(sheet, sections.CellName(11, r), hp.CoOwnerPAN)
			if hp.CoOwnerSharePct > 0 {
				_ = f.SetCellValue(sheet, sections.CellName(12, r), hp.CoOwnerSharePct)
			}
			_ = f.SetCellValue(sheet, sections.CellName(13, r), hp.TenantName)
			_ = f.SetCellValue(sheet, sections.CellName(14, r), hp.TenantPAN)
			for j, v := range []float64{hp.GrossRentINR, hp.UnrealizedRentINR, hp.MunicipalTaxINR} {
				cell := sections.CellName(15+j, r)
				_ = f.SetCellValue(sheet, cell, v)
				_ = f.SetCellStyle(sheet, cell, cell, styles.Currency)
			}
			_ = f.SetCellValue(sheet, sections.CellName(18, r), hp.LoanTakenFrom)
			_ = f.SetCellValue(sheet, sections.CellName(19, r), hp.LenderName)
			_ = f.SetCellValue(sheet, sections.CellName(20, r), hp.LoanAccountNo)
			if hp.HasLoanDate {
				cell := sections.CellName(21, r)
				_ = f.SetCellValue(sheet, cell, hp.LoanDate)
				_ = f.SetCellStyle(sheet, cell, cell, styles.Date)
			}
			for j, v := range []float64{hp.TotalLoanINR, hp.OutstandingLoanINR, hp.Interest24bINR, hp.ArrearsRentINR} {
				cell := sections.CellName(22+j, r)
				_ = f.SetCellValue(sheet, cell, v)
				_ = f.SetCellStyle(sheet, cell, cell, styles.Currency)
			}
			_ = f.SetCellValue(sheet, sections.CellName(26, r), hp.Notes)
			r++
		}
	}

	// 5. Other Sources.
	{
		c := cfg.OtherSourcesCols
		headers := []string{
			c.Source, c.Category, c.PayerName, c.PayerTAN, c.SectionCode,
			c.Date, c.GrossAmountINR, c.TDSDeductedINR, c.TDSDepositedINR, c.Notes,
		}
		widths := []float64{12, 26, 26, 14, 10, 14, 20, 18, 18, 34}
		r, err := useSheet(cfg.OtherSourcesSheet, headers, widths, len(data.OtherSources) > 0)
		if err != nil {
			return err
		}
		sheet := sections.FindSheetName(f, cfg.OtherSourcesSheet)
		for _, osr := range data.OtherSources {
			_ = f.SetCellValue(sheet, sections.CellName(1, r), osr.Source)
			_ = f.SetCellValue(sheet, sections.CellName(2, r), osr.Category)
			_ = f.SetCellValue(sheet, sections.CellName(3, r), osr.PayerName)
			_ = f.SetCellValue(sheet, sections.CellName(4, r), osr.PayerTAN)
			_ = f.SetCellValue(sheet, sections.CellName(5, r), osr.SectionCode)
			if osr.HasDate {
				c := sections.CellName(6, r)
				_ = f.SetCellValue(sheet, c, osr.TransactionDate)
				_ = f.SetCellStyle(sheet, c, c, styles.Date)
			}
			for j, v := range []float64{osr.GrossAmountINR, osr.TDSDeductedINR, osr.TDSDepositedINR} {
				c := sections.CellName(7+j, r)
				_ = f.SetCellValue(sheet, c, v)
				_ = f.SetCellStyle(sheet, c, c, styles.Currency)
			}
			_ = f.SetCellValue(sheet, sections.CellName(10, r), osr.Notes)
			r++
		}
	}

	// 6. Indian Capital Gains (Sec 111A / 112A).
	{
		c := cfg.IndianCGCols
		headers := []string{
			c.AssetType, c.SymbolOrScheme, c.ISIN, c.Quantity,
			c.BuyDate, c.SellDate, c.BuyValueINR, c.SellValueINR,
			c.ExpensesINR, c.FMV31Jan2018INR, c.RealizedGainINR,
			c.GainType, c.Broker, c.Notes,
		}
		widths := []float64{20, 34, 16, 12, 14, 14, 18, 18, 14, 20, 20, 14, 14, 38}
		r, err := useSheet(cfg.IndianCGSheet, headers, widths, len(data.IndianCapitalGains) > 0)
		if err != nil {
			return err
		}
		sheet := sections.FindSheetName(f, cfg.IndianCGSheet)
		for _, cg := range data.IndianCapitalGains {
			_ = f.SetCellValue(sheet, sections.CellName(1, r), cg.AssetType)
			_ = f.SetCellValue(sheet, sections.CellName(2, r), cg.SymbolOrScheme)
			_ = f.SetCellValue(sheet, sections.CellName(3, r), cg.ISIN)
			cQty := sections.CellName(4, r)
			_ = f.SetCellValue(sheet, cQty, cg.Quantity)
			_ = f.SetCellStyle(sheet, cQty, cQty, styles.Quantity)
			if cg.HasBuyDate {
				c := sections.CellName(5, r)
				_ = f.SetCellValue(sheet, c, cg.BuyDate)
				_ = f.SetCellStyle(sheet, c, c, styles.Date)
			}
			if cg.HasSellDate {
				c := sections.CellName(6, r)
				_ = f.SetCellValue(sheet, c, cg.SellDate)
				_ = f.SetCellStyle(sheet, c, c, styles.Date)
			}
			for j, v := range []float64{cg.BuyValueINR, cg.SellValueINR, cg.ExpensesINR, cg.FMV31Jan2018INR} {
				c := sections.CellName(7+j, r)
				_ = f.SetCellValue(sheet, c, v)
				_ = f.SetCellStyle(sheet, c, c, styles.Currency)
			}
			if cg.HasRealizedGain {
				c := sections.CellName(11, r)
				_ = f.SetCellValue(sheet, c, cg.RealizedGainINR)
				_ = f.SetCellStyle(sheet, c, c, styles.Currency)
			}
			_ = f.SetCellValue(sheet, sections.CellName(12, r), cg.GainType)
			_ = f.SetCellValue(sheet, sections.CellName(13, r), cg.Broker)
			_ = f.SetCellValue(sheet, sections.CellName(14, r), cg.Notes)
			r++
		}
	}

	// 7. Property & Other CG (Sec 112).
	{
		c := cfg.OtherAssetsCGCols
		headers := []string{
			c.AssetType, c.AssetDescription, c.AcquisitionDate, c.SaleDate,
			c.SaleConsiderationINR, c.StampDutyValueINR, c.CostOfAcquisitionINR,
			c.CostOfImprovementINR, c.TransferExpensesINR, c.IndexedCostINR,
			c.ExemptionSection, c.ExemptionClaimedINR, c.BuyerName, c.BuyerPAN,
			c.PropertyAddress, c.Notes,
		}
		widths := []float64{18, 32, 18, 16, 22, 20, 22, 22, 20, 18, 16, 22, 20, 14, 34, 44}
		r, err := useSheet(cfg.OtherAssetsCGSheet, headers, widths, len(data.OtherAssetCapitalGains) > 0)
		if err != nil {
			return err
		}
		sheet := sections.FindSheetName(f, cfg.OtherAssetsCGSheet)
		for _, cg := range data.OtherAssetCapitalGains {
			_ = f.SetCellValue(sheet, sections.CellName(1, r), cg.AssetType)
			_ = f.SetCellValue(sheet, sections.CellName(2, r), cg.AssetDescription)
			if cg.HasAcqDate {
				cell := sections.CellName(3, r)
				_ = f.SetCellValue(sheet, cell, cg.AcquisitionDate)
				_ = f.SetCellStyle(sheet, cell, cell, styles.Date)
			}
			if cg.HasSaleDate {
				cell := sections.CellName(4, r)
				_ = f.SetCellValue(sheet, cell, cg.SaleDate)
				_ = f.SetCellStyle(sheet, cell, cell, styles.Date)
			}
			for j, v := range []float64{cg.SaleConsiderationINR, cg.StampDutyValueINR, cg.CostOfAcquisitionINR, cg.CostOfImprovementINR, cg.TransferExpensesINR} {
				cell := sections.CellName(5+j, r)
				_ = f.SetCellValue(sheet, cell, v)
				_ = f.SetCellStyle(sheet, cell, cell, styles.Currency)
			}
			if cg.HasIndexedCost {
				cell := sections.CellName(10, r)
				_ = f.SetCellValue(sheet, cell, cg.IndexedCostINR)
				_ = f.SetCellStyle(sheet, cell, cell, styles.Currency)
			}
			_ = f.SetCellValue(sheet, sections.CellName(11, r), cg.ExemptionSection)
			cEx := sections.CellName(12, r)
			_ = f.SetCellValue(sheet, cEx, cg.ExemptionClaimedINR)
			_ = f.SetCellStyle(sheet, cEx, cEx, styles.Currency)
			_ = f.SetCellValue(sheet, sections.CellName(13, r), cg.BuyerName)
			_ = f.SetCellValue(sheet, sections.CellName(14, r), cg.BuyerPAN)
			_ = f.SetCellValue(sheet, sections.CellName(15, r), cg.PropertyAddress)
			_ = f.SetCellValue(sheet, sections.CellName(16, r), cg.Notes)
			r++
		}
	}

	// 8. VDA (Crypto & NFTs — Schedule VDA / Sec 115BBH).
	{
		c := cfg.VDACols
		headers := []string{
			c.AssetName, c.AssetDescription, c.ExchangeOrWallet, c.Quantity,
			c.AcquisitionDate, c.TransferDate, c.HeadOfIncome,
			c.CostOfAcquisitionINR, c.SaleConsiderationINR, c.TDSDeducted194SINR, c.Notes,
		}
		widths := []float64{14, 20, 18, 12, 18, 16, 16, 24, 24, 22, 46}
		r, err := useSheet(cfg.VDASheet, headers, widths, len(data.VDATransactions) > 0)
		if err != nil {
			return err
		}
		sheet := sections.FindSheetName(f, cfg.VDASheet)
		for _, v := range data.VDATransactions {
			_ = f.SetCellValue(sheet, sections.CellName(1, r), v.AssetName)
			_ = f.SetCellValue(sheet, sections.CellName(2, r), v.AssetDescription)
			_ = f.SetCellValue(sheet, sections.CellName(3, r), v.ExchangeOrWallet)
			cQty := sections.CellName(4, r)
			_ = f.SetCellValue(sheet, cQty, v.Quantity)
			_ = f.SetCellStyle(sheet, cQty, cQty, styles.Quantity)
			if v.HasAcqDate {
				cell := sections.CellName(5, r)
				_ = f.SetCellValue(sheet, cell, v.AcquisitionDate)
				_ = f.SetCellStyle(sheet, cell, cell, styles.Date)
			}
			if v.HasTransferDate {
				cell := sections.CellName(6, r)
				_ = f.SetCellValue(sheet, cell, v.TransferDate)
				_ = f.SetCellStyle(sheet, cell, cell, styles.Date)
			}
			_ = f.SetCellValue(sheet, sections.CellName(7, r), v.HeadOfIncome)
			for j, amt := range []float64{v.CostOfAcquisitionINR, v.SaleConsiderationINR, v.TDSDeducted194SINR} {
				cell := sections.CellName(8+j, r)
				_ = f.SetCellValue(sheet, cell, amt)
				_ = f.SetCellStyle(sheet, cell, cell, styles.Currency)
			}
			_ = f.SetCellValue(sheet, sections.CellName(11, r), v.Notes)
			r++
		}
	}

	// 9. Chapter VI-A Deductions (Schedule VI-A).
	{
		c := cfg.DeductionsVIACols
		headers := []string{
			c.Section, c.SubCategory, c.Description, c.Identifier, c.ClaimedINR, c.EligibleCapINR, c.Notes,
		}
		widths := []float64{14, 22, 38, 22, 20, 18, 42}
		r, err := useSheet(cfg.DeductionsVIASheet, headers, widths, len(data.DeductionsVIA) > 0)
		if err != nil {
			return err
		}
		sheet := sections.FindSheetName(f, cfg.DeductionsVIASheet)
		for _, d := range data.DeductionsVIA {
			_ = f.SetCellValue(sheet, sections.CellName(1, r), d.Section)
			_ = f.SetCellValue(sheet, sections.CellName(2, r), d.SubCategory)
			_ = f.SetCellValue(sheet, sections.CellName(3, r), d.Description)
			_ = f.SetCellValue(sheet, sections.CellName(4, r), d.Identifier)
			cClm := sections.CellName(5, r)
			_ = f.SetCellValue(sheet, cClm, d.ClaimedINR)
			_ = f.SetCellStyle(sheet, cClm, cClm, styles.Currency)
			capV := d.EligibleCapINR
			if capV == 0 {
				capV = sections.DefaultChapVIACap(d.Section, d.SubCategory)
			}
			if capV > 0 {
				cCap := sections.CellName(6, r)
				_ = f.SetCellValue(sheet, cCap, capV)
				_ = f.SetCellStyle(sheet, cCap, cCap, styles.Currency)
			}
			_ = f.SetCellValue(sheet, sections.CellName(7, r), d.Notes)
			r++
		}
	}

	// 10. Exempt Income (Schedule EI).
	{
		c := cfg.ExemptIncomeCols
		headers := []string{
			c.Category, c.Description, c.GrossAmountINR, c.ExpenditureINR, c.CountryCode, c.ArticleDTAA, c.Notes,
		}
		widths := []float64{18, 34, 20, 18, 14, 16, 40}
		r, err := useSheet(cfg.ExemptIncomeSheet, headers, widths, len(data.ExemptIncomes) > 0)
		if err != nil {
			return err
		}
		sheet := sections.FindSheetName(f, cfg.ExemptIncomeSheet)
		for _, ei := range data.ExemptIncomes {
			_ = f.SetCellValue(sheet, sections.CellName(1, r), ei.Category)
			_ = f.SetCellValue(sheet, sections.CellName(2, r), ei.Description)
			cGr := sections.CellName(3, r)
			_ = f.SetCellValue(sheet, cGr, ei.GrossAmountINR)
			_ = f.SetCellStyle(sheet, cGr, cGr, styles.Currency)
			cEx := sections.CellName(4, r)
			_ = f.SetCellValue(sheet, cEx, ei.ExpenditureINR)
			_ = f.SetCellStyle(sheet, cEx, cEx, styles.Currency)
			_ = f.SetCellValue(sheet, sections.CellName(5, r), ei.CountryCode)
			_ = f.SetCellValue(sheet, sections.CellName(6, r), ei.ArticleDTAA)
			_ = f.SetCellValue(sheet, sections.CellName(7, r), ei.Notes)
			r++
		}
	}

	// 11. Assets & Liabilities (Schedule AL).
	{
		c := cfg.AssetsLiabilitiesCols
		headers := []string{
			c.Category, c.AssetType, c.Description, c.Address,
			c.City, c.StateCode, c.PinCode, c.CostOrAmountINR, c.Notes,
		}
		widths := []float64{18, 24, 30, 38, 18, 12, 12, 22, 46}
		r, err := useSheet(cfg.AssetsLiabilitiesSheet, headers, widths, len(data.AssetsLiabilities) > 0)
		if err != nil {
			return err
		}
		sheet := sections.FindSheetName(f, cfg.AssetsLiabilitiesSheet)
		for _, al := range data.AssetsLiabilities {
			_ = f.SetCellValue(sheet, sections.CellName(1, r), al.Category)
			_ = f.SetCellValue(sheet, sections.CellName(2, r), al.AssetType)
			_ = f.SetCellValue(sheet, sections.CellName(3, r), al.Description)
			_ = f.SetCellValue(sheet, sections.CellName(4, r), al.Address)
			_ = f.SetCellValue(sheet, sections.CellName(5, r), al.City)
			_ = f.SetCellValue(sheet, sections.CellName(6, r), al.StateCode)
			_ = f.SetCellValue(sheet, sections.CellName(7, r), al.PinCode)
			cAmt := sections.CellName(8, r)
			_ = f.SetCellValue(sheet, cAmt, al.CostOrAmountINR)
			_ = f.SetCellStyle(sheet, cAmt, cAmt, styles.Currency)
			_ = f.SetCellValue(sheet, sections.CellName(9, r), al.Notes)
			r++
		}
	}

	// 12. Carry Forward Losses (Schedule CFL).
	{
		c := cfg.CarryForwardLossCols
		headers := []string{
			c.AssessmentYear, c.DateOfFiling, c.HousePropertyLoss, c.STCGLoss, c.LTCGLoss, c.RaceHorseLoss, c.Notes,
		}
		widths := []float64{18, 16, 22, 18, 18, 20, 40}
		r, err := useSheet(cfg.CarryForwardLossSheet, headers, widths, len(data.CarryForwardLosses) > 0)
		if err != nil {
			return err
		}
		sheet := sections.FindSheetName(f, cfg.CarryForwardLossSheet)
		for _, cfl := range data.CarryForwardLosses {
			_ = f.SetCellValue(sheet, sections.CellName(1, r), cfl.AssessmentYear)
			if cfl.HasFilingDate {
				cell := sections.CellName(2, r)
				_ = f.SetCellValue(sheet, cell, cfl.DateOfFiling)
				_ = f.SetCellStyle(sheet, cell, cell, styles.Date)
			}
			for j, v := range []float64{cfl.HousePropertyLoss, cfl.STCGLoss, cfl.LTCGLoss, cfl.RaceHorseLoss} {
				cell := sections.CellName(3+j, r)
				_ = f.SetCellValue(sheet, cell, v)
				_ = f.SetCellStyle(sheet, cell, cell, styles.Currency)
			}
			_ = f.SetCellValue(sheet, sections.CellName(7, r), cfl.Notes)
			r++
		}
	}

	// 13. Tax Payments (Schedule IT).
	{
		c := cfg.TaxPaymentsCols
		headers := []string{
			c.PaymentType, c.BSRCode, c.DateOfDeposit, c.ChallanSerial, c.AmountINR, c.BankName, c.Notes,
		}
		widths := []float64{22, 14, 16, 18, 18, 26, 40}
		r, err := useSheet(cfg.TaxPaymentsSheet, headers, widths, len(data.TaxPayments) > 0)
		if err != nil {
			return err
		}
		sheet := sections.FindSheetName(f, cfg.TaxPaymentsSheet)
		for _, tp := range data.TaxPayments {
			_ = f.SetCellValue(sheet, sections.CellName(1, r), tp.PaymentType)
			_ = f.SetCellValue(sheet, sections.CellName(2, r), tp.BSRCode)
			if tp.HasDate {
				cell := sections.CellName(3, r)
				_ = f.SetCellValue(sheet, cell, tp.DateOfDeposit)
				_ = f.SetCellStyle(sheet, cell, cell, styles.Date)
			}
			_ = f.SetCellValue(sheet, sections.CellName(4, r), tp.ChallanSerial)
			cAmt := sections.CellName(5, r)
			_ = f.SetCellValue(sheet, cAmt, tp.AmountINR)
			_ = f.SetCellStyle(sheet, cAmt, cAmt, styles.Currency)
			_ = f.SetCellValue(sheet, sections.CellName(6, r), tp.BankName)
			_ = f.SetCellValue(sheet, sections.CellName(7, r), tp.Notes)
			r++
		}
	}

	if !existing {
		if err := buildInstructionsSheet(f, cfg, styles); err != nil {
			return err
		}
		activeSheet := firstPopulated
		if activeSheet == "" {
			activeSheet = firstUsed
		}
		if idx, err := f.GetSheetIndex(activeSheet); err == nil {
			f.SetActiveSheet(idx)
		}
	} else if sections.FindSheetName(f, "Instructions") == "" {
		_ = buildInstructionsSheet(f, cfg, styles)
	}

	if err := f.SaveAs(outputPath); err != nil {
		return fmt.Errorf("save imported workbook %q: %w", filepath.Clean(outputPath), err)
	}
	return nil
}

func buildInstructionsSheet(f *excelize.File, cfg config.Config, s *sections.Styles) error {
	sheet := "Instructions"
	if err := sections.RecreateSheet(f, sheet); err != nil {
		return err
	}

	var sectionNames []string
	for _, sec := range sections.All() {
		curr := "INR"
		if sec.RequiresFX() {
			curr = "USD->INR"
		} else if sec.ID() == "foreign-transactions" {
			curr = "USD (no FX)"
		}
		sectionNames = append(sectionNames, fmt.Sprintf("%s [%s]", sec.InputSheet(cfg), curr))
	}

	lines := []struct {
		colA  string
		colB  string
		style string
	}{
		{"incometax-tool — Input Workbook Instructions", "", "title"},
		{"", "", ""},
		{"Sheet", "Description", "header"},
		{cfg.TransactionsSheet, "[USD - No FX Conversion] Foreign stock buys, sells, RSU vests, ESPP purchases recorded in USD for reference. SBI TT conversion is applied only to Foreign Assets (FA) and Foreign source of Income (FSI).", ""},
		{cfg.DividendsSheet, "[USD -> INR] Foreign source of income (dividends, etc.) & tax withheld in USD. Leave Tax Withheld and Net Dividend blank to auto-compute 25% tax / 75% net. Converted using SBI TT Buying rates; adds Schedule OS & FSI summaries.", ""},
		{cfg.HoldingsSheet, "[USD -> INR] Foreign assets & accounts for Schedule FA (Table A1/A3). Initial/Peak/Closing always use exact-date SBI TT Buying rates.", ""},
		{cfg.SalarySheet, "[INR] Salary details from Form 16, Form 12BA (perquisites), Form 12B, and Portal Pre-fill JSON. Includes Nature of Employment and Employer Address. No FX conversion.", ""},
		{cfg.HousePropertySheet, "[INR] Schedule HP — Self-occupied, let-out, or deemed let-out house properties, co-owners, tenants, municipal tax, 30% deduction u/s 24(a), and home loan interest u/s 24(b). No FX conversion.", ""},
		{cfg.OtherSourcesSheet, "[INR] Savings bank interest, FD/term deposit interest, Indian/MF dividends from Form 26AS (Sec 194A/194/194K) or manual entry. No FX conversion.", ""},
		{cfg.IndianCGSheet, "[INR] Indian Equity & Mutual Fund sales (Sec 111A STCG & Sec 112A LTCG) from Zerodha/Groww/Kuvera/CAMS/KFintech/MFCentral XLSX. Budget 2024 & Sec 112A grandfathering applied automatically. No FX conversion.", ""},
		{cfg.OtherAssetsCGSheet, "[INR] Section 112 Capital Gains on Real Estate / Land & Building, Gold / Jewellery, Unlisted Shares, and other capital assets. Captures acquisition/sale dates, Sec 50C stamp duty value, CII indexation, Sec 54/54EC/54F exemptions, and buyer details. No FX conversion.", ""},
		{cfg.VDASheet, "[INR] Virtual Digital Assets (Bitcoin, crypto, NFTs) under Schedule VDA / Section 115BBH. Captures acquisition/transfer dates, cost of acquisition, sale consideration, flat 30% tax (with Sec 115BBH(2)(b) no-loss-setoff), and 194S TDS. No FX conversion.", ""},
		{cfg.DeductionsVIASheet, "[INR] Schedule VI-A — Itemized Chapter VI-A deductions (80C, 80CCD(1B), 80CCD(2), 80D, 80E, 80G, 80TTA/80TTB, etc.) with statutory caps. No FX conversion.", ""},
		{cfg.ExemptIncomeSheet, "[INR] Schedule EI — Exempt Income (PPF/EPF tax-free interest, agricultural income, DTAA exempt income). No FX conversion.", ""},
		{cfg.AssetsLiabilitiesSheet, "[INR] Schedule AL — Immovable Assets, Movable Assets, and Liabilities at end of financial year (imported from portal Pre-fill JSON when present). No FX conversion.", ""},
		{cfg.CarryForwardLossSheet, "[INR] Schedule CFL — Brought forward House Property, STCL, and LTCL losses from earlier Assessment Years. No FX conversion.", ""},
		{cfg.TaxPaymentsSheet, "[INR] Schedule IT — Advance Tax & Self-Assessment Tax challans (BSR Code, Date of Deposit, Serial No, Amount). No FX conversion.", ""},
		{"Registered Sections", strings.Join(sectionNames, ", "), ""},
		{"", "", ""},
		{"Rate Lookup Rules (FA & FSI Sheets Only)", "How SBI TT Buying Rates Are Selected", "header"},
		{"Default (Exact Date)", "Transaction / valuation date with prior business day fallback on weekends/holidays.", ""},
		{"--rule115 flag", "Last day of the month immediately preceding the income month (prior business day fallback). Applies to Foreign source of Income (FSI) and generic mode; Foreign Assets (FA) always uses Exact Date.", ""},
		{"", "", ""},
		{"Example Commands", "", "header"},
		{"Import Form 16 / 12BA / 26AS", "incometax-tool import -i form16.pdf,form12ba.pdf,form26as.pdf -o my_itr.xlsx --pdf-password <pw>", ""},
		{"Import Indian Equity / MF XLSX", "incometax-tool import -i zerodha_taxpnl.xlsx -o my_itr.xlsx --append", ""},
		{"Import Foreign Broker CSV", "incometax-tool import -i morgan_stanley.csv,fidelity.csv -o my_itr.xlsx --append", ""},
		{"Convert full workbook", "incometax-tool convert -i my_itr.xlsx -o my_itr_computed.xlsx", ""},
		{"List brokers / sections", "incometax-tool brokers   |   incometax-tool sections", ""},
	}

	for i, line := range lines {
		r := i + 1
		cellA := fmt.Sprintf("A%d", r)
		cellB := fmt.Sprintf("B%d", r)
		_ = f.SetCellValue(sheet, cellA, line.colA)
		_ = f.SetCellValue(sheet, cellB, line.colB)
		switch line.style {
		case "title":
			_ = f.SetCellStyle(sheet, cellA, cellA, s.Title)
		case "header":
			_ = f.SetCellStyle(sheet, cellA, cellB, s.Header)
		default:
			if line.colA != "" {
				_ = f.SetCellStyle(sheet, cellA, cellA, s.BoldText)
			}
			_ = f.SetCellStyle(sheet, cellB, cellB, s.Text)
		}
	}

	sections.ApplyColWidths(f, sheet, 1, []float64{34, 100})
	return nil
}
