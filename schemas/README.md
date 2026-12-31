# Official CBDT ITR JSON Schemas

This directory stores official Income Tax Return JSON Schemas downloaded from the CBDT e-Filing Portal:

- Portal Downloads: https://www.incometax.gov.in/iec/foportal/downloads (select Assessment Year -> **ITR-1 / ITR-2 / ITR-3 / ITR-4** -> **Schema**).

## Naming Convention

Place downloaded schema files using the naming pattern:

```text
schemas/<YYYY-YY>/<ITR1|ITR2|ITR3|ITR4>_<YYYY-YY>.json
```

For example:

```text
schemas/2026-27/ITR1_2026-27.json
schemas/2026-27/ITR2_2026-27.json
schemas/2026-27/ITR3_2026-27.json
schemas/2026-27/ITR4_2026-27.json
```

## Schema Resolution Order (`incometax-tool verify`)

When you run `incometax-tool verify <itr.json>`, Layer 3 JSON Schema validation looks for a matching schema automatically in the following order:

1. Explicit `--schema <path>` flag (highest priority)
2. Repository / working-directory `schemas/<AY>/<ITRKey>_<AY>.json`
3. Executable-adjacent `schemas/<AY>/<ITRKey>_<AY>.json`
4. User cache directory `<os.UserCacheDir()>/incometax-tool/schemas/<ITRKey>_<AY>.json` (e.g., `~/.cache/incometax-tool/schemas/ITR2_2026-27.json` on Linux)

You can therefore either commit downloaded schemas for an Assessment Year into `schemas/<AY>/`, or place them in your local cache directory without modifying the repository.

## Currently Bundled Schemas

| Assessment Year | Form | File | Source Version |
| --- | --- | --- | --- |
| AY 2026-27 | ITR-2 | `schemas/2026-27/ITR2_2026-27.json` | `ITR-2_2026_Main_V1.2.json` |
