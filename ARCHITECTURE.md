# Architecture

`incometax-tool` is a modular, single-binary Go CLI for preparing and verifying Indian Income Tax Returns (**ITR-2**) across both foreign (`USD → INR`) and domestic (`INR`) income sources. It uses only the Go standard library plus `github.com/xuri/excelize/v2` as its sole external Go dependency (and optional system `pdftotext` for PDF text extraction).

---

## High-Level Data Flow

```mermaid
flowchart LR
    subgraph Sources["Input Sources"]
        FB["Foreign Brokers\n(Morgan Stanley, Fidelity)\nCSV / XLSX"]
        IT["Indian Tax Docs\n(Pre-fill JSON, AIS JSON,\n26AS Text/PDF, Form 16/12BA/12B)"]
        IC["Indian Investments\n(Zerodha, Groww, CAMS,\nMFCentral) XLSX"]
        MN["Manual Edits\n(e.g., MS quarterly\ndividends, Holdings)"]
    end

    subgraph Import["Normalization Layer"]
        BR["internal/brokers\n(Broker Registry)"]
        TD["internal/taxdocs\n(JSON / Text / PDF / XLSX)"]
        MD["internal/model\n(Canonical Structs)"]
    end

    subgraph Workbook["Canonical Excel Checkpoint"]
        XL["Multi-sheet .xlsx\n(Transactions, Dividends, Holdings,\nSalary, Other Sources, Indian CG)"]
    end

    subgraph Engine["Processing Pipeline"]
        PR["internal/processor\n(Orchestrator + FX Gate)"]
        FX["internal/sbirates\n(SBI TT Buying Store\n+ 24h Cache)"]
        SC["internal/sections\n(Section Registry\n+ Context Bus)"]
    end

    subgraph Outputs["Outputs & Verification"]
        OX["Computed .xlsx\n+ Summary Tabs\n+ ITR Overview\n+ Rate Metadata"]
        OJ["ITR-2 .json\n(Patched Pre-fill\nor Draft)"]
        VR["internal/itrjson\nOffline Verifier\n(Rules + Workbook + Schema)"]
    end

    FB --> BR --> MD
    IT --> TD --> MD
    IC --> TD
    MD --> XL
    MN --> XL
    XL --> PR
    FX --> PR
    PR --> SC
    SC --> OX
    SC --> OJ
    OX --> VR
    OJ --> VR
```

---

## Core Design Decisions

1. **Human-Editable Excel Checkpoint:** All importers normalize data into a single canonical multi-sheet `.xlsx` workbook via `template.WriteImportedWorkbook`. Users can inspect, fix, append, or add manual entries (like Morgan Stanley quarterly dividends or Schedule FA `Holdings`) before running `convert`.
2. **Strict FX Isolation (`Section.RequiresFX()`):** Each ITR section explicitly declares whether it needs USD→INR conversion. `processor.NeedsFX` inspects active sheets before invoking `sbirates.LoadOrFetch`, so INR-only workbooks require zero network access or rate files.
3. **Zero-Bloat Dependencies:** Only `github.com/xuri/excelize/v2` is imported externally. CLI flags (`flag`), CSV/JSON parsing, HTTP caching, and JSON Schema validation are all pure Go stdlib.
4. **Plugin Registries via `init()`:** Both foreign brokers (`internal/brokers`) and ITR workbook sections (`internal/sections`) self-register in `init()`, keeping orchestration code in `processor` and `template` decoupled from concrete implementations.
5. **Formulas by Default, Auditability Always:** Computed INR columns, 25%/75% dividend defaults, salary totals, and summary grand totals emit live Excel formulas (switchable to static numbers via `--values-only`). Weekend/holiday FX fallbacks and import warnings are recorded on `Rate Metadata`.

---

## Package Structure

