package grafana_test

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/kelseyhightower/envconfig"
	"github.com/nikvakhrameev/logs-analyzer/internal/config"
	"github.com/nikvakhrameev/logs-analyzer/internal/grafana"
	"github.com/nikvakhrameev/logs-analyzer/internal/utils"
)

// Run integration tests with: go test -v ./tests/grafana/...
// Requires environment variables with LOGS_ANALYZER_GRAFANA_* prefix
// The tests will automatically load dev.env if it exists in the project root
//
// Session file format: single line with cookie string
// Example: grafana_session=xxx; _ga=yyy; _gid=zzz

func TestMain(m *testing.M) {
	// Try to load dev.env, but don't fail if it doesn't exist
	// Tests can still use environment variables set by CI/CD or other means
	_ = utils.LoadDevEnv()

	// Run tests
	os.Exit(m.Run())
}

func getTestConfig(t *testing.T) *grafana.Config {
	// Load configuration using envconfig with LOGS_ANALYZER_GRAFANA prefix
	var grafanaCfg config.GrafanaConfig
	if err := envconfig.Process("LOGS_ANALYZER_GRAFANA", &grafanaCfg); err != nil {
		t.Fatalf("Failed to load Grafana configuration from environment: %v. "+
			"Ensure LOGS_ANALYZER_GRAFANA_* variables are set.", err)
	}

	// Check if required fields are present
	if grafanaCfg.BaseURL == "" {
		t.Fatal("LOGS_ANALYZER_GRAFANA_BASE_URL not set, skipping integration test")
	}
	if grafanaCfg.DatasourceUID == "" {
		t.Fatal("LOGS_ANALYZER_GRAFANA_DATASOURCE_UID not set, skipping integration test")
	}
	if grafanaCfg.DatasourceNumericID == 0 {
		t.Fatal("LOGS_ANALYZER_GRAFANA_DATASOURCE_NUMERIC_ID not set, skipping integration test")
	}
	if grafanaCfg.SessionFile == "" {
		t.Fatal("LOGS_ANALYZER_GRAFANA_SESSION_FILE not set, skipping integration test")
	}

	// Verify session file exists
	if _, err := os.Stat(grafanaCfg.SessionFile); os.IsNotExist(err) {
		t.Fatalf("Session file %s does not exist, skipping integration test", grafanaCfg.SessionFile)
	}

	// Convert to grafana.Config using the converter method
	return grafanaCfg.ToGrafanaConfig()
}

