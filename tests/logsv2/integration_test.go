package logsv2_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nikvakhrameev/logs-analyzer/internal/grafana"
	"github.com/nikvakhrameev/logs-analyzer/internal/logs"
)

const testDataPath = "../grafana/logs_example.json"

type logsFile struct {
	Logs []grafana.LogEntry `json:"logs"`
}

func loadTestLogs(t *testing.T) []grafana.LogEntry {
	t.Helper()

	data, err := os.ReadFile(testDataPath)
	if err != nil {
		t.Fatalf("Failed to read test data from %s: %v", testDataPath, err)
	}

	var lf logsFile
	if err := json.Unmarshal(data, &lf); err != nil {
		t.Fatalf("Failed to parse test data: %v", err)
	}

	if len(lf.Logs) == 0 {
		t.Fatal("Test data contains no log entries")
	}

	return lf.Logs
}

func TestCompaction_Integration(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test in short mode")
	}

	testLogs := loadTestLogs(t)
	t.Logf("Loaded %d log entries from %s", len(testLogs), testDataPath)

	var minTS, maxTS time.Time
	for _, entry := range testLogs {
		if minTS.IsZero() || entry.Timestamp.Before(minTS) {
			minTS = entry.Timestamp
		}
		if maxTS.IsZero() || entry.Timestamp.After(maxTS) {
			maxTS = entry.Timestamp
		}
	}

	querySpan := logs.TimeRange{
		From: minTS.Add(-time.Minute),
		To:   maxTS.Add(time.Minute),
	}

	budgets := []int{10000, 6000, 4000, 2000, 1000, 500, 200}

	for _, budget := range budgets {
		t.Run(fmt.Sprintf("budget_%d", budget), func(t *testing.T) {
			result, err := logs.Compact(logs.Input{
				Logs:         testLogs,
				TokenBudget:  budget,
				QuerySpan:    querySpan,
				WasTruncated: false,
			})
			if err != nil {
				t.Fatalf("Compact failed: %v", err)
			}

			t.Logf("Budget=%d → Tier=%d, Tokens=%d, OverBudget=%v, Groups=%d",
				budget, result.Tier, result.EstimatedTokens, result.OverBudget, len(result.GroupIndex))

			if result.Tier < 5 && result.EstimatedTokens > budget {
				t.Errorf("Output exceeds budget: tokens=%d > budget=%d at tier=%d",
					result.EstimatedTokens, budget, result.Tier)
			}

			outName := fmt.Sprintf("processed_logs_%s_budget%d.yaml",
				time.Now().Format("20060102_150405"), budget)
			outPath := filepath.Join("./", outName)

			if err := os.WriteFile(outPath, []byte(result.Text), 0644); err != nil {
				t.Fatalf("Failed to write output: %v", err)
			}
			t.Logf("Output written to %s (%d bytes)", outPath, len(result.Text))
		})
	}
}

func TestCompaction_Integration_WriteOutput(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test in short mode")
	}

	testLogs := loadTestLogs(t)

	var minTS, maxTS time.Time
	for _, entry := range testLogs {
		if minTS.IsZero() || entry.Timestamp.Before(minTS) {
			minTS = entry.Timestamp
		}
		if maxTS.IsZero() || entry.Timestamp.After(maxTS) {
			maxTS = entry.Timestamp
		}
	}

	querySpan := logs.TimeRange{
		From: minTS.Add(-time.Minute),
		To:   maxTS.Add(time.Minute),
	}

	result, err := logs.Compact(logs.Input{
		Logs:         testLogs,
		TokenBudget:  4000,
		QuerySpan:    querySpan,
		WasTruncated: false,
	})
	if err != nil {
		t.Fatalf("Compact failed: %v", err)
	}

	outName := fmt.Sprintf("processed_logs_%s.yaml", time.Now().Format("20060102_150405"))
	outPath := filepath.Join(".", outName)

	if err := os.WriteFile(outPath, []byte(result.Text), 0644); err != nil {
		t.Fatalf("Failed to write output: %v", err)
	}

	t.Logf("Tier=%d, Tokens=%d, OverBudget=%v, Groups=%d",
		result.Tier, result.EstimatedTokens, result.OverBudget, len(result.GroupIndex))
	t.Logf("Output written to %s (%d bytes)", outPath, len(result.Text))
}
