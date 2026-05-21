package search

import (
	"errors"
	"fmt"
	"time"

	"github.com/nikvakhrameev/logs-analyzer/internal/llmv2"
	"github.com/nikvakhrameev/logs-analyzer/internal/types"
)

// Result is the public output of Searcher.Run.
type Result struct {
	Findings   []Finding
	Summary    string
	StepCount  int
	TotalUsage llmv2.Usage
	History    []llmv2.Message
	StopReason string
}

// Finding is one piece of evidence extracted from logs.
type Finding struct {
	Description string `json:"description" jsonschema:"required"                     jsonschema_description:"Human-readable summary of what was found in the logs."`
	Evidence    string `json:"evidence"    jsonschema:"required"                     jsonschema_description:"Exact log lines or excerpts that support this finding."`
	Confidence  string `json:"confidence"  jsonschema:"required" jsonschema_description:"Confidence score between 0.0 (uncertain) and 1.0 (certain). Must be in range 0..1."`
}

// SearchLogsInput is the tool input for a single log search step.
//
// Direction and Limit are optional in the generated schema (omitempty); the
// searcher applies defaults ("backward", 100) when the model omits them.
type SearchLogsInput struct {
	PrevStepSummary   string            `json:"prev_step_summary" jsonschema_description:"Required only for non-first step. One-sentence findings and conclusions from the previous step."`
	CurrentStepTarget string            `json:"current_step_target" jsonschema:"required"                          jsonschema_description:"One-sentence description of what this search step is trying to find."`
	Filters           StepFilters       `json:"filters"      jsonschema:"required"                          jsonschema_description:"LogQL filter expressions applied to narrow down log lines."`
	TimeRange         StepTimeRange     `json:"time_range"   jsonschema:"required"                          jsonschema_description:"Time window for the search defined by an anchor point, direction, and duration."`
	ScanDirection     LogsScanDirection `json:"scan_direction" jsonschema:"required,enum=forward,enum=backward"  jsonschema_description:"Result ordering direction: 'forward' returns oldest logs first, 'backward' returns newest logs first. Does NOT affect the time window — use time_range for that."`
}

func (i SearchLogsInput) Validate() error {
	if i.CurrentStepTarget == "" {
		return errors.New("current_step_target: is required")
	}
	if err := i.ScanDirection.Validate(); err != nil {
		return fmt.Errorf("scan_direction: %w", err)
	}
	if err := i.TimeRange.Validate(); err != nil {
		return fmt.Errorf("time_range.%w", err)
	}
	return nil
}

type LogsScanDirection string

const (
	LogsScanDirectionForward  LogsScanDirection = "forward"
	LogsScanDirectionBackward LogsScanDirection = "backward"
)

func (d LogsScanDirection) Validate() error {
	if d != LogsScanDirectionForward && d != LogsScanDirectionBackward {
		return errors.New("must be one of 'forward' or 'backward'")
	}
	return nil
}

// FinishInvestigationInput is the tool input for concluding the investigation.
type FinishInvestigationInput struct {
	Summary  string    `json:"summary"  jsonschema:"required" jsonschema_description:"Overall narrative summary of the investigation results."`
	Findings []Finding `json:"findings" jsonschema:"required" jsonschema_description:"List of individual findings extracted during the investigation."`
}

// StepFilters mirrors the planner StepFilters type, with the same JSON field names.
type StepFilters struct {
	LineContains    [][]string            `json:"line_contains" jsonschema:"required" jsonschema_description:"AND-of-OR groups for case-sensitive substring matching. A log line must match at least one term in EVERY group. Single-term groups use exact substring match; multi-term groups use regex OR. Example: [[\"error\",\"fatal\"],[\"db\"]] matches lines containing ('error' OR 'fatal') AND 'db'. Use plain text terms here — regex metacharacters will be escaped automatically."`
	LineNotContains []string              `json:"line_not_contains" jsonschema:"required" jsonschema_description:"RE2 regex patterns to exclude. A log line is dropped if it matches ANY pattern. All patterns are OR'd into a single negative regex filter (!~). Use RE2 syntax — regex metacharacters are NOT escaped. For a literal dot use '\\.', for literal parens use '\\(' etc."`
	LineRegex       []string              `json:"line_regex" jsonschema:"required" jsonschema_description:"Positive RE2 regex filters. Each pattern becomes a separate |~ filter — a log line must match ALL patterns. Use this for complex positive matching that line_contains cannot express (e.g. capture groups, alternation with anchors). Regex metacharacters are NOT escaped."`
	LabelFilters    []JSONLabelFilterSpec `json:"label_filters" jsonschema:"required" jsonschema_description:"Structured label filters applied after JSON field extraction from log lines. Use to filter on specific parsed JSON fields (e.g. status codes, user IDs) rather than raw line text."`
}

// JSONLabelFilterSpec mirrors the planner LabelFilterSpec type.
type JSONLabelFilterSpec struct {
	ParsedFieldName string `json:"parsed_field_name" jsonschema:"required" jsonschema_description:"Name of the label to assign the extracted JSON value to."`
	JSONFieldPath   string `json:"json_field_path"   jsonschema:"required" jsonschema_description:"Dot-separated path into the JSON log payload (e.g. 'response.status')."`
	Operator        string `json:"operator"   jsonschema:"required,enum==,enum=!=,enum=~,enum=!~" jsonschema_description:"LogQL comparison operator: '=' exact match, '!=' not equal, '~' regex match, '!~' regex exclude."`
	Value           string `json:"value"      jsonschema:"required"                            jsonschema_description:"Value or regex pattern to compare the field against."`
}

// StepTimeRange is the search-stage view of a time window.
//
// Field names, enum values, and semantics intentionally mirror
// parser.TimeRange so both stages speak the same time-range language.
// Search drops the parser-only 'unknown' branch (Reason) and the Confidence
// field: by the time a search step runs, the time window has been resolved.
type StepTimeRange struct {
	StartingUTCTimePoint string             `json:"starting_utc_time_point" jsonschema_description:"Anchor point in RFC3339 UTC format (e.g. '2024-01-15T10:30:00Z') in UTC timezone. When omitted, current time (now) passed in the first user message is used as the anchor. Combined with range_direction and duration to compute the final [from, to] time window."`
	RangeDirection       string             `json:"range_direction" jsonschema:"required,enum=last,enum=next" jsonschema_description:"Which direction to extend the time window from the anchor: 'last' = [anchor-duration, anchor] (look into the past), 'next' = [anchor, anchor+duration] (look into the future). This defines the time window boundaries — NOT the result ordering (use scan_direction for that)."`
	Duration             types.DurationTime `json:"duration" jsonschema:"required,enum=1m,enum=5m,enum=15m,enum=30m,enum=1h,enum=3h,enum=6h,enum=12h,enum=24h,enum=2d,enum=5d,enum=7d,enum=30d,enum=60d,enum=90d" jsonschema_description:"Length of the time window extending from the anchor in the range_direction. Start narrow (15m-1h) and widen only if needed."`
}

func (tr StepTimeRange) Validate() error {
	if tr.StartingUTCTimePoint != "" {
		if _, err := time.Parse(time.RFC3339, tr.StartingUTCTimePoint); err != nil {
			return fmt.Errorf("starting_utc_time_point: must be RFC3339 format: %w", err)
		}
	}
	if tr.RangeDirection != "last" && tr.RangeDirection != "next" {
		return errors.New("range_direction: must be one of 'last' or 'next'")
	}
	if err := tr.Duration.Validate(); err != nil {
		return fmt.Errorf("duration: %w", err)
	}
	return nil
}
