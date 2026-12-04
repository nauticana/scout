package provider

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"iter"
	"slices"
	"strings"
	"time"

	"google.golang.org/genai"

	"github.com/nauticana/scout/contract"
	"github.com/nauticana/scout/domain"
)

// Google invokes Gemini for text and Imagen/Veo for media, through either
// Vertex AI (ADC, needs Project+Location) or the Gemini Developer API (APIKey)
// on hosts without keyless Vertex access.
type Google struct {
	ProjectID string
	Location  string
	// VideoLocation is the Vertex location of GenerateVideo, because Vertex serves Veo only on
	// regional endpoints; empty uses Location.
	VideoLocation string
	UseGeminiAPI  bool
	APIKey        string
	// Temperature is sent only when set; nil leaves sampling to the model.
	Temperature *float64
	// VideoPollInterval paces the long-running video operation; zero uses one second.
	VideoPollInterval time.Duration
}

var (
	_ contract.ModelProvider = (*Google)(nil)
	_ contract.MediaProvider = (*Google)(nil)
)

func (p *Google) newClient(ctx context.Context) (*genai.Client, error) {
	return genai.NewClient(ctx, p.clientConfig(p.Location))
}

func (p *Google) clientConfig(location string) *genai.ClientConfig {
	if p.UseGeminiAPI {
		return &genai.ClientConfig{Backend: genai.BackendGeminiAPI, APIKey: p.APIKey}
	}
	return &genai.ClientConfig{Project: p.ProjectID, Location: location, Backend: genai.BackendVertexAI}
}

// separateVideoLocation is the location video runs in when it differs from Location.
func (p *Google) separateVideoLocation() string {
	if p.UseGeminiAPI || p.VideoLocation == p.Location {
		return ""
	}
	return p.VideoLocation
}

func (p *Google) Generate(ctx context.Context, selection domain.ModelSelection, request domain.ModelRequest) (domain.ModelResult, error) {
	client, err := p.newClient(ctx)
	if err != nil {
		return domain.ModelResult{}, fmt.Errorf("genai.NewClient: %w", err)
	}
	contents, config, err := p.contentParams(request)
	if err != nil {
		return domain.ModelResult{}, err
	}
	resp, err := client.Models.GenerateContent(ctx, selection.Model, contents, config)
	if err != nil {
		return domain.ModelResult{}, fmt.Errorf("genai GenerateContent: %w", err)
	}
	return googleResult(resp, request)
}

// listModels reads the base models: models/<id> on the Gemini API,
// publishers/google/models/<id> on Vertex. With a separate video location it adds the Veo models
// served there and nothing else, so a regional-only text model is not reported as routable.
func (p *Google) listModels(ctx context.Context) ([]string, error) {
	ids, err := p.listModelsAt(ctx, p.Location)
	if err != nil {
		return nil, err
	}
	location := p.separateVideoLocation()
	if location == "" {
		return ids, nil
	}
	regional, err := p.listModelsAt(ctx, location)
	if err != nil {
		return nil, err
	}
	return withVideoModels(ids, regional), nil
}

