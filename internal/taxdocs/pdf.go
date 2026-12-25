package taxdocs

import (
	"bytes"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	tanRegex        = regexp.MustCompile(`\b[A-Z]{4}[0-9]{5}[A-Z]\b`)
	trailNumRegex   = regexp.MustCompile(`-?\d+(?:,\d+)*(?:\.\d{1,2})?`)
	ayRegex         = regexp.MustCompile(`(?i)\bassessment\s+year\s*[:\-]?\s*(\d{4})\s*[\-–]\s*(\d{2,4})\b`)
	fyRegex         = regexp.MustCompile(`(?i)\bfinancial\s+year\s*[:\-]?\s*(\d{4})\s*[\-–]\s*(\d{2,4})\b`)
)

// ExtractPDFText extracts layout-preserving text from a .pdf via pdftotext (supporting optional password),
// or reads a .txt file directly (useful for testing or pre-extracted TRACES PDFs).
func ExtractPDFText(path, password string) (string, error) {
	ext := strings.ToLower(filepath.Ext(path))
	if ext == ".txt" {
		data, err := os.ReadFile(path)
		if err != nil {
			return "", fmt.Errorf("read text file %q: %w", path, err)
		}
		return string(data), nil
	}
	if ext != ".pdf" {
		return "", fmt.Errorf("unsupported document extension %q (expected .pdf or .txt)", ext)
	}

	pdfToText, err := exec.LookPath("pdftotext")
	if err != nil {
		return "", fmt.Errorf("pdftotext not found in PATH (install poppler-utils to parse PDFs)")
	}

	args := []string{"-layout"}
	if strings.TrimSpace(password) != "" {
		args = append(args, "-upw", password)
	}
	args = append(args, path, "-")

	var stdout, stderr bytes.Buffer
	cmd := exec.Command(pdfToText, args...)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		errMsg := strings.TrimSpace(stderr.String())
		lower := strings.ToLower(errMsg)
		if strings.Contains(lower, "incorrect password") || strings.Contains(lower, "password") {
			return "", fmt.Errorf("PDF %q appears password-protected or password is incorrect; pass --pdf-password <password>", path)
		}
		if errMsg != "" {
			return "", fmt.Errorf("pdftotext failed on %q: %s", path, errMsg)
		}
		return "", fmt.Errorf("pdftotext failed on %q: %w", path, err)
	}
	return stdout.String(), nil
}

// ParseINR parses Indian Rupee amounts with optional ₹, Rs., INR, Indian commas (12,34,567.89),
// and accounting parentheses.
func ParseINR(raw string) (float64, bool, error) {
	s := strings.TrimSpace(raw)
	if s == "" || s == "-" || s == "--" || strings.EqualFold(s, "nil") || strings.EqualFold(s, "n/a") {
		return 0, false, nil
	}
	neg := false
	if strings.HasPrefix(s, "(") && strings.HasSuffix(s, ")") {
		neg = true
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	s = strings.ReplaceAll(s, "₹", "")
	s = strings.ReplaceAll(s, ",", "")
	s = strings.TrimSpace(s)
	lower := strings.ToLower(s)
	for _, prefix := range []string{"rs.", "rs", "inr"} {
		if strings.HasPrefix(lower, prefix) {
			s = strings.TrimSpace(s[len(prefix):])
			lower = strings.ToLower(s)
		}
	}
	if s == "" || s == "-" || s == "--" {
		return 0, false, nil
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, false, fmt.Errorf("invalid INR amount %q: %w", raw, err)
	}
	if neg {
		v = -v
	}
	return v, true, nil
}

var indianDateLayouts = []string{
	"02-Jan-2006",
	"2-Jan-2006",
	"02-Jan-06",
	"2006-01-02",
	"2006/01/02",
	"02/01/2006",
	"2/1/2006",
	"02-01-2006",
	"2-1-2006",
	"02.01.2006",
}

// ParseIndianDate parses common Indian date formats into UTC midnight.
func ParseIndianDate(raw string) (time.Time, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Time{}, fmt.Errorf("empty date")
	}
	for _, layout := range indianDateLayouts {
		if t, err := time.Parse(layout, s); err == nil {
			return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC), nil
		}
	}
	return time.Time{}, fmt.Errorf("unrecognized Indian date %q", raw)
}

func extractRightmostAmount(line string) (float64, bool) {
	matches := trailNumRegex.FindAllString(line, -1)
	if len(matches) == 0 {
		return 0, false
	}
	// Try from rightmost backwards; skip tiny integer tokens without decimal/comma if they look like stray footnotes? No, accept valid numbers.
	last := matches[len(matches)-1]
	val, ok, err := ParseINR(last)
	if err != nil || !ok {
		return 0, false
	}
	return val, true
}

func extractTrailingAmounts(line string, n int) ([]float64, bool) {
	matches := trailNumRegex.FindAllString(line, -1)
	if len(matches) < n {
		return nil, false
	}
	out := make([]float64, n)
	start := len(matches) - n
	for i := 0; i < n; i++ {
		val, ok, err := ParseINR(matches[start+i])
		if err != nil || !ok {
			return nil, false
		}
		out[i] = val
	}
	return out, true
}

func normalizeFY(startYear int) string {
	return fmt.Sprintf("FY %d-%02d", startYear, (startYear+1)%100)
}

func extractAYAndFY(text string) (fy, ay string) {
	if m := ayRegex.FindStringSubmatch(text); len(m) == 3 {
		start, err := strconv.Atoi(m[1])
		if err == nil {
			ay = fmt.Sprintf("AY %d-%02d", start, (start+1)%100)
			fy = normalizeFY(start - 1)
		}
	}
	if m := fyRegex.FindStringSubmatch(text); len(m) == 3 {
		start, err := strconv.Atoi(m[1])
		if err == nil {
			fy = normalizeFY(start)
			if ay == "" {
				ay = fmt.Sprintf("AY %d-%02d", start+1, (start+2)%100)
			}
		}
	}
	return fy, ay
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}
