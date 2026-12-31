# incometax-tool

A unified Go CLI tool to automate Indian Income Tax Return (**ITR-1 through ITR-4**: `ITR-1 (Sahaj)`, `ITR-2`, `ITR-3`, and `ITR-4 (Sugam)`) preparation inside a single multi-sheet Excel (`.xlsx`) workbook, with optional **ITR-1..ITR-4 JSON** export and **offline verification**:

- **Multi-Form Support (`ITR-1`..`ITR-4`)** — Interactive 7-question `wizard`, automatic file-based form inference (`detect-form` and `--form auto`), form-tailored starter templates (`template --form`), and form-aware JSON export & offline verification.
- **Foreign Assets & Dividends (`USD → INR`)** — Converted automatically using historical **State Bank of India (SBI) TT Buying rates** (exact transaction date or ITR Rule 115). Supports **Morgan Stanley** and **Fidelity** CSV/XLSX exports, plus easy manual entry for quarterly dividend PDFs (with automatic **25% tax withheld / 75% net** calculation).
- **Income from Salary (`INR`, no FX)** — Imports from **ITR Pre-filled JSON**, **AIS JSON**, and **Form 16 / Form 12BA / Form 12B PDFs**.
- **Income from Other Sources (`INR`, no FX)** — Imports from **AIS / TIS JSON** (including Savings Bank interest with zero TDS), **TRACES Form 26AS `Export as Text` (`^`-delimited)**, **ITR Pre-filled JSON**, and **Form 26AS PDF**.
- **Indian Capital Gains (`INR`, no FX)** — Separate sections for **Equity & Mutual Funds (Sec 111A / 112A)** (importing Zerodha Console Tax P&L, Groww, Kuvera, CAMS, KFintech, MFCentral `.xlsx` with Budget 2024 pre/post `23-Jul-2024` split & Sec `112A` `31-Jan-2018` grandfathering), **Property & Other Assets (Sec 112)** (real estate, land/building, gold, unlisted shares with acquisition/sale dates, Sec `50C` stamp duty safe harbour, CBDT CII indexation, Sec `54`/`54EC`/`54F` exemptions, and buyer details), and **Virtual Digital Assets (VDA — Sec 115BBH)** (Bitcoin/crypto/NFTs with acquisition/transfer dates, flat 30% tax, Sec `115BBH(2)(b)` no-loss-setoff, and `194S` TDS).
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
| **`ITR-2`** *(default)* | Individuals/HUFs with no business/profession income, including foreign assets/income (`Schedule FA`/`FSI`), STCG or LTCG > **₹1.25 lakh**, Sec `112` property/other assets, VDA (`115BBH`), NRI/RNOR status, > 1 house property, total income > **₹50 lakh**, directors, or unlisted equity | `Transactions`, `Foreign source of Income (FSI)`, `Foreign Assets (FA)`, `Salary`, `House Property`, `Other Sources`, `Indian Capital Gains`, `Property & Other CG (112)`, `VDA (Crypto & NFTs)`, `Chapter VI-A Deductions`, `Exempt Income (EI)`, `Assets & Liabilities (AL)`, `Carry Forward Losses (CFL)`, `Tax Payments (IT)` | Only if `Foreign Assets (FA)` or `Foreign source of Income (FSI)` have USD data | `ITR.ITR2` |
| **`ITR-3`** | Individuals/HUFs with regular business/profession books of account, F&O trading, partnership income, or business income combined with any `ITR-4` disqualifier (e.g., foreign assets, STCG, Sec `112`, VDA, > ₹50L) | All `ITR-2` sheets + `Business & Profession` | Only if `Foreign Assets (FA)` or `Foreign source of Income (FSI)` have USD data | `ITR.ITR3` |
| **`ITR-4 (Sugam)`** | ROR individuals/HUFs under presumptive business/profession (**Sec `44AD` / `44ADA` / `44AE`**), total income ≤ **₹50 lakh**, up to 1 house property, no foreign assets/income, and optional LTCG u/s `112A` ≤ **₹1.25 lakh** (no losses) | `Salary`, `Other Sources`, `Presumptive Business`, `Indian Capital Gains` | No (INR-only) | `ITR.ITR4` |