func withVideoModels(ids, regional []string) []string {
	for _, id := range regional {
		if strings.HasPrefix(id, "veo-") && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	return ids
}

func (p *Google) listModelsAt(ctx context.Context, location string) ([]string, error) {
	client, err := genai.NewClient(ctx, p.clientConfig(location))
	if err != nil {
		return nil, fmt.Errorf("genai.NewClient: %w", err)
	}
	var ids []string
	for model, err := range client.Models.All(ctx) {
		if err != nil {
			return nil, fmt.Errorf("genai Models.List: %w", err)
		}
		ids = append(ids, model.Name[strings.LastIndex(model.Name, "/")+1:])
	}
	return ids, nil
}

func (p *Google) contentParams(request domain.ModelRequest) ([]*genai.Content, *genai.GenerateContentConfig, error) {
	if err := checkOutputMode(GoogleProviderID, request.Output); err != nil {
		return nil, nil, err
	}
	if err := checkMedia(GoogleProviderID, request, domain.CapabilityImageInput, domain.CapabilityVideoInput); err != nil {
		return nil, nil, err
	}
	config := &genai.GenerateContentConfig{MaxOutputTokens: int32(maxOutputTokens(request))}
	if temperature := sampling(p.Temperature, request); temperature != nil {
		config.Temperature = new(float32(*temperature))
	}
	if len(request.Instructions) > 0 {
		config.SystemInstruction = genai.NewContentFromText(string(request.Instructions), genai.RoleUser)
	}
	if len(request.Tools) > 0 {
		declarations := make([]*genai.FunctionDeclaration, 0, len(request.Tools))
		for _, tool := range request.Tools {
			schema, err := schemaObject(tool.InputSchema)
			if err != nil {
				return nil, nil, fmt.Errorf("tool %q: %w", tool.Name, err)
			}
			declarations = append(declarations, &genai.FunctionDeclaration{Name: tool.Name, Description: tool.Description, ParametersJsonSchema: schema})
		}
		config.Tools = []*genai.Tool{{FunctionDeclarations: declarations}}
	}
	if request.Search != nil {
		if err := checkSearchBound(GoogleProviderID, request.Search); err != nil {
			return nil, nil, err
		}
		config.Tools = append(config.Tools, &genai.Tool{GoogleSearch: &genai.GoogleSearch{}})
		if location := request.Search.Location; location != nil {
			if err := searchLocationSupport(GoogleProviderID, *location); err != nil {
				return nil, nil, err
			}
			config.ToolConfig = &genai.ToolConfig{RetrievalConfig: &genai.RetrievalConfig{
				LatLng: &genai.LatLng{Latitude: location.Latitude, Longitude: location.Longitude},
			}}
		}
	}
	if request.Output.Mode == domain.OutputModeJSONSchema {
		schema, err := schemaObject(request.Output.Schema)
		if err != nil {
			return nil, nil, err
		}
		config.ResponseMIMEType = "application/json"
		config.ResponseJsonSchema = schema
	}
	contents := make([]*genai.Content, 0, len(request.Messages)+1)
	for _, message := range conversation(request) {
		content, err := googleContent(message)
		if err != nil {
			return nil, nil, err
		}
		contents = append(contents, content)
	}
	return contents, config, nil
}

func googleContent(message domain.ModelMessage) (*genai.Content, error) {
	parts := make([]*genai.Part, 0, 1+len(message.ToolCalls)+len(message.Observations))
	if len(message.Text) > 0 {
		parts = append(parts, genai.NewPartFromText(string(message.Text)))
	}
	for _, media := range message.Media {
		parts = append(parts, genai.NewPartFromURI(media.AccessURL, media.ContentType))
	}
	for _, call := range message.ToolCalls {
		var args map[string]any
		if err := json.Unmarshal(call.Arguments, &args); err != nil {
			return nil, fmt.Errorf("%w: arguments of tool call %q: %w", domain.ErrValidation, call.CallID, err)
		}
		part := genai.NewPartFromFunctionCall(call.Name, args)
		part.FunctionCall.ID, part.ThoughtSignature = call.CallID, call.Signature
		parts = append(parts, part)
	}
	for _, observation := range message.Observations {
		part := genai.NewPartFromFunctionResponse(observation.Name, googleObservation(observation))
		part.FunctionResponse.ID = observation.CallID
		parts = append(parts, part)
	}
	if message.Role == domain.ModelRoleAssistant {
		return genai.NewContentFromParts(parts, genai.RoleModel), nil
	}
	return genai.NewContentFromParts(parts, genai.RoleUser), nil
}

// googleObservation wraps output in the object Gemini requires: "output" on
// success, "error" on failure, with JSON output passed through structured.
func googleObservation(observation domain.ModelToolObservation) map[string]any {
	key := "output"
	if observation.IsError {
		key = "error"
	}
	var decoded any
	if json.Unmarshal(observation.Output, &decoded) != nil {
		decoded = string(observation.Output)
	}
	return map[string]any{key: decoded}
}

func googleResult(resp *genai.GenerateContentResponse, request domain.ModelRequest) (domain.ModelResult, error) {
	var calls []domain.ModelToolCall
	turnNo := 1
	for _, message := range request.Messages {
		if message.Role == domain.ModelRoleAssistant {
			turnNo++
		}
	}
	var parts []*genai.Part
	if len(resp.Candidates) > 0 && resp.Candidates[0].Content != nil {
		parts = resp.Candidates[0].Content.Parts
	}
	for _, part := range parts {
		if part == nil || part.FunctionCall == nil {
			continue
		}
		call, index := part.FunctionCall, len(calls)
		arguments, err := json.Marshal(call.Args)
		if err != nil {
			return domain.ModelResult{}, fmt.Errorf("genai: encode arguments of %q: %w", call.Name, err)
		}
		if call.Args == nil {
			arguments = []byte("{}")
		}
		callID := call.ID
		if callID == "" {
			// Gemini omits ids outside Vertex. Include the assistant turn so ids
			// remain distinct across a multi-iteration tool conversation.
			callID = fmt.Sprintf("call_%d_%d", turnNo, index+1)
		}
		calls = append(calls, domain.ModelToolCall{CallID: callID, Name: call.Name, Arguments: arguments, Signature: part.ThoughtSignature})
	}
	var text strings.Builder
	for _, part := range parts {
		if part != nil && !part.Thought {
			text.WriteString(part.Text)
		}
	}
	if err := emptyResult(GoogleProviderID, text.String(), calls); err != nil {
		return domain.ModelResult{}, err
	}
	native := ""
	var grounding *genai.GroundingMetadata
	if len(resp.Candidates) > 0 {
		native = string(resp.Candidates[0].FinishReason)
		grounding = resp.Candidates[0].GroundingMetadata
	}
	usage := domain.Usage{}
	if grounding != nil {
		usage.SearchQueries = int64(len(grounding.WebSearchQueries))
	}
	if resp.UsageMetadata != nil {
		usage.InputTokens = int64(resp.UsageMetadata.PromptTokenCount)
		usage.OutputTokens = int64(resp.UsageMetadata.CandidatesTokenCount)
		usage = withCachedInput(usage, request, int64(resp.UsageMetadata.CachedContentTokenCount))
	} else {
		// Vertex omits usage on some model families; a 4-chars-per-token
		// estimate keeps accounting non-zero rather than silently free.
		usage.InputTokens = int64(len(request.Instructions)+len(request.Prompt)) / 4
		usage.OutputTokens = int64(len(text.String())) / 4
	}
	return domain.ModelResult{
		Output: []byte(text.String()), ToolCalls: calls, Citations: googleCitations(grounding),
		FinishReason: finishReason(native, calls), Usage: usage,
	}, nil
}

// googleGroundingRedirect is the host Google puts in front of every grounded
// source link, so the publisher must come from elsewhere.
const googleGroundingRedirect = "vertexaisearch.cloud.google.com"

// googleCitations maps each grounding chunk to its source; the snippet is the
// first answer segment a support attributes to that chunk.
func googleCitations(grounding *genai.GroundingMetadata) []domain.Citation {
	if grounding == nil {
		return nil
	}
	snippets := make(map[int32]string, len(grounding.GroundingSupports))
	for _, support := range grounding.GroundingSupports {
		if support == nil || support.Segment == nil {
			continue
		}
		for _, index := range support.GroundingChunkIndices {
			if _, attributed := snippets[index]; !attributed {
				snippets[index] = support.Segment.Text
			}
		}
	}
	var sources citations
	for index, chunk := range grounding.GroundingChunks {
		if chunk == nil || chunk.Web == nil {
			continue
		}
		sources.add(chunk.Web.URI, googlePublisher(chunk.Web), chunk.Web.Title, snippets[int32(index)])
	}
	return sources.list
}

// googlePublisher is the source's host: the domain Vertex reports, else the
// link's own host, else the title the Gemini API sets to the host behind its redirect.
func googlePublisher(web *genai.GroundingChunkWeb) string {
	if host := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(web.Domain)), "."); host != "" {
		return host
	}
	if host := urlHost(web.URI); host != "" && host != googleGroundingRedirect {
		return host
	}
	if title := strings.ToLower(strings.TrimSpace(web.Title)); hostName.MatchString(title) {
		return title
	}
	return ""
}

