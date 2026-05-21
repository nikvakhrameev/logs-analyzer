package logs

import (
	"fmt"
	"github.com/nikvakhrameev/logs-analyzer/internal/llmv2"
	"math"
	"sort"
	"strings"
	"time"
)

func render(ar *analysisResult, tier int, tokenBudget int) string {
	if tier == 0 {
		return renderTier0(ar, tokenBudget)
	}
	if tier == 5 {
		return renderTier5(ar, tokenBudget)
	}
	tc := tierConfigs[tier]
	return renderTiered(ar, tc, tokenBudget)
}

// --- Header ---

func renderHeader(b *strings.Builder, ar *analysisResult, tier int, tokenBudget int, estTokens int) {
	totalCount := ar.totalCount
	lokiCount := totalCount
	if ar.malformed != nil {
		lokiCount = totalCount + ar.malformed.count
	}

	if tier == 5 {
		fmt.Fprintf(b, "# Log compaction | tier=5 (OVER BUDGET) | %d/%d entries | est=%d budget=%d\n",
			totalCount, lokiCount, estTokens, tokenBudget)
	} else {
		fmt.Fprintf(b, "# Log compaction | tier=%d | %d/%d entries | est=%d budget=%d\n",
			tier, totalCount, lokiCount, estTokens, tokenBudget)
	}
}

// --- Globals ---

func renderGlobals(b *strings.Builder, ar *analysisResult) {
	b.WriteString("\nglobals:\n")

	// Labels first, sorted.
	for _, k := range sortedKeys(ar.globals.labels) {
		fmt.Fprintf(b, "  %s = %s\n", k, ar.globals.labels[k])
	}

	// Hoisted line-level fields, sorted.
	for _, k := range sortedKeys(ar.globals.fields) {
		fmt.Fprintf(b, "  %s = %s\n", k, ar.globals.fields[k])
	}

	// Time range.
	if !ar.timeRange.From.IsZero() {
		from := ar.timeRange.From.UTC().Format(time.RFC3339)
		to := ar.timeRange.To.UTC().Format(time.RFC3339)
		toShort := shortTime(ar.timeRange.From, ar.timeRange.To)
		fmt.Fprintf(b, "  time_range = %s .. %s\n", from, toShort)
		_ = to
	}

	// Query span.
	if !ar.querySpan.From.IsZero() {
		from := ar.querySpan.From.UTC().Format(time.RFC3339)
		toShort := shortTime(ar.querySpan.From, ar.querySpan.To)
		fmt.Fprintf(b, "  query_span = %s .. %s\n", from, toShort)
	}

	// Truncation info.
	if ar.wasTruncated {
		b.WriteString("  truncated = true\n")
		covSpan := ar.timeRange.Span()
		qSpan := ar.querySpan.Span()
		if qSpan > 0 {
			pct := float64(covSpan) / float64(qSpan) * 100
			fmt.Fprintf(b, "  coverage = %.1f%% of query span (%s of %s)\n",
				pct, formatDuration(covSpan), formatDuration(qSpan))
		}
		fmt.Fprintf(b, "  coverage_side = %s\n", ar.coverageSide.String())
	} else {
		b.WriteString("  truncated = false\n")
	}
}

func shortTime(from, to time.Time) string {
	fromUTC := from.UTC()
	toUTC := to.UTC()
	if fromUTC.Year() == toUTC.Year() && fromUTC.YearDay() == toUTC.YearDay() {
		return toUTC.Format("15:04:05")
	}
	return toUTC.Format(time.RFC3339)
}

func formatDuration(d time.Duration) string {
	totalSec := int(d.Seconds())
	if totalSec < 60 {
		return fmt.Sprintf("%ds", totalSec)
	}
	if totalSec < 3600 {
		m := totalSec / 60
		s := totalSec % 60
		if s == 0 {
			return fmt.Sprintf("%dm", m)
		}
		return fmt.Sprintf("%dm%ds", m, s)
	}
	h := totalSec / 3600
	m := (totalSec % 3600) / 60
	if m == 0 {
		return fmt.Sprintf("%dh", h)
	}
	return fmt.Sprintf("%dh%dm", h, m)
}

