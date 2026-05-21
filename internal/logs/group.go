package logs

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// groupEntries groups parsed entries by (component, msg, level) sorted by count descending.
func groupEntries(entries []*parsedEntry) []*group {
	byKey := make(map[groupKey][]*parsedEntry)
	for _, e := range entries {
		k := groupKey{component: e.component, msg: e.msg, level: e.level}
		byKey[k] = append(byKey[k], e)
	}

	groups := make([]*group, 0, len(byKey))
	for k, ents := range byKey {
		g := &group{
			key:     k,
			entries: ents,
		}
		g.timeRange = computeTimeRange(ents)
		groups = append(groups, g)
	}

	sort.Slice(groups, func(i, j int) bool {
		if len(groups[i].entries) != len(groups[j].entries) {
			return len(groups[i].entries) > len(groups[j].entries)
		}
		if groups[i].key.msg != groups[j].key.msg {
			return groups[i].key.msg < groups[j].key.msg
		}
		return groups[i].key.component < groups[j].key.component
	})

	for i, g := range groups {
		g.id = fmt.Sprintf("G%d", i+1)
	}

	return groups
}

// subGroupAndClassify runs sub-group detection and field classification on each group.
func subGroupAndClassify(groups []*group) {
	for _, g := range groups {
		trySubGroup(g)
		if len(g.subGroups) > 0 {
			for _, sg := range g.subGroups {
				sg.fields = classifyFields(sg.entries)
			}
			hoistSubGroupFields(g)
		} else {
			g.fields = classifyFields(g.entries)
		}
	}
}

// trySubGroup attempts to split a group into sub-groups per §5.4.
func trySubGroup(g *group) {
	if len(g.entries) < 2 {
		return
	}

	buckets := make(map[string][]*parsedEntry)
	for _, e := range g.entries {
		buckets[e.fingerprint] = append(buckets[e.fingerprint], e)
	}

	c := len(buckets)
	if c < 2 || c > 5 {
		return
	}

	minSize := len(g.entries) * 5 / 100
	if minSize < 3 {
		minSize = 3
	}
	for _, ents := range buckets {
		if len(ents) < minSize {
			return
		}
	}

	type fpBucket struct {
		fp      string
		entries []*parsedEntry
	}
	sorted := make([]fpBucket, 0, len(buckets))
	for fp, ents := range buckets {
		sorted = append(sorted, fpBucket{fp, ents})
	}
	sort.Slice(sorted, func(i, j int) bool {
		return len(sorted[i].entries) > len(sorted[j].entries)
	})

	g.subGroups = make([]*group, len(sorted))
	for i, fb := range sorted {
		letter := string(rune('a' + i))
		sg := &group{
			id:      g.id + "." + letter,
			key:     g.key,
			entries: fb.entries,
		}
		sg.timeRange = computeTimeRange(fb.entries)
		g.subGroups[i] = sg
	}
}

// hoistSubGroupFields finds fields constant across ALL sub-groups and hoists them to parent.
func hoistSubGroupFields(g *group) {
	if len(g.subGroups) == 0 {
		return
	}

	candidates := make(map[string]string)
	first := g.subGroups[0]
	for path, fs := range first.fields {
		if fs.isConstant {
			candidates[path] = fs.constantVal
		}
	}

	for _, sg := range g.subGroups[1:] {
		for path, val := range candidates {
			sgFs, ok := sg.fields[path]
			if !ok || !sgFs.isConstant || sgFs.constantVal != val {
				delete(candidates, path)
			}
		}
	}

	if len(candidates) == 0 {
		g.fields = make(map[string]*fieldStats)
		return
	}

	g.fields = make(map[string]*fieldStats, len(candidates))
	for path, val := range candidates {
		g.fields[path] = &fieldStats{
			path:        path,
			class:       classConstant,
			isConstant:  true,
			constantVal: val,
			isSentinel:  isSentinelValue(val),
		}
		for _, sg := range g.subGroups {
			delete(sg.fields, path)
		}
	}
}

// classifyFields builds field stats for a set of entries.
func classifyFields(entries []*parsedEntry) map[string]*fieldStats {
	allFields := collectFieldNames(entries)
	total := len(entries)
	result := make(map[string]*fieldStats, len(allFields))

	for _, fname := range allFields {
		fs := &fieldStats{
			path:        fname,
			total:       total,
			valueCounts: make(map[string]int),
			displayVals: make(map[string]string),
		}

		var orderedUnique []string
		seen := make(map[string]bool)

		presentCount := 0
		for _, e := range entries {
			val, ok := e.fields[fname]
			if !ok {
				continue
			}
			presentCount++
			countKey := valueForCounting(val)
			fs.valueCounts[countKey]++
			if len(val) > maxDisplayChars {
				fs.displayVals[countKey] = truncateDisplay(val)
			}
			if !seen[countKey] {
				seen[countKey] = true
				orderedUnique = append(orderedUnique, countKey)
			}
		}

		fs.presentIn = presentCount
		fs.samples = orderedUnique

		if presentCount < total {
			classifyAsPartial(fs, total, presentCount)
		} else {
			classifyByCardinality(fs, total)
		}

		result[fname] = fs
	}

	return result
}

