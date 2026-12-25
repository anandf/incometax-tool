package itrform

import (
	"fmt"
	"strings"
)

// Form identifies an Indian Income Tax Return form (ITR-1 through ITR-4) or auto-detection.
type Form string

const (
	Auto Form = "auto"
	ITR1 Form = "ITR-1"
	ITR2 Form = "ITR-2"
	ITR3 Form = "ITR-3"
	ITR4 Form = "ITR-4"

	// SimplifiedIncomeCap is the ₹50 lakh total-income ceiling for ITR-1 and ITR-4.
	SimplifiedIncomeCap = 5000000.0
	// SimplifiedLTCG112ACap is the ₹1.25 lakh Sec 112A LTCG ceiling allowed in ITR-1 and ITR-4 (AY 2025-26+).
	SimplifiedLTCG112ACap = 125000.0
)

// ParseForm parses user-supplied form flags like "ITR-1", "itr1", "1", "ITR-4", "auto", or "".
func ParseForm(raw string) (Form, error) {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case "", "AUTO":
		return Auto, nil
	case "ITR-1", "ITR1", "1", "SAHAJ":
		return ITR1, nil
	case "ITR-2", "ITR2", "2":
		return ITR2, nil
	case "ITR-3", "ITR3", "3":
		return ITR3, nil
	case "ITR-4", "ITR4", "4", "SUGAM":
		return ITR4, nil
	default:
		return "", fmt.Errorf("unknown ITR form %q (expected auto, ITR-1, ITR-2, ITR-3, or ITR-4)", raw)
	}
}

// JSONKey returns the CBDT JSON key inside root["ITR"] (e.g. "ITR1", "ITR2", "ITR3", "ITR4").
func (f Form) JSONKey() string {
	switch f {
	case ITR1:
		return "ITR1"
	case ITR3:
		return "ITR3"
	case ITR4:
		return "ITR4"
	default:
		return "ITR2"
	}
}

// FormMetaKey returns the CBDT metadata key (e.g. "Form_ITR1", "Form_ITR2", "Form_ITR3", "Form_ITR4").
func (f Form) FormMetaKey() string {
	return "Form_" + f.JSONKey()
}

// Title returns a friendly display title for the form.
func (f Form) Title() string {
	switch f {
	case ITR1:
		return "ITR-1 (Sahaj)"
	case ITR2:
		return "ITR-2"
	case ITR3:
		return "ITR-3"
	case ITR4:
		return "ITR-4 (Sugam)"
	default:
		return "auto"
	}
}

// Profile captures a taxpayer's income and eligibility facts used to select ITR-1..ITR-4.
type Profile struct {
	ResidentialStatus          string // "ROR", "RNOR", "NRI" (default ROR)
	HasBusinessOrProfession    bool
	UsesPresumptiveScheme      bool // Sec 44AD / 44ADA / 44AE
	HasRegularBooksOrFO        bool
	HasForeignAssetsOrIncome   bool
	HasSTCGOrOtherCG           bool
	LTCG112AAmount             float64
	HasBroughtForwardLosses    bool
	HousePropertiesCount       int
	TotalIncomeINR             float64
	IsDirectorOrUnlistedEquity bool
}

// Recommendation holds the selected ITR form, reasons/triggers, and disqualifiers for simplified forms.
type Recommendation struct {
	Form          Form
	Reasons       []string
	Disqualifiers []string
}

