# AGENTS.md

Guidelines for coding agents working in `incometax-tool`.

## Project Overview

`incometax-tool` is a Go CLI (`go 1.26.0` in [go.mod](go.mod)) that automates Indian Income Tax return preparation for **ITR-1 through ITR-4**:

- **Foreign assets & dividends (USD → INR):** Converts USD values using historical SBI TT Buying rates (`Exact` transaction date or `--rule115` mode), with weekend/holiday prior-business-day fallback up to 15 days.
- **Indian tax sections (INR-native):** Imports and processes Form 16/12BA/12B (PDF/TXT), Form 26AS (PDF and TRACES caret-delimited text), ITR Pre-filled JSON, AIS/TIS JSON, and Indian Equity/Mutual Fund XLSX reports without FX conversion.
- **Output & verification:** Generates Excel workbooks (`.xlsx`) with live formulas (or `--values-only`) via `convert`, exports portal-ready ITR-1..ITR-4 JSON offline via `export` (reusing converted SBI TT rates without FX lookups), and performs offline verification (`verify`) against Assessment Year rules, optional Excel reconciliation (`--workbook`), and optional CBDT JSON Schemas (`--schema`).

For end-user usage and command examples, see [README.md](README.md). For design details, see [ARCHITECTURE.md](ARCHITECTURE.md).

## Build, Test & Toolchain

```bash
# Run all tests (must pass 100% offline)
go test -v ./...

# Static analysis
go vet ./...

# Build the CLI binary
go build -o incometax-tool ./cmd/incometax-tool

# Offline dependency tidy (when sum.golang.org is unreachable)
GOPROXY=off GOSUMDB=off go mod tidy
```

- **External Go dependency policy:** Keep external dependencies limited to `github.com/xuri/excelize/v2 v2.11.1`. Use the Go standard library for CLI flags, CSV/JSON parsing, HTTP caching, and JSON Schema validation.
- **System prerequisite for PDFs:** `internal/taxdocs/pdf.go` shells out to `pdftotext` (`poppler-utils`) with layout preservation (and `-upw` when `--pdf-password` is supplied). Plain `.txt` files are read directly.
- **Legacy `.xls` files:** Not supported directly; return a clear error instructing users to re-save as `.xlsx` or `.csv`.

## Repository & Package Map