func classifyByCardinality(fs *fieldStats, total int) {
	unique := len(fs.valueCounts)

	if unique == 1 {
		for v := range fs.valueCounts {
			fs.class = classConstant
			fs.isConstant = true
			fs.constantVal = displayValue(fs, v)
			fs.isSentinel = isSentinelValue(fs.constantVal)
		}
		return
	}

	if unique <= 20 {
		fs.class = classEnumLow
	} else if unique <= 100 {
		fs.class = classEnumMed
	} else {
		fs.class = classEnumHigh
	}

	detectShape(fs)
	detectNumRange(fs)
	detectStrLenRange(fs)
}

func classifyAsPartial(fs *fieldStats, total, presentCount int) {
	unique := len(fs.valueCounts)

	if unique == 0 {
		fs.class = classConstant
		fs.isConstant = true
		return
	}

	if unique == 1 {
		for v := range fs.valueCounts {
			fs.class = classConstant
			fs.isConstant = true
			fs.constantVal = displayValue(fs, v)
			fs.isSentinel = isSentinelValue(fs.constantVal)
		}
		return
	}

	if unique <= 20 {
		fs.class = classEnumLow
	} else if unique <= 100 {
		fs.class = classEnumMed
	} else {
		fs.class = classEnumHigh
	}

	detectShape(fs)
	detectNumRange(fs)
	detectStrLenRange(fs)
}

// displayValue returns the display form of a counting key (handles hashed long values).
func displayValue(fs *fieldStats, countKey string) string {
	if dv, ok := fs.displayVals[countKey]; ok {
		return dv
	}
	return countKey
}

func collectFieldNames(entries []*parsedEntry) []string {
	nameSet := make(map[string]bool)
	for _, e := range entries {
		for k := range e.fields {
			nameSet[k] = true
		}
	}
	names := make([]string, 0, len(nameSet))
	for k := range nameSet {
		names = append(names, k)
	}
	sort.Strings(names)
	return names
}

// --- Shape detection ---

