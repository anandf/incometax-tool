# incometax-tool

A unified Go CLI tool to automate Indian Income Tax Return (**ITR-1 through ITR-4**: `ITR-1 (Sahaj)`, `ITR-2`, `ITR-3`, and `ITR-4 (Sugam)`) preparation inside a single multi-sheet Excel (`.xlsx`) workbook, with optional **ITR-1..ITR-4 JSON** export and **offline verification**:

- **Multi-Form Support (`ITR-1`..`ITR-4`)** — Interactive 7-question `wizard`, automatic file-based form inference (`detect-form` and `--form auto`), form-tailored starter templates (`template --form`), and form-aware JSON export & offline verification.
- **Foreign Assets & Dividends (`USD → INR`)** — Converted automatically using historical **State Bank of India (SBI) TT Buying rates** (exact transaction date or ITR Rule 115). Supports **Morgan Stanley** and **Fidelity** CSV/XLSX exports, plus easy manual entry for quarterly dividend PDFs (with automatic **25% tax withheld / 75% net** calculation).
- **Income from Salary (`INR`, no FX)** — Imports from **ITR Pre-filled JSON**, **AIS JSON**, and **Form 16 / Form 12BA / Form 12B PDFs**.
- **Income from Other Sources (`INR`, no FX)** — Imports from **AIS / TIS JSON** (including Savings Bank interest with zero TDS), **TRACES Form 26AS `Export as Text` (`^`-delimited)**, **ITR Pre-filled JSON**, and **Form 26AS PDF**.
- **Indian Capital Gains (`INR`, no FX)** — Imports from **Indian Equity & Mutual Fund `.xlsx`** reports (Zerodha Console Tax P&L, Groww, Kuvera, CAMS, KFintech, MFCentral), with **Budget 2024** pre/post `23-Jul-2024` split and **Sec 112A `31-Jan-2018` grandfathering**.
- **Business & Profession (`INR`, no FX)** — Presumptive business income (**Sec `44AD` / `44ADA` / `44AE`** for **`ITR-4`** with automatic `6%`/`8%`/`50%` statutory floors) and regular books / F&O P&L (**`ITR-3`**).
- **ITR-1..ITR-4 JSON Export & Offline Verification** — Patches a portal Pre-filled JSON (or exports a standalone draft) and verifies AY rules, eligibility caps, arithmetic, Excel totals, and optional official CBDT JSON Schema completely offline.

> For internal design, package layout, and how to add new broker adapters or ITR sections, see [ARCHITECTURE.md](ARCHITECTURE.md).

---

## Prerequisites & Build

- **Go 1.26+**
- **`pdftotext`** (`poppler-utils`) in `PATH` — *only required if you import PDF files* (not needed for JSON, caret text, CSV, or XLSX).

```bash
go build -o incometax-tool ./cmd/incometax-tool
```

---

## Supported ITR Forms (`ITR-1` to `ITR-4`)

| Form | Who It Applies To (AY 2025-26 / AY 2026-27) | Template Sheets Generated | FX Needed? | JSON Root Key |
| --- | --- | --- | --- | --- |
| **`ITR-1 (Sahaj)`** | ROR individuals with Salary/Other Sources, total income ≤ **₹50 lakh**, up to 1 house property, no foreign assets/income, no business income, and optional listed equity/MF LTCG u/s `112A` ≤ **₹1.25 lakh** (no losses) | `Salary`, `Other Sources`, `Indian Capital Gains` | No (INR-only) | `ITR.ITR1` |
| **`ITR-2`** *(default)* | Individuals/HUFs with no business/profession income, including foreign assets/income (`Schedule FA`/`FSI`), STCG or LTCG > **₹1.25 lakh**, NRI/RNOR status, > 1 house property, total income > **₹50 lakh**, directors, or unlisted equity | `Transactions`, `Dividends`, `Holdings`, `Salary`, `Other Sources`, `Indian Capital Gains` | Only if Foreign tabs have data | `ITR.ITR2` |
| **`ITR-3`** | Individuals/HUFs with regular business/profession books of account, F&O trading, partnership income, or business income combined with any `ITR-4` disqualifier (e.g., foreign assets, STCG, > ₹50L) | `Transactions`, `Dividends`, `Holdings`, `Salary`, `Other Sources`, `Indian Capital Gains`, `Business & Profession` | Only if Foreign tabs have data | `ITR.ITR3` |
| **`ITR-4 (Sugam)`** | ROR individuals/HUFs under presumptive business/profession (**Sec `44AD` / `44ADA` / `44AE`**), total income ≤ **₹50 lakh**, up to 1 house property, no foreign assets/income, and optional LTCG u/s `112A` ≤ **₹1.25 lakh** (no losses) | `Salary`, `Other Sources`, `Presumptive Business`, `Indian Capital Gains` | No (INR-only) | `ITR.ITR4` |

Every generated template also includes an `Instructions` tab.

### 3 Ways to Select an ITR Form