Every generated template also includes an `Instructions` tab.

### 3 Ways to Select an ITR Form

1. **Interactive questionnaire:** Run `incometax-tool wizard` (optionally `-o my_input.xlsx`), or pass `--interactive` to `template`, `convert`, or `export`.
2. **Automatic inference:** Run `incometax-tool detect-form -i <files>` to inspect Pre-filled JSON, AIS JSON, Form 26AS PDF/TRACES caret text, Form 16/12BA/12B, foreign broker CSVs, and Excel workbooks. `convert`, `export`, and `verify` all default to `--form auto`.
3. **Explicit flag:** Pass `--form ITR-1`, `ITR-2`, `ITR-3`, or `ITR-4` (also accepts aliases such as `itr1`, `1`, `sahaj`, `itr4`, `4`, `sugam`) to `template`, `convert`, `export`, or `verify`. If an explicitly selected form conflicts with detected data, `convert` and `export` emit eligibility warnings.

---

## End-to-End Workflows

### Workflow 1: Recommended Low-Error Workflow (JSON & Text First)

Prefer machine-readable portal downloads over PDFs whenever available:

1. **ITR Pre-filled JSON:** `incometax.gov.in` → *e-File → Income Tax Returns → Download Pre-filled Data* (`.json`). Both the raw portal Pre-fill JSON (`personalInfo` / `form24q` / `form26as` / `insights`) and post-utility `ITR` draft JSONs are supported natively for `import`, `detect-form`, and `export --base-json`.
2. **AIS / TIS JSON:** `incometax.gov.in` → *Services → Annual Information Statement (AIS) → Download → JSON*.
3. **TRACES Form 26AS Text:** On *View Tax Credit (Form 26AS)*, click **Export as Text** (extract the ZIP with DOB in `DDMMYYYY` format).

> **Note (`import` vs `template`):** Start directly with `import` — it creates `my_itr.xlsx` with all default ITR-2 sheet tabs pre-populated as clean header-only sheets (populated wherever imported records exist, with **no dummy sample rows**). Do **not** run `template` and then `import --append` onto it, because `template` pre-fills sample rows (e.g., `Acme India Pvt. Ltd.`, `AAPL`). Use `template` only when you prefer to fill Excel manually from scratch, want a column reference, or want a quick dry-run.

```bash
# 1. Generate a quick view of available brokers and ITR sections
./incometax-tool brokers
./incometax-tool sections

# 2. Import structured Indian tax exports (auto-detected — creates my_itr.xlsx cleanly)
./incometax-tool import -i prefill.json,ais.json,form26as.txt -o my_itr.xlsx

# 3. Append Indian Equity / Mutual Fund XLSX reports (INR — no FX conversion)
./incometax-tool import -i zerodha_taxpnl.xlsx,mfcentral_cg.xlsx -o my_itr.xlsx --append

# 4. Append Foreign Broker exports (USD -> INR via SBI TT Buying rates on convert)
./incometax-tool import -i morgan_stanley_activity.csv,fidelity_history.csv -o my_itr.xlsx --append

# 5. (Optional) Open my_itr.xlsx in Excel to add manual Foreign Assets (FA) / Foreign source of Income (FSI) rows
#    or Morgan Stanley quarterly dividends (only Date, Symbol, Gross Dividend USD needed!)

# 5a. (Optional) Check which ITR form applies based on your input files
./incometax-tool detect-form -i prefill.json,ais.json,form26as.txt

# 6. Convert USD->INR using SBI TT Buying rates and compute all summaries & ITR Overview
#    (defaults to --form auto; pass --form ITR-1..ITR-4 to override explicitly)
./incometax-tool convert -i my_itr.xlsx -o my_itr_computed.xlsx

# 7. Export portal-ready ITR-1..ITR-4 JSON offline from the converted workbook
#    (reuses converted SBI TT rates — never fetches FX rates; --base-json patches prefill.json)
./incometax-tool export -i my_itr_computed.xlsx -o itr2_upload.json \
  --base-json prefill.json \
  --ay AY2026-2027

# 8. Verify offline (auto-discovers bundled schemas/<AY>/<ITRKey>_<AY>.json or ~/.cache/incometax-tool/schemas/)
./incometax-tool verify -i itr2_upload.json --ay AY2026-2027 \
  --workbook my_itr_computed.xlsx

# 9. (Optional, if claiming Foreign Tax Credit) Generate Form 44 (Rule 76) Excel tabs & JSON
#    directly from your workbook's Dividends/Transactions tabs (or from broker/1042-S CSV/XLSX)
./incometax-tool form44 --workbook my_itr.xlsx --tax-year 2025-26 \
  --fetch-rates --indian-tax-rate 30
```