```text
cmd/
  root.go                   Shared Excel/file helpers & Dispatch() for package cmd subcommands
  form44.go                 Form 44 (Rule 76 FTC) CLI orchestration (stdlib flag, standalone & --workbook embed modes)
  form44_calc.go            Rule 76 paise arithmetic, DTAA cap validation, Part A/B/C & Audit Trail calculation
  form44_output.go          Standalone & embedded Form 44 Excel sheet writer, JSON export, starter template generator
  form44_parsers.go         E*TRADE, Fidelity, Schwab, Morgan Stanley, 1042-S, generic CSV/XLSX & ITR workbook parsers
  form44_rates.go           SBI TTBR preceding-month-end lookup store & downloader for Form 44
  form44_test.go            Offline unit & integration tests for Form 44
  incometax-tool/
    main.go                 CLI entry point & subcommands (template, wizard, detect-form, import, convert, verify, brokers, sections, download-rates, fetch-rates, lookup, form44)
internal/
  itrform/
    form.go                 ITR-1..ITR-4 enum, CBDT AY 2025-26/2026-27 eligibility engine (₹50L & ₹1.25L Sec 112A rules), ValidateSelection
    wizard.go               Interactive 7-question terminal wizard
    infer.go                Automatic form inference from Pre-fill JSON, AIS JSON, Form 26AS (PDF/text), CSV, and Excel
    itrform_test.go
  model/
    model.go                Canonical broker-agnostic structs (Transaction, Dividend, Holding, SalaryRecord, OtherSourceIncome, IndianCapitalGain, ImportResult)
  config/
    config.go               Default sheet names/headers & partial JSON override loader (--config)
  sbirates/
    fy.go                   Indian Financial Year (Apr 1 - Mar 31) parser and boundary helpers
    rates.go                SBI TT Buying CSV fetcher, per-currency 24h cache, zero-rate skipping, FY CSV export, Exact & Rule 115 lookup with prior-business-day fallback
    rates_test.go
  brokers/
    broker.go               Broker interface, registry, CSV/XLSX Table loader, header scanner, US date/money parsers, dividend tax pairing
    morganstanley.go        Morgan Stanley (at Work / Shareworks / StockPlan Connect) adapter
    fidelity.go             Fidelity (Brokerage & NetBenefits) adapter
    brokers_test.go
  taxdocs/
    pdf.go                  pdftotext -layout wrapper (--pdf-password), Indian currency & date helpers
    form16.go               Form 16 / 12BA / 12B parser & cross-source MergeSalaryRecords reconciler
    form26as.go             TRACES Form 26AS PDF Part A parser
    form26as_text.go        TRACES Form 26AS "Export as Text" (^ delimited) parser
    itr_prefill.go          ITR-1/2/3 Pre-filled JSON parser & JSON auto-detector
    ais_json.go             AIS / TIS JSON parser with SFT+TDS deduplication & encrypted-payload detection
    indian_investments.go   Indian Equity & Mutual Fund XLSX parser (Zerodha, Groww, Kuvera, CAMS, KFintech, MFCentral)
    importer.go             Unified auto-detecting dispatcher for Indian tax documents
    taxdocs_test.go
  sections/
    section.go              Section interface, registry, shared Context bus, styles, Excel helpers, BuildOverviewSheet
    foreign_transactions.go Order 10 | FX: true  | Sheet: Transactions
    foreign_dividends.go    Order 20 | FX: true  | Sheet: Dividends + Dividend Summary (25%/75% default)
    foreign_holdings.go     Order 30 | FX: true  | Sheet: Holdings + Schedule FA Summary (always exact date)
    salary.go               Order 40 | FX: false | Sheet: Salary
    other_sources.go        Order 50 | FX: false | Sheet: Other Sources + Other Sources Summary
    indian_capital_gains.go Order 60 | FX: false | Sheet: Indian Capital Gains + Capital Gains Summary
    presumptive_business.go Order 70 | FX: false | Sheet: Presumptive Business (ITR-4 Sec 44AD/44ADA/44AE)
    business_profession.go  Order 80 | FX: false | Sheet: Business & Profession (ITR-3 P&L)
  template/
    template.go             Generate starter template & WriteImportedWorkbook (create or --append)
  processor/
    processor.go            Orchestrates broker auto-import, NeedsFX gating, section execution, generic mode, Rate Metadata, and ITR-2 JSON export
    processor_test.go
  itrjson/
    ay.go                   AssessmentYear model, CurrentAY (Apr-Mar), ParseAY
    exporter.go             ITR-2 JSON patcher/exporter (ScheduleS, OS, FA, FSI, TR1, CGFor23, 112A)
    schema.go               Pure-Go offline JSON Schema validator (Draft-04/07/2020-12 subset)
    verifier.go             Two-layer offline verifier (built-in rules + optional workbook & CBDT schema checks)
    itrjson_test.go
testdata/                   Sample offline rates CSV, broker exports, Form 16/12BA/26AS fixtures, Pre-fill & AIS JSONs
```