func (p *Google) Stream(ctx context.Context, selection domain.ModelSelection, request domain.ModelRequest) (contract.ModelStream, error) {
	client, err := p.newClient(ctx)
	if err != nil {
		return nil, fmt.Errorf("genai.NewClient: %w", err)
	}
	contents, config, err := p.contentParams(request)
	if err != nil {
		return nil, err
	}
	return googleStream(client.Models.GenerateContentStream(ctx, selection.Model, contents, config), request), nil
}

// googleStream emits each streamed text part and folds every chunk into one
// response, so the terminal frame reports the calls, citations, and usage a
// unary call would.
func googleStream(responses iter.Seq2[*genai.GenerateContentResponse, error], request domain.ModelRequest) contract.ModelStream {
	next, stop := iter.Pull2(responses)
	aggregate := &genai.GenerateContentResponse{Candidates: []*genai.Candidate{{Content: &genai.Content{Role: genai.RoleModel}}}}
	terminal := false
	return &eventStream{
		shutdown: func() error { stop(); return nil },
		advance: func() (domain.ModelChunk, bool, error) {
			for {
				response, err, more := next()
				if err != nil {
					return domain.ModelChunk{}, false, fmt.Errorf("genai stream: %w", err)
				}
				if !more {
					break
				}
				if text := googleFold(aggregate, response); text != "" {
					return domain.ModelChunk{Payload: []byte(text)}, true, nil
				}
			}
			if terminal {
				return domain.ModelChunk{}, false, nil
			}
			terminal = true
			result, err := googleResult(aggregate, request)
			if err != nil {
				return domain.ModelChunk{}, false, err
			}
			return terminalFrame(result), true, nil
		},
	}
}