1. **Interactive questionnaire:** Run `incometax-tool wizard` (optionally `-o my_input.xlsx`), or pass `--interactive` to `template` or `convert`.
2. **Automatic inference:** Run `incometax-tool detect-form -i <files>` to inspect Pre-filled JSON, AIS JSON, Form 26AS PDF/TRACES caret text, Form 16/12BA/12B, foreign broker CSVs, and Excel workbooks. Both `convert` and `verify` default to `--form auto`.
3. **Explicit flag:** Pass `--form ITR-1`, `ITR-2`, `ITR-3`, or `ITR-4` (also accepts aliases such as `itr1`, `1`, `sahaj`, `itr4`, `4`, `sugam`) to `template`, `convert`, or `verify`. If an explicitly selected form conflicts with detected data, `convert` emits eligibility warnings.

---

## End-to-End Workflows

### Workflow 1: Recommended Low-Error Workflow (JSON & Text First)

Prefer machine-readable portal downloads over PDFs whenever available:

1. **ITR Pre-filled JSON:** `incometax.gov.in` → *e-File → Income Tax Returns → Download Pre-filled Data* (`.json`).
2. **AIS / TIS JSON:** `incometax.gov.in` → *Services → Annual Information Statement (AIS) → Download → JSON*.
3. **TRACES Form 26AS Text:** On *View Tax Credit (Form 26AS)*, click **Export as Text** (extract the ZIP with DOB in `DDMMYYYY` format).

```bash
# 1. Generate a quick view of available brokers and ITR sections
./incometax-tool brokers
./incometax-tool sections

# 2. Import structured Indian tax exports (auto-detected — no --type required)
./incometax-tool import -i prefill.json,ais.json,form26as.txt -o my_itr.xlsx

# 3. Append Indian Equity / Mutual Fund XLSX reports (INR — no FX conversion)
./incometax-tool import -i zerodha_taxpnl.xlsx,mfcentral_cg.xlsx -o my_itr.xlsx --append

# 4. Append Foreign Broker exports (USD -> INR via SBI TT Buying rates)
./incometax-tool import -i morgan_stanley_activity.csv,fidelity_history.csv -o my_itr.xlsx --append

# 5. (Optional) Open my_itr.xlsx in Excel to add manual Holdings (Schedule FA)
#    or Morgan Stanley quarterly dividends (only Date, Symbol, Gross Dividend USD needed!)

# 5a. (Optional) Check which ITR form applies based on your input files
./incometax-tool detect-form -i prefill.json,ais.json,form26as.txt

# 6. Compute all sheets, summaries, ITR Overview, AND patch Pre-filled ITR JSON
#    (defaults to --form auto; pass --form ITR-1..ITR-4 to override explicitly)
./incometax-tool convert -i my_itr.xlsx -o my_itr_computed.xlsx \
  --base-json prefill.json \
  --out-json itr2_upload.json \
  --ay AY2026-2027

# 7. Verify offline (omit --ay to default to current Assessment Year; --form defaults to auto)
./incometax-tool verify -i itr2_upload.json --ay AY2026-2027 \
  --workbook my_itr_computed.xlsx \
  --schema ITR-2_AY2026-27_Schema.json
```

> **Tip:** For **`ITR-1`**, **`ITR-4`**, or any workbook containing **only INR sections** (`Salary`, `Other Sources`, `Indian Capital Gains`, `Presumptive Business`, `Business & Profession`), `convert` skips fetching/loading SBI TT rates completely.

### Workflow 2: Importing Employer PDFs (Form 16 / 12BA / 12B / 26AS)

```bash
./incometax-tool import -i form16.pdf,form12ba.pdf,form12b.pdf,form26as.pdf \
  -o my_itr.xlsx --pdf-password <your-pdf-password>
```

### Workflow 3: Manual Foreign Dividend Entry (e.g., Morgan Stanley Quarterly Statements)

When a broker only gives quarterly PDF statements for dividends (~4 rows/year per stock), enter them directly in the `Dividends` tab of `my_itr.xlsx` (or `input_template.xlsx`). **Leave `Tax Withheld (USD)` and `Net Dividend (USD)` blank** — `incometax-tool` automatically calculates:

- **`Tax Withheld (USD)`** = `25%` of `Gross Dividend (USD)` (`=ROUND(E2*0.25,2)`)
- **`Net Dividend (USD)`** = `75%` of `Gross Dividend (USD)` (`=ROUND(E2-F2,2)`)

If a row has a different tax withholding (e.g. `0` or a `15%` treaty rate), enter that amount explicitly and it will be preserved as-is.

### Workflow 4: Direct Broker CSV Conversion (One-Step)

```bash
./incometax-tool convert -i fidelity_history.csv -o fidelity_inr.xlsx
./incometax-tool convert -i ms_releases.csv,ms_sales.csv -o ms_inr.xlsx --broker morgan-stanley
./incometax-tool convert -i fidelity_history.csv -o fidelity_r115.xlsx --rule115
```

### Workflow 5: Generic Single-Sheet Conversion (Any Excel File)

```bash
./incometax-tool convert -i broker.xlsx -o broker_inr.xlsx \
  --sheet Sheet1 \
  --date-col "Trade Date" \
  --usd-cols "Amount (USD),Fee (USD)"
```

If `--date-col` or `--usd-cols` are omitted, the tool auto-detects the first header containing `date` and all headers containing `USD` or `$`.

### Workflow 6: Form-Specific Workflows (`ITR-1`, `ITR-4`, `ITR-3`)