---

## Extensibility Guide

### 1. Adding a New Foreign Broker Adapter

1. Create `internal/brokers/<broker>.go`.
2. Implement the `brokers.Broker` interface:
   - `Name() string` — canonical CLI slug (e.g. `"schwab"`)
   - `DisplayName() string` — human-readable label
   - `Aliases() []string` — alternate names accepted by `--broker`
   - `Detect(tables []Table) int` — confidence score (`0` = no match; higher wins in auto-detection)
   - `Parse(tables []Table) (*model.ImportResult, error)` — extract canonical records using shared helpers (`FindHeaderRow`, `FirstCol`, `ParseUSDate`, `ParseMoney`, `pairDividendTaxes`)
3. Self-register in `init()`:
   ```go
   func init() { Register(&schwabBroker{}) }
   ```

The new adapter is automatically available in `brokers`, `import`, and direct `convert` auto-detection.

### 2. Adding a New Indian ITR Section

1. Create `internal/sections/<section>.go` (e.g. `house_property.go`).
2. Implement the `sections.Section` interface:
   - `ID() string` — kebab-case slug used by `--sections`
   - `Name() string` — human-readable label shown in `sections` and `ITR Overview`
   - `InputSheet(cfg config.Config) string` — target Excel sheet name
   - `Order() int` — execution and template tab order (e.g. `70`)
   - `RequiresFX() bool` — return `true` if the section converts foreign currency via `ctx.Store`, or `false` for INR-native sections
   - `HasData(ctx *Context) bool` — check whether the workbook has input for this section
   - `Process(ctx *Context) (int, []SummaryItem, error)` — enrich the tab, generate any summary tabs, store cross-section data on `ctx`, and return `SummaryItem`s for `ITR Overview`
   - `WriteTemplate(f *excelize.File, cfg config.Config, st *Styles) error` — generate the starter tab for `template`
3. Self-register in `init()`:
   ```go
   func init() { Register(&housePropertySection{}) }
   ```

The new section automatically appears in `template`, `sections`, `convert` (filterable via `--sections`), and `ITR Overview`.

---

## Component Deep Dives

### Foreign Dividend 25% / 75% Auto-Calculation (`internal/sections/foreign_dividends.go`)
- Defines `DefaultForeignDividendTaxRate = 0.25`.
- During `Process`, blank `Tax Withheld (USD)` cells populate with `=ROUND(<grossCell>*0.25,2)` (or rounded numeric value with `--values-only`), and blank `Net Dividend (USD)` cells populate with `=ROUND(<grossCell>-<taxCell>,2)`.
- Any explicit numeric value entered by the user (including `0` or a treaty rate like `15%`) is preserved untouched.
- `WriteTemplate` pre-populates the same live formulas so Excel users immediately see the automatic calculation.

### SBI TT Buying Rate Store (`internal/sbirates/rates.go`)
- Downloads `SBI_REFERENCE_RATES_USD.csv` from `sahilgupta/sbi-fx-ratekeeper` and caches it atomically (`.tmp` + rename) at `~/.cache/incometax-tool/SBI_REFERENCE_RATES_USD.csv` for 24 hours.
- If a refresh fails and a stale cache exists, emits a warning and falls back to the stale cache.
- Skips rows with blank, non-numeric, or `<= 0` `TT BUY` rates (avoiding corrupt PDF-parse zeros).
- `Lookup` supports `ModeExactDate` (transaction date) and `ModeRule115` (last day of preceding month via `time.Date(y, m, 0, ...)`), walking backward up to `MaxFallbackDays` (15) to find the latest prior business day.

