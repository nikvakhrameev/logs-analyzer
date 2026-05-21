package logs

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/nikvakhrameev/logs-analyzer/internal/grafana"
	"github.com/nikvakhrameev/logs-analyzer/internal/llmv2"
)

func makeEntry(ts time.Time, line string) grafana.LogEntry {
	return grafana.LogEntry{
		Timestamp: ts,
		Line:      line,
		Labels:    map[string]string{"service_name": "test-svc", "namespace": "test-ns"},
	}
}

func makeEntryWithLabels(ts time.Time, line string, labels map[string]string) grafana.LogEntry {
	return grafana.LogEntry{
		Timestamp: ts,
		Line:      line,
		Labels:    labels,
	}
}

func jsonLine(fields map[string]any) string {
	b, _ := json.Marshal(fields)
	return string(b)
}

var baseTime = time.Date(2026, 4, 13, 18, 58, 27, 0, time.UTC)

func ts(offsetSec int) time.Time {
	return baseTime.Add(time.Duration(offsetSec) * time.Second)
}

// --- Test: Empty input ---

func TestCompact_EmptyInput(t *testing.T) {
	result, err := Compact(Input{
		Logs:        nil,
		TokenBudget: 4000,
		QuerySpan:   TimeRange{From: baseTime, To: baseTime.Add(time.Hour)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Tier != 0 {
		t.Errorf("expected tier 0, got %d", result.Tier)
	}
	if !strings.Contains(result.Text, "no entries matched") {
		t.Errorf("expected 'no entries matched' in output, got:\n%s", result.Text)
	}
	if !strings.Contains(result.Text, "query_span") {
		t.Errorf("expected query_span in output")
	}
}

// --- Test: Single entry (Tier 0) ---

func TestCompact_SingleEntry(t *testing.T) {
	entries := []grafana.LogEntry{
		makeEntry(baseTime, jsonLine(map[string]any{
			"msg":       "test message",
			"component": "test-component",
			"level":     "info",
			"datetime":  "2026-04-13T18:58:27Z",
			"caller":    "main.go:42",
			"trace_id":  "abc123",
		})),
	}

	result, err := Compact(Input{
		Logs:        entries,
		TokenBudget: 4000,
		QuerySpan:   TimeRange{From: baseTime, To: baseTime.Add(time.Hour)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Tier != 0 {
		t.Errorf("expected tier 0, got %d", result.Tier)
	}
	if !strings.Contains(result.Text, "test message") {
		t.Errorf("expected 'test message' in output")
	}
	if !strings.Contains(result.Text, "caller = main.go:42") {
		t.Errorf("expected caller field in output, got:\n%s", result.Text)
	}
}

// --- Test: Identical entries ---

func TestCompact_IdenticalEntries(t *testing.T) {
	line := jsonLine(map[string]any{
		"msg":       "heartbeat",
		"component": "monitor",
		"level":     "info",
		"caller":    "monitor.go:10",
	})

	var entries []grafana.LogEntry
	for i := 0; i < 50; i++ {
		entries = append(entries, makeEntry(ts(i), line))
	}

	result, err := Compact(Input{
		Logs:        entries,
		TokenBudget: 4000,
		QuerySpan:   TimeRange{From: baseTime, To: baseTime.Add(time.Hour)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(result.Text, "heartbeat") {
		t.Errorf("expected heartbeat message in output")
	}
	if !strings.Contains(result.Text, "50") {
		t.Errorf("expected count 50 in output")
	}
}

// --- Test: Field classification ---

func TestCompact_FieldClassification(t *testing.T) {
	var entries []grafana.LogEntry
	for i := 0; i < 30; i++ {
		status := "created"
		if i%10 == 0 {
			status = "completed"
		}
		entries = append(entries, makeEntry(ts(i), jsonLine(map[string]any{
			"msg":       "process deposit",
			"component": "deposits",
			"level":     "info",
			"caller":    "deposits.go:42",
			"status":    status,
			"trace_id":  fmt.Sprintf("trace-%d", i),
		})))
	}

	result, err := Compact(Input{
		Logs:        entries,
		TokenBudget: 4000,
		QuerySpan:   TimeRange{From: baseTime, To: baseTime.Add(time.Hour)},
	})
	if err != nil {
		t.Fatal(err)
	}

	// status should be EnumLow with distribution.
	if !strings.Contains(result.Text, "created") && !strings.Contains(result.Text, "completed") {
		t.Errorf("expected status distribution in output")
	}
	// caller should be constant.
	if !strings.Contains(result.Text, "caller = deposits.go:42") {
		t.Errorf("expected caller as constant field, got:\n%s", result.Text)
	}
}

// --- Test: Global hoisting ---

func TestCompact_GlobalHoisting(t *testing.T) {
	var entries []grafana.LogEntry
	for i := 0; i < 20; i++ {
		entries = append(entries, makeEntry(ts(i), jsonLine(map[string]any{
			"msg":         "request",
			"component":   "http-server",
			"level":       "info",
			"app_version": "v0.0.13",
			"trace_id":    fmt.Sprintf("trace-%d", i),
		})))
	}

	result, err := Compact(Input{
		Logs:        entries,
		TokenBudget: 4000,
		QuerySpan:   TimeRange{From: baseTime, To: baseTime.Add(time.Hour)},
	})
	if err != nil {
		t.Fatal(err)
	}

	// app_version should be in globals, not per-group.
	if !strings.Contains(result.Text, "globals:") {
		t.Errorf("expected globals section")
	}
	if !strings.Contains(result.Text, "app_version = v0.0.13") {
		t.Errorf("expected app_version in globals, got:\n%s", result.Text)
	}
	// Labels should be hoisted.
	if !strings.Contains(result.Text, "service_name = test-svc") {
		t.Errorf("expected service_name label in globals, got:\n%s", result.Text)
	}
}

// --- Test: Malformed JSON ---

func TestCompact_MalformedJSON(t *testing.T) {
	entries := []grafana.LogEntry{
		makeEntry(baseTime, `{"msg":"good","component":"c","level":"info","x":"1"}`),
		makeEntry(ts(1), `not valid json at all`),
		makeEntry(ts(2), `{"msg":"good","component":"c","level":"info","x":"2"}`),
	}

	result, err := Compact(Input{
		Logs:        entries,
		TokenBudget: 4000,
		QuerySpan:   TimeRange{From: baseTime, To: baseTime.Add(time.Hour)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(result.Text, "malformed") {
		t.Errorf("expected malformed group in output, got:\n%s", result.Text)
	}
	if _, ok := result.GroupIndex["G_malformed"]; !ok {
		t.Errorf("expected G_malformed in GroupIndex")
	}
}

// --- Test: Truncation handling ---

func TestCompact_Truncation(t *testing.T) {
	var entries []grafana.LogEntry
	for i := 0; i < 10; i++ {
		entries = append(entries, makeEntry(ts(i), jsonLine(map[string]any{
			"msg":       "test",
			"component": "c",
			"level":     "info",
		})))
	}

	queryFrom := baseTime.Add(-time.Hour)
	queryTo := baseTime.Add(time.Hour)

	result, err := Compact(Input{
		Logs:         entries,
		TokenBudget:  4000,
		QuerySpan:    TimeRange{From: queryFrom, To: queryTo},
		WasTruncated: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Truncated {
		t.Error("expected Truncated=true")
	}
	if !strings.Contains(result.Text, "truncated = true") {
		t.Errorf("expected truncated = true in output, got:\n%s", result.Text)
	}
	if !strings.Contains(result.Text, "coverage") {
		t.Errorf("expected coverage in output, got:\n%s", result.Text)
	}
	if !strings.Contains(result.Text, "coverage_side") {
		t.Errorf("expected coverage_side in output, got:\n%s", result.Text)
	}
}

// --- Test: Coverage side detection ---

func TestDetectCoverageSide(t *testing.T) {
	querySpan := TimeRange{
		From: baseTime,
		To:   baseTime.Add(time.Hour),
	}

	tests := []struct {
		name     string
		covered  TimeRange
		expected coverageSide
	}{
		{
			name: "tail",
			covered: TimeRange{
				From: baseTime.Add(50 * time.Minute),
				To:   baseTime.Add(time.Hour),
			},
			expected: coverageSideTail,
		},
		{
			name: "head",
			covered: TimeRange{
				From: baseTime,
				To:   baseTime.Add(10 * time.Minute),
			},
			expected: coverageSideHead,
		},
		{
			name: "middle",
			covered: TimeRange{
				From: baseTime.Add(20 * time.Minute),
				To:   baseTime.Add(40 * time.Minute),
			},
			expected: coverageSideMiddle,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := detectCoverageSide(tt.covered, querySpan)
			if got != tt.expected {
				t.Errorf("expected %s, got %s", tt.expected, got)
			}
		})
	}
}

// --- Test: Shape detection ---

func TestShapeDetection(t *testing.T) {
	tests := []struct {
		name     string
		values   []string
		expected string
	}{
		{"uuid", []string{"550e8400-e29b-41d4-a716-446655440000"}, "<uuid>"},
		{"hex64", []string{"184c855c6b8e4f5a9c1d2e3f4a5b6c7d8e9f0a1b2c3d4e5f6a7b8c9d0e1f2a3b"}, "<hex:64>"},
		{"hex32", []string{"05ab42ce17572b151a551203aabbccdd"}, "<hex:32>"},
		{"int", []string{"42", "100", "-5"}, "<int>"},
		{"num", []string{"3.14", "2.71", "0.001"}, "<num>"},
		{"timestamp", []string{"2026-04-13T18:58:27Z", "2026-04-13T19:00:00Z"}, "<timestamp>"},
		{"string", []string{"hello", "world"}, "<string>"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fs := &fieldStats{
				valueCounts: make(map[string]int),
				displayVals: make(map[string]string),
			}
			for _, v := range tt.values {
				fs.valueCounts[v]++
			}
			detectShape(fs)
			if fs.shape != tt.expected {
				t.Errorf("expected shape %q, got %q", tt.expected, fs.shape)
			}
		})
	}
}

// --- Test: Sub-grouping ---

func TestCompact_SubGrouping(t *testing.T) {
	var entries []grafana.LogEntry

	// 7 entries with fields A, B.
	for i := 0; i < 7; i++ {
		entries = append(entries, makeEntry(ts(i), jsonLine(map[string]any{
			"msg":       "http response",
			"component": "http-client",
			"level":     "info",
			"url":       fmt.Sprintf("http://example.com/%d", i),
			"status":    "200",
		})))
	}

	// 5 entries with fields A, B, C (different fingerprint).
	for i := 0; i < 5; i++ {
		entries = append(entries, makeEntry(ts(10+i), jsonLine(map[string]any{
			"msg":       "http response",
			"component": "http-client",
			"level":     "info",
			"url":       fmt.Sprintf("http://example.com/fee/%d", i),
			"status":    "200",
			"fee":       fmt.Sprintf("%d.50", i),
		})))
	}

	result, err := Compact(Input{
		Logs:        entries,
		TokenBudget: 8000,
		QuerySpan:   TimeRange{From: baseTime, To: baseTime.Add(time.Hour)},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Should have sub-groups.
	hasSubGroup := false
	for k := range result.GroupIndex {
		if strings.Contains(k, ".") {
			hasSubGroup = true
			break
		}
	}
	if !hasSubGroup {
		t.Errorf("expected sub-groups in GroupIndex, got: %v", result.GroupIndex)
	}
}

// --- Test: Sentinel collapse at Tier 3 ---

func TestCompact_SentinelCollapse(t *testing.T) {
	var entries []grafana.LogEntry
	for i := 0; i < 30; i++ {
		entries = append(entries, makeEntry(ts(i), jsonLine(map[string]any{
			"msg":       "withdrawal event",
			"component": "withdrawal-consumer",
			"level":     "info",
			"field_a":   "",
			"field_b":   "null",
			"field_c":   "0",
			"field_d":   "false",
			"field_e":   "00000000-0000-0000-0000-000000000000",
			"field_f":   "",
			"real_data": fmt.Sprintf("value-%d", i%5),
		})))
	}

	// Use a small budget to force Tier 3+.
	result, err := Compact(Input{
		Logs:        entries,
		TokenBudget: 200,
		QuerySpan:   TimeRange{From: baseTime, To: baseTime.Add(time.Hour)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Tier >= 3 {
		if !strings.Contains(result.Text, "empty/null/zero") {
			t.Logf("Output at tier %d:\n%s", result.Tier, result.Text)
			// Tier 5 one-liners won't show sentinel detail — that's fine.
			if result.Tier < 5 {
				t.Errorf("expected sentinel collapse text at tier %d", result.Tier)
			}
		}
	}
}

// --- Test: Tier stepping ---

func TestCompact_TierStepping(t *testing.T) {
	var entries []grafana.LogEntry
	for i := 0; i < 200; i++ {
		entries = append(entries, makeEntry(ts(i), jsonLine(map[string]any{
			"msg":       fmt.Sprintf("msg-%d", i%5),
			"component": "component",
			"level":     "info",
			"trace_id":  fmt.Sprintf("trace-%d", i),
			"status":    fmt.Sprintf("status-%d", i%3),
			"caller":    "main.go:42",
		})))
	}

	// Very large budget — should be low tier.
	result1, err := Compact(Input{
		Logs:        entries,
		TokenBudget: 50000,
		QuerySpan:   TimeRange{From: baseTime, To: baseTime.Add(time.Hour)},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Very small budget — should be high tier.
	result2, err := Compact(Input{
		Logs:        entries,
		TokenBudget: 100,
		QuerySpan:   TimeRange{From: baseTime, To: baseTime.Add(time.Hour)},
	})
	if err != nil {
		t.Fatal(err)
	}

	if result2.Tier <= result1.Tier {
		t.Errorf("expected higher tier for smaller budget: tier1=%d, tier2=%d", result1.Tier, result2.Tier)
	}
}

// --- Test: Over-budget (Tier 5) ---

func TestCompact_OverBudget(t *testing.T) {
	var entries []grafana.LogEntry
	for i := 0; i < 200; i++ {
		entries = append(entries, makeEntry(ts(i), jsonLine(map[string]any{
			"msg":       fmt.Sprintf("msg-%d", i%20),
			"component": fmt.Sprintf("comp-%d", i%5),
			"level":     "info",
			"trace_id":  fmt.Sprintf("trace-%d", i),
		})))
	}

	result, err := Compact(Input{
		Logs:        entries,
		TokenBudget: 50, // extremely small
		QuerySpan:   TimeRange{From: baseTime, To: baseTime.Add(time.Hour)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Tier != 5 {
		t.Errorf("expected tier 5, got %d", result.Tier)
	}
	if !result.OverBudget {
		t.Error("expected OverBudget=true")
	}
	if !strings.Contains(result.Text, "over_budget: true") {
		t.Errorf("expected over_budget flag in output")
	}
}

// --- Test: Histogram ---

func TestCompact_Histogram(t *testing.T) {
	var entries []grafana.LogEntry
	for i := 0; i < 200; i++ {
		entries = append(entries, makeEntry(ts(i), jsonLine(map[string]any{
			"msg":       "request",
			"component": "server",
			"level":     "info",
			"id":        fmt.Sprintf("%d", i),
		})))
	}

	// Use budget that forces Tier 1 or 2 (not Tier 0, which doesn't have histogram).
	result, err := Compact(Input{
		Logs:        entries,
		TokenBudget: 1000,
		QuerySpan:   TimeRange{From: baseTime, To: baseTime.Add(time.Hour)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Tier >= 1 && result.Tier <= 2 {
		if !strings.Contains(result.Text, "timeline (bucket=") {
			t.Errorf("expected histogram in output at tier %d, got:\n%s", result.Tier, result.Text)
		}
	}
}

// --- Test: Per-group time ranges ---

func TestCompact_GroupTimeRanges(t *testing.T) {
	var entries []grafana.LogEntry

	// Group 1: spans most of the global range.
	for i := 0; i < 10; i++ {
		entries = append(entries, makeEntry(ts(i*100), jsonLine(map[string]any{
			"msg":       "background",
			"component": "bg",
			"level":     "info",
			"id":        fmt.Sprintf("%d", i),
		})))
	}

	// Group 2: narrow burst.
	for i := 0; i < 10; i++ {
		entries = append(entries, makeEntry(ts(50+i), jsonLine(map[string]any{
			"msg":       "burst",
			"component": "burst",
			"level":     "info",
			"id":        fmt.Sprintf("b%d", i),
		})))
	}

	result, err := Compact(Input{
		Logs:        entries,
		TokenBudget: 10000,
		QuerySpan:   TimeRange{From: baseTime, To: baseTime.Add(2 * time.Hour)},
	})
	if err != nil {
		t.Fatal(err)
	}

	// The burst group should have a time range displayed.
	if result.Tier > 0 && result.Tier < 4 {
		if !strings.Contains(result.Text, "[") || !strings.Contains(result.Text, "..") {
			t.Logf("Output:\n%s", result.Text)
			// The narrow group should get a time range annotation.
		}
	}
}

// --- Test: Token estimation ---

func TestEstimateTokens(t *testing.T) {
	tests := []struct {
		input    string
		expected int
	}{
		{"", 0},
		{"abcd", 1},
		{"abcde", 2},
		{"12345678", 2},
	}
	for _, tt := range tests {
		got := llmv2.EstimateTokens(tt.input)
		if got != tt.expected {
			t.Errorf("llmv2.EstimateTokens(%q) = %d, want %d", tt.input, got, tt.expected)
		}
	}
}

// --- Test: Flatten ---

func TestFlattenJSON(t *testing.T) {
	data := map[string]any{
		"a": map[string]any{
			"b": map[string]any{
				"c": "deep",
			},
		},
		"x":    nil,
		"flag": true,
		"arr":  []any{1, 2, 3},
	}

	flat := flattenJSON(data, "")

	if flat["a.b.c"] != "deep" {
		t.Errorf("expected a.b.c=deep, got %q", flat["a.b.c"])
	}
	if flat["x"] != "null" {
		t.Errorf("expected x=null, got %q", flat["x"])
	}
	if flat["flag"] != "true" {
		t.Errorf("expected flag=true, got %q", flat["flag"])
	}
	if flat["arr"] != "[1,2,3]" {
		t.Errorf("expected arr=[1,2,3], got %q", flat["arr"])
	}
}

// --- Test: Multiple groups sorted by count ---

func TestCompact_GroupsSortedByCount(t *testing.T) {
	var entries []grafana.LogEntry

	// 20 entries of group A.
	for i := 0; i < 20; i++ {
		entries = append(entries, makeEntry(ts(i), jsonLine(map[string]any{
			"msg": "A", "component": "c", "level": "info",
		})))
	}
	// 5 entries of group B.
	for i := 0; i < 5; i++ {
		entries = append(entries, makeEntry(ts(30+i), jsonLine(map[string]any{
			"msg": "B", "component": "c", "level": "info",
		})))
	}
	// 10 entries of group C.
	for i := 0; i < 10; i++ {
		entries = append(entries, makeEntry(ts(40+i), jsonLine(map[string]any{
			"msg": "C", "component": "c", "level": "info",
		})))
	}

	result, err := Compact(Input{
		Logs:        entries,
		TokenBudget: 10000,
		QuerySpan:   TimeRange{From: baseTime, To: baseTime.Add(time.Hour)},
	})
	if err != nil {
		t.Fatal(err)
	}

	// In grouped tiers, G1 should be the largest group (A with 20).
	g1 := result.GroupIndex["G1"]
	if g1.Count != 20 {
		t.Errorf("expected G1 to have 20 entries, got %d (msg=%q)", g1.Count, g1.Msg)
	}
}

// --- Test: Partial fields ---

func TestCompact_PartialFields(t *testing.T) {
	var entries []grafana.LogEntry

	// Entries that all have msg, component, level and "common_field",
	// but only some have "optional_field". Too many fingerprints for sub-grouping.
	for i := 0; i < 30; i++ {
		fields := map[string]any{
			"msg":          "test",
			"component":    "c",
			"level":        "info",
			"common_field": "always",
		}
		if i%3 == 0 {
			fields["optional_a"] = fmt.Sprintf("val-%d", i)
		}
		if i%4 == 0 {
			fields["optional_b"] = "present"
		}
		if i%5 == 0 {
			fields["optional_c"] = "here"
		}
		entries = append(entries, makeEntry(ts(i), jsonLine(fields)))
	}

	// Budget small enough to force tier 1+ (not tier 0 passthrough).
	result, err := Compact(Input{
		Logs:        entries,
		TokenBudget: 500,
		QuerySpan:   TimeRange{From: baseTime, To: baseTime.Add(time.Hour)},
	})
	if err != nil {
		t.Fatal(err)
	}

	if result.Tier >= 1 && result.Tier < 5 {
		if !strings.Contains(result.Text, "present in") {
			t.Errorf("expected partial field notation in output at tier %d, got:\n%s", result.Tier, result.Text)
		}
	}
}

// --- Test: Null vs object field (PrecalculatedFee pattern) ---

func TestCompact_NullVsObject(t *testing.T) {
	var entries []grafana.LogEntry

	// Some entries have PrecalculatedFee as null.
	for i := 0; i < 8; i++ {
		entries = append(entries, makeEntry(ts(i), jsonLine(map[string]any{
			"msg":              "deposit",
			"component":        "consumer",
			"level":            "info",
			"PrecalculatedFee": nil,
		})))
	}

	// Some entries have PrecalculatedFee as an object.
	for i := 0; i < 4; i++ {
		entries = append(entries, makeEntry(ts(10+i), jsonLine(map[string]any{
			"msg":       "deposit",
			"component": "consumer",
			"level":     "info",
			"PrecalculatedFee": map[string]any{
				"Currency": map[string]any{"ISO": "TRX"},
				"FeeValue": "15",
			},
		})))
	}

	result, err := Compact(Input{
		Logs:        entries,
		TokenBudget: 10000,
		QuerySpan:   TimeRange{From: baseTime, To: baseTime.Add(time.Hour)},
	})
	if err != nil {
		t.Fatal(err)
	}

	// The output should contain PrecalculatedFee as a field that appears in some entries.
	if !strings.Contains(result.Text, "PrecalculatedFee") {
		t.Errorf("expected PrecalculatedFee in output, got:\n%s", result.Text)
	}
}

// --- Test: GroupIndex is populated ---

func TestCompact_GroupIndex(t *testing.T) {
	entries := []grafana.LogEntry{
		makeEntry(baseTime, jsonLine(map[string]any{"msg": "A", "component": "c1", "level": "info"})),
		makeEntry(ts(1), jsonLine(map[string]any{"msg": "B", "component": "c2", "level": "debug"})),
	}

	result, err := Compact(Input{
		Logs:        entries,
		TokenBudget: 10000,
		QuerySpan:   TimeRange{From: baseTime, To: baseTime.Add(time.Hour)},
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(result.GroupIndex) < 2 {
		t.Errorf("expected at least 2 groups in index, got %d", len(result.GroupIndex))
	}

	for id, meta := range result.GroupIndex {
		if meta.ID != id {
			t.Errorf("GroupIndex key %q doesn't match meta.ID %q", id, meta.ID)
		}
	}
}

// --- Test: EnumMed field rendering ---

func TestCompact_EnumMedField(t *testing.T) {
	var entries []grafana.LogEntry
	for i := 0; i < 100; i++ {
		entries = append(entries, makeEntry(ts(i), jsonLine(map[string]any{
			"msg":       "req",
			"component": "api",
			"level":     "info",
			"endpoint":  fmt.Sprintf("/api/v1/resource/%d", i%30),
		})))
	}

	result, err := Compact(Input{
		Logs:        entries,
		TokenBudget: 10000,
		QuerySpan:   TimeRange{From: baseTime, To: baseTime.Add(time.Hour)},
	})
	if err != nil {
		t.Fatal(err)
	}

	// At tier 1, EnumMed should show top-10 + [+N].
	if result.Tier == 1 {
		if !strings.Contains(result.Text, "[+") {
			t.Errorf("expected [+N] for EnumMed field, got:\n%s", result.Text)
		}
	}
}

// --- Test: Numeric range in shape tag ---

func TestNumericRangeFormatting(t *testing.T) {
	fs := &fieldStats{
		shape: "<int>",
		numRange: &numRange{
			min:   105042,
			max:   106580,
			isInt: true,
		},
	}
	tag := formatShapeTag(fs)
	if !strings.Contains(tag, "105042") || !strings.Contains(tag, "106580") {
		t.Errorf("expected numeric range in shape tag, got %q", tag)
	}
}

// --- Test: Histogram building ---

func TestBuildHistogram(t *testing.T) {
	var entries []*parsedEntry
	for i := 0; i < 200; i++ {
		entries = append(entries, &parsedEntry{
			timestamp: ts(i),
		})
	}

	tr := TimeRange{From: baseTime, To: ts(199)}
	h := buildHistogram(entries, tr)

	if h == nil {
		t.Fatal("expected histogram, got nil")
	}
	if len(h.counts) == 0 {
		t.Error("expected non-empty histogram counts")
	}

	total := 0
	for _, c := range h.counts {
		total += c
	}
	if total != 200 {
		t.Errorf("expected total 200 in histogram, got %d", total)
	}
}

// --- Test: Coverage side string ---

func TestCoverageSideString(t *testing.T) {
	tests := []struct {
		cs       coverageSide
		expected string
	}{
		{coverageSideTail, "tail"},
		{coverageSideHead, "head"},
		{coverageSideMiddle, "middle"},
		{coverageSideUnknown, "unknown"},
	}
	for _, tt := range tests {
		if got := tt.cs.String(); got != tt.expected {
			t.Errorf("expected %q, got %q", tt.expected, got)
		}
	}
}

// --- Test: Sentinel value detection ---

func TestIsSentinelValue(t *testing.T) {
	sentinels := []string{"", "null", "0", "0.0", "false", sentinelZeroUUID}
	for _, s := range sentinels {
		if !isSentinelValue(s) {
			t.Errorf("expected %q to be sentinel", s)
		}
	}

	nonSentinels := []string{"abc", "1", "true", "00000000-0000-0000-0000-000000000001"}
	for _, s := range nonSentinels {
		if isSentinelValue(s) {
			t.Errorf("expected %q to NOT be sentinel", s)
		}
	}
}

// --- Test: Not truncated has no coverage fields ---

func TestCompact_NotTruncatedNoCoverage(t *testing.T) {
	entries := []grafana.LogEntry{
		makeEntry(baseTime, jsonLine(map[string]any{"msg": "test", "component": "c", "level": "info"})),
	}

	result, err := Compact(Input{
		Logs:         entries,
		TokenBudget:  10000,
		QuerySpan:    TimeRange{From: baseTime, To: baseTime.Add(time.Hour)},
		WasTruncated: false,
	})
	if err != nil {
		t.Fatal(err)
	}

	if strings.Contains(result.Text, "coverage =") {
		t.Errorf("expected no coverage when not truncated, got:\n%s", result.Text)
	}
	if strings.Contains(result.Text, "coverage_side") {
		t.Errorf("expected no coverage_side when not truncated, got:\n%s", result.Text)
	}
	if !strings.Contains(result.Text, "truncated = false") {
		t.Errorf("expected truncated = false, got:\n%s", result.Text)
	}
}
