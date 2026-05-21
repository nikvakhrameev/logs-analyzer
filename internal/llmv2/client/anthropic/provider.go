package anthropic

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"

	"github.com/anthropics/anthropic-sdk-go/packages/param"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/option"

	"github.com/nikvakhrameev/logs-analyzer/internal/llmv2"
)

// Config holds the provider settings.
type Config struct {
	BaseURL   string
	APIKey    string
	ModelsMap map[llmv2.ModelType]string
}

// Provider implements llmv2.Provider against the Anthropic Messages API.
type Provider struct {
	client   anthropic.Client
	modelMap map[llmv2.ModelType]anthropic.Model
}

// NewProvider creates a Provider with default model mappings:
//
//	small  → Claude Haiku 4.5
//	medium → Claude Sonnet 4.6
//	large  → Claude Opus 4.6
func NewProvider(cfg Config) *Provider {
	c := anthropic.NewClient(
		option.WithAPIKey(cfg.APIKey),
		option.WithBaseURL(cfg.BaseURL),
		option.WithMaxRetries(3),
		option.WithDebugLog(log.Default()),
	)
	return &Provider{
		client:   c,
		modelMap: cfg.ModelsMap,
	}
}

// Send implements llmv2.Provider.
func (p *Provider) Send(ctx context.Context, req llmv2.Request) (llmv2.Response, error) {
	params, err := p.toSDKParams(req)
	if err != nil {
		return llmv2.Response{}, &llmv2.Error{
			Kind:     llmv2.ErrInvalidRequest,
			Provider: "anthropic",
			Message:  err.Error(),
			Cause:    err,
		}
	}
	msg, err := p.client.Messages.New(ctx, params)
	if err != nil {
		return llmv2.Response{}, mapError(err)
	}
	return fromSDKMessage(msg), nil
}

// toSDKParams converts a llmv2.Request into SDK MessageNewParams.
func (p *Provider) toSDKParams(req llmv2.Request) (anthropic.MessageNewParams, error) {
	model, ok := p.modelMap[req.Model]
	if !ok {
		return anthropic.MessageNewParams{},
			fmt.Errorf("anthropic: unknown model type %q", req.Model)
	}

	params := anthropic.MessageNewParams{
		Model:     model,
		MaxTokens: int64(req.MaxTokens),
	}

	if req.AutoCache {
		params.CacheControl = anthropic.CacheControlEphemeralParam{Type: "ephemeral"}
	}

	// System blocks.
	if len(req.System) > 0 {
		sys := make([]anthropic.TextBlockParam, 0, len(req.System))
		for _, b := range req.System {
			tp := anthropic.TextBlockParam{Text: b.Text}
			if b.Cached {
				tp.CacheControl = anthropic.CacheControlEphemeralParam{
					Type: "ephemeral",
				}
			}
			sys = append(sys, tp)
		}
		params.System = sys
	}

	// Messages.
	msgs, err := p.toSDKMessages(req.Messages)
	if err != nil {
		return params, err
	}
	params.Messages = msgs

	// Tools.
	if len(req.Tools) > 0 {
		tools := make([]anthropic.ToolUnionParam, 0, len(req.Tools))
		for i, t := range req.Tools {
			tp, err := p.toSDKTool(t)
			if err != nil {
				return params, fmt.Errorf("tool %q: %w", t.Name(), err)
			}
			if req.CacheTools && i == len(req.Tools)-1 {
				tp.CacheControl = anthropic.NewCacheControlEphemeralParam()
			}
			tools = append(tools, anthropic.ToolUnionParam{OfTool: &tp})
		}
		params.Tools = tools
	}

	// Tool choice.
	if tc := req.ToolChoice; tc != nil {
		params.ToolChoice = p.toSDKToolChoice(*tc)
	}

	// Sampling.
	if req.Temperature != nil {
		params.Temperature = anthropic.Float(*req.Temperature)
	}
	if req.TopP != nil {
		params.TopP = anthropic.Float(*req.TopP)
	}
	if len(req.StopWords) > 0 {
		params.StopSequences = req.StopWords
	}

	// Thinking.
	if req.Thinking.Type != llmv2.ThinkingDisabled {
		params.Thinking = p.toSDKThinking(req.Thinking)
	}

	return params, nil
}

