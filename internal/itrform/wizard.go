package itrform

import (
	"bufio"
	"fmt"
	"io"
	"strings"
)

// RunWizard interactively prompts the taxpayer about income sources and eligibility
// to recommend the appropriate form among ITR-1, ITR-2, ITR-3, and ITR-4.
func RunWizard(r io.Reader, w io.Writer) (Profile, Recommendation, error) {
	sc := bufio.NewScanner(r)
	ask := func(prompt, def string) string {
		fmt.Fprintf(w, "%s ", prompt)
		if !sc.Scan() {
			return def
		}
		ans := strings.TrimSpace(sc.Text())
		if ans == "" {
			return def
		}
		return ans
	}
	askYesNo := func(prompt string) bool {
		a := strings.ToLower(ask(prompt+" [y/N]:", "n"))
		return a == "y" || a == "yes"
	}

	fmt.Fprintln(w, "=== Indian Income Tax Return (ITR-1 to ITR-4) Selector ===")
	fmt.Fprintln(w, "Press Enter to accept the default option shown in brackets.")

	var p Profile
	p.ResidentialStatus = "ROR"

	// 1. Residential status.
	resAns := ask("\n1. Residential status?\n   [1] Resident & Ordinarily Resident (ROR)\n   [2] Resident but Not Ordinarily Resident (RNOR)\n   [3] Non-Resident (NRI)\n   Choice [1]:", "1")
	switch strings.ToUpper(resAns) {
	case "2", "RNOR":
		p.ResidentialStatus = "RNOR"
	case "3", "NRI":
		p.ResidentialStatus = "NRI"
	default:
		p.ResidentialStatus = "ROR"
	}

	// 2. Business / Profession.
	if askYesNo("\n2. Do you have Business, Profession, Freelancing, or F&O trading income?") {
		p.HasBusinessOrProfession = true
		bAns := ask("   2a. Which scheme applies?\n       [1] Presumptive scheme (Sec 44AD / 44ADA / 44AE)\n       [2] Regular books of account / F&O trading / Partnership\n       Choice [1]:", "1")
		if bAns == "2" {
			p.HasRegularBooksOrFO = true
		} else {
			p.UsesPresumptiveScheme = true
		}
	}

	// 3. Foreign assets / income.
	if askYesNo("\n3. Do you hold Foreign Assets, Foreign Stocks/RSUs, or receive Foreign Dividends (Schedule FA/FSI)?") {
		p.HasForeignAssetsOrIncome = true
	}

	// 4. Capital gains.
	cgAns := ask("\n4. Capital gains during the financial year?\n   [1] None\n   [2] Only listed equity/MF LTCG u/s 112A ≤ ₹1.25 lakh (no losses)\n   [3] STCG, LTCG > ₹1.25 lakh, property/gold/debt/VDA gains, or brought-forward losses\n   Choice [1]:", "1")
	switch cgAns {
	case "2":
		p.LTCG112AAmount = 100000 // Representative <= ₹1.25L
	case "3":
		p.HasSTCGOrOtherCG = true
	}

	// 5. House properties.
	hpAns := ask("\n5. How many house properties do you own?\n   [1] 0 or 1\n   [2] More than 1\n   Choice [1]:", "1")
	if hpAns == "2" {
		p.HousePropertiesCount = 2
	} else {
		p.HousePropertiesCount = 1
	}

	// 6. Total income > ₹50L.
	if askYesNo("\n6. Is your total taxable income likely to exceed ₹50 lakh?") {
		p.TotalIncomeINR = SimplifiedIncomeCap + 1
	}

	// 7. Director / unlisted shares.
	if askYesNo("\n7. Are you a Director in a company or holding unlisted Indian equity shares?") {
		p.IsDirectorOrUnlistedEquity = true
	}

	if err := sc.Err(); err != nil {
		return p, Recommendation{}, err
	}

	rec := Recommend(p)
	fmt.Fprintf(w, "\nRecommended Form: %s\n", rec.Form.Title())
	for _, reason := range rec.Reasons {
		fmt.Fprintf(w, "  - %s\n", reason)
	}
	return p, rec, nil
}