// --- Tier 0 ---

func renderTier0(ar *analysisResult, tokenBudget int) string {
	var b strings.Builder

	body := renderTier0Body(ar)
	est := llmv2.EstimateTokens(body)

	renderHeader(&b, ar, 0, tokenBudget, est)
	b.WriteString(body)

	return b.String()
}

func renderTier0Body(ar *analysisResult) string {
	var b strings.Builder

	renderGlobals(&b, ar)

	if ar.totalCount == 0 {
		b.WriteString("\nno entries matched\n")
		return b.String()
	}

	b.WriteString("\nentries:\n")

	type entryWithIdx struct {
		entry *parsedEntry
	}

	// Collect all entries across groups, sort by original index.
	var allEntries []*parsedEntry
	for _, g := range ar.groups {
		allEntries = append(allEntries, g.entries...)
	}
	sort.Slice(allEntries, func(i, j int) bool {
		return allEntries[i].timestamp.Before(allEntries[j].timestamp)
	})

	for i, e := range allEntries {
		ts := formatTimeWithMs(e.timestamp)
		fmt.Fprintf(&b, "  [%d] %s %s  %s %q\n", i+1, ts, e.level, e.component, e.msg)

		fields := sortedKeys(e.fields)
		for _, k := range fields {
			v := e.fields[k]
			fmt.Fprintf(&b, "      %s = %s\n", k, v)
		}
		b.WriteByte('\n')
	}

	if ar.malformed != nil {
		fmt.Fprintf(&b, "  [malformed] %d entries could not be parsed\n", ar.malformed.count)
		fmt.Fprintf(&b, "      sample: %s\n", ar.malformed.rawSample)
	}

	return b.String()
}

// --- Tier 5 (over-budget) ---

func renderTier5(ar *analysisResult, tokenBudget int) string {
	var b strings.Builder

	body := renderTier5Body(ar)
	est := llmv2.EstimateTokens(body)

	renderHeader(&b, ar, 5, tokenBudget, est)
	b.WriteString(body)
	b.WriteString("\nover_budget: true\n")

	return b.String()
}

func renderTier5Body(ar *analysisResult) string {
	var b strings.Builder

	renderGlobals(&b, ar)

	b.WriteString("\ngroups (sorted by count desc):\n")
	for _, g := range ar.groups {
		fmt.Fprintf(&b, "  [%s] %s %q — %d (%d%%) %s\n",
			g.id, g.key.component, g.key.msg,
			len(g.entries), pct(len(g.entries), ar.totalCount), g.key.level)
	}

	if ar.malformed != nil {
		fmt.Fprintf(&b, "  [G_malformed] malformed JSON — %d entries\n", ar.malformed.count)
	}

	return b.String()
}

// --- Tiers 1–4 ---

func renderTiered(ar *analysisResult, tc tierConfig, tokenBudget int) string {
	var b strings.Builder

	body := renderTieredBody(ar, tc, tokenBudget)
	est := llmv2.EstimateTokens(body)

	renderHeader(&b, ar, tc.tier, tokenBudget, est)
	b.WriteString(body)

	return b.String()
}

