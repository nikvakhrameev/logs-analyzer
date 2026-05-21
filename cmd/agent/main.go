package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/nikvakhrameev/logs-analyzer/internal/agent/knowledge"
	"github.com/nikvakhrameev/logs-analyzer/internal/agent/orchestrator"
	"github.com/nikvakhrameev/logs-analyzer/internal/agent/parser"
	"github.com/nikvakhrameev/logs-analyzer/internal/agent/search"
	"github.com/nikvakhrameev/logs-analyzer/internal/config"
	"github.com/nikvakhrameev/logs-analyzer/internal/grafana"
	"github.com/nikvakhrameev/logs-analyzer/internal/llmv2"
	"github.com/nikvakhrameev/logs-analyzer/internal/llmv2/client/anthropic"
	"github.com/nikvakhrameev/logs-analyzer/internal/utils"
)

const (
	parserSystemPromptPath = "prompts/prompt_parser_system.md"
	searchSystemPromptPath = "prompts/search_planner_system.md"
	businessKnowledgePath  = "prompts/business_knowledge.md"
	investigationsSaveDir  = "completed_investigations"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := utils.LoadDevEnv(); err != nil {
		log.Fatal(err)
	}

	cfg, err := config.LoadFromEnv()
	if err != nil {
		log.Fatal(err)
	}

	provider := anthropic.NewProvider(anthropic.Config{
		BaseURL: cfg.LLM.BaseURL,
		APIKey:  cfg.LLM.APIKey,
		ModelsMap: map[llmv2.ModelType]string{
			llmv2.ModelSmall:  cfg.LLM.ModelSmall,
			llmv2.ModelMedium: cfg.LLM.ModelMedium,
			llmv2.ModelLarge:  cfg.LLM.ModelLarge,
		},
	})

	business, err := knowledge.Load(businessKnowledgePath)
	if err != nil {
		log.Fatal(err)
	}

	parserPrompt, err := os.ReadFile(parserSystemPromptPath)
	if err != nil {
		log.Fatal(err)
	}
	searchPrompt, err := os.ReadFile(searchSystemPromptPath)
	if err != nil {
		log.Fatal(err)
	}

	gfx, err := grafana.NewClient(cfg.Grafana.ToGrafanaConfig())
	if err != nil {
		log.Fatal(err)
	}

	scanner := bufio.NewScanner(os.Stdin)
	userIO := parser.NewStdinUserIO(scanner, os.Stdout)

	p, err := parser.New(provider, string(parserPrompt), business, userIO, 10, cfg.Parser.MaxTokens)
	if err != nil {
		log.Fatal(err)
	}

	s, err := search.New(provider, gfx, string(searchPrompt), business, search.Config{
		LogStreamSelector: cfg.Search.LogStreamSelector,
		MaxSteps:          cfg.Search.MaxSteps,
		LogTokenBudget:    cfg.Search.LogTokenBudget,
		MaxTokens:         cfg.Search.MaxTokens,
	})
	if err != nil {
		log.Fatal(err)
	}

	orch := orchestrator.New(p, s, investigationsSaveDir)

	fmt.Println("Enter your query (press Enter twice to submit):")
	query := readMultiline(scanner)
	if query == "" {
		log.Fatal("empty query")
	}

	if err := orch.Run(ctx, query); err != nil {
		if errors.Is(err, context.Canceled) {
			return
		}
		log.Fatal(err)
	}
}

// readMultiline collects lines from scanner until two consecutive blank lines
// are encountered (so single blank lines inside the query are preserved).
func readMultiline(scanner *bufio.Scanner) string {
	var lines []string
	blankRun := 0
	for scanner.Scan() {
		line := scanner.Text()
		if strings.TrimSpace(line) == "" {
			blankRun++
			if blankRun >= 2 {
				break
			}
			lines = append(lines, line)
			continue
		}
		blankRun = 0
		lines = append(lines, line)
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}
