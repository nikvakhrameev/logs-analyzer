package logs

import (
	"time"

	"github.com/nikvakhrameev/logs-analyzer/internal/grafana"
)

// Input holds everything the compaction engine needs from the caller.
type Input struct {
	Logs         []grafana.LogEntry
	TokenBudget  int
	QuerySpan    TimeRange
	WasTruncated bool // TODO: change naming to full response or something like this
}

// TimeRange represents a time interval.
type TimeRange struct {
	From, To time.Time
}

// Span returns the duration of the time range.
func (tr TimeRange) Span() time.Duration {
	return tr.To.Sub(tr.From)
}

// Result is the output of the compaction engine.
type Result struct {
	Text            string
	Tier            int
	GroupIndex      map[string]GroupMeta
	OverBudget      bool
	Truncated       bool
	EstimatedTokens int
}

// GroupMeta provides metadata about a group or sub-group for the planner.
type GroupMeta struct {
	ID        string
	Parent    string
	Component string
	Msg       string
	Count     int
	Level     string
	TimeRange TimeRange
}

// --- internal types ---

type coverageSide int

const (
	coverageSideUnknown coverageSide = iota
	coverageSideTail
	coverageSideHead
	coverageSideMiddle
)

func (cs coverageSide) String() string {
	switch cs {
	case coverageSideTail:
		return "tail"
	case coverageSideHead:
		return "head"
	case coverageSideMiddle:
		return "middle"
	default:
		return "unknown"
	}
}

type parsedEntry struct {
	timestamp   time.Time
	labels      map[string]string
	fields      map[string]string // flat dotted paths → string values
	msg         string
	component   string
	level       string
	fingerprint string // sorted field paths joined
	originalIdx int    // position in input slice (for stable ordering)
}

type groupKey struct {
	component string
	msg       string
	level     string
}

type group struct {
	id        string // "G1", "G2", ...
	key       groupKey
	entries   []*parsedEntry
	subGroups []*group
	fields    map[string]*fieldStats
	timeRange TimeRange
}

type fieldClass int

const (
	classConstant fieldClass = iota
	classEnumLow             // 2–20 unique
	classEnumMed             // 21–100 unique
	classEnumHigh            // >100 unique
)

type fieldStats struct {
	path        string
	class       fieldClass
	isConstant  bool
	constantVal string
	isSentinel  bool
	valueCounts map[string]int    // value → count (for display keying, long values are hashed)
	displayVals map[string]string // hash → truncated display value (only for long values)
	numRange    *numRange
	strLenRange *intRange
	shape       string // "<uuid>", "<hex:64>", "<int>", etc.
	presentIn   int
	total       int
	samples     []string // first K unique values in insertion order
}

type numRange struct {
	min, max float64
	isInt    bool
}

type intRange struct {
	min, max int
}

const (
	maxDisplayChars   = 120
	sentinelZeroUUID  = "00000000-0000-0000-0000-000000000000"
	sentinelThreshold = 5
)

func isSentinelValue(v string) bool {
	switch v {
	case "", "null", "0", "0.0", "false", sentinelZeroUUID:
		return true
	}
	return false
}

// globals holds fields constant across all entries, extracted during parsing.
type globals struct {
	labels map[string]string // labels common to all entries
	fields map[string]string // line-level fields constant across all entries
}

// analysisResult holds the full intermediate analysis before rendering.
type analysisResult struct {
	globals      globals
	groups       []*group
	malformed    *malformedGroup
	histogram    *histogram
	coverageSide coverageSide
	totalCount   int
	timeRange    TimeRange
	querySpan    TimeRange
	wasTruncated bool
}

type malformedGroup struct {
	count     int
	rawSample string
}

type histogram struct {
	bucketWidth time.Duration
	counts      []int
	spikes      []spike
}

type spike struct {
	bucketIdx int
	timeLabel string
}

// tierConfig controls rendering behavior per tier.
type tierConfig struct {
	tier              int
	enumHighSamples   int     // how many samples for EnumHigh
	enumMedTop        int     // how many top values for EnumMed
	showSubGroups     bool    // whether to render sub-groups or merge
	collapseSentinels bool    // Tier 3+: collapse sentinel constants
	showHistogram     bool    // Tier 1-2: show global histogram
	timeRangePct      float64 // emit per-group range if span < X% of global; 0 = never
}

var tierConfigs = [6]tierConfig{
	0: {tier: 0},
	1: {tier: 1, enumHighSamples: 3, enumMedTop: 10, showSubGroups: true, collapseSentinels: false, showHistogram: true, timeRangePct: 90},
	2: {tier: 2, enumHighSamples: 1, enumMedTop: 5, showSubGroups: true, collapseSentinels: false, showHistogram: true, timeRangePct: 90},
	3: {tier: 3, enumHighSamples: 0, enumMedTop: 3, showSubGroups: false, collapseSentinels: true, showHistogram: false, timeRangePct: 50},
	4: {tier: 4, enumHighSamples: 0, enumMedTop: 3, showSubGroups: false, collapseSentinels: true, showHistogram: false, timeRangePct: 0},
	5: {tier: 5},
}