func renderTieredBody(ar *analysisResult, tc tierConfig, tokenBudget int) string {
	var b strings.Builder

	renderGlobals(&b, ar)

	if ar.totalCount == 0 {
		b.WriteString("\nno entries matched\n")
		return b.String()
	}

	// Histogram (Tiers 1-2 only).
	if tc.showHistogram && ar.histogram != nil {
		b.WriteByte('\n')
		b.WriteString(formatHistogram(ar.histogram))
		b.WriteByte('\n')
	}

	b.WriteString("\ngroups:\n")

	// For Tier 4, determine which groups get full detail vs one-liner.
	detailedSet := make(map[string]bool)
	if tc.tier == 4 {
		detailedSet = selectTopK(ar, tc, tokenBudget)
	}

	for _, g := range ar.groups {
		if tc.tier == 4 && !detailedSet[g.id] {
			fmt.Fprintf(&b, "  [%s] %s %q — %d (%d%%) %s\n",
				g.id, g.key.component, g.key.msg,
				len(g.entries), pct(len(g.entries), ar.totalCount), g.key.level)
			continue
		}
		renderGroup(&b, g, ar, tc)
	}

	if ar.malformed != nil {
		fmt.Fprintf(&b, "  [G_malformed] malformed JSON — %d (%d%%) entries, sample: %s\n",
			ar.malformed.count, pct(ar.malformed.count, ar.totalCount+ar.malformed.count), ar.malformed.rawSample)
	}

	return b.String()
}

func renderGroup(b *strings.Builder, g *group, ar *analysisResult, tc tierConfig) {
	count := len(g.entries)
	pctVal := pct(count, ar.totalCount)

	// Group header.
	header := fmt.Sprintf("  [%s] %s %q — %d (%d%%) %s",
		g.id, g.key.component, g.key.msg, count, pctVal, g.key.level)

	// Per-group time range.
	if count == 1 {
		header += fmt.Sprintf("  @ %s", formatTimeForEntry(g.entries[0].timestamp))
	} else if shouldShowTimeRange(g.timeRange, ar.timeRange, tc.timeRangePct) {
		header += fmt.Sprintf("  %s", formatGroupTimeRange(g.timeRange))
	}

	fmt.Fprintf(b, "%s\n", header)

	// All-identical group: no field details needed.
	fields := g.fields
	if tc.tier >= 3 && !tc.showSubGroups && len(g.subGroups) > 0 {
		fields = mergeSubGroupsToPartial(g)
	}

	if isAllIdentical(fields) && count > 1 {
		return
	}

	// Fields for the group level (hoisted from sub-groups, or all fields if no sub-groups).
	renderFields(b, fields, tc, "    ")

	// Sub-groups.
	if tc.showSubGroups && len(g.subGroups) > 0 {
		for _, sg := range g.subGroups {
			sgCount := len(sg.entries)
			sgHeader := fmt.Sprintf("    [%s] — %d entr%s",
				sg.id, sgCount, pluralIes(sgCount))

			if sgCount == 1 {
				sgHeader += fmt.Sprintf("  @ %s", formatTimeForEntry(sg.entries[0].timestamp))
			} else if shouldShowTimeRange(sg.timeRange, ar.timeRange, tc.timeRangePct) {
				sgHeader += fmt.Sprintf("  %s", formatGroupTimeRange(sg.timeRange))
			}

			fmt.Fprintf(b, "%s\n", sgHeader)
			renderFields(b, sg.fields, tc, "      ")
		}
	}
}

func renderFields(b *strings.Builder, fields map[string]*fieldStats, tc tierConfig, indent string) {
	if len(fields) == 0 {
		return
	}

	// Separate fields into categories.
	var constants []*fieldStats
	var partials []*fieldStats
	var enums []*fieldStats

	for _, path := range sortedKeys(fields) {
		fs := fields[path]
		if fs.presentIn < fs.total && fs.total > 0 {
			partials = append(partials, fs)
			continue
		}
		if fs.isConstant {
			constants = append(constants, fs)
			continue
		}
		enums = append(enums, fs)
	}

	// Sentinel collapse at Tier 3+.
	var sentinelCollapse map[string][]string
	if tc.collapseSentinels {
		sentinelCollapse = sentinelFieldsFromList(constants)
	}

	// Render constants.
	if len(constants) > 0 {
		renderConstants(b, constants, sentinelCollapse, indent)
	}

	// Render enum fields.
	for _, fs := range enums {
		renderEnumField(b, fs, tc, indent)
	}

	// Render partial fields.
	if len(partials) > 0 {
		for _, fs := range partials {
			renderPartialField(b, fs, tc, indent)
		}
	}
}

