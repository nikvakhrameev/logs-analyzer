package logs

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"time"

	"github.com/nikvakhrameev/logs-analyzer/internal/grafana"
)

// parseAll parses raw log entries, hoists globals, and separates malformed entries.
func parseAll(entries []grafana.LogEntry) ([]*parsedEntry, *malformedGroup, globals) {
	var parsed []*parsedEntry
	var malformed []string

	for i, entry := range entries {
		pe, err := parseOne(entry, i)
		if err != nil {
			malformed = append(malformed, entry.Line)
			continue
		}
		parsed = append(parsed, pe)
	}

	var mf *malformedGroup
	if len(malformed) > 0 {
		mf = &malformedGroup{
			count:     len(malformed),
			rawSample: truncateDisplay(malformed[0]),
		}
	}

	g := hoistGlobals(parsed)
	return parsed, mf, g
}

func parseOne(entry grafana.LogEntry, idx int) (*parsedEntry, error) {
	var raw map[string]any
	dec := json.NewDecoder(strings.NewReader(entry.Line))
	dec.UseNumber()
	if err := dec.Decode(&raw); err != nil {
		return nil, err
	}

	flat := flattenJSON(raw, "")

	pe := &parsedEntry{
		timestamp:   entry.Timestamp,
		labels:      entry.Labels,
		fields:      make(map[string]string),
		originalIdx: idx,
	}

	for k, v := range flat {
		switch k {
		case "datetime":
			// skip — always high-cardinality timestamp, not useful for analysis
		case "msg":
			pe.msg = v
		case "component":
			pe.component = v
		case "level":
			pe.level = v
		default:
			pe.fields[k] = v
		}
	}

	if pe.msg == "" {
		pe.msg = "<unknown>"
	}

	pe.fingerprint = fieldKeySet(pe.fields)
	return pe, nil
}

// hoistGlobals extracts labels and line-level fields constant across ALL entries,
// removing them from individual entries.
func hoistGlobals(entries []*parsedEntry) globals {
	g := globals{
		labels: make(map[string]string),
		fields: make(map[string]string),
	}

	if len(entries) == 0 {
		return g
	}

	// Hoist labels common to all entries.
	if entries[0].labels != nil {
		for k, v := range entries[0].labels {
			g.labels[k] = v
		}
	}
	for _, e := range entries[1:] {
		for k, v := range g.labels {
			ev, ok := e.labels[k]
			if !ok || ev != v {
				delete(g.labels, k)
			}
		}
	}

	// Hoist line-level fields constant across all entries.
	// A field is global-constant if every entry has it and all values are equal.
	candidates := make(map[string]string)
	for k, v := range entries[0].fields {
		candidates[k] = v
	}
	for _, e := range entries[1:] {
		for k, v := range candidates {
			ev, ok := e.fields[k]
			if !ok || ev != v {
				delete(candidates, k)
			}
		}
	}
	g.fields = candidates

	// Remove hoisted fields from entries.
	for _, e := range entries {
		for k := range g.fields {
			delete(e.fields, k)
		}
		// Recompute fingerprint after field removal.
		e.fingerprint = fieldKeySet(e.fields)
	}

	return g
}

// computeTimeRange finds min/max timestamps from parsed entries.
func computeTimeRange(entries []*parsedEntry) TimeRange {
	var tr TimeRange
	for _, e := range entries {
		if e.timestamp.IsZero() {
			continue
		}
		if tr.From.IsZero() || e.timestamp.Before(tr.From) {
			tr.From = e.timestamp
		}
		if tr.To.IsZero() || e.timestamp.After(tr.To) {
			tr.To = e.timestamp
		}
	}
	return tr
}

// detectCoverageSide determines where the covered range sits within the query span.
func detectCoverageSide(covered, querySpan TimeRange) coverageSide {
	covSpan := covered.Span().Seconds()
	tolerance := covSpan * 0.05
	if tolerance < 1 {
		tolerance = 1
	}

	toClose := abs(covered.To.Sub(querySpan.To).Seconds()) <= tolerance
	fromClose := abs(covered.From.Sub(querySpan.From).Seconds()) <= tolerance

	switch {
	case toClose && !fromClose:
		return coverageSideTail
	case fromClose && !toClose:
		return coverageSideHead
	case !fromClose && !toClose && covered.From.After(querySpan.From) && covered.To.Before(querySpan.To):
		return coverageSideMiddle
	default:
		return coverageSideUnknown
	}
}

func abs(f float64) float64 {
	if f < 0 {
		return -f
	}
	return f
}

// truncateDisplay truncates a string to maxDisplayChars for display, appending "…".
func truncateDisplay(s string) string {
	if len(s) <= maxDisplayChars {
		return s
	}
	return s[:maxDisplayChars] + "…"
}

// hashValue returns a short hash for use as a distribution key for long values.
func hashValue(s string) string {
	h := sha256.Sum256([]byte(s))
	return "h:" + hex.EncodeToString(h[:8])
}

// valueForCounting returns the value to use as distribution key.
// For long strings, returns a hash so counts stay accurate.
func valueForCounting(s string) string {
	if len(s) > maxDisplayChars {
		return hashValue(s)
	}
	return s
}

// formatTimeOnly formats a time as HH:MM:SS for compact range display.
func formatTimeOnly(t time.Time) string {
	return t.UTC().Format("15:04:05")
}

// formatTimeWithMs formats a time as HH:MM:SS.mmm for single-entry timestamps.
func formatTimeWithMs(t time.Time) string {
	return t.UTC().Format("15:04:05.000")
}
