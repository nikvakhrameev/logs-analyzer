package config

import (
	"fmt"
	"path/filepath"
	"time"

	"github.com/kelseyhightower/envconfig"
	"github.com/nikvakhrameev/logs-analyzer/internal/grafana"
)

type Config struct {
	LLM     LLMConfig     `envconfig:"LLM"`
	Grafana GrafanaConfig `envconfig:"GRAFANA"`
	Parser  ParserConfig  `envconfig:"PARSER"`
	Search  SearchConfig  `envconfig:"SEARCH"`
}

type LLMConfig struct {
	BaseURL     string `envconfig:"BASE_URL"     default:"https://api.deepseek.com/anthropic"`
	APIKey      string `envconfig:"API_KEY"      required:"true"`
	ModelSmall  string `envconfig:"MODEL_SMALL"  default:"deepseek-v4-pro"`
	ModelMedium string `envconfig:"MODEL_MEDIUM" default:"deepseek-v4-pro"`
	ModelLarge  string `envconfig:"MODEL_LARGE"  default:"deepseek-v4-pro"`
}

// GrafanaConfig holds Grafana client configuration.
type GrafanaConfig struct {
	BaseURL             string        `envconfig:"BASE_URL"              required:"true"`
	DatasourceUID       string        `envconfig:"DATASOURCE_UID"        required:"true"`
	DatasourceNumericID int           `envconfig:"DATASOURCE_NUMERIC_ID" required:"true"`
	SessionFile         string        `envconfig:"SESSION_FILE"          required:"true"`
	Timeout             time.Duration `envconfig:"TIMEOUT"               default:"30s"`
}

// ToGrafanaConfig converts GrafanaConfig to grafana.Config.
func (c *GrafanaConfig) ToGrafanaConfig() *grafana.Config {
	return &grafana.Config{
		BaseURL:             c.BaseURL,
		DatasourceUID:       c.DatasourceUID,
		DatasourceNumericID: c.DatasourceNumericID,
		SessionFile:         c.SessionFile,
		Timeout:             c.Timeout,
	}
}

type ParserConfig struct {
	MaxTokens int `envconfig:"MAX_TOKENS" default:"4096"`
}

type SearchConfig struct {
	LogStreamSelector string `envconfig:"LOG_STREAM_SELECTOR" required:"true"`
	MaxSteps          int    `envconfig:"MAX_STEPS"           default:"15"`
	LogTokenBudget    int    `envconfig:"LOG_TOKEN_BUDGET"    default:"4000"`
	MaxTokens         int    `envconfig:"MAX_TOKENS"          default:"10000"`
}

// LoadFromEnv loads configuration from environment variables.
// The prefix "LOGS_ANALYZER" is used for all environment variables.
func LoadFromEnv() (*Config, error) {
	var cfg Config
	if err := envconfig.Process("LOGS_ANALYZER", &cfg); err != nil {
		return nil, fmt.Errorf("failed to load config from environment: %w", err)
	}

	if cfg.Grafana.SessionFile != "" && !filepath.IsAbs(cfg.Grafana.SessionFile) {
		absPath, err := filepath.Abs(cfg.Grafana.SessionFile)
		if err != nil {
			return nil, fmt.Errorf("failed to resolve session file path: %w", err)
		}
		cfg.Grafana.SessionFile = absPath
	}

	return &cfg, nil
}