> **Tip:** For **`ITR-1`**, **`ITR-4`**, or any workbook containing **only INR sections** (`Salary`, `Other Sources`, `Indian Capital Gains`, `Presumptive Business`, `Business & Profession`), `convert` skips fetching/loading SBI TT rates completely — and `export` can also run directly on an INR-only workbook without needing `convert` for FX.

### Workflow 2: Importing Employer PDFs (Form 16 / 12BA / 12B / 26AS)

```bash
./incometax-tool import -i form16.pdf,form12ba.pdf,form12b.pdf,form26as.pdf \
  -o my_itr.xlsx --pdf-password <your-pdf-password>
```

### Workflow 3: Manual Foreign Dividend Entry (e.g., Morgan Stanley Quarterly Statements)

When a broker only gives quarterly PDF statements for dividends (~4 rows/year per stock), enter them directly in the `Foreign source of Income (FSI)` tab of `my_itr.xlsx` (or `input_template.xlsx`). **Leave `Tax Withheld (USD)` and `Net Dividend (USD)` blank** — `incometax-tool` automatically calculates:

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
./incometax-tool convert -i itr4_input.xlsx -o itr4_out.xlsx --form ITR-4
./incometax-tool export -i itr4_out.xlsx -o itr4.json --form ITR-4 --ay AY2026-2027
./incometax-tool verify -i itr4.json --workbook itr4_out.xlsx --ay AY2026-2027

# ITR-3 (Regular Business Books / F&O + optional Foreign Assets)
./incometax-tool template --form ITR-3 -o itr3_input.xlsx
./incometax-tool convert -i itr3_input.xlsx -o itr3_out.xlsx --form ITR-3
./incometax-tool export -i itr3_out.xlsx -o itr3.json --form ITR-3 --ay AY2026-2027
./incometax-tool verify -i itr3.json --form ITR-3 --workbook itr3_out.xlsx --ay AY2026-2027
```

---

## Command Reference

### `template`
Generate a starter `.xlsx` workbook tailored to an ITR form (`ITR-1` through `ITR-4`), pre-populated with realistic sample rows and an `Instructions` tab. Intended for **manual Excel entry** (for example, tabs without file importers such as `Presumptive Business`, `Business & Profession`, or `Holdings`), as a **column-header reference**, or for **dry-run testing**. Non-interactive by default (generates `ITR-2` tabs when `--form` is omitted).

> **Note:** If you are importing files via `import`, skip `template` and start directly with `import -o my_itr.xlsx` so sample rows are not mixed into your real data.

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
Process an Excel workbook (or foreign broker CSV/XLSX directly), converting **only Foreign USD sheets** at SBI TT Buying rates and computing INR-native sections untouched. Generates summary sheets, `ITR Overview`, and `Rate Metadata`. Run `export` afterwards to generate the portal upload JSON.

| Flag | Default | Description |
| --- | --- | --- |
| `-i` | *(required)* | Input `.xlsx` workbook or foreign broker CSV/XLSX file(s) — comma-separated or repeatable |
| `-o` | `<input>_inr.xlsx` | Output Excel workbook path |
| `--rule115` | `false` | Use ITR Rule 115 (last day of preceding month) for `Foreign source of Income (FSI)` and generic mode |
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
| `--form` | `auto` | Target ITR form: `auto`, `ITR-1`, `ITR-2`, `ITR-3`, `ITR-4` (warns if ineligible) |
| `--interactive` | `false` | Launch interactive questionnaire to pick the ITR form |

```bash
# Convert with Rule 115 and offline rates CSV
./incometax-tool convert -i my_itr.xlsx -o my_itr_r115.xlsx --rule115 --rates-file testdata/sbi_usd_sample.csv

