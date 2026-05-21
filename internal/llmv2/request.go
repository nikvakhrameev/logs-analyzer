package llmv2

import (
	"context"
	"errors"
	"fmt"
)

// NewRequest starts a new fluent builder. Use WithProvider(Model, MaxTokens, ...)
// to build the request; Provider is required.
func NewRequest(provider Provider) *RequestBuilder {
	return &RequestBuilder{provider: provider}
}

// RequestBuilder accumulates request fields via chained calls. It owns its own
// error so callers write fluent chains and check err once at the terminal
// Send/Run rather than after every step.
type RequestBuilder struct {
	provider Provider

	model       ModelType
	maxTokens   int
	system      []SystemBlock
	messages    []Message
	tools       []ToolDefinition
	toolChoice  *ToolChoice
	temperature *float64
	topP        *float64
	stop        []string
	thinking    ThinkingConfig
	cacheTools  bool
	autoCache   bool

	err error
}

// fail records the first error; subsequent failures are ignored to keep the
// builder chainable without panics.
func (r *RequestBuilder) fail(err error) {
	if r.err == nil {
		r.err = err
	}
}

// Model sets the model type. Required.
func (r *RequestBuilder) Model(m ModelType) *RequestBuilder {
	r.model = m
	return r
}

// MaxTokens sets the upper bound on generated tokens. Required.
func (r *RequestBuilder) MaxTokens(n int) *RequestBuilder {
	r.maxTokens = n
	return r
}

// System appends a plain (uncached) system text block. Call multiple times
// to compose a multi-block system prompt.
func (r *RequestBuilder) System(text string) *RequestBuilder {
	r.system = append(r.system, SystemBlock{Text: text})
	return r
}

// SystemCached appends a system text block followed by a cache breakpoint.
func (r *RequestBuilder) SystemCached(text string) *RequestBuilder {
	r.system = append(r.system, SystemBlock{Text: text, Cached: true})
	return r
}

// UserText appends a user turn containing a single text block.
func (r *RequestBuilder) UserText(text string) *RequestBuilder {
	r.messages = append(r.messages, NewUserText(text))
	return r
}

// UserBlocks appends a user turn with arbitrary content blocks.
func (r *RequestBuilder) UserBlocks(blocks ...ContentBlock) *RequestBuilder {
	if len(blocks) == 0 {
		r.fail(errors.New("UserBlocks: at least one block required"))
		return r
	}
	r.messages = append(r.messages, Message{Role: RoleUser, Content: blocks})
	return r
}

// UserImageBase64 appends a user turn containing one image (base64).
func (r *RequestBuilder) UserImageBase64(mediaType, data string) *RequestBuilder {
	return r.UserBlocks(ImageBlock{Source: ImageSource{
		Type: ImageSourceBase64, MediaType: mediaType, Data: data,
	}})
}

// UserImageURL appends a user turn containing one image referenced by URL.
func (r *RequestBuilder) UserImageURL(url string) *RequestBuilder {
	return r.UserBlocks(ImageBlock{Source: ImageSource{
		Type: ImageSourceURL, URL: url,
	}})
}

// AssistantText appends an assistant turn with a single text block. Useful
// for prefilling responses or replaying conversation history.
func (r *RequestBuilder) AssistantText(text string) *RequestBuilder {
	r.messages = append(r.messages, NewAssistantText(text))
	return r
}

// Message appends a pre-built Message. Useful for replaying agent history.
func (r *RequestBuilder) Message(m Message) *RequestBuilder {
	r.messages = append(r.messages, m)
	return r
}

// Messages appends several messages in order.
func (r *RequestBuilder) Messages(ms ...Message) *RequestBuilder {
	r.messages = append(r.messages, ms...)
	return r
}

func (r *RequestBuilder) ToolsSet(cacheTools bool, tools ...ToolDefinition) *RequestBuilder {
	for _, tool := range tools {
		r.Tool(tool)
	}
	r.ToolChoice(ToolChoice{Mode: ToolChoiceAutoWithForcingToUseATool})
	if cacheTools {
		r.CacheTools()
	}
	return r
}

