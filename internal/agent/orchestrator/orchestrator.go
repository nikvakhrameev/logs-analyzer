package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/nikvakhrameev/logs-analyzer/internal/agent/parser"
	"github.com/nikvakhrameev/logs-analyzer/internal/agent/search"
)

// Orchestrator wires the parser and searcher stages together.
type Orchestrator struct {
	parser   *parser.Parser
	searcher *search.Searcher
	saveDir  string
}

type AnalysisResult struct {
	ParsesResult *parser.ParsedRequest
	SearchResult *search.Result
}

// New creates an Orchestrator. saveDir defaults to "completed_investigations"
// when empty.
func New(p *parser.Parser, s *search.Searcher, saveDir string) *Orchestrator {
	if saveDir == "" {
		saveDir = "completed_investigations"
	}
	return &Orchestrator{
		parser:   p,
		searcher: s,
		saveDir:  saveDir,
	}
}

// Run executes the full investigation pipeline for userQuery.
func (o *Orchestrator) Run(ctx context.Context, userQuery string) error {
	log.Printf("[orchestrator] starting")

	parsed, err := o.parser.Run(ctx, userQuery)
	if err != nil {
		return fmt.Errorf("orchestrator: parser: %w", err)
	}

	log.Printf("[orchestrator] parser done, starting search")

	searchResult, err := o.searcher.Run(ctx, parsed)
	if err != nil {
		if errors.Is(err, search.ErrMaxStepsHit) || errors.Is(err, search.ErrMaxTokensHit) {
			log.Printf("[orchestrator] warning: agent hit limit: %v: proceeding with partial result", searchResult.StopReason)
		} else {
			return fmt.Errorf("orchestrator: searcher: %w", err)
		}
	}

	result := AnalysisResult{
		ParsesResult: parsed,
		SearchResult: searchResult,
	}

	// Save result to disk.
	if saveErr := o.saveResult(result); saveErr != nil {
		log.Printf("[orchestrator] warning: failed to save result: %v", saveErr)
	}

	// Print findings table.
	o.printFindings(searchResult)

	return nil
}

// saveResult persists the result as a JSON file inside saveDir.
func (o *Orchestrator) saveResult(result AnalysisResult) error {
	if err := os.MkdirAll(o.saveDir, 0o755); err != nil {
		return fmt.Errorf("create save dir: %w", err)
	}

	// Replace colons so the name is filesystem-safe on all platforms (Windows
	// disallows ':' in filenames).
	ts := strings.ReplaceAll(time.Now().UTC().Format(time.RFC3339), ":", "-")
	filename := fmt.Sprintf("investigation_%s.json", ts)
	safeName := filepath.Join(o.saveDir, filename)

	data, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal result: %w", err)
	}

	if err := os.WriteFile(safeName, data, 0o644); err != nil {
		return fmt.Errorf("write file: %w", err)
	}

	log.Printf("[orchestrator] result saved to %s", safeName)
	return nil
}

// printFindings prints the findings table to stdout.
func (o *Orchestrator) printFindings(result *search.Result) {
	fmt.Printf("\n=== Investigation Summary ===\n%s\n\n", result.Summary)
	fmt.Printf("=== Findings (%d) ===\n", len(result.Findings))
	for i, f := range result.Findings {
		fmt.Printf("[%d] confidence=%v  %s\n    Evidence: %s\n",
			i+1, f.Confidence, f.Description, f.Evidence)
	}
	fmt.Printf("\nSteps used: %d\n", result.StepCount)
}
