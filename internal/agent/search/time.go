package search

import (
	"fmt"
	"time"

	"github.com/nikvakhrameev/logs-analyzer/internal/types"
)

var durationMap = map[types.DurationTime]time.Duration{
	types.Duration1m:  1 * time.Minute,
	types.Duration5m:  5 * time.Minute,
	types.Duration15m: 15 * time.Minute,
	types.Duration30m: 30 * time.Minute,
	types.Duration1h:  1 * time.Hour,
	types.Duration3h:  3 * time.Hour,
	types.Duration6h:  6 * time.Hour,
	types.Duration12h: 12 * time.Hour,
	types.Duration24h: 24 * time.Hour,
	types.Duration2d:  2 * 24 * time.Hour,
	types.Duration5d:  5 * 24 * time.Hour,
	types.Duration7d:  7 * 24 * time.Hour,
	types.Duration30d: 30 * 24 * time.Hour,
	types.Duration60d: 60 * 24 * time.Hour,
	types.Duration90d: 90 * 24 * time.Hour,
}

// ResolveTimeRange converts a StepTimeRange into concrete from/to timestamps.
// StartingUTCTimePoint defaults to now when empty. RangeDirection "last" looks
// backward from the anchor; "next" looks forward.
func ResolveTimeRange(tr StepTimeRange, now time.Time) (from, to time.Time, err error) {
	anchor := now
	if tr.StartingUTCTimePoint != "" {
		anchor, err = time.Parse(time.RFC3339, tr.StartingUTCTimePoint)
		if err != nil {
			return time.Time{}, time.Time{}, fmt.Errorf("parse starting_utc_time_point: %w", err)
		}
	}

	d, ok := durationMap[tr.Duration]
	if !ok {
		return time.Time{}, time.Time{}, fmt.Errorf("unknown duration %q", tr.Duration)
	}

	switch tr.RangeDirection {
	case "last":
		return anchor.Add(-d), anchor, nil
	case "next":
		return anchor, anchor.Add(d), nil
	default:
		return time.Time{}, time.Time{}, fmt.Errorf("unknown range_direction %q", tr.RangeDirection)
	}
}
