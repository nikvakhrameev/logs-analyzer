# Grafana Client

HTTP client for Grafana's internal `/api/ds/query` endpoint (not public Loki API). Executes LogQL queries against a Loki datasource and parses columnar data frame responses.

## Query

`Query(ctx, logQLExpr, from, to, QueryOptions) → *QueryResult`

- `QueryOptions.MaxLines` defaults to 1000 if zero.
- `QueryOptions.Direction` defaults to `"backward"` if empty.
- `QueryResult.Truncated` is true when `len(Entries) >= MaxLines` — signals to callers that more logs exist beyond the limit.

## Data Frame Parsing

Grafana returns results as columnar data frames: `results[refId].frames[].data.values` is an array of columns (`[[timestamps...], [lines...], [labels...]]`). Field indices are located by matching schema field names case-insensitively (`Time`/`time`/`timestamp`, `Line`/`line`, `labels`).

Timestamps can arrive as float64 (milliseconds), int64, or RFC3339 string — all three are handled.

## Auth

Session cookies loaded from a file (path in config) on every request. The file contains the raw `Cookie` header value. Sessions are short-lived and must be refreshed manually from browser DevTools.