// toSDKMessages converts Message slices.
func (p *Provider) toSDKMessages(messages []llmv2.Message) ([]anthropic.MessageParam, error) {
	out := make([]anthropic.MessageParam, 0, len(messages))
	for _, m := range messages {
		blocks, err := p.toSDKContentBlocks(m.Content)
		if err != nil {
			return nil, err
		}
		if m.Cached && len(blocks) > 0 {
			setCacheControlOnLastBlock(&blocks[len(blocks)-1])
		}
		var role anthropic.MessageParamRole
		switch m.Role {
		case llmv2.RoleUser:
			role = anthropic.MessageParamRoleUser
		case llmv2.RoleAssistant:
			role = anthropic.MessageParamRoleAssistant
		default:
			return nil, fmt.Errorf("anthropic: unknown role %q", m.Role)
		}
		out = append(out, anthropic.MessageParam{Role: role, Content: blocks})
	}
	return out, nil
}

// toSDKContentBlocks converts ContentBlock variants to SDK content block unions.
func (p *Provider) toSDKContentBlocks(blocks []llmv2.ContentBlock) ([]anthropic.ContentBlockParamUnion, error) {
	out := make([]anthropic.ContentBlockParamUnion, 0, len(blocks))
	for _, b := range blocks {
		result, err := p.toSDKContentBlock(b)
		if err != nil {
			return nil, err
		}
		out = append(out, result)
	}
	return out, nil
}

// toSDKContentBlock dispatches a single ContentBlock to the correct SDK variant.
func (p *Provider) toSDKContentBlock(b llmv2.ContentBlock) (anthropic.ContentBlockParamUnion, error) {
	switch v := b.(type) {
	case *llmv2.TextBlock:
		return anthropic.ContentBlockParamUnion{
			OfText: &anthropic.TextBlockParam{Text: v.Text},
		}, nil
	case llmv2.TextBlock:
		return anthropic.ContentBlockParamUnion{
			OfText: &anthropic.TextBlockParam{Text: v.Text},
		}, nil

	case *llmv2.ImageBlock:
		return p.toSDKImageBlock(v.Source), nil
	case llmv2.ImageBlock:
		return p.toSDKImageBlock(v.Source), nil

	case *llmv2.ToolUseBlock:
		var input any
		if len(v.Input) > 0 {
			if err := json.Unmarshal(v.Input, &input); err != nil {
				return anthropic.ContentBlockParamUnion{},
					fmt.Errorf("tool_use %q input: %w", v.Name, err)
			}
		}
		return anthropic.ContentBlockParamUnion{
			OfToolUse: &anthropic.ToolUseBlockParam{
				ID:    v.ID,
				Name:  v.Name,
				Input: input,
			},
		}, nil
	case llmv2.ToolUseBlock:
		var input any
		if len(v.Input) > 0 {
			if err := json.Unmarshal(v.Input, &input); err != nil {
				return anthropic.ContentBlockParamUnion{},
					fmt.Errorf("tool_use %q input: %w", v.Name, err)
			}
		}
		return anthropic.ContentBlockParamUnion{
			OfToolUse: &anthropic.ToolUseBlockParam{
				ID:    v.ID,
				Name:  v.Name,
				Input: input,
			},
		}, nil

	case *llmv2.ThinkingBlock:
		return anthropic.ContentBlockParamUnion{
			OfThinking: &anthropic.ThinkingBlockParam{
				Thinking:  v.Thinking,
				Signature: v.Signature,
			},
		}, nil
	case llmv2.ThinkingBlock:
		return anthropic.ContentBlockParamUnion{
			OfThinking: &anthropic.ThinkingBlockParam{
				Thinking:  v.Thinking,
				Signature: v.Signature,
			},
		}, nil

	case *llmv2.RedactedThinkingBlock:
		return anthropic.ContentBlockParamUnion{
			OfRedactedThinking: &anthropic.RedactedThinkingBlockParam{Data: v.Data},
		}, nil
	case llmv2.RedactedThinkingBlock:
		return anthropic.ContentBlockParamUnion{
			OfRedactedThinking: &anthropic.RedactedThinkingBlockParam{Data: v.Data},
		}, nil

	case llmv2.ToolUseResultContentBlock:
		return p.toSDKToolResult(v)

	default:
		return anthropic.ContentBlockParamUnion{},
			fmt.Errorf("anthropic: unsupported content block %T", b)
	}
}

