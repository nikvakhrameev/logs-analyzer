package search

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/nikvakhrameev/logs-analyzer/internal/agent/parser"
	"github.com/nikvakhrameev/logs-analyzer/internal/grafana"
	"github.com/nikvakhrameev/logs-analyzer/internal/grafana/logql"
	"github.com/nikvakhrameev/logs-analyzer/internal/llmv2"
	"github.com/nikvakhrameev/logs-analyzer/internal/logs"
)

// ErrMaxStepsHit is returned by Run when the agent exhausts MaxSteps without
// calling finish_investigation.
var (
	ErrMaxStepsHit  = errors.New("search: max steps reached without finishing")
	ErrMaxTokensHit = errors.New("search: max tokens reached without finishing")
)

// Config holds configuration for the Searcher.
type Config struct {
	LogStreamSelector string
	MaxSteps          int // default 15
	LogTokenBudget    int // default 4000
	MaxTokens         int // default 10000
}

// Searcher runs an agentic log-investigation loop.
type Searcher struct {
	provider     llmv2.Provider
	grafana      *grafana.Client
	systemPrompt string
	knowledge    string
	cfg          Config
	result       *Result // captured by finish tool
}

// New constructs a Searcher. Returns an error if any required field is missing.
func New(
	provider llmv2.Provider,
	grafanaClient *grafana.Client,
	systemPrompt, knowledge string,
	cfg Config,
) (*Searcher, error) {
	if provider == nil {
		return nil, fmt.Errorf("search: provider is required")
	}
	if grafanaClient == nil {
		return nil, fmt.Errorf("search: grafana client is required")
	}
	if cfg.LogStreamSelector == "" {
		return nil, fmt.Errorf("search: LogStreamSelector is required")
	}
	if cfg.MaxSteps <= 0 {
		cfg.MaxSteps = 15
	}
	if cfg.LogTokenBudget <= 0 {
		cfg.LogTokenBudget = 4000
	}
	return &Searcher{
		provider:     provider,
		grafana:      grafanaClient,
		systemPrompt: systemPrompt,
		knowledge:    knowledge,
		cfg:          cfg,
	}, nil
}

// Run executes the investigation loop for the given parsed request.
// It returns a Result when the model calls finish_investigation, or an error
// (including ErrMaxStepsHit) when the loop terminates without a result.
func (s *Searcher) Run(ctx context.Context, parsed *parser.ParsedRequest) (*Result, error) {
	s.result = nil

	// Build the search_logs tool.
	searchLogsTool, err := llmv2.NewTool(
		"search_logs",
		"Run one log search query against Grafana/Loki. Returns compacted log results.",
		func(ctx context.Context, callID string, input SearchLogsInput) (llmv2.ToolUseResultContentBlock, error) {
			return s.handleSearchLogs(ctx, callID, input)
		},
	)
	if err != nil {
		return nil, fmt.Errorf("search: create search_logs tool: %w", err)
	}

	// Build the finish_investigation tool.
	finishTool, err := llmv2.NewTool(
		"finish_investigation",
		"Conclude the investigation with structured findings and a summary.",
		func(ctx context.Context, callID string, input FinishInvestigationInput) (llmv2.ToolUseResultContentBlock, error) {
			s.result = &Result{
				Findings: input.Findings,
				Summary:  input.Summary,
			}
			return nil, llmv2.ErrToolInterruptConversation
		},
	)
	if err != nil {
		return nil, fmt.Errorf("search: create finish_investigation tool: %w", err)
	}

	agentResult, err := llmv2.NewRequest(s.provider).
		Model(llmv2.ModelLarge).
		MaxTokens(s.cfg.MaxTokens).
		SystemCached(s.systemPrompt).
		ThinkingAdaptive().
		//SystemCached(s.knowledge).
		ToolsSet(true, searchLogsTool, finishTool).
		UserText(FormatParsedRequest(parsed, time.Now())).
		Run(ctx, llmv2.AgentOptions{
			MaxIterations: s.cfg.MaxSteps,
			OnIteration: func(iter int, resp llmv2.Response) {
				log.Printf("[search] iteration %d: stop_reason=%s tokens_out=%d",
					iter, resp.StopReason, resp.Usage.OutputTokens)
			},
			OnToolCall: func(name, id string, input []byte) {
				log.Printf("[search] tool call: name=%s id=%s input=%s", name, id, string(input))
			},
			OnToolResult: func(name, id string, result llmv2.ToolUseResultContentBlock, err error) {
				if err != nil {
					log.Printf("[search] tool result: name=%s id=%s err=%v", name, id, err)
				} else {
					_, isErr := result.ResultMeta()
					log.Printf("[search] tool result: name=%s id=%s is_error=%v", name, id, isErr)
				}
			},
		})
	if err != nil {
		return nil, fmt.Errorf("search: agent run: %w", err)
	}

	switch agentResult.StopReason {
	case llmv2.AgentInterruptedByTool:
		if s.result == nil {
			return nil, fmt.Errorf("search: interrupted by tool but result was not captured")
		}
		s.result.StepCount = agentResult.Iterations
		s.result.TotalUsage = agentResult.TotalUsage
		s.result.History = agentResult.History
		s.result.StopReason = "completed investigation"
		return s.result, nil

	case llmv2.AgentStopMaxIterations:
		return &Result{
			Summary:    "max steps hit",
			StepCount:  agentResult.Iterations,
			TotalUsage: agentResult.TotalUsage,
			History:    agentResult.History,
			Findings:   nil,
			StopReason: "max steps hit",
		}, ErrMaxStepsHit
	case llmv2.AgentStopMaxTokens:
		return &Result{
			Summary:    "max tokens hit",
			StepCount:  agentResult.Iterations,
			TotalUsage: agentResult.TotalUsage,
			History:    agentResult.History,
			Findings:   nil,
			StopReason: "max tokens hit",
		}, ErrMaxTokensHit
	default:
		return nil, fmt.Errorf("search: unexpected stop reason %q", agentResult.StopReason)
	}
}

