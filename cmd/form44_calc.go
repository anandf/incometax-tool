package cmd

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Form44Profile holds Part A taxpayer details and Indian tax rate parameters.
type Form44Profile struct {
	Name               string             `json:"name,omitempty"`
	PAN                string             `json:"pan,omitempty"`
	ResidentialStatus  string             `json:"residential_status,omitempty"`
	Email              string             `json:"email,omitempty"`
	Mobile             string             `json:"mobile,omitempty"`
	TotalIndianTax     float64            `json:"total_indian_tax,omitempty"`
	TotalTaxableIncome float64            `json:"total_taxable_income,omitempty"`
	IndianTaxRate      float64            `json:"indian_tax_rate,omitempty"`
	HeadTaxRates       map[string]float64 `json:"head_tax_rates,omitempty"`
}

// Form44CalcConfig controls Rule 76 computation behavior.
type Form44CalcConfig struct {
	TaxYear          string
	Profile          Form44Profile
	EnforceDTAACap   bool
	IncludeOutOfYear bool
}

// Form44PartA stores general taxpayer and filing metadata for Part A.
type Form44PartA struct {
	Name                  string  `json:"name,omitempty"`
	PAN                   string  `json:"pan,omitempty"`
	ResidentialStatus     string  `json:"residential_status"`
	Email                 string  `json:"email,omitempty"`
	Mobile                string  `json:"mobile,omitempty"`
	TaxYear               string  `json:"tax_year"`
	AssessmentYear        string  `json:"assessment_year"`
	EffectiveIndianRate   float64 `json:"effective_indian_tax_rate_pct"`
	TotalIndianTax        float64 `json:"total_indian_tax,omitempty"`
	TotalTaxableIncome    float64 `json:"total_taxable_income,omitempty"`
}

// AuditTrailRow records per-event Rule 76 FX conversion and DTAA validation.
type AuditTrailRow struct {
	Date                  string  `json:"date"`
	Country               string  `json:"country"`
	CountryCode           string  `json:"country_code"`
	HeadOfIncome          string  `json:"head_of_income"`
	IncomeNature          string  `json:"income_nature"`
	Symbol                string  `json:"symbol,omitempty"`
	Currency              string  `json:"currency"`
	GrossIncomeFC         float64 `json:"gross_income_fc"`
	TaxWithheldFC         float64 `json:"tax_withheld_fc"`
	DTAAArticle           string  `json:"dtaa_article,omitempty"`
	DTAARate              float64 `json:"dtaa_rate_pct,omitempty"`
	TTBRTargetDate        string  `json:"ttbr_target_date"`
	TTBREffectiveDate     string  `json:"ttbr_effective_date"`
	TTBRRate              float64 `json:"ttbr_rate"`
	TTBRSourcePDF         string  `json:"ttbr_source_pdf,omitempty"`
	GrossIncomeINR        float64 `json:"gross_income_inr"`
	TaxPaidINR            float64 `json:"tax_paid_inr"`
	DTAACapApplied        bool    `json:"dtaa_cap_applied"`
	ExcessOverDTAACapFC   float64 `json:"excess_over_dtaa_cap_fc,omitempty"`
	ExcessOverDTAACapINR  float64 `json:"excess_over_dtaa_cap_inr,omitempty"`
	EligibleForeignTaxINR float64 `json:"eligible_foreign_tax_inr"`
	IndianTaxRate         float64 `json:"indian_tax_rate_pct"`
	IndianTaxPayableINR   float64 `json:"indian_tax_payable_inr"`
	DTAAStatusNote        string  `json:"dtaa_status_note"`
	SourceRef             string  `json:"source_ref,omitempty"`
}