```bash
# Let the interactive wizard pick the right form and generate a tailored workbook
./incometax-tool wizard -o my_itr.xlsx

# Or infer the form automatically from your portal downloads
./incometax-tool detect-form -i prefill.json,form26as.txt

# ITR-4 (Presumptive Business — 100% INR-native, no SBI TT rates loaded)
./incometax-tool template --form ITR-4 -o itr4_input.xlsx
./incometax-tool convert -i itr4_input.xlsx -o itr4_out.xlsx \
  --form ITR-4 --out-json itr4.json --ay AY2026-2027
./incometax-tool verify -i itr4.json --workbook itr4_out.xlsx --ay AY2026-2027

# ITR-3 (Regular Business Books / F&O + optional Foreign Assets)
./incometax-tool template --form ITR-3 -o itr3_input.xlsx
./incometax-tool convert -i itr3_input.xlsx -o itr3_out.xlsx \
  --form ITR-3 --out-json itr3.json --ay AY2026-2027
./incometax-tool verify -i itr3.json --form ITR-3 --workbook itr3_out.xlsx --ay AY2026-2027
```

---

## Command Reference

### `template`
Generate a starter `.xlsx` workbook tailored to an ITR form (`ITR-1` through `ITR-4`). Non-interactive by default (generates `ITR-2` tabs when `--form` is omitted).

| Flag | Default | Description |
| --- | --- | --- |
| `-o` | `input_template.xlsx` | Output Excel template path |
| `--form` | `ITR-2` | Target form: `ITR-1`, `ITR-2`, `ITR-3`, `ITR-4` |
| `--interactive` | `false` | Launch interactive questionnaire to pick the ITR form first |

```bash
./incometax-tool template -o input_template.xlsx              # Default: ITR-2 tabs
./incometax-tool template --form ITR-4 -o itr4_input.xlsx     # Salary, Other Sources, Presumptive Business, Indian CG
./incometax-tool template --interactive -o my_input.xlsx      # Ask questions, then generate matching template
```

### `wizard`
Run the interactive 7-question eligibility wizard to determine which form (**ITR-1** to **ITR-4**) applies under AY 2025-26 / AY 2026-27 rules:

1. Residential status (`ROR` / `RNOR` / `NRI`)
2. Business, profession, freelancing, or F&O trading income (presumptive `44AD`/`44ADA`/`44AE` vs regular books/F&O/partnership)
3. Foreign assets, foreign stocks/RSUs, or foreign dividends (`Schedule FA`/`FSI`)
4. Capital gains (none, only listed equity/MF LTCG u/s `112A` ≤ ₹1.25L without losses, or STCG/other CG/losses)
5. Number of house properties (`0 or 1` vs `> 1`)
6. Whether total taxable income is likely to exceed ₹50 lakh
7. Whether you are a company director or hold unlisted Indian equity shares

| Flag | Default | Description |
| --- | --- | --- |
| `-o` | *(empty)* | Optional path to generate a tailored Excel template for the recommended form |

```bash
./incometax-tool wizard
./incometax-tool wizard -o my_input.xlsx
```

### `detect-form`
Infer the appropriate ITR form (`ITR-1`..`ITR-4`) directly from input files by inspecting Pre-filled JSON schedules (`ITR1`–`ITR4`, `ScheduleFA`/`ScheduleFSI`/`ScheduleBP`/`ScheduleCGFor23`), AIS JSON & Form 26AS (PDF or TRACES caret text — checking business/professional TDS sections `194C`/`194J`/`194JB`/`194H`/`194O` and VDA `194S`), Form 16/12BA/12B salary records, foreign broker CSVs, Excel workbook sheets, and estimated total income (> ₹50L).

| Flag | Default | Description |
| --- | --- | --- |
| `-i` | *(required)* | Input file(s): Pre-fill JSON, AIS JSON, Form 26AS PDF/text, broker CSV, or Excel workbook — comma-separated or repeatable |
| `--pdf-password` | *(empty)* | Password for encrypted PDF files |

```bash
./incometax-tool detect-form -i prefill.json,form26as.txt
./incometax-tool detect-form -i morgan_stanley_activity.csv
```

---

### `import`
Import one or more files into the canonical multi-sheet Excel format. File types are **auto-detected** (`--type auto`), including `.json` (ITR Pre-fill vs AIS/TIS), `.pdf`/`.txt` (Form 16/12BA/12B/26AS PDF vs TRACES `^`-delimited text), `.csv` (Morgan Stanley vs Fidelity), and `.xlsx` (Indian Equity/MF vs foreign broker).

| Flag | Default | Description |
| --- | --- | --- |
| `-i` | *(required)* | Input file(s) — comma-separated or repeatable |
| `-o` | `imported_input.xlsx` | Output Excel workbook path |
| `--type` | `auto` | Override type: `auto`, `broker`, `itr-prefill` (`prefill`, `itr-json`), `ais` (`tis`, `ais-json`), `26as-text` (`traces-text`), `26as`, `form16`, `form12ba`, `form12b`, `indian-cg` |
| `--broker` | `auto` | Foreign broker format when importing broker exports: `auto`, `morgan-stanley` (`ms`, `shareworks`, `stockplan`), `fidelity` (`fid`, `netbenefits`) |
| `--pdf-password` | *(empty)* | Password for encrypted Form 16 / 12BA / 26AS PDFs |
| `--append` | `false` | Append imported rows to an existing `-o` workbook instead of overwriting |

