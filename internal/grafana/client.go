package grafana

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"time"
)

// Client wraps HTTP client for Grafana/Loki API interactions
type Client struct {
	httpClient          *http.Client
	baseURL             string
	datasourceUID       string
	datasourceNumericID int
	sessionFile         string
}

// Config holds configuration for the Grafana client
type Config struct {
	BaseURL             string        `envconfig:"BASE_URL" required:"true"`              // e.g., "https://prodeucp.grafana.net"
	DatasourceUID       string        `envconfig:"DATASOURCE_UID" required:"true"`        // Loki datasource UID (from datasource config)
	DatasourceNumericID int           `envconfig:"DATASOURCE_NUMERIC_ID" required:"true"` // Loki datasource numeric ID (from Grafana API)
	SessionFile         string        `envconfig:"SESSION_FILE" required:"true"`          // Path to file containing session cookies
	Timeout             time.Duration `envconfig:"TIMEOUT" default:"30s"`
}

// QueryRequest represents a Loki query request
type QueryRequest struct {
	Queries []Query `json:"queries"`
	From    string  `json:"from"` // Unix timestamp in milliseconds
	To      string  `json:"to"`   // Unix timestamp in milliseconds
}

// Query represents a single Loki query
type Query struct {
	RefID         string     `json:"refId"`
	Expr          string     `json:"expr"`      // LogQL query expression
	QueryType     string     `json:"queryType"` // "range" or "instant"
	Datasource    Datasource `json:"datasource"`
	EditorMode    string     `json:"editorMode"` // "builder" or "code"
	Direction     string     `json:"direction"`  // "backward" or "forward"
	MaxLines      int        `json:"maxLines"`
	Step          string     `json:"step,omitempty"`
	LegendFormat  string     `json:"legendFormat,omitempty"`
	DatasourceID  int        `json:"datasourceId"`
	IntervalMs    int        `json:"intervalMs"`
	MaxDataPoints int        `json:"maxDataPoints"`
}

// Datasource identifies the Loki datasource
type Datasource struct {
	Type string `json:"type"` // "loki"
	UID  string `json:"uid"`
}

// QueryResponse represents the response from Grafana query API
type QueryResponse struct {
	Results map[string]apiQueryResult `json:"results"`
}

// QueryOptions configures a log query.
type QueryOptions struct {
	MaxLines  int    // 0 defaults to 1000
	Direction string // "forward" or "backward"; empty defaults to "backward"
}

// QueryResult is the public result of a log query.
type QueryResult struct {
	Entries   []LogEntry
	Truncated bool // true when len(Entries) >= resolved MaxLines
}

// apiQueryResult contains the result for a single query in the Grafana API response.
type apiQueryResult struct {
	Status int         `json:"status"`
	Frames []DataFrame `json:"frames"`
	Error  string      `json:"error,omitempty"`
}

// DataFrame represents a data frame in the response
type DataFrame struct {
	Schema DataFrameSchema        `json:"schema"`
	Data   DataFrameData          `json:"data,omitempty"`
	Meta   map[string]interface{} `json:"meta,omitempty"`
}

// DataFrameSchema describes the structure of the data frame
type DataFrameSchema struct {
	Name   string  `json:"name"`
	RefID  string  `json:"refId"`
	Fields []Field `json:"fields"`
}

// Field represents a field in the data frame schema
type Field struct {
	Name   string                 `json:"name"`
	Type   string                 `json:"type"`
	Config map[string]interface{} `json:"config,omitempty"`
}

// DataFrameData contains the actual data values
type DataFrameData struct {
	Values [][]interface{} `json:"values"`
}

// LogEntry represents a parsed log entry from Loki
type LogEntry struct {
	Timestamp time.Time
	Line      string
	Labels    map[string]string
}

// NewClient creates a new Grafana client
func NewClient(cfg *Config) (*Client, error) {
	if cfg == nil {
		return nil, fmt.Errorf("config cannot be nil")
	}

	if cfg.BaseURL == "" {
		return nil, fmt.Errorf("base URL is required")
	}

	if cfg.DatasourceUID == "" {
		return nil, fmt.Errorf("datasource UID is required")
	}

	if cfg.DatasourceNumericID == 0 {
		return nil, fmt.Errorf("datasource numeric ID is required")
	}

	timeout := cfg.Timeout
	if timeout == 0 {
		timeout = 30 * time.Second
	}

	return &Client{
		httpClient: &http.Client{
			Timeout: timeout,
		},
		baseURL:             strings.TrimSuffix(cfg.BaseURL, "/"),
		datasourceUID:       cfg.DatasourceUID,
		datasourceNumericID: cfg.DatasourceNumericID,
		sessionFile:         cfg.SessionFile,
	}, nil
}

// Query executes a LogQL query against Loki
func (c *Client) Query(ctx context.Context, logQLExpr string, from, to time.Time, opts QueryOptions) (*QueryResult, error) {
	maxLines := opts.MaxLines
	if maxLines == 0 {
		maxLines = 1000
	}

	direction := opts.Direction
	if direction == "" {
		direction = "backward"
	}

	fromMs := fmt.Sprintf("%d", from.UnixMilli())
	toMs := fmt.Sprintf("%d", to.UnixMilli())

	query := Query{
		RefID:     "A",
		Expr:      logQLExpr,
		QueryType: "range",
		Datasource: Datasource{
			Type: "loki",
			UID:  c.datasourceUID,
		},
		EditorMode:    "code",
		Direction:     direction,
		MaxLines:      maxLines,
		DatasourceID:  c.datasourceNumericID,
		IntervalMs:    5000,
		MaxDataPoints: 689,
	}

	reqBody := QueryRequest{
		Queries: []Query{query},
		From:    fromMs,
		To:      toMs,
	}

	response, err := c.executeQuery(ctx, reqBody)
	if err != nil {
		return nil, err
	}

	entries, err := c.parseLogEntries(response)
	if err != nil {
		return nil, err
	}

	return &QueryResult{
		Entries:   entries,
		Truncated: len(entries) >= maxLines,
	}, nil
}