// PartBSummaryRow is a portal-ready aggregated row grouped by Country, Head of Income, and DTAA Article.
type PartBSummaryRow struct {
	SlNo                  int     `json:"sl_no"`
	Country               string  `json:"country"`
	CountryCode           string  `json:"country_code"`
	HeadOfIncome          string  `json:"head_of_income"`
	ReliefSection         string  `json:"relief_section"`
	DTAAArticle           string  `json:"dtaa_article,omitempty"`
	DTAARate              float64 `json:"dtaa_rate_pct,omitempty"`
	Currency              string  `json:"currency"`
	GrossIncomeFC         float64 `json:"gross_income_fc"`
	GrossIncomeINR        float64 `json:"gross_income_inr"`
	TaxPaidFC             float64 `json:"tax_paid_fc"`
	TaxPaidINR            float64 `json:"tax_paid_inr"`
	EligibleForeignTaxINR float64 `json:"eligible_foreign_tax_inr"`
	IndianTaxRate         float64 `json:"indian_tax_rate_pct"`
	IndianTaxPayableINR   float64 `json:"indian_tax_payable_inr"`
	FTCClaimedINR         float64 `json:"ftc_claimed_inr"`
	EventCount            int     `json:"event_count"`
}

// PartCRefundRow is a Rule 76(14) foreign tax refund adjustment row.
type PartCRefundRow struct {
	SlNo                  int     `json:"sl_no"`
	RefundDate            string  `json:"refund_date"`
	Country               string  `json:"country"`
	CountryCode           string  `json:"country_code"`
	OriginalTaxYear       string  `json:"original_tax_year"`
	Reason                string  `json:"reason"`
	Currency              string  `json:"currency"`
	RefundAmountFC        float64 `json:"refund_amount_fc"`
	FTCPortionFC          float64 `json:"ftc_portion_fc"`
	TTBRTargetDate        string  `json:"ttbr_target_date"`
	TTBREffectiveDate     string  `json:"ttbr_effective_date"`
	TTBRRate              float64 `json:"ttbr_rate"`
	TTBRSourcePDF         string  `json:"ttbr_source_pdf,omitempty"`
	RefundAmountINR       float64 `json:"refund_amount_inr"`
	FTCPortionINR         float64 `json:"ftc_portion_inr"`
	OriginalFTCClaimedINR float64 `json:"original_ftc_claimed_inr,omitempty"`
	SourceRef             string  `json:"source_ref,omitempty"`
}

// Form44Totals summarizes all monetary totals in INR.
type Form44Totals struct {
	TotalForeignIncomeINR      float64 `json:"total_foreign_income_inr"`
	TotalForeignTaxPaidINR     float64 `json:"total_foreign_tax_paid_inr"`
	TotalEligibleForeignTaxINR float64 `json:"total_eligible_foreign_tax_inr"`
	TotalIndianTaxPayableINR   float64 `json:"total_indian_tax_payable_inr"`
	TotalFTCClaimedINR         float64 `json:"total_ftc_claimed_inr"`
	TotalPartCRefundINR        float64 `json:"total_part_c_refund_inr"`
	TotalPartCFTCPortionINR    float64 `json:"total_part_c_ftc_portion_inr"`
}

// Form44Report is the complete computed output serialized to Excel and JSON.
type Form44Report struct {
	SchemaVersion  string            `json:"schema_version"`
	Rule           string            `json:"rule"`
	TaxYear        string            `json:"tax_year"`
	AssessmentYear string            `json:"assessment_year"`
	GeneratedAt    string            `json:"generated_at"`
	PartA          Form44PartA       `json:"part_a"`
	PartB          []PartBSummaryRow `json:"part_b"`
	PartC          []PartCRefundRow  `json:"part_c"`
	AuditTrail     []AuditTrailRow   `json:"audit_trail"`
	Warnings       []string          `json:"warnings,omitempty"`
	Totals         Form44Totals      `json:"totals"`
}

