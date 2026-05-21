package llmv2

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/google/jsonschema-go/jsonschema"
	invjsonschema "github.com/invopop/jsonschema"
)

var (
	// ErrToolContentError can be returned by tool handler - it will be converted to tool result block with is_error=true and content=err.String()
	ErrToolContentError = errors.New("tool handler content error")
	// ErrToolInterruptConversation errors that tools can you to stop conversation.
	ErrToolInterruptConversation = errors.New("tool handler interrupt conversation")
)

// ToolDefinition is the type-erased view of a tool, used by the request and
// agent layers. Each Tool[T] satisfies ToolDefinition so a heterogeneous
// []ToolDefinition can be passed to the model while every handler stays
// strongly typed.
type ToolDefinition interface {
	Name() string
	Description() string
	// InputSchema returns the JSON Schema for the tool's input as a decoded
	// generic map. The map is shaped like a JSON Schema object (with "type",
	// "properties", "required", etc.); providers extract whichever subset they
	// need.
	InputSchema() map[string]any
	// Handle decodes raw input into the tool's concrete type, calls the typed
	// handler and returns its result block. A non-nil error is surfaced to the
	// agent loop, which converts it into an error tool_result.
	Handle(ctx context.Context, callID string, input json.RawMessage) (ToolUseResultContentBlock, error)
}

// Tool is a strongly-typed tool definition. The input type T must be a struct
// with json tags; the JSON Schema is derived from T on first use and cached
// alongside a resolved validator used by Handle.
type Tool[T any] struct {
	name        string
	description string
	handleFunc  func(ctx context.Context, callID string, input T) (ToolUseResultContentBlock, error)
	inputSchema map[string]any
	resolved    *jsonschema.Resolved
}

// NewTool constructs a Tool[T] with a typed handler. Handler must be non-nil;
// it is called with the decoded input on every tool invocation.
func NewTool[T any](
	name string,
	description string,
	handle func(ctx context.Context, callID string, input T) (ToolUseResultContentBlock, error),
) (*Tool[T], error) {
	t := &Tool[T]{
		name:        name,
		description: description,
		handleFunc:  handle,
	}

	if err := t.createSchemaCache(); err != nil {
		return nil, fmt.Errorf("failed to create input type json schema: %w", err)
	}

	return t, nil
}

// Name implements ToolDefinition.
func (t *Tool[T]) Name() string { return t.name }

// Description implements ToolDefinition.
func (t *Tool[T]) Description() string { return t.description }