| Path | Responsibility |
| --- | --- |
| [cmd/incometax-tool/main.go](cmd/incometax-tool/main.go) | CLI entrypoint and subcommands: `template`, `wizard`, `detect-form`, `import`, `convert`, `export`, `verify`, `brokers`, `sections`, `download-rates`, `fetch-rates`, `lookup`, `form44`. |
| `cmd/` | `root.go` shared helpers & `Dispatch()`, plus `form44*.go` (Rule 76 Foreign Tax Credit Excel/JSON generator & parsers, stdlib `flag` only). |
| `internal/model/` | Canonical data structs shared across brokers, taxdocs, templates, and sections (`model.go`). |
| `internal/config/` | Sheet names, Excel column header mappings, JSON config overrides, and `NormalizeHeader` (`config.go`). |
| `internal/sbirates/` | SBI USD TT Buying rate store, 24h CSV cache (`~/.cache/incometax-tool/SBI_REFERENCE_RATES_USD.csv`), offline CSV loading, Rule 115 / exact-date lookup, and prior-business-day fallback (`MaxFallbackDays = 15`). |
| `internal/brokers/` | Pluggable foreign broker CSV/XLSX adapters (`morganstanley.go`, `fidelity.go`), registry, auto-detection scoring, and dividend withholding tax pairing (`broker.go`). |
| `internal/taxdocs/` | Indian INR-native importers: Form 16/12BA/12B (`form16.go`), Form 26AS PDF (`form26as.go`), TRACES `^`-delimited text (`form26as_text.go`), ITR Pre-fill JSON (`itr_prefill.go`), AIS/TIS JSON (`ais_json.go`), Indian Equity/MF XLSX (`indian_investments.go`), PDF extraction (`pdf.go`), and unified import/merge (`importer.go`). |
| `internal/itrform/` | ITR-1..ITR-4 eligibility definitions (`form.go`), interactive questionnaire (`wizard.go`), and file-based form inference (`infer.go`). |
| `internal/sections/` | Pluggable workbook section registry (`section.go`) and 16 registered sections: `foreign-transactions`, `foreign-dividends`, `foreign-holdings`, `salary`, `house-property`, `other-sources`, `indian-capital-gains`, `capital-gains-112`, `vda`, `deductions-via`, `exempt-income`, `assets-liabilities`, `carry-forward-losses`, `presumptive-business`, `tax-payments`, `business-profession`. |
| `internal/template/` | Form-tailored starter workbook generator (`template.go`), `SectionIDsForForm`, and `WriteImportedWorkbook`. |
| `internal/processor/` | Workbook conversion orchestration (`processor.go`: conditional FX loading, section execution, `ITR Overview` / fallback reporting) and offline JSON export (`export.go`: `ExportJSON`). |
| `internal/itrjson/` | Assessment Year math (`ay.go`), ITR-1..ITR-4 JSON exporter (`exporter.go`), offline JSON Schema subset validator (`schema.go`), and offline verifier (`verifier.go`). |
| `schemas/` | Bundled official CBDT ITR JSON Schemas per AY (e.g., `schemas/2026-27/ITR2_2026-27.json`), auto-discovered by `verify`. |
| `testdata/` | Offline fixtures for tests (SBI rates CSV, Morgan Stanley & Fidelity CSVs, Form 16/12BA/26AS samples, TRACES caret text, ITR Pre-fill & AIS JSON samples). |

## Architectural Invariants

1. **No import cycles:** `internal/sections` must never import `internal/itrform` or `internal/processor`. Keep `internal/itrform/form.go` and `internal/itrform/wizard.go` stdlib-only.
2. **Strict FX isolation:** Only the 2 foreign FX sections (`foreign-dividends` → `Foreign source of Income (FSI)`, `foreign-holdings` → `Foreign Assets (FA)`) return `RequiresFX() == true`. `Transactions` (`foreign-transactions`) and all INR-native sections return `RequiresFX() == false` and must process cleanly with `ctx.Store == nil`.
3. **Schedule FA exact-date rule:** `Foreign Assets (FA)` valuations must always use `sbirates.ModeExactDate`, even when `--rule115` is enabled globally.
4. **Foreign dividend 25% / 75% auto-calculation:** `DefaultForeignDividendTaxRate = 0.25`. When `Tax Withheld (USD)` and `Net Dividend (USD)` are blank, auto-compute them as `=ROUND(<gross>*0.25,2)` and `=ROUND(<gross>-<tax>,2)` (or static rounded values when `ValuesOnly: true`). Always preserve explicit numeric values, including `0`.
5. **Excel date & formula conventions:**
   - Parse dates with `sections.ParseExcelDate` (unambiguous string → raw Excel serial → ambiguous slash/dash fallback).
   - Emit live Excel formulas by default (`sections.WriteINRCell`, `sections.WriteTotalCell`); emit static rounded values only when `ValuesOnly: true`.
