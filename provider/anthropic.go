package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/option"
	"github.com/anthropics/anthropic-sdk-go/packages/ssestream"

	"github.com/nauticana/scout/contract"
	"github.com/nauticana/scout/domain"
)

// Anthropic invokes the Messages API with tool use and native structured
// output. Text only: image and video are served by providers that implement
// contract.MediaProvider.
type Anthropic struct {
	APIKey string
	// Temperature is sent only when set; nil leaves sampling to the model, which is
	// the only form models without sampling support accept.
	Temperature *float64
}

var _ contract.ModelProvider = (*Anthropic)(nil)

func (p *Anthropic) Generate(ctx context.Context, selection domain.ModelSelection, request domain.ModelRequest) (domain.ModelResult, error) {
	if p.APIKey == "" {
		return domain.ModelResult{}, fmt.Errorf("%w: anthropic API key is not set", domain.ErrNotReady)
	}
	params, err := p.messageParams(selection, request)
	if err != nil {
		return domain.ModelResult{}, err
	}
	client := anthropic.NewClient(option.WithAPIKey(p.APIKey))
	resp, err := client.Messages.New(ctx, params)
	if err != nil {
		return domain.ModelResult{}, fmt.Errorf("anthropic Messages.New: %w", err)
	}
	return anthropicResult(resp, request)
}

func (p *Anthropic) listModels(ctx context.Context) ([]string, error) {
	if p.APIKey == "" {
		return nil, fmt.Errorf("%w: anthropic API key is not set", domain.ErrNotReady)
	}
	client := anthropic.NewClient(option.WithAPIKey(p.APIKey))
	var ids []string
	pages := client.Models.ListAutoPaging(ctx, anthropic.ModelListParams{})
	for pages.Next() {
		ids = append(ids, pages.Current().ID)
	}
	if err := pages.Err(); err != nil {
		return nil, fmt.Errorf("anthropic Models.List: %w", err)
	}
	return ids, nil
}

func (p *Anthropic) messageParams(selection domain.ModelSelection, request domain.ModelRequest) (anthropic.MessageNewParams, error) {
	if err := checkOutputMode(AnthropicProviderID, request.Output); err != nil {
		return anthropic.MessageNewParams{}, err
	}
	if err := request.Search.Validate(); err != nil {
		return anthropic.MessageNewParams{}, err
	}
	if err := checkMedia(AnthropicProviderID, request, domain.CapabilityImageInput); err != nil {
		return anthropic.MessageNewParams{}, err
	}
	params := anthropic.MessageNewParams{
		Model:     anthropic.Model(selection.Model),
		MaxTokens: maxOutputTokens(request),
	}
	if temperature := sampling(p.Temperature, request); temperature != nil {
		params.Temperature = anthropic.Float(*temperature)
	}
	if len(request.Instructions) > 0 {
		params.System = []anthropic.TextBlockParam{{Text: string(request.Instructions)}}
		if request.PromptCache {
			params.System[0].CacheControl = anthropic.NewCacheControlEphemeralParam()
		}
	}
	for _, message := range conversation(request) {
		params.Messages = append(params.Messages, anthropicMessage(message))
	}
	for _, tool := range request.Tools {
		schema, err := schemaObject(tool.InputSchema)
		if err != nil {
			return anthropic.MessageNewParams{}, fmt.Errorf("tool %q: %w", tool.Name, err)
		}
		input := anthropic.ToolInputSchemaParam{ExtraFields: map[string]any{}}
		for key, value := range schema {
			switch key {
			case "type":
			case "properties":
				input.Properties = value
			default:
				input.ExtraFields[key] = value
			}
		}
		param := anthropic.ToolParam{Name: tool.Name, InputSchema: input}
		if tool.Description != "" {
			param.Description = anthropic.String(tool.Description)
		}
		params.Tools = append(params.Tools, anthropic.ToolUnionParam{OfTool: &param})
	}
	if request.Search != nil {
		search := anthropic.WebSearchTool20250305Param{}
		if request.Search.MaxSearches > 0 {
			search.MaxUses = anthropic.Int(request.Search.MaxSearches)
		}
		if location := request.Search.Location; location != nil {
			if err := searchLocationSupport(AnthropicProviderID, *location); err != nil {
				return anthropic.MessageNewParams{}, err
			}
			search.UserLocation = anthropicLocation(*location)
		}
		params.Tools = append(params.Tools, anthropic.ToolUnionParam{OfWebSearchTool20250305: &search})
	}
	if request.Output.Mode == domain.OutputModeJSONSchema {
		schema, err := schemaObject(request.Output.Schema)
		if err != nil {
			return anthropic.MessageNewParams{}, err
		}
		params.OutputConfig = anthropic.OutputConfigParam{Format: anthropic.JSONOutputFormatParam{
			Schema: projectSchema(schema, anthropicUnsupportedKeywords),
		}}
	}
	return params, nil
}

