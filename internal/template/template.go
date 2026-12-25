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
		return []string{"foreign-transactions", "foreign-dividends", "foreign-holdings", "salary", "other-sources", "indian-capital-gains", "business-profession"}
	case itrform.ITR4:
		return []string{"salary", "other-sources", "presumptive-business", "indian-capital-gains"}
	default: // ITR-2
		return []string{"foreign-transactions", "foreign-dividends", "foreign-holdings", "salary", "other-sources", "indian-capital-gains"}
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
	useSheet := func(name string, headers []string, widths []float64) (int, error) {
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

	if len(data.Transactions) > 0 {
		c := cfg.TransactionsCols
		headers := []string{
			c.Date, c.Type, c.Symbol, c.EntityName, c.Country,
			c.Quantity, c.PriceUSD, c.GrossAmountUSD, c.FeesUSD, c.NetAmountUSD, c.Notes,
		}
		widths := []float64{14, 12, 10, 24, 16, 12, 14, 18, 12, 18, 36}
		r, err := useSheet(cfg.TransactionsSheet, headers, widths)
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

	if len(data.Dividends) > 0 {
		c := cfg.DividendsCols
		headers := []string{
			c.Date, c.Symbol, c.EntityName, c.Country,
			c.GrossDividendUSD, c.TaxWithheldUSD, c.NetDividendUSD, c.Notes,
		}
		widths := []float64{14, 10, 24, 16, 20, 18, 18, 36}
		r, err := useSheet(cfg.DividendsSheet, headers, widths)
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
			vals := []any{
				dv.Date, dv.Symbol, dv.EntityName, dv.Country,
				dv.GrossDividendUSD, dv.TaxWithheldUSD, dv.NetDividendUSD, notes,
			}
			for j, v := range vals {
				cell := sections.CellName(j+1, r)
				_ = f.SetCellValue(sheet, cell, v)
				switch j {
				case 0:
					_ = f.SetCellStyle(sheet, cell, cell, styles.Date)
				case 4, 5, 6:
					_ = f.SetCellStyle(sheet, cell, cell, styles.Currency)
				}
			}
			r++
		}
	}

	if len(data.Holdings) > 0 {
		c := cfg.HoldingsCols
		headers := []string{
			c.Symbol, c.EntityName, c.EntityAddress, c.Country, c.NatureOfInterest,
			c.AcquisitionDate, c.InitialValueUSD, c.PeakDate, c.PeakValueUSD,
			c.ClosingDate, c.ClosingValueUSD, c.GrossDividendsUSD, c.GrossSaleProceedsUSD,
		}
		widths := []float64{10, 24, 36, 16, 22, 18, 18, 14, 16, 14, 18, 22, 24}
		r, err := useSheet(cfg.HoldingsSheet, headers, widths)
		if err != nil {
			return err
		}
		sheet := sections.FindSheetName(f, cfg.HoldingsSheet)
		for _, h := range data.Holdings {
			_ = f.SetCellValue(sheet, sections.CellName(1, r), h.Symbol)
			_ = f.SetCellValue(sheet, sections.CellName(2, r), h.EntityName)
			_ = f.SetCellValue(sheet, sections.CellName(3, r), h.EntityAddress)
			_ = f.SetCellValue(sheet, sections.CellName(4, r), h.Country)
			_ = f.SetCellValue(sheet, sections.CellName(5, r), h.NatureOfInterest)
			if h.HasAcqDate {
				c := sections.CellName(6, r)
				_ = f.SetCellValue(sheet, c, h.AcquisitionDate)
				_ = f.SetCellStyle(sheet, c, c, styles.Date)
			}
			cInit := sections.CellName(7, r)
			_ = f.SetCellValue(sheet, cInit, h.InitialValueUSD)
			_ = f.SetCellStyle(sheet, cInit, cInit, styles.Currency)
			if h.HasPeakDate {
				c := sections.CellName(8, r)
				_ = f.SetCellValue(sheet, c, h.PeakDate)
				_ = f.SetCellStyle(sheet, c, c, styles.Date)
			}
			cPeak := sections.CellName(9, r)
			_ = f.SetCellValue(sheet, cPeak, h.PeakValueUSD)
			_ = f.SetCellStyle(sheet, cPeak, cPeak, styles.Currency)
			if h.HasClosingDate {
				c := sections.CellName(10, r)
				_ = f.SetCellValue(sheet, c, h.ClosingDate)
				_ = f.SetCellStyle(sheet, c, c, styles.Date)
			}
			cClose := sections.CellName(11, r)
			_ = f.SetCellValue(sheet, cClose, h.ClosingValueUSD)
			_ = f.SetCellStyle(sheet, cClose, cClose, styles.Currency)
			if h.HasGrossDividends {
				c := sections.CellName(12, r)
				_ = f.SetCellValue(sheet, c, h.GrossDividendsUSD)
				_ = f.SetCellStyle(sheet, c, c, styles.Currency)
			}
			if h.HasGrossSales {
				c := sections.CellName(13, r)
				_ = f.SetCellValue(sheet, c, h.GrossSaleProceedsUSD)
				_ = f.SetCellStyle(sheet, c, c, styles.Currency)
			}
			r++
		}
	}

	if len(data.Salaries) > 0 {
		c := cfg.SalaryCols
		headers := []string{
			c.Source, c.EmployerName, c.EmployerTAN, c.FinancialYear,
			c.GrossSalary17_1, c.Perquisites17_2, c.ProfitsInLieu17_3,
			c.ExemptionsSec10, c.StandardDeduction, c.EntertainmentAllowance,
			c.ProfessionalTax, c.ChapterVIADeductions, c.TDSDeducted, c.Notes,
		}
		widths := []float64{12, 24, 14, 14, 22, 20, 22, 20, 26, 26, 22, 24, 22, 40}
		r, err := useSheet(cfg.SalarySheet, headers, widths)
		if err != nil {
			return err
		}
		sheet := sections.FindSheetName(f, cfg.SalarySheet)
		for _, sal := range data.Salaries {
			vals := []any{
				sal.Source, sal.EmployerName, sal.EmployerTAN, sal.FinancialYear,
				sal.GrossSalary17_1, sal.Perquisites17_2, sal.ProfitsInLieu17_3,
				sal.ExemptionsSec10, sal.StandardDeduction, sal.EntertainmentAllowance,
				sal.ProfessionalTax, sal.ChapterVIADeductions, sal.TDSDeducted, sal.Notes,
			}
			for j, v := range vals {
				cell := sections.CellName(j+1, r)
				_ = f.SetCellValue(sheet, cell, v)
				if j >= 4 && j <= 12 {
					_ = f.SetCellStyle(sheet, cell, cell, styles.Currency)
				}
			}
			r++
		}
	}

	if len(data.OtherSources) > 0 {
		c := cfg.OtherSourcesCols
		headers := []string{
			c.Source, c.Category, c.PayerName, c.PayerTAN, c.SectionCode,
			c.Date, c.GrossAmountINR, c.TDSDeductedINR, c.TDSDepositedINR, c.Notes,
		}
		widths := []float64{12, 26, 26, 14, 10, 14, 20, 18, 18, 34}
		r, err := useSheet(cfg.OtherSourcesSheet, headers, widths)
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

	if len(data.IndianCapitalGains) > 0 {
		c := cfg.IndianCGCols
		headers := []string{
			c.AssetType, c.SymbolOrScheme, c.ISIN, c.Quantity,
			c.BuyDate, c.SellDate, c.BuyValueINR, c.SellValueINR,
			c.ExpensesINR, c.FMV31Jan2018INR, c.RealizedGainINR,
			c.GainType, c.Broker, c.Notes,
		}
		widths := []float64{20, 34, 16, 12, 14, 14, 18, 18, 14, 20, 20, 14, 14, 38}
		r, err := useSheet(cfg.IndianCGSheet, headers, widths)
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

	if !existing {
		if firstUsed == "" {
			_ = f.SetSheetName("Sheet1", cfg.TransactionsSheet)
			if sec, ok := sections.Get("foreign-transactions"); ok {
				_ = sec.WriteTemplate(f, cfg, styles)
			}
			firstUsed = cfg.TransactionsSheet
		}
		if err := buildInstructionsSheet(f, cfg, styles); err != nil {
			return err
		}
		if idx, err := f.GetSheetIndex(firstUsed); err == nil {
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
		{cfg.TransactionsSheet, "[USD -> INR] Foreign stock buys, sells, RSU vests, ESPP purchases in USD. Converted using SBI TT Buying rates.", ""},
		{cfg.DividendsSheet, "[USD -> INR] Foreign dividends & tax withheld in USD. Leave Tax Withheld and Net Dividend blank to auto-compute 25% tax / 75% net. Converted using SBI TT Buying rates; adds Schedule OS & FSI summaries.", ""},
		{cfg.HoldingsSheet, "[USD -> INR] Foreign assets for Schedule FA (Table A3). Initial/Peak/Closing always use exact-date SBI TT Buying rates.", ""},
		{cfg.SalarySheet, "[INR] Salary details from Form 16, Form 12BA (perquisites), and Form 12B (previous employer). No FX conversion.", ""},
		{cfg.OtherSourcesSheet, "[INR] Savings bank interest, FD/term deposit interest, Indian/MF dividends from Form 26AS (Sec 194A/194/194K) or manual entry. No FX conversion.", ""},
		{cfg.IndianCGSheet, "[INR] Indian Equity & Mutual Fund sales from Zerodha/Groww/Kuvera/CAMS/KFintech/MFCentral XLSX. Budget 2024 & Sec 112A grandfathering applied automatically. No FX conversion.", ""},
		{"Registered Sections", strings.Join(sectionNames, ", "), ""},
		{"", "", ""},
		{"Rate Lookup Rules (Foreign Sheets Only)", "How SBI TT Buying Rates Are Selected", "header"},
		{"Default (Exact Date)", "Transaction date with prior business day fallback on weekends/holidays.", ""},
		{"--rule115 flag", "Last day of the month immediately preceding the transaction month (prior business day fallback). Applies to Foreign Transactions, Foreign Dividends, and generic mode.", ""},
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
