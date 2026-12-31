package itrform

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/anandf/incometax-tool/internal/brokers"
	"github.com/anandf/incometax-tool/internal/config"
	"github.com/anandf/incometax-tool/internal/sections"
	"github.com/anandf/incometax-tool/internal/taxdocs"
	"github.com/xuri/excelize/v2"
)

var (
	reBusinessTDS = regexp.MustCompile(`\b(194C|194J|194JB|194H|194O)\b`)
	reVDATDS      = regexp.MustCompile(`\b194S\b`)
)

// InferFromFiles inspects input files (Pre-filled JSON, AIS JSON, Form 26AS PDF/caret text,
// Form 16/12BA/12B, Foreign broker CSVs, and Excel workbooks) to infer the appropriate ITR form.
func InferFromFiles(paths []string, pdfPassword string) (Recommendation, error) {
	if len(paths) == 0 {
		return Recommend(Profile{}), nil
	}

	var p Profile
	var notes []string
	var salaryEst, otherEst, bizEst float64

	for _, path := range paths {
		ext := strings.ToLower(filepath.Ext(path))
		base := filepath.Base(path)

		switch ext {
		case ".json":
			data, err := os.ReadFile(path)
			if err != nil {
				return Recommendation{}, fmt.Errorf("read %q: %w", path, err)
			}
			kind := taxdocs.DetectJSONDocType(data)
			switch kind {
			case "itr-prefill":
				inferFromPrefillJSON(data, base, &p, &salaryEst, &otherEst, &bizEst, &notes)
			case "ais":
				inferFromAISJSON(data, base, &p, &salaryEst, &otherEst, &bizEst, &notes)
			default:
				notes = append(notes, fmt.Sprintf("%s: unrecognized JSON format", base))
			}

		case ".pdf", ".txt":
			text, err := taxdocs.ExtractPDFText(path, pdfPassword)
			if err != nil {
				return Recommendation{}, err
			}
			kind := taxdocs.DetectTextDocType(text)
			switch kind {
			case "26as-text":
				inferFrom26AS(text, true, base, &p, &salaryEst, &otherEst, &bizEst, &notes)
			case "26as":
				inferFrom26AS(text, false, base, &p, &salaryEst, &otherEst, &bizEst, &notes)
			case "form16", "form12ba", "form12b":
				rec, _, err := taxdocs.ParseSalaryDoc(text, kind, base)
				if err == nil && rec != nil {
					gross := rec.GrossSalary17_1 + rec.Perquisites17_2 + rec.ProfitsInLieu17_3 - rec.ExemptionsSec10
					if gross > 0 {
						salaryEst += gross
						notes = append(notes, fmt.Sprintf("%s: detected %s salary (est. ₹%.0f)", base, rec.Source, gross))
					}
				}
			}

		case ".csv":
			tables, err := brokers.LoadTables(path)
			if err == nil {
				if b, err := brokers.Detect(tables); err == nil {
					p.HasForeignAssetsOrIncome = true
					notes = append(notes, fmt.Sprintf("%s: detected foreign broker export (%s)", base, b.Name()))
				}
			}

		case ".xlsx", ".xlsm":
			if err := inferFromXLSX(path, base, &p, &salaryEst, &otherEst, &bizEst, &notes); err != nil {
				return Recommendation{}, err
			}
		}
	}

	estTotal := salaryEst + otherEst + bizEst + p.LTCG112AAmount
	if estTotal > p.TotalIncomeINR {
		p.TotalIncomeINR = estTotal
	}

	rec := Recommend(p)
	rec.Reasons = append(rec.Reasons, notes...)
	return rec, nil
}