// Recommend applies CBDT AY 2025-26 / AY 2026-27 eligibility rules to choose ITR-1..ITR-4.
func Recommend(p Profile) Recommendation {
	var disqualifiers []string
	resStatus := strings.ToUpper(strings.TrimSpace(p.ResidentialStatus))
	if resStatus == "NRI" || resStatus == "RNOR" {
		disqualifiers = append(disqualifiers, fmt.Sprintf("Residential status is %s (only Resident Ordinary Resident can use ITR-1/ITR-4)", resStatus))
	}
	if p.HasForeignAssetsOrIncome {
		disqualifiers = append(disqualifiers, "Foreign assets, foreign equity/RSUs, or foreign income (Schedule FA/FSI) present")
	}
	if p.HasSTCGOrOtherCG {
		disqualifiers = append(disqualifiers, "Short-term capital gains (111A/slab) or non-112A long-term capital gains / VDA present")
	}
	if p.LTCG112AAmount > SimplifiedLTCG112ACap {
		disqualifiers = append(disqualifiers, fmt.Sprintf("LTCG u/s 112A (₹%.0f) exceeds ₹1,25,000 limit for ITR-1/ITR-4", p.LTCG112AAmount))
	}
	if p.HasBroughtForwardLosses {
		disqualifiers = append(disqualifiers, "Brought-forward or carry-forward losses present")
	}
	if p.HousePropertiesCount > 1 {
		disqualifiers = append(disqualifiers, fmt.Sprintf("More than 1 house property (%d)", p.HousePropertiesCount))
	}
	if p.TotalIncomeINR > SimplifiedIncomeCap {
		disqualifiers = append(disqualifiers, fmt.Sprintf("Total income (₹%.0f) exceeds ₹50,00,000 limit for ITR-1/ITR-4", p.TotalIncomeINR))
	}
	if p.IsDirectorOrUnlistedEquity {
		disqualifiers = append(disqualifiers, "Company director or holding unlisted Indian equity shares")
	}

	hasBusiness := p.HasBusinessOrProfession || p.UsesPresumptiveScheme || p.HasRegularBooksOrFO
	if hasBusiness {
		if p.UsesPresumptiveScheme && !p.HasRegularBooksOrFO && len(disqualifiers) == 0 {
			reasons := []string{"Presumptive business/profession income (Sec 44AD/44ADA/44AE) with total income ≤ ₹50L and no disqualifiers"}
			if p.LTCG112AAmount > 0 {
				reasons = append(reasons, fmt.Sprintf("LTCG u/s 112A (₹%.0f) is within the ₹1,25,000 allowance for ITR-4", p.LTCG112AAmount))
			}
			return Recommendation{Form: ITR4, Reasons: reasons}
		}
		var reasons []string
		if p.HasRegularBooksOrFO {
			reasons = append(reasons, "Regular business/profession books or F&O trading income present")
		} else {
			reasons = append(reasons, "Business/profession income combined with ITR-4 disqualifier(s)")
		}
		reasons = append(reasons, disqualifiers...)
		return Recommendation{Form: ITR3, Reasons: reasons, Disqualifiers: disqualifiers}
	}

	if len(disqualifiers) == 0 {
		reasons := []string{"Resident individual with Salary/Other Sources (≤ ₹50L) and no business or foreign income"}
		if p.LTCG112AAmount > 0 {
			reasons = append(reasons, fmt.Sprintf("LTCG u/s 112A (₹%.0f) is within the ₹1,25,000 allowance for ITR-1", p.LTCG112AAmount))
		}
		return Recommendation{Form: ITR1, Reasons: reasons}
	}

	return Recommendation{
		Form:          ITR2,
		Reasons:       append([]string{"No business/profession income, but ineligible for ITR-1:"}, disqualifiers...),
		Disqualifiers: disqualifiers,
	}
}

// ValidateSelection returns warnings when a user explicitly overrides --form with an ineligible form.
func ValidateSelection(chosen Form, rec Recommendation) []string {
	if chosen == "" || chosen == Auto || chosen == rec.Form {
		return nil
	}
	var warnings []string
	switch chosen {
	case ITR1:
		warnings = append(warnings, fmt.Sprintf("Selected %s may be ineligible; recommended %s (%s)", chosen, rec.Form, strings.Join(rec.Reasons, "; ")))
	case ITR4:
		if rec.Form == ITR2 || rec.Form == ITR3 {
			warnings = append(warnings, fmt.Sprintf("Selected %s may be ineligible; recommended %s (%s)", chosen, rec.Form, strings.Join(rec.Reasons, "; ")))
		}
	case ITR2:
		if rec.Form == ITR3 || rec.Form == ITR4 {
			warnings = append(warnings, fmt.Sprintf("Selected %s cannot report business/profession income; recommended %s (%s)", chosen, rec.Form, strings.Join(rec.Reasons, "; ")))
		}
	}
	return warnings
}