# Filter Schedule FA summary dividends/sales to calendar year 2025
./incometax-tool convert -i my_itr.xlsx -o my_itr_out.xlsx --cy 2025

# Run only specific sections
./incometax-tool convert -i my_itr.xlsx -o divs_only.xlsx --sections foreign-dividends
```

---

### `export`
Generate a portal-uploadable **ITR-1..ITR-4 JSON** file completely **offline** (never fetches or loads SBI FX rates) from an Excel workbook.

- For workbooks containing **Foreign USD FX sheets** (`Foreign source of Income (FSI)`, `Foreign Assets (FA)`), `export` strictly requires the workbook produced by `incometax-tool convert` (reusing the converted SBI TT Buying rates already present in the workbook, and returning an error if any FX sheet has not been converted yet).
- For **INR-only workbooks** (`ITR-1`, `ITR-4`, or workbooks with only `Salary`, `Other Sources`, `Indian Capital Gains`, `Presumptive Business`, or `Business & Profession`), `export` works on either a converted workbook or an imported workbook directly.

| Flag | Default | Description |
| --- | --- | --- |
| `-i` | *(required)* | Input `.xlsx` workbook (already converted via `convert` if foreign USD sheets are present) |
| `-o` | `<input>.json` | Output ITR-1..ITR-4 JSON file path |
| `--base-json` | *(empty)* | Base portal Pre-filled JSON to patch (preserves personal details, bank accounts, and untouched schedules) |
| `--ay` | *(current AY)* | Assessment Year (e.g. `AY2026-2027`, `2026-27`, `2026`) |
| `--form` | `auto` | Target ITR form: `auto`, `ITR-1`, `ITR-2`, `ITR-3`, `ITR-4` (warns if ineligible) |
| `--interactive` | `false` | Launch interactive questionnaire to pick the ITR form |
| `--cy` | `0` (all years) | Filter `ScheduleFA` dividends/sale proceeds to this calendar year (e.g. `2025`) |
| `--sections` | *(all active)* | Comma-separated section IDs to include in the JSON export |
| `--config` | *(empty)* | JSON config file mapping custom sheet names and column headers |

```bash
# Patch a portal Pre-filled JSON from a converted ITR-2 workbook
./incometax-tool export -i my_itr_computed.xlsx -o itr2_upload.json \
  --base-json prefill.json --ay AY2026-2027 --cy 2025

# Export ITR-4 JSON explicitly (or use --interactive to choose the form)
./incometax-tool export -i itr4_out.xlsx -o itr4.json --form ITR-4 --ay AY2026-2027
./incometax-tool export -i my_itr_computed.xlsx -o itr_out.json --interactive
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
| `--schema` | *(auto-discover)* | Optional official CBDT ITR JSON Schema file. If omitted, automatically checks `schemas/<YYYY-YY>/<ITR1\|ITR2\|ITR3\|ITR4>_<YYYY-YY>.json` (working directory or executable directory) and `~/.cache/incometax-tool/schemas/<ITR1\|ITR2\|ITR3\|ITR4>_<YYYY-YY>.json`. See [schemas/README.md](schemas/README.md). |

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
Generate **Form 44** (**Rule 76, Income-tax Rules, 2026**) Foreign Tax Credit (**Part B**) and Foreign Tax Refund (**Part C**) Excel sheets & JSON from foreign broker CSV/XLSX exports (E\*TRADE, Fidelity, Charles Schwab, Morgan Stanley / Shareworks, Form 1042-S CSV/XLSX, generic CSV/XLSX) or directly from an `incometax-tool` `.xlsx` workbook (`Dividends` and `Transactions` tabs). Uses **Rule 76 preceding-month-end SBI TTBR** rates and DTAA treaty caps.

