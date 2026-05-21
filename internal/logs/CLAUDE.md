# Log Compaction Engine

Multi-tier compaction engine that transforms raw Grafana log entries into token-budgeted summaries for LLM consumption.

## Pipeline

`Compact(Input) → Result`

1. **Parse** (`parse.go`) — Extract JSON fields, component, msg, level from each log line. Malformed entries separated.
2. **Globals** — Fields/labels constant across all entries are hoisted out and displayed once.
3. **Group** (`group.go`) — Entries grouped by `(component, msg, level)`. Groups get IDs: G1, G2, ...
4. **Sub-group** — Within each group, entries split by field "fingerprint" (sorted set of present field paths). Only creates sub-groups if 2–5 buckets exist and each has ≥5% of entries. IDs: G1.a, G1.b. Fields constant across all sub-groups are hoisted to parent.
5. **Field classification** — Each field classified by cardinality: constant, enum-low (≤20), enum-med (21–100), enum-high (>100). Shape detected via regex (uuid, hex, int, timestamp, base58). Sentinel values: `""`, `"null"`, `"0"`, zero-UUID.
6. **Histogram** (`histogram.go`) — Time-bucketed entry density. Spike detection: buckets >5× median.
7. **Render** (`render.go`) — Tier-specific rendering (see below).
8. **Tier selection** (`compact.go`) — Try tier 0; if over budget, try 1, 2, ..., 5.

## Tiers

| Tier | Strategy | What's shown |
|------|----------|-------------|
| 0 | Pass-through | Every entry with all fields |
| 1 | Full detail | Groups, sub-groups, histogram. Enum-high: 3 samples. Enum-med: top 10. |
| 2 | Moderate | Same structure, fewer samples. Enum-high: 1 sample. Enum-med: top 5. |
| 3 | Minimal | No sub-groups, no histogram. Sentinels collapsed. Enum-med: top 3. Enum-high: shape only. |
| 4 | Budget-constrained | Like tier 3, but only top-K groups get field detail. Rest are one-liners. |
| 5 | Over-budget | Group names + counts only. No field detail. Header says `OVER BUDGET`. |

## Key Files

- `compact.go` — Entry point, tier selection loop
- `parse.go` — JSON parsing, field flattening, global extraction
- `group.go` — Grouping, sub-grouping, field classification, shape detection
- `render.go` — Tier-specific text rendering
- `histogram.go` — Time histogram with spike detection
- `types.go` — All type definitions, tier configs

## Invariants

- Token budget is estimated at ~4 chars/token (`internal/tokens/`).
- `totalCount` in header = parsed + malformed; `GroupIndex` counts = parsed only.
- Coverage side (head/tail/middle) only computed when `WasTruncated` is true.
- Display values >120 chars are hashed for counting, truncated for display.