func TestGrafanaClient_Query_Integration(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test in short mode")
	}

	cfg := getTestConfig(t)

	client, err := grafana.NewClient(cfg)
	if err != nil {
		t.Fatalf("Failed to create client: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	// Test basic query
	t.Run("BasicQuery", func(t *testing.T) {
		// Query logs from the last hour
		to := time.Now()
		from := to.Add(-1 * time.Hour)

		// Simple query to get logs from a specific namespace
		logQL := `{namespace="service-namespace", service_name=~"backend-service.*"}`

		result, err := client.Query(ctx, logQL, from, to, grafana.QueryOptions{MaxLines: 1000})
		if err != nil {
			t.Fatalf("Failed to query logs: %v", err)
		}

		logsArray := struct {
			Logs []grafana.LogEntry `json:"logs"`
		}{
			Logs: result.Entries,
		}

		f, err := os.Create("./logs_example.json")
		if err != nil {
			t.Fatalf("Failed to create file: %v", err)
		}

		defer f.Close()

		w := bufio.NewWriter(f)
		defer w.Flush()

		if err := json.NewEncoder(w).Encode(logsArray); err != nil {
			t.Fatalf("Failed to encode json: %v", err)
		}

		t.Logf("Retrieved %d log entries (truncated=%v)", len(result.Entries), result.Truncated)

		if len(result.Entries) == 0 {
			t.Log("Warning: No logs found (this might be expected if there are no logs in the time range)")
		} else {
			t.Logf("First log entry:")
			t.Logf("  Timestamp: %s", result.Entries[0].Timestamp)
			t.Logf("  Line: %s", result.Entries[0].Line)
			t.Logf("  Labels: %v", result.Entries[0].Labels)
		}
	})

	// Test query with filters
	t.Run("QueryWithFilter", func(t *testing.T) {
		to := time.Now()
		from := to.Add(-24 * time.Hour)

		// Query with line filter
		logQL := `{namespace="service-namespace"} |= "error"`

		result, err := client.Query(ctx, logQL, from, to, grafana.QueryOptions{MaxLines: 100})
		if err != nil {
			t.Fatalf("Failed to query logs: %v", err)
		}

		t.Logf("Retrieved %d log entries with 'error'", len(result.Entries))

		for i, entry := range result.Entries {
			if i >= 5 {
				break
			}
			t.Logf("Log %d: %s", i+1, entry.Line)
		}
	})

	// Test query with JSON parsing
	t.Run("QueryWithJSONParsing", func(t *testing.T) {
		to := time.Now()
		from := to.Add(-1 * time.Hour)

		// Query with JSON field extraction
		logQL := `{namespace="service-namespace"} | json`

		result, err := client.Query(ctx, logQL, from, to, grafana.QueryOptions{MaxLines: 10})
		if err != nil {
			t.Fatalf("Failed to query logs: %v", err)
		}

		t.Logf("Retrieved %d log entries", len(result.Entries))

		if len(result.Entries) > 0 {
			t.Logf("Sample log entry: %s", result.Entries[0].Line)
		}
	})

	// Test query with time range constraints
	t.Run("QueryWithTimeRange", func(t *testing.T) {
		// Query from 2 hours ago to 1 hour ago
		to := time.Now().Add(-1 * time.Hour)
		from := to.Add(-1 * time.Hour)

		logQL := `{namespace="service-namespace"}`

		result, err := client.Query(ctx, logQL, from, to, grafana.QueryOptions{MaxLines: 50})
		if err != nil {
			t.Fatalf("Failed to query logs: %v", err)
		}

		t.Logf("Retrieved %d log entries from specific time range", len(result.Entries))

		for _, entry := range result.Entries {
			if entry.Timestamp.Before(from) || entry.Timestamp.After(to) {
				t.Errorf("Log timestamp %s is outside range [%s, %s]",
					entry.Timestamp, from, to)
			}
		}
	})
}

func TestGrafanaClient_SessionFileUpdate(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test in short mode")
	}

	cfg := getTestConfig(t)

	client, err := grafana.NewClient(cfg)
	if err != nil {
		t.Fatalf("Failed to create client: %v", err)
	}

	// Test session file update
	newSessionFile := "/tmp/new_session_file"
	client.SetSessionFile(newSessionFile)

	// The client should now use the new session file
	// (we won't actually query since the file doesn't exist)
	t.Log("Session file updated successfully")
}

func TestGrafanaClient_ErrorHandling(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test in short mode")
	}

	cfg := getTestConfig(t)

	client, err := grafana.NewClient(cfg)
	if err != nil {
		t.Fatalf("Failed to create client: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// Test with invalid LogQL query
	t.Run("InvalidQuery", func(t *testing.T) {
		to := time.Now()
		from := to.Add(-1 * time.Hour)

		// Invalid LogQL syntax
		logQL := `{invalid query syntax`

		_, err := client.Query(ctx, logQL, from, to, grafana.QueryOptions{MaxLines: 10})
		if err == nil {
			t.Error("Expected error for invalid query, got nil")
		} else {
			t.Logf("Got expected error: %v", err)
		}
	})

	// Test with expired session (if possible)
	t.Run("InvalidSession", func(t *testing.T) {
		// Create a client with a non-existent session file
		invalidCfg := *cfg
		invalidCfg.SessionFile = "/tmp/nonexistent_session_file_12345"

		invalidClient, err := grafana.NewClient(&invalidCfg)
		if err != nil {
			t.Fatalf("Failed to create client: %v", err)
		}

		to := time.Now()
		from := to.Add(-1 * time.Hour)
		logQL := `{namespace="service-namespace"}`

		_, err = invalidClient.Query(ctx, logQL, from, to, grafana.QueryOptions{MaxLines: 10})
		if err == nil {
			t.Error("Expected error for invalid session, got nil")
		} else {
			t.Logf("Got expected error: %v", err)
		}
	})
}
