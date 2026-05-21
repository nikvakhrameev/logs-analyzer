package parser

import (
	"context"
	"errors"
	"fmt"
	"log"

	"github.com/nikvakhrameev/logs-analyzer/internal/llmv2"
)

// UserIO is the interface the Parser uses to ask the user clarifying questions
// and collect their replies. Implementations can use stdin, a web socket, or
// any other transport.
type UserIO interface {
	Ask(question string) string
}

// Parser runs a clarification loop with the LLM to extract a structured
// ParsedRequest from a free-form user query. It exposes two tools to the
// model: ask_user to gather missing information and submit_parsed_request to
// finalise the result.
type Parser struct {
	provider     llmv2.Provider
	systemPrompt string
	knowledge    string
	userIO       UserIO
	maxRounds    int
	maxTokens    int

	// captured holds the ParsedRequest provided by the model via submitTool.
	// It is set exactly once, inside the tool handler closure.
	captured *ParsedRequest
}

// New constructs a Parser. All parameters are required; an error is returned
// only when validation of the internal tool schemas fails at construction time.
func New(provider llmv2.Provider, systemPrompt, knowledge string,
	userIO UserIO, maxRounds, maxTokens int) (*Parser, error) {
	if provider == nil {
		return nil, errors.New("parser: provider must not be nil")
	}
	if userIO == nil {
		return nil, errors.New("parser: userIO must not be nil")
	}
	if maxRounds <= 0 {
		return nil, errors.New("parser: maxRounds must be > 0")
	}
	if maxTokens <= 0 {
		return nil, errors.New("parser: maxTokens must be > 0")
	}
	return &Parser{
		provider:     provider,
		systemPrompt: systemPrompt,
		knowledge:    knowledge,
		userIO:       userIO,
		maxRounds:    maxRounds,
		maxTokens:    maxTokens,
	}, nil
}

// Run executes the clarification loop for userQuery and returns the structured
// ParsedRequest once the model calls submit_parsed_request.
//
// Errors are returned when:
//   - the tool schema build fails (construction-time, surfaced here for
//     safety)
//   - the agent loop terminates without the model calling submitTool
//     (i.e. max iterations exhausted or unexpected stop reason)
//   - the underlying provider returns an error
func (p *Parser) Run(ctx context.Context, userQuery string) (*ParsedRequest, error) {
	// Reset captured result so Run is re-entrant on the same Parser instance.
	p.captured = nil

	// --- askUserTool ---
	type askUserInput struct {
		Question string `json:"question" jsonschema:"required" jsonschema_description:"A single clarifying question to ask the user. Phrase it so a short free-form answer is enough."`
	}

	askUserTool, err := llmv2.NewTool[askUserInput](
		"ask_user",
		"Ask the user a single clarifying question and receive their answer.",
		func(ctx context.Context, callID string, input askUserInput) (llmv2.ToolUseResultContentBlock, error) {
			answer := p.userIO.Ask(input.Question)
			return llmv2.NewToolResultTextBlock(callID, false, answer), nil
		},
	)
	if err != nil {
		return nil, fmt.Errorf("parser: build ask_user tool: %w", err)
	}

	// --- submitTool ---
	submitTool, err := llmv2.NewTool[ParsedRequest](
		"submit_parsed_request",
		"Finalize parsing and stop the conversation.",
		func(ctx context.Context, callID string, input ParsedRequest) (llmv2.ToolUseResultContentBlock, error) {
			if err := input.Validate(); err != nil {
				return llmv2.NewToolResultTextBlock(callID, true, err.Error()), nil
			}
			cp := input
			p.captured = &cp
			return nil, llmv2.ErrToolInterruptConversation
		},
	)
	if err != nil {
		return nil, fmt.Errorf("parser: build submit_parsed_request tool: %w", err)
	}

	logIter := func(iter int, resp llmv2.Response) {
		log.Printf("[parser] iteration %d: stop=%s tokens(in=%d out=%d)",
			iter, resp.StopReason, resp.Usage.InputTokens, resp.Usage.OutputTokens)
	}
	logCall := func(name, id string, input []byte) {
		log.Printf("[parser] tool call: %s id=%s input=%s", name, id, string(input))
	}
	logResult := func(name, id string, result llmv2.ToolUseResultContentBlock, err error) {
		if err != nil {
			log.Printf("[parser] tool result error: %s id=%s err=%v", name, id, err)
			return
		}
		if tb, ok := result.(llmv2.ToolResultTextBlock); ok {
			log.Printf("[parser] tool result: %s id=%s text=%s", name, id, tb.Text)
		}
	}

	agentResult, err := llmv2.NewRequest(p.provider).
		Model(llmv2.ModelMedium).
		MaxTokens(p.maxTokens).
		ThinkingAdaptive().
		SystemCached(p.systemPrompt).
		//SystemCached(p.knowledge).
		ToolsSet(true, askUserTool, submitTool).
		UserText(userQuery).
		Run(ctx, llmv2.AgentOptions{
			MaxIterations: p.maxRounds,
			OnIteration:   logIter,
			OnToolCall:    logCall,
			OnToolResult:  logResult,
		})
	if err != nil {
		return nil, fmt.Errorf("parser: agent run: %w", err)
	}

	if agentResult.StopReason != llmv2.AgentInterruptedByTool {
		return nil, fmt.Errorf("parser: agent stopped with reason %q without submitting a result (iterations=%d)",
			agentResult.StopReason, agentResult.Iterations)
	}

	if p.captured == nil {
		return nil, errors.New("parser: submit_parsed_request was not called despite AgentInterruptedByTool")
	}

	return p.captured, nil
}