// toSDKToolResult converts a ToolUseResultContentBlock into a tool_result content block union.
func (p *Provider) toSDKToolResult(tr llmv2.ToolUseResultContentBlock) (anthropic.ContentBlockParamUnion, error) {
	callID, isError := tr.ResultMeta()

	switch v := tr.(type) {
	case llmv2.ToolResultTextBlock:
		return anthropic.ContentBlockParamUnion{
			OfToolResult: &anthropic.ToolResultBlockParam{
				ToolUseID: callID,
				Content: []anthropic.ToolResultBlockParamContentUnion{
					{OfText: &anthropic.TextBlockParam{Text: v.Text}},
				},
				IsError: anthropic.Bool(isError),
			},
		}, nil

	case llmv2.ToolResultImageBlock:
		img := p.toSDKImageContent(v.Source)
		return anthropic.ContentBlockParamUnion{
			OfToolResult: &anthropic.ToolResultBlockParam{
				ToolUseID: callID,
				Content:   []anthropic.ToolResultBlockParamContentUnion{img},
				IsError:   anthropic.Bool(isError),
			},
		}, nil

	case llmv2.ToolResultMultiBlock:
		content := make([]anthropic.ToolResultBlockParamContentUnion, 0, len(v.Blocks))
		for _, child := range v.Blocks {
			switch c := child.(type) {
			case llmv2.ToolResultTextBlock:
				content = append(content, anthropic.ToolResultBlockParamContentUnion{
					OfText: &anthropic.TextBlockParam{Text: c.Text},
				})
			case llmv2.ToolResultImageBlock:
				content = append(content, p.toSDKImageContent(c.Source))
			default:
				return anthropic.ContentBlockParamUnion{},
					fmt.Errorf("anthropic: unsupported tool result child %T", child)
			}
		}
		return anthropic.ContentBlockParamUnion{
			OfToolResult: &anthropic.ToolResultBlockParam{
				ToolUseID: callID,
				Content:   content,
				IsError:   anthropic.Bool(isError),
			},
		}, nil

	default:
		return anthropic.ContentBlockParamUnion{},
			fmt.Errorf("anthropic: unsupported tool result %T", tr)
	}
}

// setCacheControlOnLastBlock sets cache_control on the last content block of a message.
func setCacheControlOnLastBlock(block *anthropic.ContentBlockParamUnion) {
	cc := anthropic.NewCacheControlEphemeralParam()
	switch {
	case block.OfText != nil:
		block.OfText.CacheControl = cc
	case block.OfToolUse != nil:
		block.OfToolUse.CacheControl = cc
	case block.OfToolResult != nil:
		block.OfToolResult.CacheControl = cc
	}
}

// toSDKImageBlock builds a ContentBlockParamUnion for an image.
func (p *Provider) toSDKImageBlock(src llmv2.ImageSource) anthropic.ContentBlockParamUnion {
	return anthropic.ContentBlockParamUnion{
		OfImage: p.toSDKImageParam(src),
	}
}

// toSDKImageParam builds an ImageBlockParam from an ImageSource.
func (p *Provider) toSDKImageParam(src llmv2.ImageSource) *anthropic.ImageBlockParam {
	img := &anthropic.ImageBlockParam{}
	switch src.Type {
	case llmv2.ImageSourceBase64:
		img.Source = anthropic.ImageBlockParamSourceUnion{
			OfBase64: &anthropic.Base64ImageSourceParam{
				Data:      src.Data,
				MediaType: anthropic.Base64ImageSourceMediaType(src.MediaType),
			},
		}
	case llmv2.ImageSourceURL:
		img.Source = anthropic.ImageBlockParamSourceUnion{
			OfURL: &anthropic.URLImageSourceParam{URL: src.URL},
		}
	}
	return img
}