func inferFromPrefillJSON(data []byte, base string, p *Profile, salaryEst, otherEst, bizEst *float64, notes *[]string) {
	var root map[string]any
	if err := json.Unmarshal(data, &root); err != nil {
		return
	}
	if itr, ok := root["ITR"].(map[string]any); ok {
		for _, k := range []string{"ITR1", "ITR2", "ITR3", "ITR4"} {
			if sub, ok := itr[k].(map[string]any); ok {
				*notes = append(*notes, fmt.Sprintf("%s: base JSON contains %s", base, k))
				if _, hasFA := sub["ScheduleFA"]; hasFA {
					p.HasForeignAssetsOrIncome = true
				}
				if _, hasFSI := sub["ScheduleFSI"]; hasFSI {
					p.HasForeignAssetsOrIncome = true
				}
				if _, hasBP := sub["ScheduleBP"]; hasBP {
					p.HasBusinessOrProfession = true
					if k == "ITR4" {
						p.UsesPresumptiveScheme = true
					} else {
						p.HasRegularBooksOrFO = true
					}
				}
				if _, hasCG := sub["ScheduleCGFor23"]; hasCG {
					p.HasSTCGOrOtherCG = true
				}
				if _, hasVDA := sub["ScheduleVDA"]; hasVDA {
					p.HasSTCGOrOtherCG = true
				}
			}
		}
	} else if taxdocs.IsRawPortalPrefillJSON(root) {
		*notes = append(*notes, fmt.Sprintf("%s: raw CBDT e-Filing portal Pre-fill JSON", base))
		if pi, ok := root["personalInfo"].(map[string]any); ok {
			if fs, ok := pi["filingStatus"].(map[string]any); ok {
				if rs, ok := fs["residentialStatus"].(string); ok {
					switch strings.ToUpper(strings.TrimSpace(rs)) {
					case "NRI", "NR":
						p.ResidentialStatus = "NRI"
					case "RNOR", "NOR":
						p.ResidentialStatus = "RNOR"
					}
				}
			}
		}
		if f26, ok := root["form26as"].(map[string]any); ok {
			if p44, ok := f26["persumptiveInc44ADA"].(map[string]any); ok {
				if gr, ok := p44["grsReceipt"].(float64); ok && gr > 0 {
					p.HasBusinessOrProfession = true
					p.UsesPresumptiveScheme = true
					*bizEst += gr * 0.50
					*notes = append(*notes, fmt.Sprintf("%s: form26as shows Sec 44ADA gross receipts (₹%.0f)", base, gr))
				}
			}
		}
		if last, ok := root["lastFiledITR"].(map[string]any); ok {
			if flag, ok := last["assetOutIndiaFlag"].(string); ok && strings.EqualFold(strings.TrimSpace(flag), "YES") {
				p.HasForeignAssetsOrIncome = true
				*notes = append(*notes, fmt.Sprintf("%s: lastFiledITR indicates foreign assets (assetOutIndiaFlag=YES)", base))
			}
			if hp, ok := last["scheduleHP"].(map[string]any); ok {
				if props, ok := hp["propertyDetails"].([]any); ok && len(props) > 1 {
					if len(props) > p.HousePropertiesCount {
						p.HousePropertiesCount = len(props)
					}
					*notes = append(*notes, fmt.Sprintf("%s: lastFiledITR lists %d house properties", base, len(props)))
				}
			}
			if dir, ok := last["compDirectorPrvYrFlg"].(string); ok && strings.EqualFold(strings.TrimSpace(dir), "Y") {
				p.IsDirectorOrUnlistedEquity = true
			}
			if unl, ok := last["heldUnlistedEqShrPrYrFlg"].(string); ok && strings.EqualFold(strings.TrimSpace(unl), "Y") {
				p.IsDirectorOrUnlistedEquity = true
			}
		}
	}
	if res, err := taxdocs.ParseITRPrefillJSON(data, base); err == nil {
		for _, s := range res.Salaries {
			*salaryEst += s.GrossSalary17_1 + s.Perquisites17_2 + s.ProfitsInLieu17_3 - s.ExemptionsSec10
		}
		for _, o := range res.OtherSources {
			*otherEst += o.GrossAmountINR
		}
	}
}

func inferFromAISJSON(data []byte, base string, p *Profile, salaryEst, otherEst, bizEst *float64, notes *[]string) {
	upper := strings.ToUpper(string(data))
	if reBusinessTDS.MatchString(upper) {
		p.HasBusinessOrProfession = true
		p.UsesPresumptiveScheme = true
		*notes = append(*notes, fmt.Sprintf("%s: AIS contains business/professional TDS section (194C/194J/194H/194O)", base))
	}
	if reVDATDS.MatchString(upper) {
		p.HasSTCGOrOtherCG = true
		*notes = append(*notes, fmt.Sprintf("%s: AIS contains VDA/crypto TDS section 194S", base))
	}
	if res, err := taxdocs.ParseAISJSON(data, base); err == nil {
		for _, s := range res.Salaries {
			*salaryEst += s.GrossSalary17_1
		}
		for _, o := range res.OtherSources {
			if reBusinessTDS.MatchString(strings.ToUpper(o.SectionCode)) {
				*bizEst += o.GrossAmountINR
			} else {
				*otherEst += o.GrossAmountINR
			}
		}
	}
}