// googleFold folds one streamed response into the aggregate and returns the
// answer text it added. Gemini reports usage cumulatively, so the last count wins.
func googleFold(aggregate, response *genai.GenerateContentResponse) string {
	if response == nil {
		return ""
	}
	if response.UsageMetadata != nil {
		aggregate.UsageMetadata = response.UsageMetadata
	}
	if len(response.Candidates) == 0 || response.Candidates[0] == nil {
		return ""
	}
	candidate, streamed := aggregate.Candidates[0], response.Candidates[0]
	if streamed.FinishReason != "" {
		candidate.FinishReason = streamed.FinishReason
	}
	if streamed.GroundingMetadata != nil {
		if candidate.GroundingMetadata == nil {
			candidate.GroundingMetadata = &genai.GroundingMetadata{}
		}
		grounding := candidate.GroundingMetadata
		// Supports that arrive with their own chunks index into that response's
		// list; without chunks they index into what was already streamed.
		offset := int32(0)
		if len(streamed.GroundingMetadata.GroundingChunks) > 0 {
			offset = int32(len(grounding.GroundingChunks))
		}
		grounding.GroundingChunks = append(grounding.GroundingChunks, streamed.GroundingMetadata.GroundingChunks...)
		for _, support := range streamed.GroundingMetadata.GroundingSupports {
			if support == nil {
				continue
			}
			rebased := *support
			rebased.GroundingChunkIndices = make([]int32, len(support.GroundingChunkIndices))
			for i, index := range support.GroundingChunkIndices {
				rebased.GroundingChunkIndices[i] = index + offset
			}
			grounding.GroundingSupports = append(grounding.GroundingSupports, &rebased)
		}
		if len(streamed.GroundingMetadata.WebSearchQueries) > 0 {
			grounding.WebSearchQueries = streamed.GroundingMetadata.WebSearchQueries
		}
	}
	if streamed.Content == nil {
		return ""
	}
	var text strings.Builder
	for _, part := range streamed.Content.Parts {
		if part == nil {
			continue
		}
		candidate.Content.Parts = append(candidate.Content.Parts, part)
		if !part.Thought {
			text.WriteString(part.Text)
		}
	}
	return text.String()
}