func renderConstants(b *strings.Builder, constants []*fieldStats, sentinelCollapse map[string][]string, indent string) {
	collapsed := make(map[string]bool)
	if sentinelCollapse != nil {
		for _, names := range sentinelCollapse {
			for _, n := range names {
				collapsed[n] = true
			}
		}
	}

	for _, fs := range constants {
		if collapsed[fs.path] {
			continue
		}
		fmt.Fprintf(b, "%s%s = %s\n", indent, fs.path, fs.constantVal)
	}

	// Render sentinel collapse lines.
	if sentinelCollapse != nil {
		for prefix, names := range sentinelCollapse {
			shortNames := make([]string, len(names))
			for i, n := range names {
				if prefix != "" && strings.HasPrefix(n, prefix+".") {
					shortNames[i] = n[len(prefix)+1:]
				} else {
					shortNames[i] = n
				}
			}
			if prefix != "" {
				fmt.Fprintf(b, "%s%s: [%d fields all empty/null/zero: %s]\n",
					indent, prefix, len(names), strings.Join(shortNames, ", "))
			} else {
				fmt.Fprintf(b, "%s[%d fields all empty/null/zero: %s]\n",
					indent, len(names), strings.Join(shortNames, ", "))
			}
		}
	}
}

func renderEnumField(b *strings.Builder, fs *fieldStats, tc tierConfig, indent string) {
	unique := len(fs.valueCounts)
	shapeTag := formatShapeTag(fs)

	switch fs.class {
	case classEnumLow:
		pairs := topValues(fs.valueCounts, 0)
		fmt.Fprintf(b, "%s%s: ", indent, fs.path)
		renderDistribution(b, pairs, fs, 0)
		b.WriteByte('\n')

	case classEnumMed:
		topN := tc.enumMedTop
		pairs := topValues(fs.valueCounts, topN)
		remaining := unique - len(pairs)
		fmt.Fprintf(b, "%s%s: ", indent, fs.path)
		renderDistribution(b, pairs, fs, remaining)
		b.WriteByte('\n')

	case classEnumHigh:
		samples := sampleValues(fs, tc.enumHighSamples)
		remaining := unique - len(samples)
		if tc.enumHighSamples == 0 {
			// Shape tag only (Tier 3+).
			if shapeTag != "" {
				fmt.Fprintf(b, "%s%s %s\n", indent, fs.path, shapeTag)
			} else {
				fmt.Fprintf(b, "%s%s (%d unique)\n", indent, fs.path, unique)
			}
		} else if len(samples) > 0 {
			if shapeTag != "" {
				fmt.Fprintf(b, "%s%s %s: ", indent, fs.path, shapeTag)
			} else {
				fmt.Fprintf(b, "%s%s: ", indent, fs.path)
			}
			for i, s := range samples {
				if i > 0 {
					b.WriteByte(' ')
				}
				fmt.Fprintf(b, "%q", s)
			}
			if remaining > 0 {
				fmt.Fprintf(b, " [+%d]", remaining)
			}
			b.WriteByte('\n')
		}
	}
}

func renderPartialField(b *strings.Builder, fs *fieldStats, tc tierConfig, indent string) {
	total := fs.total
	present := fs.presentIn
	unique := len(fs.valueCounts)
	shapeTag := formatShapeTag(fs)

	fmt.Fprintf(b, "%s%s (present in %d/%d): ", indent, fs.path, present, total)

	if fs.isConstant {
		fmt.Fprintf(b, "constant %s", fs.constantVal)
		b.WriteByte('\n')
		return
	}

	switch fs.class {
	case classEnumLow:
		pairs := topValues(fs.valueCounts, 0)
		renderDistribution(b, pairs, fs, 0)

	case classEnumMed:
		topN := tc.enumMedTop
		pairs := topValues(fs.valueCounts, topN)
		remaining := unique - len(pairs)
		renderDistribution(b, pairs, fs, remaining)

	case classEnumHigh:
		samples := sampleValues(fs, tc.enumHighSamples)
		if tc.enumHighSamples == 0 {
			if shapeTag != "" {
				fmt.Fprintf(b, "%d unique %s", unique, shapeTag)
			} else {
				fmt.Fprintf(b, "%d unique", unique)
			}
		} else {
			fmt.Fprintf(b, "%d unique", unique)
			if len(samples) > 0 {
				b.WriteString(", samples: ")
				for i, s := range samples {
					if i > 0 {
						b.WriteByte(' ')
					}
					fmt.Fprintf(b, "%q", s)
				}
			}
		}
	}

	b.WriteByte('\n')
}

