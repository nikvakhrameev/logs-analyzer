package logs

import (
	"fmt"
	"github.com/nikvakhrameev/logs-analyzer/internal/llmv2"
)

// Compact is the main entry point for the compaction engine.
// It transforms raw log entries into a token-budgeted compacted summary.
func Compact(input Input) (*Result, error) {
	if input.TokenBudget <= 0 {
		return nil, fmt.Errorf("token budget must be positive")
	}

	// 1. Parse entries, separate malformed, hoist globals.
	parsed, malformed, globals := parseAll(input.Logs)

	totalCount := len(parsed)
	if malformed != nil {
		totalCount += malformed.count
	}

	// Empty input — emit globals + "no entries matched".
	if len(parsed) == 0 && malformed == nil {
		ar := &analysisResult{
			globals:      globals,
			totalCount:   0,
			querySpan:    input.QuerySpan,
			wasTruncated: input.WasTruncated,
		}
		text := render(ar, 0, input.TokenBudget)
		return &Result{
			Text:            text,
			Tier:            0,
			GroupIndex:      map[string]GroupMeta{},
			OverBudget:      false,
			Truncated:       input.WasTruncated,
			EstimatedTokens: llmv2.EstimateTokens(text),
		}, nil
	}

	// 2. Compute time range from entries.
	entryTimeRange := computeTimeRange(parsed)

	// 3. Detect coverage side (if truncated).
	var covSide coverageSide
	if input.WasTruncated {
		covSide = detectCoverageSide(entryTimeRange, input.QuerySpan)
	}

	// 4. Group entries by (component, msg, level).
	groups := groupEntries(parsed)

	// 5. Sub-group and classify fields.
	subGroupAndClassify(groups)

	// 6. Build histogram.
	hist := buildHistogram(parsed, entryTimeRange)

	// 7. Assemble analysis result.
	ar := &analysisResult{
		globals:      globals,
		groups:       groups,
		malformed:    malformed,
		histogram:    hist,
		coverageSide: covSide,
		totalCount:   len(parsed),
		timeRange:    entryTimeRange,
		querySpan:    input.QuerySpan,
		wasTruncated: input.WasTruncated,
	}

	// 8. Try Tier 0 first (pass-through).
	tier0Text := render(ar, 0, input.TokenBudget)
	if llmv2.EstimateTokens(tier0Text) <= input.TokenBudget {
		return buildResult(ar, tier0Text, 0, input), nil
	}

	// 9. Try Tiers 1–4.
	for tier := 1; tier <= 4; tier++ {
		text := render(ar, tier, input.TokenBudget)
		if llmv2.EstimateTokens(text) <= input.TokenBudget {
			return buildResult(ar, text, tier, input), nil
		}
	}

	// 10. Tier 5 — over budget.
	text := render(ar, 5, input.TokenBudget)
	result := buildResult(ar, text, 5, input)
	result.OverBudget = true
	return result, nil
}

func buildResult(ar *analysisResult, text string, tier int, input Input) *Result {
	return &Result{
		Text:            text,
		Tier:            tier,
		GroupIndex:      buildGroupIndex(ar),
		OverBudget:      false,
		Truncated:       input.WasTruncated,
		EstimatedTokens: llmv2.EstimateTokens(text),
	}
}

func buildGroupIndex(ar *analysisResult) map[string]GroupMeta {
	idx := make(map[string]GroupMeta)

	for _, g := range ar.groups {
		idx[g.id] = GroupMeta{
			ID:        g.id,
			Component: g.key.component,
			Msg:       g.key.msg,
			Count:     len(g.entries),
			Level:     g.key.level,
			TimeRange: g.timeRange,
		}

		for _, sg := range g.subGroups {
			idx[sg.id] = GroupMeta{
				ID:        sg.id,
				Parent:    g.id,
				Component: sg.key.component,
				Msg:       sg.key.msg,
				Count:     len(sg.entries),
				Level:     sg.key.level,
				TimeRange: sg.timeRange,
			}
		}
	}

	if ar.malformed != nil {
		idx["G_malformed"] = GroupMeta{
			ID:    "G_malformed",
			Msg:   "malformed JSON",
			Count: ar.malformed.count,
		}
	}

	return idx
}