// Tool registers a tool definition.
func (r *RequestBuilder) Tool(t ToolDefinition) *RequestBuilder {
	if t == nil {
		r.fail(errors.New("Tool: nil ToolDefinition"))
		return r
	}
	r.tools = append(r.tools, t)
	return r
}

// ToolChoice sets how the model is to use tools on this turn.
func (r *RequestBuilder) ToolChoice(tc ToolChoice) *RequestBuilder {
	r.toolChoice = &tc
	return r
}

// CacheTools places a cache breakpoint after the tools list.
func (r *RequestBuilder) CacheTools() *RequestBuilder {
	r.cacheTools = true
	return r
}

// AutoCache enables top-level automatic prompt caching. The system
// automatically applies the cache breakpoint to the last cacheable block.
func (r *RequestBuilder) AutoCache() *RequestBuilder {
	r.autoCache = true
	return r
}

// Temperature sets sampling temperature.
func (r *RequestBuilder) Temperature(t float64) *RequestBuilder {
	r.temperature = &t
	return r
}

// TopP sets nucleus sampling.
func (r *RequestBuilder) TopP(p float64) *RequestBuilder {
	r.topP = &p
	return r
}

// Stop sets stop sequences.
func (r *RequestBuilder) Stop(seq ...string) *RequestBuilder {
	r.stop = append(r.stop, seq...)
	return r
}

// Thinking enables extended thinking with the given budget.
func (r *RequestBuilder) Thinking(budgetTokens int) *RequestBuilder {
	r.thinking = ThinkingConfig{Type: ThinkingEnabled, BudgetTokens: budgetTokens}
	return r
}

// ThinkingAdaptive enables adaptive extended thinking with the given budget.
func (r *RequestBuilder) ThinkingAdaptive() *RequestBuilder {
	r.thinking = ThinkingConfig{Type: ThinkingAdaptive}
	return r
}

// build validates and snapshots the accumulated state into a Request.
func (r *RequestBuilder) build() (Request, error) {
	if r.err != nil {
		return Request{}, r.err
	}
	if r.provider == nil {
		return Request{}, errors.New("llmv2: Provider is required")
	}
	if r.model == "" {
		return Request{}, errors.New("llmv2: Model is required")
	}
	if r.maxTokens <= 0 {
		return Request{}, errors.New("llmv2: MaxTokens must be > 0")
	}
	if r.thinking.Type == ThinkingEnabled {
		if r.thinking.BudgetTokens < 1024 {
			return Request{}, errors.New("llmv2: thinking budget must be >= 1024")
		}
		if r.thinking.BudgetTokens >= r.maxTokens {
			return Request{}, fmt.Errorf("llmv2: thinking budget (%d) must be < MaxTokens (%d)",
				r.thinking.BudgetTokens, r.maxTokens)
		}
	}
	if r.toolChoice != nil && r.toolChoice.Mode == ToolChoiceTool && r.toolChoice.Name == "" {
		return Request{}, errors.New("llmv2: ToolChoice{Mode: Tool} requires Name")
	}

	req := Request{
		Model:       r.model,
		MaxTokens:   r.maxTokens,
		System:      append([]SystemBlock(nil), r.system...),
		Messages:    append([]Message(nil), r.messages...),
		Tools:       append([]ToolDefinition(nil), r.tools...),
		ToolChoice:  r.toolChoice,
		Temperature: r.temperature,
		TopP:        r.topP,
		StopWords:   append([]string(nil), r.stop...),
		Thinking:    r.thinking,
		CacheTools:  r.cacheTools,
		AutoCache:   r.autoCache,
	}
	return req, nil
}

// Send executes the request once and returns the raw response.
func (r *RequestBuilder) Send(ctx context.Context) (Response, error) {
	req, err := r.build()
	if err != nil {
		return Response{}, err
	}
	return r.provider.Send(ctx, req)
}