// handleSearchLogs is the handler for the search_logs tool.
func (s *Searcher) handleSearchLogs(
	ctx context.Context,
	callID string,
	input SearchLogsInput,
) (llmv2.ToolUseResultContentBlock, error) {
	if err := input.Validate(); err != nil {
		return nil, fmt.Errorf("invalid input: %w", err)
	}

	const defaultLimit = 2000
	direction := string(input.ScanDirection)

	// Build LogQL expression.
	expr, err := logql.Build(s.cfg.LogStreamSelector, FiltersToLogQL(input.Filters))
	if err != nil {
		log.Printf("[search] search_logs: build logql: %v", err)
		return llmv2.NewToolResultTextBlock(callID, true, fmt.Sprintf("build LogQL: %v", err)), nil
	}

	// Resolve time range.
	from, to, err := ResolveTimeRange(input.TimeRange, time.Now().UTC())
	if err != nil {
		log.Printf("[search] search_logs: resolve time range: %v", err)
		return llmv2.NewToolResultTextBlock(callID, true, fmt.Sprintf("resolve time range: %v", err)), nil
	}

	log.Printf("[search] search_logs: expr=%q from=%s to=%s limit=%d direction=%s",
		expr, from.Format(time.RFC3339), to.Format(time.RFC3339), defaultLimit, direction)

	// Execute query.
	queryResult, err := s.grafana.Query(ctx, expr, from, to, grafana.QueryOptions{
		MaxLines:  defaultLimit,
		Direction: direction,
	})
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return nil, err
		}
		log.Printf("[search] search_logs: grafana query error: %v", err)
		return llmv2.NewToolResultTextBlock(callID, true, fmt.Sprintf("grafana query: %v", err)), nil
	}

	// Compact results.
	compactResult, err := logs.Compact(logs.Input{
		Logs:         queryResult.Entries,
		TokenBudget:  s.cfg.LogTokenBudget,
		QuerySpan:    logs.TimeRange{From: from, To: to},
		WasTruncated: queryResult.Truncated,
	})
	if err != nil {
		log.Printf("[search] search_logs: compact error: %v", err)
		return llmv2.NewToolResultTextBlock(callID, true, fmt.Sprintf("compact logs: %v", err)), nil
	}

	return llmv2.NewToolResultTextBlock(callID, false, compactResult.Text), nil
}