var (
	uuidRe   = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	hex64Re  = regexp.MustCompile(`^[0-9a-f]{64}$`)
	hex32Re  = regexp.MustCompile(`^[0-9a-f]{32}$`)
	base58Re = regexp.MustCompile(`^[1-9A-HJ-NP-Za-km-z]{26,44}$`)
	intRe    = regexp.MustCompile(`^-?[0-9]+$`)
	numRe    = regexp.MustCompile(`^-?[0-9]*\.?[0-9]+([eE][+-]?[0-9]+)?$`)
	isoRe    = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}`)
)

func detectShape(fs *fieldStats) {
	if len(fs.valueCounts) == 0 {
		return
	}

	values := make([]string, 0, len(fs.valueCounts))
	for v := range fs.valueCounts {
		values = append(values, displayValue(fs, v))
	}

	if allMatch(values, uuidRe) {
		fs.shape = "<uuid>"
		return
	}
	if allMatch(values, hex64Re) {
		fs.shape = "<hex:64>"
		return
	}
	if allMatch(values, hex32Re) {
		fs.shape = "<hex:32>"
		return
	}
	if allMatch(values, base58Re) {
		fs.shape = "<base58>"
		return
	}

	allInt := allMatch(values, intRe)
	allNum := allInt || allMatch(values, numRe)

	if allInt {
		fs.shape = "<int>"
		return
	}
	if allNum {
		fs.shape = "<num>"
		return
	}

	if allMatch(values, isoRe) {
		fs.shape = "<timestamp>"
		return
	}

	fs.shape = "<string>"
}

func allMatch(values []string, re *regexp.Regexp) bool {
	for _, v := range values {
		if !re.MatchString(v) {
			return false
		}
	}
	return true
}

func detectNumRange(fs *fieldStats) {
	if fs.shape != "<int>" && fs.shape != "<num>" {
		return
	}

	var min, max float64
	first := true
	isInt := fs.shape == "<int>"

	for v := range fs.valueCounts {
		dv := displayValue(fs, v)
		n, err := strconv.ParseFloat(dv, 64)
		if err != nil {
			return
		}
		if first {
			min, max = n, n
			first = false
		} else {
			if n < min {
				min = n
			}
			if n > max {
				max = n
			}
		}
	}

	fs.numRange = &numRange{min: min, max: max, isInt: isInt}
}

func detectStrLenRange(fs *fieldStats) {
	if fs.shape != "<string>" {
		return
	}

	var min, max int
	first := true
	for v := range fs.valueCounts {
		dv := displayValue(fs, v)
		l := len(dv)
		if first {
			min, max = l, l
			first = false
		} else {
			if l < min {
				min = l
			}
			if l > max {
				max = l
			}
		}
	}

	fs.strLenRange = &intRange{min: min, max: max}
}

// --- Value sorting for distributions ---

// topValues returns the top N values by count, sorted by count desc then value asc.
func topValues(valueCounts map[string]int, n int) []valuePair {
	pairs := sortedValuePairs(valueCounts)
	if n > 0 && len(pairs) > n {
		return pairs[:n]
	}
	return pairs
}

type valuePair struct {
	value string
	count int
}

func sortedValuePairs(vc map[string]int) []valuePair {
	pairs := make([]valuePair, 0, len(vc))
	for v, c := range vc {
		pairs = append(pairs, valuePair{v, c})
	}
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i].count != pairs[j].count {
			return pairs[i].count > pairs[j].count
		}
		return pairs[i].value < pairs[j].value
	})
	return pairs
}

// sampleValues returns first K unique values in insertion order (for EnumHigh).
func sampleValues(fs *fieldStats, k int) []string {
	if k <= 0 || len(fs.samples) == 0 {
		return nil
	}
	if k >= len(fs.samples) {
		result := make([]string, len(fs.samples))
		for i, s := range fs.samples {
			result[i] = displayValue(fs, s)
		}
		return result
	}
	result := make([]string, k)
	for i := 0; i < k; i++ {
		result[i] = displayValue(fs, fs.samples[i])
	}
	return result
}

// formatShapeTag returns the shape tag with optional range info.
func formatShapeTag(fs *fieldStats) string {
	if fs.shape == "" {
		return ""
	}
	switch fs.shape {
	case "<int>":
		if fs.numRange != nil {
			return fmt.Sprintf("<int, range %s..%s>", formatNum(fs.numRange.min, true), formatNum(fs.numRange.max, true))
		}
		return "<int>"
	case "<num>":
		if fs.numRange != nil {
			return fmt.Sprintf("<num, range %s..%s>", formatNum(fs.numRange.min, false), formatNum(fs.numRange.max, false))
		}
		return "<num>"
	case "<string>":
		if fs.strLenRange != nil && fs.strLenRange.min != fs.strLenRange.max {
			return fmt.Sprintf("<string, len %d..%d>", fs.strLenRange.min, fs.strLenRange.max)
		}
		if fs.strLenRange != nil {
			return fmt.Sprintf("<string, len~%d>", fs.strLenRange.min)
		}
		return "<string>"
	default:
		return fs.shape
	}
}

func formatNum(n float64, isInt bool) string {
	if isInt {
		return strconv.FormatInt(int64(n), 10)
	}
	s := strconv.FormatFloat(n, 'f', -1, 64)
	return s
}

// mergeSubGroupsToPartial merges sub-groups back to the parent at Tier 3+.
// It creates a single fields map with partial-field information.
func mergeSubGroupsToPartial(g *group) map[string]*fieldStats {
	if len(g.subGroups) == 0 {
		return g.fields
	}

	allEntries := g.entries
	merged := classifyFields(allEntries)

	// Also include parent-level fields (hoisted constants).
	for path, fs := range g.fields {
		if _, exists := merged[path]; !exists {
			merged[path] = fs
		}
	}

	return merged
}

// sentinelFields returns constant sentinel-valued fields grouped by common prefix.
func sentinelFields(fields map[string]*fieldStats) map[string][]string {
	sentinels := make(map[string][]string)
	for _, fs := range fields {
		if fs.isConstant && fs.isSentinel {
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

// formatTimeRange formats a time range as [HH:MM:SS..HH:MM:SS].
func formatGroupTimeRange(tr TimeRange) string {
	return fmt.Sprintf("[%s..%s]", formatTimeOnly(tr.From), formatTimeOnly(tr.To))
}

// shouldShowTimeRange determines if a group's time range should be displayed.
func shouldShowTimeRange(groupTR, globalTR TimeRange, pctThreshold float64) bool {
	if pctThreshold <= 0 {
		return false
	}
	globalSpan := globalTR.Span()
	if globalSpan <= 0 {
		return false
	}
	groupSpan := groupTR.Span()
	pct := float64(groupSpan) / float64(globalSpan) * 100
	return pct < pctThreshold
}

func formatTimeForEntry(t time.Time) string {
	return formatTimeWithMs(t)
}