### Indian Tax Document Parsers (`internal/taxdocs`)
- **PDF Extraction (`pdf.go`):** Invokes `pdftotext -layout` (with `-upw` when `--pdf-password` is supplied); `.txt` files are read directly.
- **Form 16 / 12BA / 12B (`form16.go`):** Checks the first 10 lines for Form 16 before Form 12BA so Part B's `(as per Form No. 12BA)` reference never misclassifies Form 16. `MergeSalaryRecords` reconciles Form 12BA perquisites and AIS JSON summary rows into matching Form 16 / ITR Pre-fill JSON records by TAN/name without double-counting, while keeping Form 12B (previous employer) separate.
- **Form 26AS (`form26as.go`, `form26as_text.go`):** Both PDF and TRACES caret-delimited (`^`) parsers emit detail rows instead of also summing deductor totals, and route Section `192` salary away from `Other Sources`.
- **ITR Pre-fill JSON (`itr_prefill.go`):** Uses recursive case-insensitive lookup helpers to survive minor schema nesting changes across AYs (`ITR-1`/`ITR-2`/`ITR-3`). Emits only excess `ScheduleOS` FD interest and dividends beyond `TDSonOthThanSals`.
- **AIS / TIS JSON (`ais_json.go`):** Deduplicates overlapping `SFT-016` + `TDS-194A` (and `SFT-015` + `TDS-194`) rows for the same payer and amount (within ₹1). Falls back to `tisDetails` only when no detailed entries exist, and rejects encrypted AIS Utility payloads (`encryptedData`) with an actionable error.

### ITR-2 JSON Exporter & Offline Verifier (`internal/itrjson`)
- **Exporter (`exporter.go`):** When `--base-json` is provided, preserves untouched portal sections (`PartA_GEN1`, bank accounts, `Verification`, etc.) and updates `Form_ITR2`, `ScheduleS`, `TDSonSalaries`, `UsrDeductUndChapVIA`, `ScheduleOS`, `TDSonOthThanSals`, `ScheduleFA` (`DetailsOfEquityAndDebtInterest`), `ScheduleFSI`, `ScheduleTR1`, `ScheduleCGFor23`, and `Schedule112A` with whole-rupee rounded values. Any ±₹1 rounding drift across the 5 `ScheduleOS.IncOthThanOwnRaceHorse.DividendIncDt` buckets is reconciled into the last active bucket so their sum equals `DividendGross` exactly.
- **Built-in Verifier (`verifier.go`):** Checks Assessment Year alignment, PAN/TAN/ISIN regexes, schedule arithmetic, ₹75,000 Standard Deduction cap, 5-bucket dividend sum, `ScheduleFA` calendar-year date bounds and `Peak < Closing`, `ScheduleFSI`/`ScheduleTR1` relief consistency (plus Form 67 reminder), and optional Excel `ITR Overview` reconciliation (`--workbook`).
- **Offline Schema Validator (`schema.go`):** Self-contained Go validator supporting `$ref` (`#/definitions/...`, `#/$defs/...`), `type`, `required`, `properties`, `additionalProperties`, `items`, `minItems`, `maxItems`, `enum`, `const`, `pattern`, `minLength`, `maxLength`, `minimum`, `maximum`, `allOf`, `anyOf`, and `oneOf`.

---

## Testing Strategy

All packages are tested offline with no network access required:

- `internal/sbirates/rates_test.go` — CSV parsing, zero-rate skipping, Exact/Rule 115 lookups (leap year, year boundary, weekend fallback), `httptest` caching/refresh/stale-fallback.
- `internal/brokers/brokers_test.go` — Broker registry/aliases, auto-detection, Morgan Stanley (unified + releases + XLSX), Fidelity (preamble/footer stripping, core sweep skip, dividend+tax pairing), multi-file merge.
- `internal/taxdocs/taxdocs_test.go` — Form 16/12BA/12B parsing & dedup, Form 26AS PDF & caret-delimited text, real PDF extraction via `pdftotext` on a generated minimal PDF, Indian Equity/MF XLSX parsing, ITR Pre-fill JSON, AIS JSON (SFT+TDS dedup, TIS fallback, encrypted error).
- `internal/itrjson/itrjson_test.go` — `CurrentAY`/`ParseAY`, standalone + patched export, Form 67 reminder, built-in error/warning checks, offline `$ref`/enum/pattern schema validation.
- `internal/processor/processor_test.go` — End-to-end template conversion (formulas & `--values-only`), Rule 115, CY filter, generic serial dates, `--config` overrides, broker append, INR-only `Store: nil` conversion, Sec 112A grandfathering, Budget 2024 split, 25%/75% dividend auto-calculation, and export + `verify --workbook`.

Run the full verification suite with:

```bash
go test -v ./... && go vet ./...
```