func inferFrom26AS(text string, isCaret bool, base string, p *Profile, salaryEst, otherEst, bizEst *float64, notes *[]string) {
	var other []taxdocsOtherRef
	var err error
	if isCaret {
		osList, salList, _, e := taxdocs.ParseForm26ASCaretText(text, base)
		err = e
		for _, o := range osList {
			other = append(other, taxdocsOtherRef{sec: o.SectionCode, gross: o.GrossAmountINR})
		}
		if len(salList) > 0 {
			for _, line := range strings.Split(text, "\n") {
				if strings.Contains(line, "^192^") {
					fields := strings.Split(line, "^")
					if len(fields) >= 3 {
						if v, ok, _ := taxdocs.ParseINR(fields[len(fields)-3]); ok && v > 0 {
							*salaryEst += v
						}
					}
				}
			}
		}
	} else {
		osList, _, _, e := taxdocs.ParseForm26AS(text, base)
		err = e
		for _, o := range osList {
			other = append(other, taxdocsOtherRef{sec: o.SectionCode, gross: o.GrossAmountINR})
		}
		// Estimate Sec 192 salary from plain text lines containing "192" and date.
		for _, line := range strings.Split(text, "\n") {
			fields := strings.Fields(line)
			if len(fields) >= 6 && strings.Contains(line, " 192 ") {
				if v, ok, _ := taxdocs.ParseINR(fields[len(fields)-3]); ok && v > 0 {
					*salaryEst += v
				}
			}
		}
	}
	if err != nil {
		return
	}

	var sawBiz, sawVDA bool
	for _, o := range other {
		sec := strings.ToUpper(strings.TrimSpace(o.sec))
		switch {
		case reBusinessTDS.MatchString(sec):
			p.HasBusinessOrProfession = true
			p.UsesPresumptiveScheme = true
			*bizEst += o.gross
			sawBiz = true
		case reVDATDS.MatchString(sec):
			p.HasSTCGOrOtherCG = true
			sawVDA = true
		default:
			*otherEst += o.gross
		}
	}
	if sawBiz {
		*notes = append(*notes, fmt.Sprintf("%s: Form 26AS shows business/professional TDS (194C/194J/194H/194O); assuming presumptive (ITR-4) unless regular books apply (ITR-3)", base))
	}
	if sawVDA {
		*notes = append(*notes, fmt.Sprintf("%s: Form 26AS shows VDA/crypto TDS (194S)", base))
	}
}

type taxdocsOtherRef struct {
	sec   string
	gross float64
}