func (t *Tool[T]) createSchemaCache() error {
	if t.inputSchema != nil {
		return nil
	}

	r := &invjsonschema.Reflector{
		// Anthropic expects inline schemas (no $ref / $defs).
		ExpandedStruct:            true,
		DoNotReference:            true,
		AllowAdditionalProperties: false,
	}
	var zero T
	s := r.Reflect(zero)
	// Strip the $schema field so payloads stay tidy; providers don't need it.
	s.Version = ""

	raw, err := json.Marshal(s)
	if err != nil {
		return fmt.Errorf("unable to marshal schema of type %T: %w", zero, err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return fmt.Errorf("unable to unmarshal schema of type %T: %w", zero, err)
	}
	t.inputSchema = decoded

	// Resolve a validator from the same JSON form so Handle can validate
	// incoming tool inputs without re-parsing the schema on every call.
	var validatorSchema jsonschema.Schema
	if err := json.Unmarshal(raw, &validatorSchema); err != nil {
		return fmt.Errorf("unable to unmarshal validation schema of type %T: %w", zero, err)
	}
	resolved, err := validatorSchema.Resolve(nil)
	if err != nil {
		return fmt.Errorf("unable to resolve validation schema of type %T: %w", zero, err)
	}
	t.resolved = resolved

	return nil
}

// InputSchema implements ToolDefinition. The schema is generated once from T
// via invopop/jsonschema and cached on the Tool instance.
func (t *Tool[T]) InputSchema() map[string]any {
	return t.inputSchema
}

// Handle implements ToolDefinition. An empty/null raw input is treated as the
// zero value of T. The typed input is then re-marshalled and validated against
// the cached JSON Schema; this also catches the empty-input case (a zero-value
// T missing required fields fails schema validation). A schema mismatch is
// surfaced to the model as an IsError tool_result so the agent loop can
// recover instead of bubbling up as a hard error.
func (t *Tool[T]) Handle(ctx context.Context, callID string, raw json.RawMessage) (ToolUseResultContentBlock, error) {
	if t.handleFunc == nil {
		return nil, fmt.Errorf("tool %q has no handler", t.name)
	}

	var input T
	if len(raw) > 0 && string(raw) != "null" {
		if err := json.Unmarshal(raw, &input); err != nil {
			return NewToolResultTextBlock(
				callID,
				true,
				fmt.Errorf("unmarshal tool input with provided json data: %w", err).Error(),
			), nil
		}
	}

	if err := t.validateInputSchema(input); err != nil {
		return NewToolResultTextBlock(callID, true, err.Error()), nil
	}

	res, err := t.handleFunc(ctx, callID, input)
	if err != nil {
		if errors.Is(err, ErrToolContentError) {
			return NewToolResultTextBlock(callID, true, err.Error()), nil
		}
		if errors.Is(err, ErrToolInterruptConversation) {
			return nil, err
		}
		return nil, fmt.Errorf("tool handler func: %w", err)
	}

	return res, nil
}

func (t *Tool[T]) validateInputSchema(input T) error {
	marshalled, err := json.Marshal(input)
	if err != nil {
		return fmt.Errorf("marshal tool input: %w", err)
	}
	var data any
	if err := json.Unmarshal(marshalled, &data); err != nil {
		return fmt.Errorf("unmarshal tool input to prepare for schema validation: %w", err)
	}
	if err := t.resolved.Validate(data); err != nil {
		return fmt.Errorf("input does not match schema: %w", err)
	}
	return nil
}

// ToolUseResultContentBlock is the sealed subset of ContentBlock that a tool
// handler is allowed to return. It mirrors the shape Anthropic accepts as the
// content of a tool_result block (text, image, or a list of those).
type ToolUseResultContentBlock interface {
	ContentBlock
	isToolUseResultContentBlock()
	// ResultMeta returns the tool_use ID this result responds to and whether
	// it is an error. Provider adapters use this to build the wire format.
	ResultMeta() (callID string, isError bool)
}

type toolUseResultContentBlock struct {
	CallID  string
	IsError bool
}

func newToolUseResultContentBlock(callID string, isError bool) toolUseResultContentBlock {
	return toolUseResultContentBlock{callID, isError}
}

func (t toolUseResultContentBlock) ResultMeta() (string, bool) {
	return t.CallID, t.IsError
}

func (toolUseResultContentBlock) isContentBlock()              {}
func (toolUseResultContentBlock) isToolUseResultContentBlock() {}

// ToolResultTextBlock is a plain-text tool output. IsError marks the result
// as a tool failure for the model.
type ToolResultTextBlock struct {
	Text string

	toolUseResultContentBlock
}

func NewToolResultTextBlock(callID string, isError bool, text string) ToolResultTextBlock {
	return ToolResultTextBlock{
		Text:                      text,
		toolUseResultContentBlock: newToolUseResultContentBlock(callID, isError),
	}
}

// ToolResultImageBlock is an image tool output.
type ToolResultImageBlock struct {
	Source ImageSource
	toolUseResultContentBlock
}

func NewToolResultImageBlock(callID string, isError bool, source ImageSource) ToolResultImageBlock {
	return ToolResultImageBlock{
		Source:                    source,
		toolUseResultContentBlock: newToolUseResultContentBlock(callID, isError),
	}
}

// ToolResultMultiBlock groups several result blocks (e.g. text plus an image)
// into one tool_result. The IsError flag and CacheControl apply to the
// containing tool_result, not to individual children.
type ToolResultMultiBlock struct {
	Blocks []ToolUseResultContentBlock
	toolUseResultContentBlock
}

func NewToolResultMultiBlock(callID string, isError bool, blocks []ToolUseResultContentBlock) ToolResultMultiBlock {
	return ToolResultMultiBlock{
		Blocks:                    blocks,
		toolUseResultContentBlock: newToolUseResultContentBlock(callID, isError),
	}
}