func (p *Google) GenerateImage(ctx context.Context, model string, request domain.ImageRequest) (domain.MediaResult, error) {
	if model == "" {
		return domain.MediaResult{}, fmt.Errorf("%w: no image model configured", domain.ErrValidation)
	}
	client, err := p.newClient(ctx)
	if err != nil {
		return domain.MediaResult{}, fmt.Errorf("genai.NewClient: %w", err)
	}
	aspectRatio := request.AspectRatio
	if aspectRatio == "" {
		aspectRatio = "16:9"
	}
	resp, err := client.Models.GenerateImages(ctx, model, mediaPrompt(request.Prompt, request.StyleHint), &genai.GenerateImagesConfig{
		NumberOfImages: atLeastOne(request.Count),
		AspectRatio:    aspectRatio,
	})
	if err != nil {
		return domain.MediaResult{}, fmt.Errorf("genai GenerateImages: %w", err)
	}
	results := make([]domain.GeneratedMedia, 0, len(resp.GeneratedImages))
	for _, image := range resp.GeneratedImages {
		if image.Image != nil && len(image.Image.ImageBytes) > 0 {
			results = append(results, domain.GeneratedMedia{Data: image.Image.ImageBytes, MimeType: "image/png"})
		}
	}
	if len(results) == 0 {
		return domain.MediaResult{}, fmt.Errorf("genai: no images generated")
	}
	return domain.MediaResult{Media: results, Usage: domain.ModelUsage{Images: int64(len(results))}}, nil
}

func (p *Google) GenerateVideo(ctx context.Context, model string, request domain.VideoRequest) (domain.MediaResult, error) {
	if model == "" {
		return domain.MediaResult{}, fmt.Errorf("%w: no video model configured", domain.ErrValidation)
	}
	client, err := genai.NewClient(ctx, p.clientConfig(cmp.Or(p.separateVideoLocation(), p.Location)))
	if err != nil {
		return domain.MediaResult{}, fmt.Errorf("genai.NewClient: %w", err)
	}
	duration := request.DurationSeconds
	if duration <= 0 {
		duration = 5
	}
	operation, err := client.Models.GenerateVideos(ctx, model, mediaPrompt(request.Prompt, request.StyleHint), nil, &genai.GenerateVideosConfig{
		DurationSeconds: new(duration),
		NumberOfVideos:  atLeastOne(request.Count),
	})
	if err != nil {
		return domain.MediaResult{}, fmt.Errorf("genai GenerateVideos: %w", err)
	}
	interval := p.VideoPollInterval
	if interval <= 0 {
		interval = time.Second
	}
	for !operation.Done {
		select {
		case <-ctx.Done():
			return domain.MediaResult{}, ctx.Err()
		case <-time.After(interval):
		}
		if operation, err = client.Operations.GetVideosOperation(ctx, operation, nil); err != nil {
			return domain.MediaResult{}, fmt.Errorf("genai GetVideosOperation: %w", err)
		}
	}
	if operation.Error != nil {
		return domain.MediaResult{}, fmt.Errorf("genai video generation failed: %v", operation.Error)
	}
	if operation.Response == nil || len(operation.Response.GeneratedVideos) == 0 {
		return domain.MediaResult{}, fmt.Errorf("genai: no videos generated")
	}
	results := make([]domain.GeneratedMedia, 0, len(operation.Response.GeneratedVideos))
	for _, video := range operation.Response.GeneratedVideos {
		if video.Video != nil && len(video.Video.VideoBytes) > 0 {
			results = append(results, domain.GeneratedMedia{Data: video.Video.VideoBytes, MimeType: "video/mp4"})
		}
	}
	return domain.MediaResult{Media: results, Usage: domain.ModelUsage{VideoSeconds: int64(len(results)) * int64(duration)}}, nil
}