func anthropicLocation(location domain.SearchLocation) anthropic.UserLocationParam {
	var user anthropic.UserLocationParam
	if location.City != "" {
		user.City = anthropic.String(location.City)
	}
	if location.Region != "" {
		user.Region = anthropic.String(location.Region)
	}
	if location.Country != "" {
		user.Country = anthropic.String(location.Country)
	}
	if location.Timezone != "" {
		user.Timezone = anthropic.String(location.Timezone)
	}
	return user
}

func anthropicMessage(message domain.ModelMessage) anthropic.MessageParam {
	blocks := make([]anthropic.ContentBlockParamUnion, 0, 1+len(message.ToolCalls)+len(message.Observations))
	if len(message.Text) > 0 {
		blocks = append(blocks, anthropic.NewTextBlock(string(message.Text)))
	}
	for _, media := range message.Media {
		blocks = append(blocks, anthropic.NewImageBlock(anthropic.URLImageSourceParam{URL: media.AccessURL}))
	}
	for _, call := range message.ToolCalls {
		blocks = append(blocks, anthropic.NewToolUseBlock(call.CallID, json.RawMessage(call.Arguments), call.Name))
	}
	for _, observation := range message.Observations {
		blocks = append(blocks, anthropic.NewToolResultBlock(observation.CallID, string(observation.Output), observation.IsError))
	}
	if message.Role == domain.ModelRoleAssistant {
		return anthropic.NewAssistantMessage(blocks...)
	}
	return anthropic.NewUserMessage(blocks...)
}

func anthropicResult(resp *anthropic.Message, request domain.ModelRequest) (domain.ModelResult, error) {
	var text strings.Builder
	var calls []domain.ModelToolCall
	var sources citations
	for _, block := range resp.Content {
		switch block.Type {
		case "text":
			text.WriteString(block.Text)
			for _, citation := range block.Citations {
				if citation.Type == "web_search_result_location" {
					sources.add(citation.URL, urlHost(citation.URL), citation.Title, citation.CitedText)
				}
			}
		case "tool_use":
			calls = append(calls, domain.ModelToolCall{CallID: block.ID, Name: block.Name, Arguments: []byte(block.Input)})
		}
	}
	if err := emptyResult(AnthropicProviderID, text.String(), calls); err != nil {
		return domain.ModelResult{}, err
	}
	return domain.ModelResult{
		Output:       []byte(text.String()),
		ToolCalls:    calls,
		Citations:    sources.list,
		FinishReason: finishReason(string(resp.StopReason), calls),
		Usage:        anthropicUsage(resp.Usage, request),
	}, nil
}

// anthropicUsage keeps cache tokens apart only when the request asked for caching; Anthropic
// bills them outside input_tokens, so otherwise they rejoin the input at its rate.
func anthropicUsage(usage anthropic.Usage, request domain.ModelRequest) domain.Usage {
	out := domain.Usage{InputTokens: usage.InputTokens, OutputTokens: usage.OutputTokens, SearchQueries: usage.ServerToolUse.WebSearchRequests}
	if request.PromptCache {
		out.CacheReadTokens, out.CacheWriteTokens = usage.CacheReadInputTokens, usage.CacheCreationInputTokens
	} else {
		out.InputTokens += usage.CacheReadInputTokens + usage.CacheCreationInputTokens
	}
	return out
}

func (p *Anthropic) Stream(ctx context.Context, selection domain.ModelSelection, request domain.ModelRequest) (contract.ModelStream, error) {
	if p.APIKey == "" {
		return nil, fmt.Errorf("%w: anthropic API key is not set", domain.ErrNotReady)
	}
	params, err := p.messageParams(selection, request)
	if err != nil {
		return nil, err
	}
	client := anthropic.NewClient(option.WithAPIKey(p.APIKey))
	return anthropicStream(client.Messages.NewStreaming(ctx, params), request), nil
}

// anthropicStream emits each text delta as it arrives and accumulates the same
// message a unary call returns, so both paths report the same terminal frame.
func anthropicStream(stream *ssestream.Stream[anthropic.MessageStreamEventUnion], request domain.ModelRequest) contract.ModelStream {
	accumulated := anthropic.Message{}
	terminal := false
	return &eventStream{
		shutdown: stream.Close,
		advance: func() (domain.ModelChunk, bool, error) {
			for stream.Next() {
				event := stream.Current()
				if err := accumulated.Accumulate(event); err != nil {
					return domain.ModelChunk{}, false, fmt.Errorf("anthropic stream: %w", err)
				}
				if text := event.Delta.Text; text != "" {
					return domain.ModelChunk{Payload: []byte(text)}, true, nil
				}
			}
			if err := stream.Err(); err != nil {
				return domain.ModelChunk{}, false, fmt.Errorf("anthropic stream: %w", err)
			}
			if terminal {
				return domain.ModelChunk{}, false, nil
			}
			terminal = true
			result, err := anthropicResult(&accumulated, request)
			if err != nil {
				return domain.ModelChunk{}, false, err
			}
			return terminalFrame(result), true, nil
		},
	}
}