> **Note (Form 1042-S PDFs):** `form44` only parses **`.csv` and `.xlsx`** files — it does **not** parse `.pdf` files directly. If you only have a Form 1042-S PDF, either enter the figures into a CSV/XLSX (use `--init-template form44_input.xlsx` for a starter sheet) or point `form44` at your existing ITR workbook via `--workbook my_itr.xlsx`.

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

- **`ITR-1`:** `Salary`, `Other Sources`, `Indian Capital Gains`
- **`ITR-2`** *(default)*: `Transactions`, `Foreign source of Income (FSI)`, `Foreign Assets (FA)`, `Salary`, `House Property`, `Other Sources`, `Indian Capital Gains`, `Property & Other CG (112)`, `VDA (Crypto & NFTs)`, `Chapter VI-A Deductions`, `Exempt Income (EI)`, `Assets & Liabilities (AL)`, `Carry Forward Losses (CFL)`, `Tax Payments (IT)`
- **`ITR-3`:** All `ITR-2` sheets + `Business & Profession`
- **`ITR-4`:** `Salary`, `Other Sources`, `Presumptive Business`, `Indian Capital Gains`

### 1. `Transactions` (`USD`, no FX conversion)
Recorded in USD for reference (SBI TT Buying rate conversion is applied only to `Foreign Assets (FA)` and `Foreign source of Income (FSI)`). Leave `Gross Amount (USD)` or `Net Amount (USD)` blank to auto-compute from `Quantity × Price (USD)` and `Fees (USD)`.

| Date | Type | Symbol | Entity Name | Country | Quantity | Price (USD) | Gross Amount (USD) | Fees (USD) | Net Amount (USD) | Notes |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| `2024-05-15` | `RSU VEST` | `AAPL` | Apple Inc. | United States | `10` | `189.72` | `1897.20` | `0.00` | `1897.20` | Q2 RSU vest |
| `2024-06-15` | `BUY` | `MSFT` | Microsoft Corporation | United States | `5` | `442.57` | `2212.85` | `1.50` | `2214.35` | Sample buy |
| `2024-11-15` | `SELL` | `AAPL` | Apple Inc. | United States | `4` | `225.00` | `900.00` | `2.25` | `897.75` | Partial sale |

### 2. `Foreign source of Income (FSI)` (`USD → INR`)
Leave **`Tax Withheld (USD)`** and **`Net Dividend (USD)`** blank to automatically calculate **25% tax withheld** and **75% net dividend** (as live Excel formulas). Explicit values (including `0` or treaty rates like `15%`) are preserved.

| Date | Symbol | Entity Name | Country | Country Code | Taxpayer ID (TIN) | Income Head | DTAA Article | Gross Dividend (USD) | Tax Withheld (USD) | Net Dividend (USD) | Notes |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| `2024-05-15` | `AAPL` | Apple Inc. | United States | `2` | | `OS` | `Article 10(2)` | `25.00` | *(blank → `6.25`)* | *(blank → `18.75`)* | Q1 FY24-25 |
| `2024-09-12` | `MSFT` | Microsoft Corporation | United States | `2` | | `OS` | `Article 10(2)` | `37.50` | *(blank → `9.38`)* | *(blank → `28.12`)* | Q2 FY24-25 |
| `2024-12-12` | `MSFT` | Microsoft Corporation | United States | `2` | | `OS` | `Article 10(2)` | `41.50` | `10.38` | `31.12` | Explicit values preserved |