```bash
# Auto-detect mixed sources in one command
./incometax-tool import -i ais.json,form26as.txt,morgan_stanley.csv -o my_itr.xlsx

# Append more files later
./incometax-tool import -i fidelity_history.csv -o my_itr.xlsx --append

# Force a specific type for an encrypted Form 16 PDF
./incometax-tool import -i f16.pdf -o my_itr.xlsx --type form16 --pdf-password ABCDE1234F
```

---

### `convert`
Process an Excel workbook (or foreign broker CSV/XLSX directly), converting **only Foreign USD sheets** at SBI TT Buying rates and computing INR-native sections untouched. Generates summary sheets, `ITR Overview`, `Rate Metadata`, and optionally an **ITR-1..ITR-4 JSON** file.

| Flag | Default | Description |
| --- | --- | --- |
| `-i` | *(required)* | Input `.xlsx` workbook or foreign broker CSV/XLSX file(s) — comma-separated or repeatable |
| `-o` | `<input>_inr.xlsx` | Output Excel workbook path |
| `--rule115` | `false` | Use ITR Rule 115 (last day of preceding month) for Foreign `Transactions`, `Dividends`, and generic mode |
| `--rates-file` | *(empty)* | Local SBI USD rates CSV path (offline mode; supports `sbi-fx-ratekeeper` or simple `Date,Rate` CSV) |
| `--rates-url` | `sahilgupta/sbi-fx-ratekeeper` raw URL | Override download URL for SBI USD rates CSV |
| `--cache-dir` | `~/.cache/incometax-tool` | Override directory for cached SBI rates CSV |
| `--refresh-rates` | `false` | Force re-download of cached SBI rates CSV |
| `--config` | *(empty)* | JSON config file mapping custom sheet names and column headers |
| `--broker` | *(empty)* | Force/auto-detect foreign broker import (`auto`, `morgan-stanley`, `fidelity`) |
| `--sections` | *(all active)* | Comma-separated section IDs to run (e.g. `foreign-dividends,salary`) |
| `--sheet` | *(empty)* | Convert a single arbitrary sheet in generic USD→INR mode |
| `--date-col` | *(auto)* | Date column header for generic mode |
| `--usd-cols` | *(auto)* | Comma-separated USD column headers for generic mode |
| `--cy` | `0` (all years) | Filter `Schedule FA Summary` dividends/sale proceeds to this calendar year (e.g. `2025`) |
| `--values-only` | `false` | Write static rounded numbers instead of live Excel formulas |
| `--out-json` | *(empty)* | Also export an ITR-1..ITR-4 JSON file to this path |
| `--base-json` | *(empty)* | Base portal Pre-filled JSON to patch when exporting `--out-json` |
| `--ay` | *(current AY)* | Assessment Year (e.g. `AY2026-2027`, `2026-27`, `2026`) |
| `--form` | `auto` | Target ITR form: `auto`, `ITR-1`, `ITR-2`, `ITR-3`, `ITR-4` (warns if ineligible) |
| `--interactive` | `false` | Launch interactive questionnaire to pick the ITR form |

```bash
# Convert with Rule 115 and offline rates CSV
./incometax-tool convert -i my_itr.xlsx -o my_itr_r115.xlsx --rule115 --rates-file testdata/sbi_usd_sample.csv

# Filter Schedule FA dividends/sales to calendar year 2025 and export ITR-2 JSON
./incometax-tool convert -i my_itr.xlsx -o my_itr_out.xlsx --cy 2025 --base-json prefill.json --out-json itr2.json --ay AY2026-2027

# Run only specific sections
./incometax-tool convert -i my_itr.xlsx -o divs_only.xlsx --sections foreign-dividends

# Export ITR-4 JSON explicitly (or use --interactive to choose the form)
./incometax-tool convert -i itr4_input.xlsx -o itr4_out.xlsx --form ITR-4 --out-json itr4.json --ay AY2026-2027
./incometax-tool convert -i my_itr.xlsx -o my_itr_out.xlsx --interactive --out-json itr_out.json
```

---

### `verify`
Run completely offline verification on an **ITR-1..ITR-4 JSON** file: checks Assessment Year match, envelope/PAN/TAN/ISIN formats, schedule arithmetic, form-specific eligibility rules, optional Excel workbook reconciliation, and optional official CBDT JSON Schema validation.

- **`ITR-1` / `ITR-4`:** Checks the ₹50 lakh total income cap, ₹1.25 lakh Sec `112A` LTCG cap, standard deduction cap (₹75,000 warning), and disallows `ScheduleFA` / `ScheduleFSI`.
- **`ITR-4`:** Additionally checks Sec `44AD` (≤ ₹3 Cr turnover, `6%`/`8%` statutory floor) and Sec `44ADA` (≤ ₹75 lakh receipts, `50%` statutory floor).
- **`ITR-2` / `ITR-3`:** Checks `ScheduleS`, `ScheduleOS` 5-bucket dividend sum, `ScheduleFA` date/value rules, `ScheduleFSI`/`ScheduleTR1` relief reconciliation (with Form 67 reminder), and `ScheduleCG`.
- **`ITR-3`:** Additionally validates regular `ScheduleBP` business/profession entries.