func renderDistribution(b *strings.Builder, pairs []valuePair, fs *fieldStats, remaining int) {
	for i, p := range pairs {
		if i > 0 {
			b.WriteByte(' ')
		}
		dv := displayValue(fs, p.value)
		fmt.Fprintf(b, "%s(%d)", dv, p.count)
	}
	if remaining > 0 {
		fmt.Fprintf(b, " [+%d]", remaining)
	}
}

// --- Tier 4: select top-K groups ---

func selectTopK(ar *analysisResult, tc tierConfig, tokenBudget int) map[string]bool {
	selected := make(map[string]bool)
	if len(ar.groups) == 0 {
		return selected
	}

	baseCost := estimateBaseCost(ar, tc, tokenBudget)
	remaining := tokenBudget*llmv2.CharsPerToken - baseCost
	if remaining <= 0 {
		return selected
	}

	for _, g := range ar.groups {
		cost := estimateGroupCost(g, ar, tc)
		oneLineCost := estimateOneLineCost(g, ar.totalCount)
		marginal := cost - oneLineCost
		if marginal <= remaining {
			selected[g.id] = true
			remaining -= marginal
		}
	}

	return selected
}

func estimateBaseCost(ar *analysisResult, tc tierConfig, tokenBudget int) int {
	headerLine := fmt.Sprintf("# Log compaction | tier=%d | %d/%d entries | est=0000 budget=%d\n",
		tc.tier, ar.totalCount, ar.totalCount, tokenBudget)
	cost := len(headerLine)

	var b strings.Builder
	renderGlobals(&b, ar)
	cost += len(b.String())

	cost += len("\ngroups:\n")

	for _, g := range ar.groups {
		cost += estimateOneLineCost(g, ar.totalCount)
	}

	if ar.malformed != nil {
		cost += len(fmt.Sprintf("  [G_malformed] malformed JSON — %d entries\n", ar.malformed.count))
	}

	return cost
}

func estimateOneLineCost(g *group, totalCount int) int {
	line := fmt.Sprintf("  [%s] %s %q — %d (%d%%) %s\n",
		g.id, g.key.component, g.key.msg,
		len(g.entries), pct(len(g.entries), totalCount), g.key.level)
	return len(line)
}

func estimateGroupCost(g *group, ar *analysisResult, tc tierConfig) int {
	var b strings.Builder
	renderGroup(&b, g, ar, tc)
	return len(b.String())
}

// --- Helpers ---

func pct(count, total int) int {
	if total == 0 {
		return 0
	}
	return int(math.Round(float64(count) / float64(total) * 100))
}

func isAllIdentical(fields map[string]*fieldStats) bool {
	for _, fs := range fields {
		if !fs.isConstant {
			return false
		}
	}
	return true
}

func sentinelFieldsFromList(constants []*fieldStats) map[string][]string {
	sentinels := make(map[string][]string)
	for _, fs := range constants {
		if fs.isSentinel {
			prefix := ""
			if idx := strings.LastIndex(fs.path, "."); idx >= 0 {
				prefix = fs.path[:idx]
			}
			sentinels[prefix] = append(sentinels[prefix], fs.path)
		}
	}

	for prefix, names := range sentinels {
		if len(names) < sentinelThreshold {
			delete(sentinels, prefix)
		} else {
			sort.Strings(names)
		}
	}

	return sentinels
}

func pluralIes(n int) string {
	if n == 1 {
		return "y"
	}
	return "ies"
}