// toSDKImageContent builds a ToolResultBlockParamContentUnion for an image.
func (p *Provider) toSDKImageContent(src llmv2.ImageSource) anthropic.ToolResultBlockParamContentUnion {
	switch src.Type {
	case llmv2.ImageSourceBase64:
		return anthropic.ToolResultBlockParamContentUnion{
			OfImage: &anthropic.ImageBlockParam{
				Source: anthropic.ImageBlockParamSourceUnion{
					OfBase64: &anthropic.Base64ImageSourceParam{
						Data:      src.Data,
						MediaType: anthropic.Base64ImageSourceMediaType(src.MediaType),
					},
				},
			},
		}
	case llmv2.ImageSourceURL:
		return anthropic.ToolResultBlockParamContentUnion{
			OfImage: &anthropic.ImageBlockParam{
				Source: anthropic.ImageBlockParamSourceUnion{
					OfURL: &anthropic.URLImageSourceParam{URL: src.URL},
				},
			},
		}
	default:
		return anthropic.ToolResultBlockParamContentUnion{}
	}
}

// toSDKTool converts a ToolDefinition into an SDK ToolParam.
func (p *Provider) toSDKTool(t llmv2.ToolDefinition) (anthropic.ToolParam, error) {
	schema := t.InputSchema()
	if typ, _ := schema["type"].(string); typ != "" && typ != "object" {
		return anthropic.ToolParam{},
			fmt.Errorf("tool input schema type must be object, got %q", typ)
	}

	var props map[string]any
	if p, ok := schema["properties"].(map[string]any); ok {
		props = p
	}
	var required []string
	if r, ok := schema["required"].([]any); ok {
		required = make([]string, 0, len(r))
		for _, item := range r {
			if s, ok := item.(string); ok {
				required = append(required, s)
			}
		}
	}

	return anthropic.ToolParam{
		Name:        t.Name(),
		Description: anthropic.String(t.Description()),
		Strict:      param.NewOpt(true),
		InputSchema: anthropic.ToolInputSchemaParam{
			Properties:  props,
			Required:    required,
			ExtraFields: map[string]any{"additionalProperties": false},
		},
	}, nil
}

// toSDKToolChoice maps ToolChoice modes to the SDK union.
func (p *Provider) toSDKToolChoice(tc llmv2.ToolChoice) anthropic.ToolChoiceUnionParam {
	switch tc.Mode {
	case llmv2.ToolChoiceAny:
		return anthropic.ToolChoiceUnionParam{
			OfAny: &anthropic.ToolChoiceAnyParam{},
		}
	case llmv2.ToolChoiceNone:
		return anthropic.ToolChoiceUnionParam{
			OfNone: &anthropic.ToolChoiceNoneParam{},
		}
	case llmv2.ToolChoiceTool:
		return anthropic.ToolChoiceUnionParam{
			OfTool: &anthropic.ToolChoiceToolParam{Name: tc.Name},
		}
	case llmv2.ToolChoiceAuto, llmv2.ToolChoiceAutoWithForcingToUseATool:
		return anthropic.ToolChoiceUnionParam{
			OfAuto: &anthropic.ToolChoiceAutoParam{},
		}
	default:
		return anthropic.ToolChoiceUnionParam{
			OfAuto: &anthropic.ToolChoiceAutoParam{},
		}
	}
}

// toSDKThinking maps ThinkingConfig to the SDK union.
func (p *Provider) toSDKThinking(tc llmv2.ThinkingConfig) anthropic.ThinkingConfigParamUnion {
	switch tc.Type {
	case llmv2.ThinkingEnabled:
		return anthropic.ThinkingConfigParamUnion{
			OfEnabled: &anthropic.ThinkingConfigEnabledParam{
				BudgetTokens: int64(tc.BudgetTokens),
			},
		}
	case llmv2.ThinkingAdaptive:
		return anthropic.ThinkingConfigParamUnion{
			OfAdaptive: &anthropic.ThinkingConfigAdaptiveParam{},
		}
	default:
		disabled := anthropic.NewThinkingConfigDisabledParam()
		return anthropic.ThinkingConfigParamUnion{
			OfDisabled: &disabled,
		}
	}
}