*Added automatically on `convert`:* `Rate Target Date`, `SBI Rate Date`, `SBI TT Buy Rate`, `Gross Dividend (INR)`, `Tax Withheld (INR)`, `Net Dividend (INR)`.

### 3. `Foreign Assets (FA)` (`USD → INR` — Schedule FA Table A1 / A3)
Always uses **exact-date** SBI TT Buying rates (prior business day fallback), even when `--rule115` is passed. Includes Schedule FA JSON fields (`ZIP Code`, `Country Code`, `Owner Status`, `Foreign Account Number`). Leave `Gross Dividends Paid (USD)` blank to auto-sum from `Foreign source of Income (FSI)`.

| Symbol | Entity Name | Entity Address | ZIP Code | Country | Country Code | Nature of Interest | Owner Status | Foreign Account Number | Date of Acquisition | Initial Value (USD) | Peak Date | Peak Value (USD) | Closing Date | Closing Value (USD) | Gross Dividends Paid (USD) | Gross Sale Proceeds (USD) |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| `AAPL` | Apple Inc. | One Apple Park Way, Cupertino, CA | `95014` | United States | `2` | Direct (Equity Shares) | `OWNER` | | `2024-05-15` | `1897.20` | `2024-12-31` | `1502.52` | `2024-12-31` | `1502.52` | *(auto)* | |
| `MSFT` | Microsoft Corporation | One Microsoft Way, Redmond, WA | `98052` | United States | `2` | Direct (Equity Shares) | `OWNER` | | `2024-06-15` | `2212.85` | `2024-07-31` | `2091.75` | `2024-12-31` | `2107.50` | *(auto)* | |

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

### 6. `Indian Capital Gains` (`INR`, no FX — Equity & Mutual Funds, Sec 111A / 112A)
| Asset Type | Symbol / Scheme Name | ISIN | Quantity | Buy Date | Sell Date | Buy Value (INR) | Sell Value (INR) | Expenses (INR) | FMV 31-Jan-2018 (INR) | Realized Gain/Loss (INR) | Gain Type | Broker | Notes |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| `Indian Equity` | `RELIANCE` | `INE002A01018` | `10` | `2024-02-10` | `2024-09-15` | `28000.00` | `31500.00` | `45.00` | `0.00` | `3455.00` | | Zerodha | STCG 111A (post 23-Jul-2024) |
| `Indian Equity` | `TCS` | `INE467B01029` | `5` | `2017-06-01` | `2024-08-20` | `6000.00` | `22000.00` | `30.00` | `15500.00` | `6470.00` | | Zerodha | Pre-2018 Sec 112A grandfathered |
| `Equity Mutual Fund` | Parag Parikh Flexi Cap Direct Growth | `INF879O01027` | `500` | `2022-03-10` | `2024-06-15` | `25000.00` | `38000.00` | `0.00` | `0.00` | `13000.00` | | MFCentral | LTCG 112A (pre 23-Jul-2024) |

*Added automatically on `convert`:* `Holding Days`, `Effective Cost (INR)`, `Computed Gain/Loss (INR)`, `Tax Category`, `Budget 2024 Period`.

### 7. `Property & Other CG (112)` (`INR`, no FX — Real Estate, Gold, Unlisted Assets, Sec 112)
Leave `Indexed Cost (INR)` blank to auto-apply the official CBDT Cost Inflation Index (CII, FY 2001-02 = `100` through FY 2026-27 = `384`). For Land/Building, Sec `50C` automatically adopts `Stamp Duty Value (INR)` when it exceeds `110%` of `Sale Consideration (INR)`, and compares `12.5%` without indexation vs `20%` with indexation for properties acquired before `23-Jul-2024` (Sec `112` proviso).

