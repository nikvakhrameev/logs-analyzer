package llmv2

import (
	"context"
	"errors"
	"fmt"
	"log"
)

// AgentStopReason explains why the agent loop returned.
type AgentStopReason string

const (
	AgentStopFinished      AgentStopReason = "finished"
	AgentStopMaxIterations AgentStopReason = "max_iterations"
	AgentStopMaxTokens     AgentStopReason = "max_tokens"
	AgentStopOther         AgentStopReason = "other"
	AgentInterruptedByTool AgentStopReason = "interrupted_by_tool"
)

// AgentOptions configures Run.
type AgentOptions struct {
	// MaxIterations caps the number of (model call, tool batch) cycles. Defaults to 10 when zero.
	MaxIterations int

	// OnIteration is called after every model response with the 0-based iteration index.
	OnIteration func(iter int, resp Response)

	// OnToolCall is called immediately before a tool is invoked.
	OnToolCall func(name, id string, input []byte)

	// OnToolResult is called after a tool completes. err is non-nil only for
	// unexpected handler failures (not ErrToolContentError, which is surfaced
	// to the model as an IsError result).
	OnToolResult func(name, id string, result ToolUseResultContentBlock, err error)
}

// AgentResult is the outcome of an agent run. History contains every message
// exchanged so callers can resume by feeding it back into a new RequestBuilder.
type AgentResult struct {
	FinalResponse Response
	Iterations    int
	History       []Message
	StopReason    AgentStopReason
	TotalUsage    Usage
}

// Run executes a tool-use loop until the model returns a non-tool-use stop
// reason or MaxIterations is reached. Tools are invoked synchronously in the
// order the model emitted them.
func (r *RequestBuilder) Run(ctx context.Context, opts AgentOptions) (*AgentResult, error) {
	base, err := r.build()
	if err != nil {
		return nil, fmt.Errorf("failed to build request: %w", err)
	}
	if opts.MaxIterations <= 0 {
		opts.MaxIterations = 10
	}
	
	registry := make(map[string]ToolDefinition, len(base.Tools))
	for _, t := range base.Tools {
		registry[t.Name()] = t
	}

	history := append([]Message(nil), base.Messages...)
	var lastResponse Response
	var totalUsage Usage

	for i := 0; i < opts.MaxIterations; i++ {
		if len(history) > 0 {
			for j := range history {
				history[j].Cached = false
			}
			history[len(history)-1].Cached = true
		}

		turn := base
		turn.Messages = history

		resp, err := r.provider.Send(ctx, turn)
		if err != nil {
			return nil, fmt.Errorf("iteration %d: %w", i, err)
		}
		lastResponse = resp
		totalUsage.Add(resp.Usage)
		if opts.OnIteration != nil {
			opts.OnIteration(i, resp)
		}

		for _, b := range resp.Content {
			switch v := b.(type) {
			case ThinkingBlock:
				log.Printf("[thinking] %s", v.Thinking)
			case RedactedThinkingBlock:
				log.Printf("[thinking] <redacted, %d bytes>", len(v.Data))
			case TextBlock:
				log.Printf("[assistant] %s", v.Text)
			}
		}

		history = append(history, Message{Role: RoleAssistant, Content: resp.Content})

		switch resp.StopReason {
		case StopToolUse:
			// continue to tool dispatch below
		case StopEndTurn, StopStopSequence:
			if base.ToolChoice != nil && base.ToolChoice.Mode == ToolChoiceAutoWithForcingToUseATool {
				history = append(history, NewUserText("YOU MUST USE AT LEAST ONE TOOL DEFINED IN THE LIST OF TOOLS"))
				continue
			}
			return &AgentResult{
				FinalResponse: resp,
				Iterations:    i + 1,
				History:       history,
				StopReason:    AgentStopFinished,
				TotalUsage:    totalUsage,
			}, nil
		case StopMaxTokens:
			return &AgentResult{
				FinalResponse: resp,
				Iterations:    i + 1,
				History:       history,
				StopReason:    AgentStopMaxTokens,
				TotalUsage:    totalUsage,
			}, nil
		default:
			return &AgentResult{
				FinalResponse: resp,
				Iterations:    i + 1,
				History:       history,
				StopReason:    AgentStopOther,
				TotalUsage:    totalUsage,
			}, nil
		}

		toolUses := resp.ToolUses()
		results := make([]ContentBlock, 0, len(toolUses))
		for _, tu := range toolUses {
			tool, ok := registry[tu.Name]
			if !ok {
				notFound := NewToolResultTextBlock(
					tu.ID, true,
					fmt.Sprintf("tool %q is not registered", tu.Name),
				)
				results = append(results, notFound)
				if opts.OnToolResult != nil {
					opts.OnToolResult(tu.Name, tu.ID, notFound, fmt.Errorf("tool %q not registered", tu.Name))
				}
				continue
			}

			if opts.OnToolCall != nil {
				opts.OnToolCall(tu.Name, tu.ID, tu.Input)
			}

			out, handleErr := tool.Handle(ctx, tu.ID, tu.Input)
			if opts.OnToolResult != nil {
				opts.OnToolResult(tu.Name, tu.ID, out, handleErr)
			}
			if handleErr != nil {
				if errors.Is(handleErr, ErrToolInterruptConversation) {
					return &AgentResult{
						FinalResponse: resp,
						Iterations:    i + 1,
						History:       history,
						StopReason:    AgentInterruptedByTool,
						TotalUsage:    totalUsage,
					}, nil
				}
				return nil, fmt.Errorf("tool %v handler: %w", tu.Name, handleErr)
			}
			results = append(results, out)
		}
		history = append(history, Message{Role: RoleUser, Content: results})
	}

	return &AgentResult{
		FinalResponse: lastResponse,
		Iterations:    opts.MaxIterations,
		History:       history,
		StopReason:    AgentStopMaxIterations,
		TotalUsage:    totalUsage,
	}, nil
}