// fromSDKMessage maps an SDK response into the typed Response.
func fromSDKMessage(msg *anthropic.Message) llmv2.Response {
	resp := llmv2.Response{
		ID:         msg.ID,
		Model:      string(msg.Model),
		StopReason: mapStopReason(msg.StopReason),
		Usage: llmv2.Usage{
			InputTokens:              int(msg.Usage.InputTokens),
			OutputTokens:             int(msg.Usage.OutputTokens),
			CacheCreationInputTokens: int(msg.Usage.CacheCreationInputTokens),
			CacheReadInputTokens:     int(msg.Usage.CacheReadInputTokens),
		},
	}
	resp.Content = make([]llmv2.ContentBlock, 0, len(msg.Content))
	for _, b := range msg.Content {
		switch v := b.AsAny().(type) {
		case anthropic.TextBlock:
			resp.Content = append(resp.Content, llmv2.TextBlock{Text: v.Text})
		case anthropic.ToolUseBlock:
			resp.Content = append(resp.Content, llmv2.ToolUseBlock{
				ID:    v.ID,
				Name:  v.Name,
				Input: json.RawMessage(v.Input),
			})
		case anthropic.ThinkingBlock:
			resp.Content = append(resp.Content, llmv2.ThinkingBlock{
				Thinking:  v.Thinking,
				Signature: v.Signature,
			})
		case anthropic.RedactedThinkingBlock:
			resp.Content = append(resp.Content, llmv2.RedactedThinkingBlock{
				Data: v.Data,
			})
		}
	}
	return resp
}

func mapStopReason(s anthropic.StopReason) llmv2.StopReason {
	switch s {
	case anthropic.StopReasonEndTurn:
		return llmv2.StopEndTurn
	case anthropic.StopReasonToolUse:
		return llmv2.StopToolUse
	case anthropic.StopReasonMaxTokens:
		return llmv2.StopMaxTokens
	case anthropic.StopReasonStopSequence:
		return llmv2.StopStopSequence
	case anthropic.StopReasonRefusal:
		return llmv2.StopRefusal
	default:
		return llmv2.StopEndTurn
	}
}

func mapError(err error) error {
	var apiErr *anthropic.Error
	if errors.As(err, &apiErr) {
		kind := classifyHTTPStatus(apiErr.StatusCode)
		// Context-length errors come back as 400 with "invalid_request_error"
		// and a body mentioning "prompt is too long". Refine the kind so
		// callers can distinguish from malformed-request 400s.
		if kind == llmv2.ErrInvalidRequest && isContextLengthError(apiErr) {
			kind = llmv2.ErrContextLength
		}
		return &llmv2.Error{
			Kind:     kind,
			Provider: "anthropic",
			Status:   apiErr.StatusCode,
			Message:  apiErr.Error(),
			Cause:    err,
		}
	}
	return &llmv2.Error{
		Kind:     llmv2.ErrUnknown,
		Provider: "anthropic",
		Message:  err.Error(),
		Cause:    err,
	}
}

func isContextLengthError(apiErr *anthropic.Error) bool {
	raw := apiErr.RawJSON()
	return strings.Contains(raw, "prompt is too long") ||
		strings.Contains(raw, "context_window")
}

func classifyHTTPStatus(status int) llmv2.ErrorKind {
	switch status {
	case http.StatusUnauthorized:
		return llmv2.ErrAuth
	case http.StatusForbidden:
		return llmv2.ErrPermission
	case http.StatusNotFound:
		return llmv2.ErrNotFound
	case http.StatusRequestTimeout:
		return llmv2.ErrTimeout
	case http.StatusTooManyRequests:
		return llmv2.ErrRateLimit
	case 529:
		return llmv2.ErrOverloaded
	}
	if status >= 500 {
		return llmv2.ErrServer
	}
	if status >= 400 {
		return llmv2.ErrInvalidRequest
	}
	return llmv2.ErrUnknown
}