6. **Tax parsing & deduplication rules:**
   - Detect Form 16 from header lines (first 10 lines) *before* Form 12BA because Form 16 Part B commonly cites `(as per Form No. 12BA)`.
   - Skip boilerplate lines (e.g., `"certificate under section 203"`, `"income-tax act"`) when parsing trailing numbers in Form 16 so years like `1961` are never misread as TDS.
   - `MergeSalaryRecords` reconciles Form 12BA and AIS JSON salary records into matching Form 16 / ITR Pre-fill JSON entries while keeping Form 12B (previous employer) separate.
   - Form 26AS (PDF and TRACES `^` text) emits detail rows rather than summing deductor totals alongside details, and excludes Section `192` salary TDS from `Other Sources`.
   - AIS JSON deduplicates overlapping `SFT-016` + `TDS-194A` and `SFT-015` + `TDS-194` entries, and rejects encrypted AIS payloads (`encryptedData`).
   - `ScheduleOS.IncOthThanOwnRaceHorse.DividendIncDt` 5 quarterly advance-tax buckets must sum exact-to-the-rupee to `DividendGross`.
   - Preserve Budget 2024 `23-Jul-2024` CG split, Section 112A `31-Jan-2018` grandfathering (`max(Buy, min(FMV_31Jan2018, Sell))`), Debt MF Section 50AA (`>= 2023-04-01` → STCG at slab), and AY 2025-26/2026-27 caps (`₹1.25L` Sec 112A, `₹50L` total income) for ITR-1 and ITR-4.
7. **CLI non-interactivity:** Keep `template` and `convert` non-interactive by default (default template form is `ITR-2`). Run the interactive questionnaire only via `wizard` or `--interactive`.
8. **Assessment Year & cache paths:**
   - Default Indian AY runs Apr 1–Mar 31 (Apr–Dec `Y` → `AY Y-(Y+1)`, Jan–Mar `Y` → `AY (Y-1)-Y`).
   - SBI rates cache: `<os.UserCacheDir()>/incometax-tool/SBI_REFERENCE_RATES_USD.csv` (24h TTL, source `sahilgupta/sbi-fx-ratekeeper`).
   - CBDT schema resolution: explicit `--schema`, then `schemas/<YYYY-YY>/<ITR1|ITR2|ITR3|ITR4>_<YYYY-YY>.json` (CWD or executable directory), then `<os.UserCacheDir()>/incometax-tool/schemas/<ITR1|ITR2|ITR3|ITR4>_<YYYY-YY>.json`.

## Extension Checklists

### Add a Foreign Broker Adapter
1. Create `internal/brokers/<broker>.go` implementing `brokers.Broker` (`Name`, `DisplayName`, `Aliases`, `Detect`, `Parse`).
2. Register the adapter via `init()` calling `brokers.Register(&<adapter>{})`.
3. Reuse `LoadTables`, `FindHeaderRow`, `FirstCol`, `ParseUSDate`, `ParseMoney`, and `pairDividendTaxes` from `internal/brokers/broker.go`.
4. Add a fixture in `testdata/` and unit tests in `internal/brokers/brokers_test.go` covering `Detect` and `Parse`.

### Add a New ITR Workbook Section
1. Add sheet name and column header structs/defaults in `internal/config/config.go` (and wire them into `mergeConfig`).
2. Create `internal/sections/<section>.go` implementing `sections.Section` and call `sections.Register(&<section>{})` in `init()`.
3. Set `RequiresFX() bool` accurately (`false` for INR-native sections).
4. Add the section ID to the appropriate forms in `template.SectionIDsForForm` ([internal/template/template.go](internal/template/template.go)).
5. If exported to JSON, add an enriched struct on `sections.Context`, populate it in `Process`, and map/verify it in `internal/itrjson/`.
6. Add tests in `internal/processor/processor_test.go` (and `internal/itrjson/itrjson_test.go` if exported).

### Update Indian Tax Document Parsers
1. Edit the relevant parser in `internal/taxdocs/` (keeping `DetectTextDocType` / `DetectJSONDocType` auto-detection unambiguous).
2. Preserve deduplication and boilerplate-filtering rules noted above.
3. Add or update fixtures in `testdata/` and regression tests in `internal/taxdocs/taxdocs_test.go`.

## Testing & Verification Expectations

- Keep all unit tests **100% offline** using fixtures in `testdata/` or `httptest.NewServer` (never hit live external URLs).
- Always run `go test -v ./... && go vet ./...` after code changes.
- Remove any temporary smoke-test files created in `/tmp` before finishing.
- Keep [README.md](README.md) and [ARCHITECTURE.md](ARCHITECTURE.md) in sync when adding or changing CLI commands, flags, sections, or supported formats.