// executeQuery performs the HTTP request to Grafana API
func (c *Client) executeQuery(ctx context.Context, reqBody QueryRequest) (*QueryResponse, error) {
	bodyBytes, err := json.Marshal(reqBody)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal request: %w", err)
	}

	// Construct the query endpoint URL
	// Format: /api/ds/query?ds_type=loki&requestId=explore_xxx
	url := fmt.Sprintf("%s/api/ds/query?ds_type=loki&requestId=explore_%d", c.baseURL, time.Now().Unix())

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	// Set headers
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-Datasource-UID", c.datasourceUID)
	req.Header.Set("X-Plugin-ID", "loki")
	req.Header.Set("X-Cache-Skip", "true")

	// Load and set session cookies from file
	if c.sessionFile != "" {
		if err := c.loadSession(req); err != nil {
			return nil, fmt.Errorf("failed to load session: %w", err)
		}
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to execute request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusUnauthorized {
		resp.Body.Close()
		log.Printf("[grafana] 401 Unauthorized, re-reading session file in 5s...")
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(5 * time.Second):
		}
		return c.executeQuery(ctx, reqBody)
	}

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		return nil, fmt.Errorf("unexpected status code %d: %s", resp.StatusCode, string(body))
	}

	var queryResp QueryResponse
	if err := json.NewDecoder(resp.Body).Decode(&queryResp); err != nil {
		return nil, fmt.Errorf("failed to decode response: %w", err)
	}

	return &queryResp, nil
}

// loadSession loads session cookies from file and adds them to the request
func (c *Client) loadSession(req *http.Request) error {
	data, err := os.ReadFile(c.sessionFile)
	if err != nil {
		return fmt.Errorf("failed to read session file: %w", err)
	}

	cookieStr := strings.TrimSpace(string(data))
	if cookieStr == "" {
		return fmt.Errorf("session file is empty")
	}

	// The session file should contain the Cookie header value
	// e.g., "session=xxx; _ga=yyy; ..."
	req.Header.Set("Cookie", cookieStr)

	return nil
}

// parseLogEntries extracts log entries from the query response
func (c *Client) parseLogEntries(response *QueryResponse) ([]LogEntry, error) {
	var logs []LogEntry

	for refID, result := range response.Results {
		if result.Error != "" {
			return nil, fmt.Errorf("query %s failed: %s", refID, result.Error)
		}

		if result.Status != 200 {
			return nil, fmt.Errorf("query %s returned status %d", refID, result.Status)
		}

		for _, frame := range result.Frames {
			entries, err := c.parseDataFrame(frame)
			if err != nil {
				return nil, fmt.Errorf("failed to parse data frame: %w", err)
			}
			logs = append(logs, entries...)
		}
	}

	return logs, nil
}

// parseDataFrame extracts log entries from a single data frame
func (c *Client) parseDataFrame(frame DataFrame) ([]LogEntry, error) {
	if frame.Data.Values == nil || len(frame.Data.Values) == 0 {
		return []LogEntry{}, nil
	}

	// Find field indices
	timestampIdx := -1
	lineIdx := -1
	labelsIdx := -1

	for i, field := range frame.Schema.Fields {
		switch field.Name {
		case "Time", "time", "timestamp":
			timestampIdx = i
		case "Line", "line":
			lineIdx = i
		case "labels":
			labelsIdx = i
		}
	}

	if timestampIdx < 0 || lineIdx < 0 {
		return nil, fmt.Errorf("missing required fields (timestamp or line)")
	}

	var logs []LogEntry

	// Values are organized as columns: [[timestamps...], [lines...], [labels...]]
	numRows := len(frame.Data.Values[0])
	for i := 0; i < numRows; i++ {
		entry := LogEntry{}

		// Parse timestamp
		if tsVal := frame.Data.Values[timestampIdx][i]; tsVal != nil {
			switch v := tsVal.(type) {
			case float64:
				entry.Timestamp = time.UnixMilli(int64(v))
			case int64:
				entry.Timestamp = time.UnixMilli(v)
			case string:
				// Try parsing as RFC3339
				if t, err := time.Parse(time.RFC3339, v); err == nil {
					entry.Timestamp = t
				}
			}
		}

		// Parse line
		if lineVal := frame.Data.Values[lineIdx][i]; lineVal != nil {
			if line, ok := lineVal.(string); ok {
				entry.Line = line
			}
		}

		// Parse labels (if present)
		if labelsIdx >= 0 && labelsIdx < len(frame.Data.Values) {
			if labelsVal := frame.Data.Values[labelsIdx][i]; labelsVal != nil {
				if labelsMap, ok := labelsVal.(map[string]interface{}); ok {
					entry.Labels = make(map[string]string)
					for k, v := range labelsMap {
						if strVal, ok := v.(string); ok {
							entry.Labels[k] = strVal
						}
					}
				}
			}
		}

		logs = append(logs, entry)
	}

	return logs, nil
}

// SetSessionFile updates the session file path
func (c *Client) SetSessionFile(path string) {
	c.sessionFile = path
}

// GetBaseURL returns the base URL
func (c *Client) GetBaseURL() string {
	return c.baseURL
}