| Asset Type | Asset Description | Date of Acquisition | Date of Sale | Sale Consideration (INR) | Stamp Duty Value (INR) | Cost of Acquisition (INR) | Cost of Improvement (INR) | Transfer Expenses (INR) | Indexed Cost (INR) | Exemption Section | Exemption Claimed (INR) | Buyer Name | Buyer PAN | Property Address | Notes |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| `Land / Building` | 3BHK Flat, Whitefield, Bengaluru | `2018-05-10` | `2024-11-20` | `12000000.00` | `12200000.00` | `6500000.00` | `500000.00` | `120000.00` | *(auto CII)* | `54EC` | `0.00` | Rahul Verma | `ABCDE1234F` | Whitefield, Bengaluru, KA 560066 | Compares 12.5% vs 20% indexed |
| `Gold / Jewellery` | Physical Gold Coins (50g) | `2021-10-15` | `2024-09-10` | `380000.00` | `0.00` | `240000.00` | `0.00` | `2000.00` | *(auto)* | | `0.00` | | | | LTCG u/s 112 @ 12.5% |

*Added automatically on `convert`:* `Holding Days`, `Effective FVC 50C (INR)`, `Computed Indexed Cost (INR)`, `Net Gain Without Indexation (INR)`, `Net Gain With Indexation (INR)`, `Taxable Gain (INR)`, `Tax Category`, `Budget 2024 Period`, `Recommended Tax Option`.

### 8. `VDA (Crypto & NFTs)` (`INR`, no FX — Schedule VDA, Sec 115BBH & 194S)
Captures Bitcoin, Ethereum, NFTs, and other Virtual Digital Assets. Only `Cost of Acquisition (INR)` is deductible; losses on any VDA transfer are clamped to `₹0` taxable income (`=MAX(0, RawGain)`) per **Sec `115BBH(2)(b)`** (no set-off or carry-forward).

| Asset / Token | Asset Description | Exchange / Wallet | Quantity | Date of Acquisition | Date of Transfer | Head of Income | Cost of Acquisition (INR) | Sale Consideration (INR) | TDS Deducted 194S (INR) | Notes |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| `BTC` | Bitcoin | CoinDCX | `0.05` | `2023-06-15` | `2024-11-10` | `Capital Gains` | `120000.00` | `325000.00` | `3250.00` | 30% flat tax u/s 115BBH |
| `ETH` | Ethereum | CoinDCX | `0.5` | `2024-03-10` | `2024-08-25` | `Capital Gains` | `145000.00` | `115000.00` | `1150.00` | Loss disallowed u/s 115BBH(2)(b) |

*Added automatically on `convert`:* `Holding Days`, `Raw Gain/Loss (INR)`, `Taxable VDA Income (INR)`, `Tax @ 30% u/s 115BBH (INR)`.

### 9. `Presumptive Business` (`INR`, no FX — ITR-4)
Leave `Declared Presumptive Income (INR)` blank to auto-apply statutory floors (`6%` digital / `8%` cash for Sec `44AD`; `50%` for Sec `44ADA`).

| Section | Business / Profession Name | Nature of Business | Digital Receipts (INR) | Cash / Non-Digital Receipts (INR) | Declared Presumptive Income (INR) | TDS Deducted (INR) | Notes |
| --- | --- | --- | --- | --- | --- | --- | --- |
| `44ADA` | Tech Consulting | Software Engineering Consultancy | `1200000.00` | `0.00` | *(blank → `600000.00`)* | `120000.00` | Auto 50% floor |
| `44AD` | Online Store | Retail E-Commerce | `500000.00` | `50000.00` | *(blank → `34000.00`)* | `5000.00` | Auto 6%/8% floor |

*Added automatically on `convert`:* `Total Turnover / Receipts (INR)`, `Min Statutory Income (INR)`, `Taxable Presumptive Income (INR)`.

