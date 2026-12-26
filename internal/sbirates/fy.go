package sbirates

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// FinancialYear represents an Indian Financial Year (April 1 – March 31, e.g. FY 2026-27).
type FinancialYear struct {
	StartYear int
	EndYear   int
}

// CurrentFY derives the current Indian Financial Year from now (runs April 1 – March 31).
func CurrentFY(now time.Time) FinancialYear {
	y := now.Year()
	if now.Month() >= time.April {
		return FinancialYear{StartYear: y, EndYear: y + 1}
	}
	return FinancialYear{StartYear: y - 1, EndYear: y}
}

// ParseFY parses formats like "FY2026-27", "FY 2026-27", "FY2026-2027", "2026-27", "2026-2027", or "2026".
// If raw is empty or whitespace, it defaults to CurrentFY(now).
func ParseFY(raw string, now time.Time) (FinancialYear, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return CurrentFY(now), nil
	}
	u := strings.ToUpper(s)
	u = strings.TrimPrefix(u, "FY")
	u = strings.TrimSpace(u)
	u = strings.ReplaceAll(u, "–", "-")

	if !strings.Contains(u, "-") {
		start, err := strconv.Atoi(u)
		if err != nil || start < 2000 || start > 2100 {
			return FinancialYear{}, fmt.Errorf("invalid financial year %q (expected e.g. FY2026-27 or 2026-27)", raw)
		}
		return FinancialYear{StartYear: start, EndYear: start + 1}, nil
	}

	parts := strings.Split(u, "-")
	if len(parts) != 2 {
		return FinancialYear{}, fmt.Errorf("invalid financial year %q (expected e.g. FY2026-27 or 2026-27)", raw)
	}
	start, err := strconv.Atoi(strings.TrimSpace(parts[0]))
	if err != nil || start < 2000 || start > 2100 {
		return FinancialYear{}, fmt.Errorf("invalid financial year start %q in %q", parts[0], raw)
	}
	endPart := strings.TrimSpace(parts[1])
	var end int
	if len(endPart) == 2 {
		short, err := strconv.Atoi(endPart)
		if err != nil {
			return FinancialYear{}, fmt.Errorf("invalid financial year end %q in %q", endPart, raw)
		}
		end = (start/100)*100 + short
		if end < start {
			end += 100
		}
	} else {
		end, err = strconv.Atoi(endPart)
		if err != nil {
			return FinancialYear{}, fmt.Errorf("invalid financial year end %q in %q", endPart, raw)
		}
	}
	if end != start+1 {
		return FinancialYear{}, fmt.Errorf("invalid financial year %q: end year %d must equal %d", raw, end, start+1)
	}
	return FinancialYear{StartYear: start, EndYear: end}, nil
}

// StartDate returns April 1 of StartYear (UTC midnight).
func (fy FinancialYear) StartDate() time.Time {
	return time.Date(fy.StartYear, time.April, 1, 0, 0, 0, 0, time.UTC)
}

// EndDate returns March 31 of EndYear (UTC midnight).
func (fy FinancialYear) EndDate() time.Time {
	return time.Date(fy.EndYear, time.March, 31, 0, 0, 0, 0, time.UTC)
}

// Short returns "2026-27".
func (fy FinancialYear) Short() string {
	return fmt.Sprintf("%d-%02d", fy.StartYear, fy.EndYear%100)
}

// Display returns "FY 2026-27".
func (fy FinancialYear) Display() string {
	return fmt.Sprintf("FY %d-%02d", fy.StartYear, fy.EndYear%100)
}

// Slug returns "FY2026-27".
func (fy FinancialYear) Slug() string {
	return fmt.Sprintf("FY%d-%02d", fy.StartYear, fy.EndYear%100)
}
