package itrjson

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// AssessmentYear represents an Indian Income Tax Assessment Year (e.g. AY 2026-27).
type AssessmentYear struct {
	StartYear int
	EndYear   int
}

// IsZero reports whether the AssessmentYear is unset.
func (a AssessmentYear) IsZero() bool {
	return a.StartYear == 0 || a.EndYear == 0
}

// Short returns "2026-27".
func (a AssessmentYear) Short() string {
	return fmt.Sprintf("%d-%02d", a.StartYear, a.EndYear%100)
}

// Long returns "AY2026-2027".
func (a AssessmentYear) Long() string {
	return fmt.Sprintf("AY%d-%d", a.StartYear, a.EndYear)
}

// Display returns "AY 2026-27".
func (a AssessmentYear) Display() string {
	return fmt.Sprintf("AY %d-%02d", a.StartYear, a.EndYear%100)
}

// CBDTCode returns the 4-digit start year string used in CBDT Form_ITR2.AssessmentYear (e.g. "2026").
func (a AssessmentYear) CBDTCode() string {
	return strconv.Itoa(a.StartYear)
}

// FYDisplay returns the corresponding Financial Year (e.g. "FY 2025-26" for AY 2026-27).
func (a AssessmentYear) FYDisplay() string {
	return fmt.Sprintf("FY %d-%02d", a.StartYear-1, a.StartYear%100)
}

// CalendarYearForFA returns the calendar year relevant for Schedule FA reporting (StartYear - 1).
func (a AssessmentYear) CalendarYearForFA() int {
	return a.StartYear - 1
}

// CurrentAY derives the current Indian Assessment Year from now (tax year runs Apr 1 - Mar 31).
func CurrentAY(now time.Time) AssessmentYear {
	y := now.Year()
	if now.Month() >= time.April {
		return AssessmentYear{StartYear: y, EndYear: y + 1}
	}
	return AssessmentYear{StartYear: y - 1, EndYear: y}
}

// ParseAY parses formats like "AY2026-2027", "AY 2026-27", "2026-27", "2026-2027", or "2026".
// If raw is empty, it defaults to CurrentAY(now).
func ParseAY(raw string, now time.Time) (AssessmentYear, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return CurrentAY(now), nil
	}
	u := strings.ToUpper(s)
	u = strings.TrimPrefix(u, "AY")
	u = strings.TrimSpace(u)
	u = strings.ReplaceAll(u, "–", "-")

	if !strings.Contains(u, "-") {
		start, err := strconv.Atoi(u)
		if err != nil || start < 2015 || start > 2100 {
			return AssessmentYear{}, fmt.Errorf("invalid assessment year %q (expected e.g. AY2026-2027 or 2026-27)", raw)
		}
		return AssessmentYear{StartYear: start, EndYear: start + 1}, nil
	}

	parts := strings.Split(u, "-")
	if len(parts) != 2 {
		return AssessmentYear{}, fmt.Errorf("invalid assessment year %q (expected e.g. AY2026-2027 or 2026-27)", raw)
	}
	start, err := strconv.Atoi(strings.TrimSpace(parts[0]))
	if err != nil || start < 2015 || start > 2100 {
		return AssessmentYear{}, fmt.Errorf("invalid assessment year start %q in %q", parts[0], raw)
	}
	endPart := strings.TrimSpace(parts[1])
	var end int
	if len(endPart) == 2 {
		short, err := strconv.Atoi(endPart)
		if err != nil {
			return AssessmentYear{}, fmt.Errorf("invalid assessment year end %q in %q", endPart, raw)
		}
		end = (start/100)*100 + short
		if end < start {
			end += 100
		}
	} else {
		end, err = strconv.Atoi(endPart)
		if err != nil {
			return AssessmentYear{}, fmt.Errorf("invalid assessment year end %q in %q", endPart, raw)
		}
	}
	if end != start+1 {
		return AssessmentYear{}, fmt.Errorf("invalid assessment year %q: end year %d must equal %d", raw, end, start+1)
	}
	return AssessmentYear{StartYear: start, EndYear: end}, nil
}