// ParseTaxYearBounds parses a tax year like "2026-27" into its Indian FY date bounds
// (2026-04-01 through 2027-03-31) and corresponding Assessment Year ("2027-28").
func ParseTaxYearBounds(taxYear string) (start, end time.Time, assessmentYear string, err error) {
	s := strings.TrimSpace(taxYear)
	u := strings.ToUpper(s)
	if strings.HasPrefix(u, "FY") {
		s = strings.TrimSpace(s[2:])
	}
	parts := strings.Split(s, "-")
	if len(parts) != 2 || len(parts[0]) != 4 {
		return time.Time{}, time.Time{}, "", fmt.Errorf("invalid --tax-year %q; expected format YYYY-YY (e.g. 2026-27)", taxYear)
	}
	startYear, err := strconv.Atoi(parts[0])
	if err != nil {
		return time.Time{}, time.Time{}, "", fmt.Errorf("invalid start year in --tax-year %q", taxYear)
	}
	endSuffix := parts[1]
	if len(endSuffix) == 4 {
		endSuffix = endSuffix[2:]
	}
	if len(endSuffix) != 2 {
		return time.Time{}, time.Time{}, "", fmt.Errorf("invalid end year in --tax-year %q; expected YYYY-YY", taxYear)
	}
	endYY, err := strconv.Atoi(endSuffix)
	if err != nil || endYY != (startYear+1)%100 {
		return time.Time{}, time.Time{}, "", fmt.Errorf("invalid --tax-year %q; end year must follow start year (e.g. %d-%02d)",
			taxYear, startYear, (startYear+1)%100)
	}
	start = time.Date(startYear, time.April, 1, 0, 0, 0, 0, time.UTC)
	end = time.Date(startYear+1, time.March, 31, 0, 0, 0, 0, time.UTC)
	assessmentYear = fmt.Sprintf("%d-%02d", startYear+1, (startYear+2)%100)
	return start, end, assessmentYear, nil
}

// ResolveEffectiveIndianTaxRate determines the applicable Indian tax rate (%) for a given head of income.
func ResolveEffectiveIndianTaxRate(profile Form44Profile, head string) (float64, error) {
	if profile.IndianTaxRate < 0 || profile.TotalIndianTax < 0 || profile.TotalTaxableIncome < 0 {
		return 0, fmt.Errorf("Indian tax rates and amounts must be non-negative")
	}
	if profile.HeadTaxRates != nil {
		if rate, ok := profile.HeadTaxRates[head]; ok && rate > 0 {
			return rate, nil
		}
	}
	if profile.IndianTaxRate > 0 {
		return profile.IndianTaxRate, nil
	}
	if profile.TotalTaxableIncome > 0 {
		return (profile.TotalIndianTax / profile.TotalTaxableIncome) * 100.0, nil
	}
	return 0, nil
}

func paiseToRupees(p int64) float64 {
	return float64(p) / 100.0
}

type partBKey struct {
	country       string
	head          string
	reliefSection string
	dtaaArticle   string
	currency      string
}

type partBAccum struct {
	countryCode     string
	dtaaRate        float64
	grossFCPaise    int64
	grossINRPaise   int64
	taxPaidFCPaise  int64
	taxPaidINRPaise int64
	eligiblePaise   int64
	indianRate      float64
	eventCount      int
}

