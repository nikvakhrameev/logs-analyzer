package search

import (
	"testing"
	"time"
)

func TestResolveTimeRange(t *testing.T) {
	now := time.Date(2026, 4, 23, 12, 0, 0, 0, time.UTC)

	tests := []struct {
		name     string
		tr       StepTimeRange
		wantFrom time.Time
		wantTo   time.Time
		wantErr  bool
	}{
		{
			name: "last 1h from now",
			tr: StepTimeRange{
				RangeDirection: "last",
				Duration:       "1h",
			},
			wantFrom: now.Add(-1 * time.Hour),
			wantTo:   now,
		},
		{
			name: "last 30m from now",
			tr: StepTimeRange{
				RangeDirection: "last",
				Duration:       "30m",
			},
			wantFrom: now.Add(-30 * time.Minute),
			wantTo:   now,
		},
		{
			name: "last 7d from now",
			tr: StepTimeRange{
				RangeDirection: "last",
				Duration:       "7d",
			},
			wantFrom: now.Add(-7 * 24 * time.Hour),
			wantTo:   now,
		},
		{
			name: "next 3h from anchor",
			tr: StepTimeRange{
				StartingUTCTimePoint: "2026-04-23T10:00:00Z",
				RangeDirection:       "next",
				Duration:             "3h",
			},
			wantFrom: time.Date(2026, 4, 23, 10, 0, 0, 0, time.UTC),
			wantTo:   time.Date(2026, 4, 23, 13, 0, 0, 0, time.UTC),
		},
		{
			name: "last 24h from anchor",
			tr: StepTimeRange{
				StartingUTCTimePoint: "2026-04-23T10:00:00Z",
				RangeDirection:       "last",
				Duration:             "24h",
			},
			wantFrom: time.Date(2026, 4, 22, 10, 0, 0, 0, time.UTC),
			wantTo:   time.Date(2026, 4, 23, 10, 0, 0, 0, time.UTC),
		},
		{
			name: "invalid anchor format",
			tr: StepTimeRange{
				StartingUTCTimePoint: "not-a-date",
				RangeDirection:       "last",
				Duration:             "1h",
			},
			wantErr: true,
		},
		{
			name: "unknown duration",
			tr: StepTimeRange{
				RangeDirection: "last",
				Duration:       "99y",
			},
			wantErr: true,
		},
		{
			name: "unknown range direction",
			tr: StepTimeRange{
				RangeDirection: "sideways",
				Duration:       "1h",
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			from, to, err := ResolveTimeRange(tt.tr, now)
			if tt.wantErr {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !from.Equal(tt.wantFrom) {
				t.Errorf("from = %v, want %v", from, tt.wantFrom)
			}
			if !to.Equal(tt.wantTo) {
				t.Errorf("to = %v, want %v", to, tt.wantTo)
			}
		})
	}
}