| Flag | Default | Description |
| --- | --- | --- |
| `-i` | *(required)* | Path to ITR-1..ITR-4 JSON file to verify |
| `--form` | `auto` | Expected ITR form: `auto`, `ITR-1`, `ITR-2`, `ITR-3`, `ITR-4` |
| `--ay` | *(current AY)* | Assessment Year (`AY2026-2027`, `2026-27`, `2026`). Automatically defaults to current AY based on today's date (Apr 1 – Mar 31) |
| `--workbook` | *(empty)* | Optional computed `.xlsx` workbook to reconcile totals against `ITR Overview` |
| `--schema` | *(auto-cache)* | Optional official CBDT ITR JSON Schema file (also auto-loaded from `~/.cache/incometax-tool/schemas/<ITR1|ITR2|ITR3|ITR4>_<YYYY-YY>.json`) |

```bash
# Uses current Assessment Year automatically
./incometax-tool verify -i itr2.json

# Full offline verification with explicit AY, workbook check, and CBDT schema
./incometax-tool verify -i itr2.json --ay AY2026-2027 \
  --workbook my_itr_computed.xlsx \
  --schema ITR-2_AY2026-27_Schema.json

# Verify an ITR-4 JSON explicitly
./incometax-tool verify -i itr4.json --form ITR-4 --ay AY2026-2027 \
  --workbook itr4_out.xlsx
```

Exits with code `0` on `PASS` (warnings/info allowed) and code `1` on `FAIL` (one or more `ERROR` findings).

---

### `brokers` & `sections`
List registered foreign broker adapters and ITR workbook sections (with execution order, sheet name, and currency mode).

```bash
./incometax-tool brokers
./incometax-tool sections
```

---

