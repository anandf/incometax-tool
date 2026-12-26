package cmd

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/xuri/excelize/v2"
)

const inrNumFmt = "₹#,##0.00"

// Dispatch runs a subcommand implemented in package cmd.
// Returns handled=false if sub is not registered here.
func Dispatch(sub string, args []string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(sub)) {
	case "form44":
		return true, RunForm44(args)
	default:
		return false, nil
	}
}

// FileExists reports whether path exists and is not a directory.
func FileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func toPaise(v float64) int64 {
	return int64(math.Round(v * 100))
}

func strPtr(s string) *string {
	return &s
}

func newINRStyle(f *excelize.File) (int, error) {
	return f.NewStyle(&excelize.Style{
		CustomNumFmt: strPtr(inrNumFmt),
	})
}

func safeSaveWorkbook(f *excelize.File, path string) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create output directory %q: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, ".incometax-*.xlsx")
	if err != nil {
		return fmt.Errorf("create temp workbook file: %w", err)
	}
	tmpName := tmp.Name()
	_ = tmp.Close()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()

	if err := f.SaveAs(tmpName); err != nil {
		return fmt.Errorf("save workbook %q: %w", path, err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("replace workbook %q: %w", path, err)
	}
	cleanup = false
	return nil
}

func getCell(row []string, idx int) string {
	if idx < 0 || idx >= len(row) {
		return ""
	}
	return strings.TrimSpace(row[idx])
}

func isRowEmpty(row []string) bool {
	for _, c := range row {
		if strings.TrimSpace(c) != "" {
			return false
		}
	}
	return true
}