### 10. `Business & Profession` (`INR`, no FX — ITR-3)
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
| `Schedule FA Summary` | Table A3 valuations (Initial/Peak/Closing INR) with auto-aggregated dividends (or derived summary if `Foreign Assets (FA)` is absent) |
| `Other Sources Summary` | Category breakdown (Savings, FD, Dividends, TDS) + Sec 80TTA ₹10,000 Old Regime reference |
| `Capital Gains Summary` | Totals by Tax Category & Budget 2024 period (Sec 111A/112A equity & MF) + breakdown by Asset Type |
| `Sec 112 CG Summary` | Section 112 totals for Property/Real Estate, Gold, Unlisted Shares & Other Assets (with Sec 50C FVC & exemptions) |
| `VDA Summary` | Per-token Virtual Digital Assets summary showing disallowed losses u/s 115BBH(2)(b), taxable VDA income, 30% tax & 194S TDS |
| `ITR Overview` | Consolidated roll-up of key INR metrics across every active section |
| `Rate Metadata` | Generation timestamp, broker adapter, FX mode, dataset range, skipped rows, warnings, and weekend/holiday fallback audit log |

---

## Built-in Tax Rules & Safeguards

- **Foreign Dividend 25% / 75% Default:** Blank `Tax Withheld (USD)` and `Net Dividend (USD)` auto-populate as 25% and 75% of `Gross Dividend (USD)`. Explicit values (including `0`) are never overwritten.
- **SBI TT Rate Rules:** Applied only to `Foreign Assets (FA)` and `Foreign source of Income (FSI)` (plus generic mode). Exact transaction date by default, or last day of the preceding month with `--rule115` (both fall back up to 15 days to the latest prior business day). `Foreign Assets (FA)` valuations always use exact-date rates.
- **No Double-Counting:**
  - Form 12BA is reconciled into matching Form 16 / ITR Pre-fill JSON records instead of doubling Sec `17(2)`.
  - AIS JSON salary rows reconcile into matching Form 16 / ITR Pre-fill JSON records.
  - AIS JSON deduplicates overlapping `SFT-016` + `TDS-194A` (and `SFT-015` + `TDS-194`) rows for the same payer and amount.
  - Form 26AS (PDF & caret text) emits detail rows instead of also summing deductor totals, and routes Sec `192` salary out of `Other Sources`.
  - ITR Pre-fill JSON emits only excess `ScheduleOS` FD interest / dividends beyond `TDSonOthThanSals`.
- **Budget 2024, Sec 112A, Sec 112 & VDA (Sec 115BBH):** Splits Indian Equity/MF gains across `Before 23-Jul-2024` vs `On/After 23-Jul-2024`, applies Sec 112A grandfathering (`max(Buy, min(FMV_31Jan2018, Sell))`) for pre-`01-Feb-2018` equity/equity MF purchases, treats Debt MFs bought on/after `01-Apr-2023` (Sec 50AA) as `STCG Slab`, applies Sec `50C` 10% safe harbour & CBDT CII indexation (`12.5%` vs `20%` Sec `112` proviso comparison) for Property/Other Assets, and enforces flat `30%` tax with no loss set-off (`Sec 115BBH(2)(b)`) for Virtual Digital Assets.
- **ITR-1..ITR-4 Eligibility & Form Safeguards:** Enforces AY 2025-26 / AY 2026-27 limits (₹50 lakh total income cap and ₹1.25 lakh Sec `112A` LTCG allowance for `ITR-1` / `ITR-4`; Sec `44AD` `6%`/`8%` up to ₹3 Cr and Sec `44ADA` `50%` up to ₹75 lakh statutory floors for `ITR-4`), and prints warnings when an explicit `--form` override conflicts with detected data.
- **Legacy `.xls` & Encrypted AIS:** Both return actionable error messages (save `.xls` as `.xlsx`/`.csv`; export unencrypted AIS JSON/PDF).
- **Portal Submission Note:** Always open generated **ITR-1..ITR-4 JSON** files in the official CBDT ITR Offline Utility / e-Filing portal to compute final `PartB_TTI` tax & interest and complete `Verification` before filing. Remember to file **Form 67** before submitting **ITR-2 or ITR-3** if claiming Foreign Tax Credit.