### `download-rates`, `fetch-rates` & `lookup`
Download SBI TT Buying rates (`TT BR`) for the current (or specified) Indian Financial Year (`Apr 1 – Mar 31`) to a clean CSV (`Date,TT Buying Rate`), and manage/inspect the locally cached historical rates CSV (auto-refreshed every 24 hours from [`sahilgupta/sbi-fx-ratekeeper`](https://github.com/sahilgupta/sbi-fx-ratekeeper)).

#### `download-rates` Flags

| Flag | Default | Description |
| --- | --- | --- |
| `-o` | `sbi_ttbr_<CCY>_<FY>.csv` | Output CSV file path (e.g. `sbi_ttbr_USD_FY2026-27.csv`) |
| `--fy` | *(current FY)* | Indian Financial Year (e.g. `FY2026-27`, `2026-27`, `2026`) |
| `--currency` | `USD` | 3-letter ISO currency code (e.g. `USD`, `EUR`, `GBP`) |
| `--include-prior-month` | `false` | Start on March 1 of the preceding year (for Rule 115 / April 1 fallback lookups) |
| `--rates-file` | *(empty)* | Local SBI rates CSV to filter offline instead of downloading |
| `--rates-url` | `sahilgupta/sbi-fx-ratekeeper` URL | Override download URL for SBI rates CSV |
| `--cache-dir` | `~/.cache/incometax-tool` | Override directory for cached SBI rates CSV |
| `--use-cache` | `false` | Reuse fresh (`<24h`) cached CSV instead of forcing a fresh download |

#### `fetch-rates` & `lookup` Flags

| Command | Flags |
| --- | --- |
| `fetch-rates` | `--rates-url`, `--cache-dir` (forces fresh download and prints count, date range, latest rate) |
| `lookup` | `--date YYYY-MM-DD` *(required)*, `--rule115`, `--rates-file`, `--rates-url`, `--cache-dir` |

```bash
./incometax-tool download-rates                              # Current FY USD -> sbi_ttbr_USD_FY<YYYY-YY>.csv
./incometax-tool download-rates --fy 2025-26 --include-prior-month -o sbi_fy2526.csv
./incometax-tool download-rates --currency EUR --fy 2025-26
./incometax-tool fetch-rates
./incometax-tool lookup --date 2025-04-15
./incometax-tool lookup --date 2025-04-15 --rule115
```

---

### `form44`
Generate **Form 44** (**Rule 76, Income-tax Rules, 2026**) Foreign Tax Credit (**Part B**) and Foreign Tax Refund (**Part C**) Excel sheets & JSON from foreign broker CSV/XLSX exports (E\*TRADE, Fidelity, Charles Schwab, Morgan Stanley / Shareworks, Form 1042-S, generic CSV/XLSX) or directly from an `incometax-tool` `.xlsx` workbook (`Dividends` and `Transactions` tabs). Uses **Rule 76 preceding-month-end SBI TTBR** rates and DTAA treaty caps.

| Flag | Default | Description |
| --- | --- | --- |
| `-i` / positional args | *(required unless `--workbook` / `--init-template` / `--fetch-rates`)* | Input CSV/XLSX file(s) (comma-separated, repeatable, or positional) |
| `--workbook` | *(empty)* | Existing ITR `.xlsx` workbook to embed Form 44 sheets into (`Form 44 - Part A`, `Form 44 - Part B FTC`, `Form 44 - Part C Refunds`, `Form 44 - Audit Trail`, `Form 44 - Warnings`) without disturbing existing tabs; also used as input if no other files are passed |
| `--append` | `false` | Append/update Form 44 sheets inside existing `-o` workbook instead of overwriting |
| `-o`, `--output` | `form44_prefill_<tax-year>.xlsx` | Output Excel path |
| `--json-out` | `<output-stem>.json` | Output JSON path (`none` to disable) |
| `--tax-year` | *(current FY)* | Indian Tax Year (`YYYY-YY`, e.g. `2025-26`) |
| `--format` | `auto` | `auto`, `generic`, `etrade`, `fidelity`, `schwab`, `morganstanley`, `1042s` |
| `--rates` | *(auto-cache)* | Local SBI TTBR CSV file (auto-checks `~/.cache/incometax-tool/SBI_REFERENCE_RATES_<CCY>.csv` if omitted) |
| `--fetch-rates` | `false` | Download fresh SBI TTBR CSV before running |
| `--currency` | `USD` | Default foreign currency code |
| `--indian-tax-rate` | `0` | Effective Indian tax rate (%) for slab-taxed foreign income |
| `--total-indian-tax`, `--total-taxable-income` | `0` | Compute effective Indian tax rate automatically |
| `--ltcg-rate`, `--stcg-rate` | `0` | Override Indian tax rate (%) for LTCG / STCG |
| `--dtaa-cap` | `true` | Cap eligible FTC at applicable DTAA treaty rate |
| `--include-out-of-year` | `false` | Include events outside `--tax-year` |
| `--refunds` | *(empty)* | Optional CSV/XLSX for Part C foreign tax refund disclosures |
| `--profile` | *(empty)* | Optional JSON file with Part A taxpayer profile & rates |
| `--init-template` | *(empty)* | Create a starter Form 44 `.xlsx` or `.csv` template and exit |

```bash
# Standalone Form 44 workbook + JSON from broker exports
./incometax-tool form44 --tax-year 2024-25 --rates sbi_ttbr_FY2024-25.csv \
  --indian-tax-rate 30 -o form44_2425.xlsx fidelity_history.csv morgan_stanley_activity.csv

# Embed Form 44 sheets directly into an existing incometax-tool workbook
./incometax-tool form44 --workbook my_itr.xlsx --tax-year 2024-25 \
  --rates sbi_ttbr_FY2024-25.csv --indian-tax-rate 30
```

---

## Excel Template Examples

Run `./incometax-tool template -o input_template.xlsx` (or pass `--form ITR-1|ITR-2|ITR-3|ITR-4`) to generate a styled workbook tailored to your form, plus an `Instructions` tab:

- **`ITR-1`:** Sheets 4–6 (`Salary`, `Other Sources`, `Indian Capital Gains`)
- **`ITR-2`** *(default)*: Sheets 1–6 (`Transactions`, `Dividends`, `Holdings`, `Salary`, `Other Sources`, `Indian Capital Gains`)
- **`ITR-3`:** Sheets 1–6 & 8 (`ITR-2` sheets + `Business & Profession`)
- **`ITR-4`:** Sheets 4–7 (`Salary`, `Other Sources`, `Presumptive Business`, `Indian Capital Gains`)

### 1. `Transactions` (`USD → INR`)
Leave `Gross Amount (USD)` or `Net Amount (USD)` blank to auto-compute from `Quantity × Price (USD)` and `Fees (USD)`.

| Date | Type | Symbol | Entity Name | Country | Quantity | Price (USD) | Gross Amount (USD) | Fees (USD) | Net Amount (USD) | Notes |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| `2024-05-15` | `RSU VEST` | `AAPL` | Apple Inc. | United States | `10` | `189.72` | `1897.20` | `0.00` | `1897.20` | Q2 RSU vest |
| `2024-06-15` | `BUY` | `MSFT` | Microsoft Corporation | United States | `5` | `442.57` | `2212.85` | `1.50` | `2214.35` | Weekend fallback demo |
| `2024-11-15` | `SELL` | `AAPL` | Apple Inc. | United States | `4` | `225.00` | `900.00` | `2.25` | `897.75` | Partial sale |

*Added automatically on `convert`:* `Rate Target Date`, `SBI Rate Date`, `SBI TT Buy Rate`, `Gross Amount (INR)`, `Fees (INR)`, `Net Amount (INR)`.

### 2. `Dividends` (`USD → INR`)
Leave **`Tax Withheld (USD)`** and **`Net Dividend (USD)`** blank to automatically calculate **25% tax withheld** and **75% net dividend** (as live Excel formulas). Explicit values (including `0` or treaty rates like `15%`) are preserved.

| Date | Symbol | Entity Name | Country | Gross Dividend (USD) | Tax Withheld (USD) | Net Dividend (USD) | Notes |
| --- | --- | --- | --- | --- | --- | --- | --- |
| `2024-05-15` | `AAPL` | Apple Inc. | United States | `25.00` | *(blank → `6.25`)* | *(blank → `18.75`)* | Q1 FY24-25 |
| `2024-09-12` | `MSFT` | Microsoft Corporation | United States | `37.50` | *(blank → `9.38`)* | *(blank → `28.12`)* | Q2 FY24-25 |
| `2024-12-12` | `MSFT` | Microsoft Corporation | United States | `41.50` | `10.38` | `31.12` | Explicit values preserved |

*Added automatically on `convert`:* `Rate Target Date`, `SBI Rate Date`, `SBI TT Buy Rate`, `Gross Dividend (INR)`, `Tax Withheld (INR)`, `Net Dividend (INR)`.

### 3. `Holdings` (`USD → INR` — Schedule FA Table A3)
Always uses **exact-date** SBI TT Buying rates (prior business day fallback), even when `--rule115` is passed. Leave `Gross Dividends Paid (USD)` and `Gross Sale Proceeds (USD)` blank to auto-sum from the `Dividends` and `Transactions` sheets.

| Symbol | Entity Name | Entity Address | Country | Nature of Interest | Date of Acquisition | Initial Value (USD) | Peak Date | Peak Value (USD) | Closing Date | Closing Value (USD) | Gross Dividends Paid (USD) | Gross Sale Proceeds (USD) |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| `AAPL` | Apple Inc. | One Apple Park Way, Cupertino, CA 95014 | United States | Direct (Equity Shares) | `2024-05-15` | `1897.20` | `2024-12-31` | `1502.52` | `2024-12-31` | `1502.52` | *(auto)* | *(auto)* |
| `MSFT` | Microsoft Corporation | One Microsoft Way, Redmond, WA 98052 | United States | Direct (Equity Shares) | `2024-06-15` | `2212.85` | `2024-07-31` | `2091.75` | `2024-12-31` | `2107.50` | *(auto)* | *(auto)* |

### 4. `Salary` (`INR`, no FX)
| Source | Employer Name | Employer TAN | Financial Year | Gross Salary 17(1) (INR) | Perquisites 17(2) (INR) | Profits in Lieu 17(3) (INR) | Exemptions Sec 10 (INR) | Standard Deduction 16(ia) (INR) | Entertainment Allow. 16(ii) (INR) | Professional Tax 16(iii) (INR) | Chapter VI-A Deductions (INR) | TDS Deducted 192 (INR) | Notes |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| `Form 16` | Acme India Pvt. Ltd. | `BLRA12345B` | `FY 2024-25` | `2400000.00` | `350000.00` | `0.00` | `120000.00` | `75000.00` | `0.00` | `2400.00` | `150000.00` | `512000.00` | Form 12BA reconciled |

*Added automatically on `convert`:* `Total Gross Salary (INR)`, `Net Salary after Sec 10 (INR)`, `Total Sec 16 Deductions (INR)`, `Income Chargeable under Salary (INR)`.

### 5. `Other Sources` (`INR`, no FX)
| Source | Category | Payer / Bank Name | Payer TAN | Section | Date | Gross Amount (INR) | TDS Deducted (INR) | TDS Deposited (INR) | Notes |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| `Manual` | Savings Interest | HDFC Bank | | | `2025-03-31` | `12500.00` | `0.00` | `0.00` | Below TDS threshold |
| `Form 26AS` | Term Deposit / FD Interest | State Bank of India | `MUMS12345A` | `194A` | `2025-03-31` | `48000.00` | `4800.00` | `4800.00` | Imported from 26AS |

### 6. `Indian Capital Gains` (`INR`, no FX)
| Asset Type | Symbol / Scheme Name | ISIN | Quantity | Buy Date | Sell Date | Buy Value (INR) | Sell Value (INR) | Expenses (INR) | FMV 31-Jan-2018 (INR) | Realized Gain/Loss (INR) | Gain Type | Broker | Notes |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| `Indian Equity` | `RELIANCE` | `INE002A01018` | `10` | `2024-02-10` | `2024-09-15` | `28000.00` | `31500.00` | `45.00` | `0.00` | `3455.00` | | Zerodha | STCG 111A (post 23-Jul-2024) |
| `Indian Equity` | `TCS` | `INE467B01029` | `5` | `2017-06-01` | `2024-08-20` | `6000.00` | `22000.00` | `30.00` | `15500.00` | `6470.00` | | Zerodha | Pre-2018 Sec 112A grandfathered |
| `Equity Mutual Fund` | Parag Parikh Flexi Cap Direct Growth | `INF879O01027` | `500` | `2022-03-10` | `2024-06-15` | `25000.00` | `38000.00` | `0.00` | `0.00` | `13000.00` | | MFCentral | LTCG 112A (pre 23-Jul-2024) |

*Added automatically on `convert`:* `Holding Days`, `Effective Cost (INR)`, `Computed Gain/Loss (INR)`, `Tax Category`, `Budget 2024 Period`.

### 7. `Presumptive Business` (`INR`, no FX — ITR-4)
Leave `Declared Presumptive Income (INR)` blank to auto-apply statutory floors (`6%` digital / `8%` cash for Sec `44AD`; `50%` for Sec `44ADA`).

| Section | Business / Profession Name | Nature of Business | Digital Receipts (INR) | Cash / Non-Digital Receipts (INR) | Declared Presumptive Income (INR) | TDS Deducted (INR) | Notes |
| --- | --- | --- | --- | --- | --- | --- | --- |
| `44ADA` | Tech Consulting | Software Engineering Consultancy | `1200000.00` | `0.00` | *(blank → `600000.00`)* | `120000.00` | Auto 50% floor |
| `44AD` | Online Store | Retail E-Commerce | `500000.00` | `50000.00` | *(blank → `34000.00`)* | `5000.00` | Auto 6%/8% floor |

*Added automatically on `convert`:* `Total Turnover / Receipts (INR)`, `Min Statutory Income (INR)`, `Taxable Presumptive Income (INR)`.

### 8. `Business & Profession` (`INR`, no FX — ITR-3)
| Business / Profession Name | Nature of Business | Gross Receipts / Turnover (INR) | Direct Expenses (INR) | Operating Expenses (INR) | Depreciation (INR) | TDS Deducted (INR) | Notes |
| --- | --- | --- | --- | --- | --- | --- | --- |
| Proprietary Consulting | IT Services (Regular Books) | `3500000.00` | `400000.00` | `350000.00` | `120000.00` | `350000.00` | P&L summary |

*Added automatically on `convert`:* `Total Expenses (INR)`, `Net Profit / Loss (INR)`.

---

### Custom Column Mapping (`--config mapping.json`)

Override only the sheet names or column headers you want to rename:

```json
{
  "dividends_sheet": "Div Log",
  "dividends_cols": {
    "date": "Pay Date",
    "gross_dividend_usd": "Gross Amt ($)",
    "tax_withheld_usd": "WHT ($)"
  }
}
```

### Offline SBI Rates CSV (`--rates-file`)

Supports both the full `sahilgupta/sbi-fx-ratekeeper` format (`DATE,PDF FILE,TT BUY,...`) and a minimal two-column CSV:

```csv
Date,Rate
2024-05-15,82.70
2025-04-15,85.15
```

Rows with empty or `0` TT Buy rates are skipped automatically so prior-business-day fallback selects the latest valid rate.

---

## Output Summary Sheets

| Sheet | Contents |
| --- | --- |
| `Dividend Summary` | Schedule OS 5-period advance-tax buckets by FY + Schedule FSI / Form 67 totals by FY, Country, and Entity |
| `Schedule FA Summary` | Table A3 valuations (Initial/Peak/Closing INR) with auto-aggregated dividends & sale proceeds (or derived summary if `Holdings` is absent) |
| `Other Sources Summary` | Category breakdown (Savings, FD, Dividends, TDS) + Sec 80TTA ₹10,000 Old Regime reference |
| `Capital Gains Summary` | Totals by Tax Category & Budget 2024 period (with rate references) + breakdown by Asset Type |
| `ITR Overview` | Consolidated roll-up of key INR metrics across every active section |
| `Rate Metadata` | Generation timestamp, broker adapter, FX mode, dataset range, skipped rows, warnings, and weekend/holiday fallback audit log |

---

## Built-in Tax Rules & Safeguards

- **Foreign Dividend 25% / 75% Default:** Blank `Tax Withheld (USD)` and `Net Dividend (USD)` auto-populate as 25% and 75% of `Gross Dividend (USD)`. Explicit values (including `0`) are never overwritten.
- **SBI TT Rate Rules:** Exact transaction date by default, or last day of the preceding month with `--rule115` (both fall back up to 15 days to the latest prior business day). `Holdings` valuations always use exact-date rates.
- **No Double-Counting:**
  - Form 12BA is reconciled into matching Form 16 / ITR Pre-fill JSON records instead of doubling Sec `17(2)`.
  - AIS JSON salary rows reconcile into matching Form 16 / ITR Pre-fill JSON records.
  - AIS JSON deduplicates overlapping `SFT-016` + `TDS-194A` (and `SFT-015` + `TDS-194`) rows for the same payer and amount.
  - Form 26AS (PDF & caret text) emits detail rows instead of also summing deductor totals, and routes Sec `192` salary out of `Other Sources`.
  - ITR Pre-fill JSON emits only excess `ScheduleOS` FD interest / dividends beyond `TDSonOthThanSals`.
- **Budget 2024 & Sec 112A:** Splits Indian Equity/MF gains across `Before 23-Jul-2024` vs `On/After 23-Jul-2024`, applies Sec 112A grandfathering (`max(Buy, min(FMV_31Jan2018, Sell))`) for pre-`01-Feb-2018` equity/equity MF purchases, and treats Debt MFs bought on/after `01-Apr-2023` (Sec 50AA) as `STCG Slab`.
- **ITR-1..ITR-4 Eligibility & Form Safeguards:** Enforces AY 2025-26 / AY 2026-27 limits (₹50 lakh total income cap and ₹1.25 lakh Sec `112A` LTCG allowance for `ITR-1` / `ITR-4`; Sec `44AD` `6%`/`8%` up to ₹3 Cr and Sec `44ADA` `50%` up to ₹75 lakh statutory floors for `ITR-4`), and prints warnings when an explicit `--form` override conflicts with detected data.
- **Legacy `.xls` & Encrypted AIS:** Both return actionable error messages (save `.xls` as `.xlsx`/`.csv`; export unencrypted AIS JSON/PDF).
- **Portal Submission Note:** Always open generated **ITR-1..ITR-4 JSON** files in the official CBDT ITR Offline Utility / e-Filing portal to compute final `PartB_TTI` tax & interest and complete `Verification` before filing. Remember to file **Form 67** before submitting **ITR-2 or ITR-3** if claiming Foreign Tax Credit.
