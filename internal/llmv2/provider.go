package llmv2

import "context"

// Provider is the abstraction every backend implements. Adapters convert
// between Request/Response and their SDK's union types; the rest of the
// library never sees vendor types.
type Provider interface {
	// Send issues a single, blocking generation. Streaming is intentionally
	// out of scope for this layer.
	Send(ctx context.Context, req Request) (Response, error)
}

// ModelType is the size class of the model to use. The provider adapter maps
// these abstract sizes to concrete vendor model IDs (small → haiku,
// medium → sonnet, large → opus for Anthropic).
type ModelType string

const (
	ModelSmall  ModelType = "small"
	ModelMedium ModelType = "medium"
	ModelLarge  ModelType = "large"
)

// ThinkingType selects the extended-thinking mode for providers that support
// it (e.g. Anthropic).
type ThinkingType int8

const (
	ThinkingDisabled ThinkingType = iota
	ThinkingEnabled
	ThinkingAdaptive
)

// ThinkingConfig configures extended thinking. BudgetTokens is the upper bound
// on tokens the model may spend reasoning before producing output; Anthropic
// requires it to be >= 1024 and < MaxTokens.
type ThinkingConfig struct {
	Type         ThinkingType
	BudgetTokens int
}

// ToolChoiceMode controls when the model is allowed (or required) to use tools.
type ToolChoiceMode string

const (
	ToolChoiceAuto                      ToolChoiceMode = "auto"                                // model decides (default)
	ToolChoiceAutoWithForcingToUseATool ToolChoiceMode = "auto_with_forcing_to_use_by_message" // model decides (default)
	ToolChoiceAny                       ToolChoiceMode = "any"                                 // must use a tool, model picks which
	ToolChoiceTool                      ToolChoiceMode = "tool"                                // must use the named tool
	ToolChoiceNone                      ToolChoiceMode = "none"                                // tools disabled for this turn
)

// ToolChoice tells the model how to handle tools on a turn. Use Mode==Tool
// together with Name to force a specific tool.
type ToolChoice struct {
	Mode ToolChoiceMode
	Name string // required when Mode == ToolChoiceTool
}

// Request is the provider-agnostic shape of a generation call.
type Request struct {
	Model     ModelType
	MaxTokens int

	// System is the system prompt as a sequence of blocks; per-block Cached
	// flags drive provider-side prompt caching.
	System []SystemBlock

	Messages []Message

	Tools      []ToolDefinition
	ToolChoice *ToolChoice

	Temperature *float64
	TopP        *float64
	StopWords   []string

	Thinking ThinkingConfig

	// CacheTools, when true, places a cache breakpoint at the end of the
	// tools list. Anthropic caches "tools+system+messages up to the marker",
	// so marking the end of tools effectively caches the whole tools block.
	CacheTools bool

	// AutoCache, when true, adds a top-level cache_control to the request
	// body for automatic prompt caching. The system automatically applies
	// the cache breakpoint to the last cacheable block.
	AutoCache bool
}

// Response is the provider-agnostic shape of a model reply.
type Response struct {
	ID         string
	Model      string
	Content    []ContentBlock
	StopReason StopReason
	Usage      Usage
}

// TextContent flattens all TextBlock children into a single string, ignoring
// thinking, tool-use, and other non-text blocks. Useful when you just want
// "the answer".
func (r *Response) TextContent() string {
	var out string
	for _, b := range r.Content {
		if tb, ok := b.(TextBlock); ok {
			out += tb.Text
		}
	}
	return out
}

// ToolUses returns every ToolUseBlock in the response in order.
func (r *Response) ToolUses() []ToolUseBlock {
	var uses []ToolUseBlock
	for _, b := range r.Content {
		if tu, ok := b.(ToolUseBlock); ok {
			uses = append(uses, tu)
		}
	}
	return uses
}