// CalculateForm44 computes Part A, Part B, Part C, and Audit Trail using Rule 76 FX rules
// and exact integer paise arithmetic.
func CalculateForm44(income []ForeignIncomeEvent, refunds []ForeignTaxRefundEvent, rates *TTBRStore, cfg Form44CalcConfig) (*Form44Report, error) {
	tyStart, tyEnd, ay, err := ParseTaxYearBounds(cfg.TaxYear)
	if err != nil {
		return nil, err
	}

	resStatus := strings.TrimSpace(cfg.Profile.ResidentialStatus)
	if resStatus == "" {
		resStatus = "Resident"
	}
	defaultRate, err := ResolveEffectiveIndianTaxRate(cfg.Profile, "")
	if err != nil {
		return nil, err
	}

	report := &Form44Report{
		SchemaVersion:  "form44-prefill-v1",
		Rule:           "Rule 76, Income-tax Rules, 2026",
		TaxYear:        cfg.TaxYear,
		AssessmentYear: ay,
		GeneratedAt:    time.Now().UTC().Format(time.RFC3339),
		PartA: Form44PartA{
			Name:                cfg.Profile.Name,
			PAN:                 cfg.Profile.PAN,
			ResidentialStatus:   resStatus,
			Email:               cfg.Profile.Email,
			Mobile:              cfg.Profile.Mobile,
			TaxYear:             cfg.TaxYear,
			AssessmentYear:      ay,
			EffectiveIndianRate: defaultRate,
			TotalIndianTax:      cfg.Profile.TotalIndianTax,
			TotalTaxableIncome:  cfg.Profile.TotalTaxableIncome,
		},
	}

	if defaultRate == 0 && len(income) > 0 {
		hasAnyOverride := false
		for _, r := range cfg.Profile.HeadTaxRates {
			if r > 0 {
				hasAnyOverride = true
				break
			}
		}
		if !hasAnyOverride {
			report.Warnings = append(report.Warnings,
				"Indian tax rate not provided (set --indian-tax-rate or both --total-indian-tax and --total-taxable-income); Indian tax payable and FTC claimed default to 0.00")
		}
	}

	groups := make(map[partBKey]*partBAccum)

	for _, ev := range income {
		if !cfg.IncludeOutOfYear && (ev.Date.Before(tyStart) || ev.Date.After(tyEnd)) {
			report.Warnings = append(report.Warnings, fmt.Sprintf(
				"Skipped out-of-year income event on %s (%s, %.2f %s, %s) — outside TY %s (%s to %s)",
				ev.Date.Format("2006-01-02"), ev.IncomeNature, ev.GrossIncomeFC, ev.Currency, ev.SourceRef,
				cfg.TaxYear, tyStart.Format("2006-01-02"), tyEnd.Format("2006-01-02")))
			continue
		}

		lookup, err := rates.LookupPrecedingMonthEnd(ev.Currency, ev.Date)
		if err != nil {
			return nil, fmt.Errorf("event %s (%s): %w", ev.Date.Format("2006-01-02"), ev.SourceRef, err)
		}

		headRate, err := ResolveEffectiveIndianTaxRate(cfg.Profile, ev.HeadOfIncome)
		if err != nil {
			return nil, err
		}

		grossFCPaise := toPaise(ev.GrossIncomeFC)
		taxFCPaise := toPaise(ev.TaxWithheldFC)
		grossINRPaise := toPaise(ev.GrossIncomeFC * lookup.Rate)
		taxPaidINRPaise := toPaise(ev.TaxWithheldFC * lookup.Rate)
		eligibleINRPaise := taxPaidINRPaise

		dtaaCapApplied := false
		excessFC := 0.0
		var excessINRPaise int64
		statusNote := "OK"

		if cfg.EnforceDTAACap && ev.DTAARate > 0 && ev.GrossIncomeFC > 0 {
			maxTreatyTaxFC := ev.GrossIncomeFC * (ev.DTAARate / 100.0)
			if ev.TaxWithheldFC > maxTreatyTaxFC+0.01 {
				dtaaCapApplied = true
				excessFC = ev.TaxWithheldFC - maxTreatyTaxFC
				eligibleINRPaise = toPaise(maxTreatyTaxFC * lookup.Rate)
				excessINRPaise = taxPaidINRPaise - eligibleINRPaise
				statusNote = fmt.Sprintf("Capped at DTAA %.2f%% (excess %.2f %s not eligible)", ev.DTAARate, excessFC, ev.Currency)
				report.Warnings = append(report.Warnings, fmt.Sprintf(
					"DTAA over-withholding on %s (%s %s): withheld %.2f %s exceeds %.2f%% treaty cap (%.2f %s) — excess %.2f %s (₹%.2f) excluded from FTC",
					ev.Date.Format("2006-01-02"), ev.CountryCode, ev.IncomeNature,
					ev.TaxWithheldFC, ev.Currency, ev.DTAARate, maxTreatyTaxFC, ev.Currency, excessFC, ev.Currency, paiseToRupees(excessINRPaise)))
			}
		}

		indianTaxINRPaise := toPaise(paiseToRupees(grossINRPaise) * (headRate / 100.0))

		report.AuditTrail = append(report.AuditTrail, AuditTrailRow{
			Date:                  ev.Date.Format("2006-01-02"),
			Country:               ev.Country,
			CountryCode:           ev.CountryCode,
			HeadOfIncome:          ev.HeadOfIncome,
			IncomeNature:          ev.IncomeNature,
			Symbol:                ev.Symbol,
			Currency:              ev.Currency,
			GrossIncomeFC:         paiseToRupees(grossFCPaise),
			TaxWithheldFC:         paiseToRupees(taxFCPaise),
			DTAAArticle:           ev.DTAAArticle,
			DTAARate:              ev.DTAARate,
			TTBRTargetDate:        lookup.TargetDate.Format("2006-01-02"),
			TTBREffectiveDate:     lookup.EffectiveDate.Format("2006-01-02"),
			TTBRRate:              lookup.Rate,
			TTBRSourcePDF:         lookup.SourcePDF,
			GrossIncomeINR:        paiseToRupees(grossINRPaise),
			TaxPaidINR:            paiseToRupees(taxPaidINRPaise),
			DTAACapApplied:        dtaaCapApplied,
			ExcessOverDTAACapFC:   paiseToRupees(toPaise(excessFC)),
			ExcessOverDTAACapINR:  paiseToRupees(excessINRPaise),
			EligibleForeignTaxINR: paiseToRupees(eligibleINRPaise),
			IndianTaxRate:         headRate,
			IndianTaxPayableINR:   paiseToRupees(indianTaxINRPaise),
			DTAAStatusNote:        statusNote,
			SourceRef:             ev.SourceRef,
		})

		key := partBKey{
			country:       ev.Country,
			head:          ev.HeadOfIncome,
			reliefSection: ev.ReliefSection,
			dtaaArticle:   ev.DTAAArticle,
			currency:      ev.Currency,
		}
		acc, ok := groups[key]
		if !ok {
			acc = &partBAccum{
				countryCode: ev.CountryCode,
				dtaaRate:    ev.DTAARate,
				indianRate:  headRate,
			}
			groups[key] = acc
		}
		acc.grossFCPaise += grossFCPaise
		acc.grossINRPaise += grossINRPaise
		acc.taxPaidFCPaise += taxFCPaise
		acc.taxPaidINRPaise += taxPaidINRPaise
		acc.eligiblePaise += eligibleINRPaise
		acc.eventCount++
	}

	// Build sorted Part B summary rows.
	keys := make([]partBKey, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].country != keys[j].country {
			return keys[i].country < keys[j].country
		}
		if keys[i].head != keys[j].head {
			return keys[i].head < keys[j].head
		}
		if keys[i].dtaaArticle != keys[j].dtaaArticle {
			return keys[i].dtaaArticle < keys[j].dtaaArticle
		}
		return keys[i].currency < keys[j].currency
	})

	var totIncomePaise, totTaxPaidPaise, totEligiblePaise, totIndianTaxPaise, totFTCPaise int64
	for i, k := range keys {
		acc := groups[k]
		indianTaxPaise := toPaise(paiseToRupees(acc.grossINRPaise) * (acc.indianRate / 100.0))
		if indianTaxPaise < 0 {
			indianTaxPaise = 0
		}
		ftcPaise := acc.eligiblePaise
		if indianTaxPaise < ftcPaise {
			ftcPaise = indianTaxPaise
		}
		if ftcPaise < 0 {
			ftcPaise = 0
		}

		report.PartB = append(report.PartB, PartBSummaryRow{
			SlNo:                  i + 1,
			Country:               k.country,
			CountryCode:           acc.countryCode,
			HeadOfIncome:          k.head,
			ReliefSection:         k.reliefSection,
			DTAAArticle:           k.dtaaArticle,
			DTAARate:              acc.dtaaRate,
			Currency:              k.currency,
			GrossIncomeFC:         paiseToRupees(acc.grossFCPaise),
			GrossIncomeINR:        paiseToRupees(acc.grossINRPaise),
			TaxPaidFC:             paiseToRupees(acc.taxPaidFCPaise),
			TaxPaidINR:            paiseToRupees(acc.taxPaidINRPaise),
			EligibleForeignTaxINR: paiseToRupees(acc.eligiblePaise),
			IndianTaxRate:         acc.indianRate,
			IndianTaxPayableINR:   paiseToRupees(indianTaxPaise),
			FTCClaimedINR:         paiseToRupees(ftcPaise),
			EventCount:            acc.eventCount,
		})

		totIncomePaise += acc.grossINRPaise
		totTaxPaidPaise += acc.taxPaidINRPaise
		totEligiblePaise += acc.eligiblePaise
		totIndianTaxPaise += indianTaxPaise
		totFTCPaise += ftcPaise
	}

	// Process Part C foreign tax refund disclosures (Rule 76(14)).
	var totRefundPaise, totRefundFTCPaise int64
	slNo := 0
	for _, r := range refunds {
		if !cfg.IncludeOutOfYear && (r.RefundDate.Before(tyStart) || r.RefundDate.After(tyEnd)) {
			report.Warnings = append(report.Warnings, fmt.Sprintf(
				"Skipped out-of-year refund event on %s (%s, %.2f %s, %s) — outside TY %s",
				r.RefundDate.Format("2006-01-02"), r.Country, r.RefundAmountFC, r.Currency, r.SourceRef, cfg.TaxYear))
			continue
		}
		lookup, err := rates.LookupPrecedingMonthEnd(r.Currency, r.RefundDate)
		if err != nil {
			return nil, fmt.Errorf("refund %s (%s): %w", r.RefundDate.Format("2006-01-02"), r.SourceRef, err)
		}
		ftcPortionFC := r.FTCPortionFC
		if ftcPortionFC <= 0 {
			ftcPortionFC = r.RefundAmountFC
		}
		refundINRPaise := toPaise(r.RefundAmountFC * lookup.Rate)
		ftcPortionINRPaise := toPaise(ftcPortionFC * lookup.Rate)
		slNo++

		report.PartC = append(report.PartC, PartCRefundRow{
			SlNo:                  slNo,
			RefundDate:            r.RefundDate.Format("2006-01-02"),
			Country:               r.Country,
			CountryCode:           r.CountryCode,
			OriginalTaxYear:       r.OriginalTaxYear,
			Reason:                r.Reason,
			Currency:              r.Currency,
			RefundAmountFC:        paiseToRupees(toPaise(r.RefundAmountFC)),
			FTCPortionFC:          paiseToRupees(toPaise(ftcPortionFC)),
			TTBRTargetDate:        lookup.TargetDate.Format("2006-01-02"),
			TTBREffectiveDate:     lookup.EffectiveDate.Format("2006-01-02"),
			TTBRRate:              lookup.Rate,
			TTBRSourcePDF:         lookup.SourcePDF,
			RefundAmountINR:       paiseToRupees(refundINRPaise),
			FTCPortionINR:         paiseToRupees(ftcPortionINRPaise),
			OriginalFTCClaimedINR: r.OriginalFTCClaimedINR,
			SourceRef:             r.SourceRef,
		})

		totRefundPaise += refundINRPaise
		totRefundFTCPaise += ftcPortionINRPaise
	}

	report.Totals = Form44Totals{
		TotalForeignIncomeINR:      paiseToRupees(totIncomePaise),
		TotalForeignTaxPaidINR:     paiseToRupees(totTaxPaidPaise),
		TotalEligibleForeignTaxINR: paiseToRupees(totEligiblePaise),
		TotalIndianTaxPayableINR:   paiseToRupees(totIndianTaxPaise),
		TotalFTCClaimedINR:         paiseToRupees(totFTCPaise),
		TotalPartCRefundINR:        paiseToRupees(totRefundPaise),
		TotalPartCFTCPortionINR:    paiseToRupees(totRefundFTCPaise),
	}

	return report, nil
}