func inferFromXLSX(path, base string, p *Profile, salaryEst, otherEst, bizEst *float64, notes *[]string) error {
	f, err := excelize.OpenFile(path)
	if err != nil {
		return fmt.Errorf("open %q: %w", path, err)
	}
	defer func() { _ = f.Close() }()

	cfg := config.DefaultConfig()
	hasDataRows := func(sheetName string) ([][]string, bool) {
		actual := sections.FindSheetName(f, sheetName)
		if actual == "" {
			return nil, false
		}
		rows, err := f.GetRows(actual)
		if err != nil || len(rows) <= 1 {
			return nil, false
		}
		for i := 1; i < len(rows); i++ {
			if !sections.IsEmptyRow(rows[i]) {
				return rows, true
			}
		}
		return nil, false
	}

	// Foreign asset / foreign source income sheets (new canonical names + legacy aliases).
	for _, sName := range []string{cfg.TransactionsSheet, cfg.DividendsSheet, "Dividends", cfg.HoldingsSheet, "Holdings"} {
		if _, ok := hasDataRows(sName); ok {
			p.HasForeignAssetsOrIncome = true
			*notes = append(*notes, fmt.Sprintf("%s: contains foreign data on %q sheet", base, sName))
			break
		}
	}

	// Presumptive business sheet (ITR-4).
	if rows, ok := hasDataRows(cfg.PresumptiveSheet); ok {
		p.HasBusinessOrProfession = true
		p.UsesPresumptiveScheme = true
		*notes = append(*notes, fmt.Sprintf("%s: contains %q sheet", base, cfg.PresumptiveSheet))
		im := sections.BuildHeaderIndex(rows[0])
		declCol := sections.FindCol(im, cfg.PresumptiveCols.DeclaredIncomeINR)
		for i := 1; i < len(rows); i++ {
			if sections.IsEmptyRow(rows[i]) || strings.EqualFold(strings.TrimSpace(sections.GetCell(rows[i], 0)), "Total") {
				continue
			}
			v, _, _ := sections.ParseAmount(sections.GetCell(rows[i], declCol))
			*bizEst += v
		}
	}

	// Regular business sheet (ITR-3).
	if rows, ok := hasDataRows(cfg.BusinessSheet); ok {
		p.HasBusinessOrProfession = true
		p.HasRegularBooksOrFO = true
		*notes = append(*notes, fmt.Sprintf("%s: contains %q sheet", base, cfg.BusinessSheet))
		im := sections.BuildHeaderIndex(rows[0])
		gCol := sections.FindCol(im, cfg.BusinessCols.GrossReceiptsINR)
		for i := 1; i < len(rows); i++ {
			if sections.IsEmptyRow(rows[i]) || strings.EqualFold(strings.TrimSpace(sections.GetCell(rows[i], 0)), "Total") {
				continue
			}
			v, _, _ := sections.ParseAmount(sections.GetCell(rows[i], gCol))
			*bizEst += v
		}
	}

	// Salary sheet.
	if rows, ok := hasDataRows(cfg.SalarySheet); ok {
		im := sections.BuildHeaderIndex(rows[0])
		g1 := sections.FindCol(im, cfg.SalaryCols.GrossSalary17_1)
		g2 := sections.FindCol(im, cfg.SalaryCols.Perquisites17_2)
		g3 := sections.FindCol(im, cfg.SalaryCols.ProfitsInLieu17_3)
		s10 := sections.FindCol(im, cfg.SalaryCols.ExemptionsSec10)
		for i := 1; i < len(rows); i++ {
			if sections.IsEmptyRow(rows[i]) || strings.EqualFold(strings.TrimSpace(sections.GetCell(rows[i], 0)), "Total") {
				continue
			}
			v1, _, _ := sections.ParseAmount(sections.GetCell(rows[i], g1))
			v2, _, _ := sections.ParseAmount(sections.GetCell(rows[i], g2))
			v3, _, _ := sections.ParseAmount(sections.GetCell(rows[i], g3))
			ex, _, _ := sections.ParseAmount(sections.GetCell(rows[i], s10))
			*salaryEst += v1 + v2 + v3 - ex
		}
	}

	// Other Sources sheet.
	if rows, ok := hasDataRows(cfg.OtherSourcesSheet); ok {
		im := sections.BuildHeaderIndex(rows[0])
		gCol := sections.FindCol(im, cfg.OtherSourcesCols.GrossAmountINR)
		for i := 1; i < len(rows); i++ {
			if sections.IsEmptyRow(rows[i]) || strings.EqualFold(strings.TrimSpace(sections.GetCell(rows[i], 0)), "Total") {
				continue
			}
			v, _, _ := sections.ParseAmount(sections.GetCell(rows[i], gCol))
			*otherEst += v
		}
	}

	// Indian Capital Gains sheet.
	if rows, ok := hasDataRows(cfg.IndianCGSheet); ok {
		im := sections.BuildHeaderIndex(rows[0])
		assetCol := sections.FindCol(im, cfg.IndianCGCols.AssetType)
		bDateCol := sections.FindCol(im, cfg.IndianCGCols.BuyDate)
		sDateCol := sections.FindCol(im, cfg.IndianCGCols.SellDate)
		bValCol := sections.FindCol(im, cfg.IndianCGCols.BuyValueINR)
		sValCol := sections.FindCol(im, cfg.IndianCGCols.SellValueINR)
		expCol := sections.FindCol(im, cfg.IndianCGCols.ExpensesINR)
		fmvCol := sections.FindCol(im, cfg.IndianCGCols.FMV31Jan2018INR)
		gainCol := sections.FindCol(im, cfg.IndianCGCols.RealizedGainINR)
		typeCol := sections.FindCol(im, cfg.IndianCGCols.GainType)
		actual := sections.FindSheetName(f, cfg.IndianCGSheet)

		for i := 1; i < len(rows); i++ {
			row := rows[i]
			if sections.IsEmptyRow(row) || strings.EqualFold(strings.TrimSpace(sections.GetCell(row, 0)), "Total") {
				continue
			}
			bVal, _, _ := sections.ParseAmount(sections.GetCell(row, bValCol))
			sVal, _, _ := sections.ParseAmount(sections.GetCell(row, sValCol))
			eVal, _, _ := sections.ParseAmount(sections.GetCell(row, expCol))
			fmv, _, _ := sections.ParseAmount(sections.GetCell(row, fmvCol))
			gVal, hasG, _ := sections.ParseAmount(sections.GetCell(row, gainCol))
			bd, bdErr := sections.ParseExcelDate(f, actual, sections.CellName(bDateCol+1, i+1), sections.GetCell(row, bDateCol))
			sd, sdErr := sections.ParseExcelDate(f, actual, sections.CellName(sDateCol+1, i+1), sections.GetCell(row, sDateCol))
			if bDateCol < 0 {
				bdErr = strconv.ErrSyntax
			}
			if sDateCol < 0 {
				sdErr = strconv.ErrSyntax
			}
			cls := sections.ClassifyIndianCG(
				sections.GetCell(row, assetCol), bd, sd, bdErr == nil, sdErr == nil,
				bVal, sVal, eVal, fmv, gVal, hasG, sections.GetCell(row, typeCol),
			)
			if cls.TaxCategory == "LTCG 112A" {
				p.LTCG112AAmount += cls.Gain
			} else if cls.Gain != 0 {
				p.HasSTCGOrOtherCG = true
			}
		}
	}

	// Section 112 Property & Other Assets Capital Gains sheet (disqualifies ITR-1/ITR-4 -> ITR-2/ITR-3).
	if rows, ok := hasDataRows(cfg.OtherAssetsCGSheet); ok {
		p.HasSTCGOrOtherCG = true
		*notes = append(*notes, fmt.Sprintf("%s: contains Section 112 capital gains on %q sheet", base, cfg.OtherAssetsCGSheet))
		im := sections.BuildHeaderIndex(rows[0])
		saleCol := sections.FindCol(im, cfg.OtherAssetsCGCols.SaleConsiderationINR)
		costCol := sections.FindCol(im, cfg.OtherAssetsCGCols.CostOfAcquisitionINR)
		for i := 1; i < len(rows); i++ {
			if sections.IsEmptyRow(rows[i]) || strings.EqualFold(strings.TrimSpace(sections.GetCell(rows[i], 0)), "Total") {
				continue
			}
			sv, _, _ := sections.ParseAmount(sections.GetCell(rows[i], saleCol))
			cv, _, _ := sections.ParseAmount(sections.GetCell(rows[i], costCol))
			if sv > cv {
				*otherEst += sv - cv
			}
		}
	}

	// Virtual Digital Assets (VDA - Sec 115BBH) sheet (disqualifies ITR-1/ITR-4 -> ITR-2/ITR-3).
	if rows, ok := hasDataRows(cfg.VDASheet); ok {
		p.HasSTCGOrOtherCG = true
		*notes = append(*notes, fmt.Sprintf("%s: contains Virtual Digital Assets (Schedule VDA) on %q sheet", base, cfg.VDASheet))
		im := sections.BuildHeaderIndex(rows[0])
		headCol := sections.FindCol(im, cfg.VDACols.HeadOfIncome)
		saleCol := sections.FindCol(im, cfg.VDACols.SaleConsiderationINR)
		costCol := sections.FindCol(im, cfg.VDACols.CostOfAcquisitionINR)
		for i := 1; i < len(rows); i++ {
			if sections.IsEmptyRow(rows[i]) || strings.EqualFold(strings.TrimSpace(sections.GetCell(rows[i], 0)), "Total") {
				continue
			}
			if strings.Contains(strings.ToLower(sections.GetCell(rows[i], headCol)), "business") {
				p.HasBusinessOrProfession = true
				p.HasRegularBooksOrFO = true
			}
			sv, _, _ := sections.ParseAmount(sections.GetCell(rows[i], saleCol))
			cv, _, _ := sections.ParseAmount(sections.GetCell(rows[i], costCol))
			if sv > cv {
				*otherEst += sv - cv
			}
		}
	}

	// If no canonical sheets matched, check foreign broker XLSX export.
	if !p.HasForeignAssetsOrIncome && !p.HasBusinessOrProfession && *salaryEst == 0 && *otherEst == 0 {
		if tables, err := brokers.LoadTables(path); err == nil {
			if b, err := brokers.Detect(tables); err == nil {
				p.HasForeignAssetsOrIncome = true
				*notes = append(*notes, fmt.Sprintf("%s: detected foreign broker XLSX (%s)", base, b.Name()))
			}
		}
	}
	return nil
}
