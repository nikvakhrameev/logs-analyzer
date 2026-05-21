package llmv2

import (
	"encoding/json"
)

// Role identifies who produced a message.
type Role string

const (
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
)

// SystemBlock is one block of the system prompt. Cached marks the end of the
// block as a cache breakpoint (Anthropic ephemeral cache). System blocks are
// not ContentBlocks: they sit in Request.System rather than inside a Message.
type SystemBlock struct {
	Text   string
	Cached bool
}

// NewSystemBlock builds a SystemBlock.
func NewSystemBlock(text string, cached bool) SystemBlock {
	return SystemBlock{Text: text, Cached: cached}
}

// ContentBlock is a sealed interface: only types in this package implement it.
// Use a type switch to inspect concrete variants returned by a Provider.
type ContentBlock interface {
	isContentBlock()
}

// contentBlock is the common embedded marker that satisfies ContentBlock for
// every concrete variant. It is a zero-sized value type so embedding it costs
// nothing and providers (or users, when applicable) can build variants with a
// plain struct literal — no constructor needed for the marker.
type contentBlock struct{}

func (contentBlock) isContentBlock() {}

// TextBlock is plain text content.
type TextBlock struct {
	Text string
	contentBlock
}

// NewTextBlock builds a TextBlock.
func NewTextBlock(text string) *TextBlock {
	return &TextBlock{Text: text}
}

// ImageSourceType selects how image data is supplied.
type ImageSourceType string

const (
	ImageSourceBase64 ImageSourceType = "base64"
	ImageSourceURL    ImageSourceType = "url"
)

// ImageSource describes an image input. For Base64, Data holds the raw
// base64-encoded payload and MediaType is e.g. "image/png". For URL, URL is
// the public address and MediaType may be empty.
type ImageSource struct {
	Type      ImageSourceType
	MediaType string
	Data      string // base64-encoded payload (Type == Base64)
	URL       string // (Type == URL)
}

// ImageBlock is an image input.
type ImageBlock struct {
	Source ImageSource
	contentBlock
}

// NewImageBlock builds an ImageBlock.
func NewImageBlock(source ImageSource) *ImageBlock {
	return &ImageBlock{Source: source}
}

// ToolUseBlock is emitted by the assistant when it wants a tool invoked.
// Input is the raw JSON arguments; decode via Tool[T].Handle or json.Unmarshal.
type ToolUseBlock struct {
	ID    string
	Name  string
	Input json.RawMessage
	contentBlock
}

// NewToolUseBlock builds a ToolUseBlock.
func NewToolUseBlock(id, name string, input json.RawMessage) *ToolUseBlock {
	return &ToolUseBlock{ID: id, Name: name, Input: input}
}

// ThinkingBlock holds Claude's extended-thinking output. Produced by providers
// in responses; users do not construct these. Inspect via type assertion on
// Response.Content. Signature must be preserved verbatim when echoed back to
// the model or the provider will reject the request.
type ThinkingBlock struct {
	Thinking  string
	Signature string
	contentBlock
}

// RedactedThinkingBlock is an opaque, encrypted thinking block that the
// provider asks us to echo back without inspection. Produced by providers;
// users do not construct these.
type RedactedThinkingBlock struct {
	Data string
	contentBlock
}

// Message is one turn in a conversation.
type Message struct {
	Role    Role
	Content []ContentBlock
	Cached  bool
}

// NewUserText is a convenience constructor for a user text turn.
func NewUserText(text string) Message {
	return Message{Role: RoleUser, Content: []ContentBlock{NewTextBlock(text)}}
}

// NewAssistantText is a convenience constructor for an assistant text turn.
func NewAssistantText(text string) Message {
	return Message{Role: RoleAssistant, Content: []ContentBlock{NewTextBlock(text)}}
}

// StopReason indicates why generation stopped.
type StopReason string

const (
	StopEndTurn      StopReason = "end_turn"
	StopToolUse      StopReason = "tool_use"
	StopMaxTokens    StopReason = "max_tokens"
	StopStopSequence StopReason = "stop_sequence"
	StopRefusal      StopReason = "refusal"
)

// Usage reports token accounting. Cache fields are populated by providers
// that support prompt caching.
type Usage struct {
	InputTokens              int
	OutputTokens             int
	CacheCreationInputTokens int
	CacheReadInputTokens     int
}

func (u *Usage) Add(other Usage) {
	u.InputTokens += other.InputTokens
	u.OutputTokens += other.OutputTokens
	u.CacheCreationInputTokens += other.CacheCreationInputTokens
	u.CacheReadInputTokens += other.CacheReadInputTokens
}