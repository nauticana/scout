package domain

import (
	"fmt"
	"math"
	"strings"
	"time"
	// Timezone validation must not depend on the host's zoneinfo.
	_ "time/tzdata"
)

// ModelRequest contains one tenant-scoped inference request.
type ModelRequest struct {
	TenantContext TenantContext
	// Principal attributes routing decisions and spend; provider adapters must
	// never forward it to a vendor.
	Principal         PrincipalRef
	RequestID         string
	ConversationID    string
	ComplexitySignals map[string]float64
	// Instructions go in the vendor's system slot, never merged into Prompt or
	// Messages; they count as input and pass the input guardrails like the prompt.
	Instructions []byte
	Prompt       []byte
	// Media is the stored images and videos the model reads with Prompt; each requires its
	// input capability of the route, and the gateway resolves its access URL.
	Media           []MediaReference
	MaxOutputTokens int64
	// RequiredCapabilities names model capabilities the request cannot do without.
	RequiredCapabilities []ModelCapability
	// AffinityKey groups requests that benefit from landing on the same route (session or prefix cache).
	AffinityKey string
	// PromptCache asks a route declaring CapabilityPromptCache to cache the Instructions prefix; a
	// route without it serves the request uncached.
	PromptCache bool
	// Idempotent marks a request safe to hedge or retry on another route.
	Idempotent bool
	// ExcludedRouteIDs are routes a hedge or retry must avoid; the router treats them as ineligible.
	ExcludedRouteIDs []string
	// Model, when set, restricts routing to the model a release pins.
	Model ModelReference
	// Messages continue the conversation after Prompt: earlier model turns with
	// their tool calls, and the observations answering them.
	Messages []ModelMessage
	// Tools are the pinned tool versions the model may call; a non-empty list
	// requires the CapabilityTools route capability.
	Tools []ModelTool
	// Output constrains the terminal answer; a set Mode requires CapabilityStructuredOutput
	// and is never downgraded to free text.
	Output OutputConstraint
	// Search asks the provider to answer from its own web search; it requires
	// CapabilityWebSearch and is never served ungrounded.
	Search *SearchGrounding
	// Temperature overrides the adapter's configured sampling for this call; it
	// requires CapabilitySampling, so a model that rejects sampling is never sent one.
	Temperature *float64
	// Assurance is the turn's working set assurance, empty when no working set is compiled; the tool
	// loop gives it to every tool call, and adapters never forward it.
	Assurance WorkingSetAssurance
}

// InputMedia lists the media the request hands the model, the prompt's first.
func (request ModelRequest) InputMedia() []MediaReference {
	media := request.Media
	for _, message := range request.Messages {
		if len(message.Media) > 0 {
			media = append(media[:len(media):len(media)], message.Media...)
		}
	}
	return media
}

// ModelCapability is a seeded model_capability code: one modality or feature a model serves.
type ModelCapability string

// Model capabilities. Text, Image, and Video are the modalities Studio assigns;
// the rest are route capabilities a request can require. Tools, a constrained
// Output, and input media imply theirs, so a caller cannot forget to ask.
const (
	CapabilityText  ModelCapability = "TX"
	CapabilityImage ModelCapability = "IM"
	CapabilityVideo ModelCapability = "VD"
	CapabilityTools ModelCapability = "TL"
	// CapabilitySampling marks a model that accepts sampling parameters.
	CapabilitySampling         ModelCapability = "SM"
	CapabilityStructuredOutput ModelCapability = "SO"
	// CapabilityWebSearch marks a route that grounds its answer in its own web
	// search and reports the sources it used.
	CapabilityWebSearch ModelCapability = "WS"
	// CapabilityEmbeddings marks a route that turns content into vectors.
	CapabilityEmbeddings ModelCapability = "EM"
	// CapabilityPromptCache marks a route that serves a request's Instructions prefix from a vendor cache.
	CapabilityPromptCache ModelCapability = "PC"
	// CapabilityImageInput and CapabilityVideoInput mark a route that reads an image or a video.
	CapabilityImageInput ModelCapability = "II"
	CapabilityVideoInput ModelCapability = "VI"
)

// ModelProtocol is the wire protocol Scout speaks to a model provider.
type ModelProtocol string

const (
	// ModelProtocolNative is a vendor Scout adapts by provider id.
	ModelProtocolNative ModelProtocol = "N"
	// ModelProtocolOpenAI is an OpenAI-compatible endpoint, such as a self-hosted inference server.
	ModelProtocolOpenAI ModelProtocol = "O"
)

// Valid reports whether the protocol is a seeded model_protocol code.
func (protocol ModelProtocol) Valid() bool {
	return protocol == ModelProtocolNative || protocol == ModelProtocolOpenAI
}

// ModelEndpoint is an operator-registered model provider row. CredentialRef is empty for an
// endpoint without a key; MaxConcurrency zero leaves calls unbounded.
type ModelEndpoint struct {
	ProviderID     string
	Protocol       ModelProtocol
	BaseURL        string
	CredentialRef  string
	MaxConcurrency int
}

// Valid reports whether the capability is a seeded model_capability code.
func (capability ModelCapability) Valid() bool {
	switch capability {
	case CapabilityText, CapabilityImage, CapabilityVideo, CapabilityTools, CapabilitySampling,
		CapabilityStructuredOutput, CapabilityWebSearch, CapabilityEmbeddings, CapabilityPromptCache,
		CapabilityImageInput, CapabilityVideoInput:
		return true
	default:
		return false
	}
}

// EmbeddingRequest is one bounded batch embedded on one route. Inputs are
// embedded in order and the result holds exactly one vector per input.
type EmbeddingRequest struct {
	TenantContext TenantContext
	RequestID     string
	Inputs        [][]byte
	// Dimensions is the width the route's index is built at; zero leaves the
	// model's own width. An adapter whose vendor cannot reduce the width
	// refuses a request that sets it, rather than returning a mismatched vector.
	Dimensions int
}

// SearchGrounding asks the selected route for provider-native web search.
type SearchGrounding struct {
	// MaxSearches bounds the searches one call may run; zero leaves the vendor
	// default. An adapter whose vendor cannot bound them refuses a request that
	// sets it rather than running an unbounded, unbudgeted search.
	MaxSearches int64 `json:"max_searches,omitempty"`
	// Location is where the searches run from; an adapter whose vendor cannot
	// honour it refuses the request rather than searching from its default.
	Location *SearchLocation `json:"location,omitempty"`
}

// SearchLocation is the approximate place a grounded search runs from. Country
// is ISO 3166-1 alpha-2 and Timezone an IANA name; coordinates come as a pair.
type SearchLocation struct {
	City      string   `json:"city,omitempty"`
	Region    string   `json:"region,omitempty"`
	Country   string   `json:"country,omitempty"`
	Timezone  string   `json:"timezone,omitempty"`
	Latitude  *float64 `json:"latitude,omitempty"`
	Longitude *float64 `json:"longitude,omitempty"`
}

// Validate rejects a negative search bound and a location that names no place,
// a malformed country code, or coordinates that are unpaired or out of range.
func (search *SearchGrounding) Validate() error {
	if search == nil {
		return nil
	}
	if search.MaxSearches < 0 {
		return fmt.Errorf("%w: max searches cannot be negative", ErrValidation)
	}
	location := search.Location
	if location == nil {
		return nil
	}
	for _, field := range []string{location.City, location.Region, location.Country, location.Timezone} {
		if field != strings.TrimSpace(field) {
			return fmt.Errorf("%w: search location fields cannot carry surrounding whitespace", ErrValidation)
		}
	}
	if location.Country != "" && !isCountryCode(location.Country) {
		return fmt.Errorf("%w: search location country must be an ISO 3166-1 alpha-2 code", ErrValidation)
	}
	if location.Timezone != "" {
		if _, err := time.LoadLocation(location.Timezone); err != nil || location.Timezone == "Local" {
			return fmt.Errorf("%w: search location timezone must be an IANA name", ErrValidation)
		}
	}
	if (location.Latitude == nil) != (location.Longitude == nil) {
		return fmt.Errorf("%w: search location coordinates come as a latitude and longitude pair", ErrValidation)
	}
	if location.Latitude != nil && (!inRange(*location.Latitude, 90) || !inRange(*location.Longitude, 180)) {
		return fmt.Errorf("%w: search location coordinates are out of range", ErrValidation)
	}
	if location.Latitude == nil && location.City == "" && location.Region == "" && location.Country == "" && location.Timezone == "" {
		return fmt.Errorf("%w: search location names no place", ErrValidation)
	}
	return nil
}

func isCountryCode(code string) bool {
	return len(code) == 2 && code[0] >= 'A' && code[0] <= 'Z' && code[1] >= 'A' && code[1] <= 'Z'
}

func inRange(degrees, bound float64) bool {
	return !math.IsNaN(degrees) && degrees >= -bound && degrees <= bound
}

// Citation is one source a grounded answer used. Position is its 1-based rank
// in the provider's own order; Snippet is the cited text where one is reported.
// URL is the link the vendor returned, which may be its own redirect; Domain is
// the publisher's host, empty when the vendor does not reveal it.
type Citation struct {
	URL      string `json:"url"`
	Domain   string `json:"domain,omitempty"`
	Title    string `json:"title,omitempty"`
	Snippet  string `json:"snippet,omitempty"`
	Position int    `json:"position"`
}

// ModelTool is one pinned tool version offered to the model. Name is the
// provider-safe identifier the model calls it by; InputSchema is JSON Schema.
type ModelTool struct {
	Name        string
	Description string
	ToolID      string
	ToolVersion string
	InputSchema []byte
}

// ModelToolCall is one structured call the model proposed. CallID pairs it with
// its observation; adapters synthesize one where the provider sends none.
type ModelToolCall struct {
	CallID    string
	Name      string
	Arguments []byte
	// Signature is opaque provider state sent back with the call, such as a Gemini thought signature.
	Signature []byte `json:",omitempty"`
}

// ModelToolObservation answers one ModelToolCall.
type ModelToolObservation struct {
	CallID  string
	Name    string
	Output  []byte
	IsError bool
}

// ModelRole names who produced a ModelMessage.
type ModelRole string

const (
	ModelRoleUser      ModelRole = "user"
	ModelRoleAssistant ModelRole = "assistant"
	ModelRoleTool      ModelRole = "tool"
)

// ModelMessage is one provider-neutral conversation entry. An assistant message
// carries Text and ToolCalls; a tool message carries Observations; only a user
// message carries Media.
type ModelMessage struct {
	Role         ModelRole
	Text         []byte
	Media        []MediaReference
	ToolCalls    []ModelToolCall
	Observations []ModelToolObservation
}

// OutputMode selects how the terminal answer is constrained.
type OutputMode string

const (
	OutputModeText       OutputMode = ""
	OutputModeJSONSchema OutputMode = "json_schema"
)

// OutputConstraint asks the provider to decode against Schema natively.
type OutputConstraint struct {
	Mode       OutputMode
	SchemaName string
	Schema     []byte
}

// FinishReasonInterrupted ends a stream that was cut after its first token; the
// output delivered so far is a partial completion, never restarted or spliced.
const FinishReasonInterrupted = "interrupted"

// FinishReasonToolCalls is the normalized reason every adapter reports when the
// model stopped to call tools; other reasons stay provider-specific.
const FinishReasonToolCalls = "tool_calls"

// ModelSelection identifies the chosen provider, model, and capacity pool, plus
// the routing provenance needed by usage, audit, rollout, and hedging consumers.
type ModelSelection struct {
	Provider     string
	Model        string
	ModelVersion string
	Region       string
	// RouteID identifies the replica or endpoint the request was bound to.
	RouteID      string
	CapacityPool string
	// RoutingGeneration is the catalog/snapshot generation the router decided from.
	RoutingGeneration int64
	// Reason is the auditable routing explanation; empty when selected by hand.
	Reason string
}

// ModelResult contains model output, termination reason, and usage.
type ModelResult struct {
	Output       []byte
	ToolCalls    []ModelToolCall
	Citations    []Citation
	FinishReason string
	Usage        Usage
}

// ModelChunk is one ordered frame with incremental usage from a streaming response.
type ModelChunk struct {
	Sequence     int64
	Payload      []byte
	ToolCalls    []ModelToolCall
	Citations    []Citation
	FinishReason string
	Usage        Usage
}

// ModelCandidate is one route the catalog offers a tenant, before capacity is considered.
type ModelCandidate struct {
	Provider         string
	Model            string
	ModelVersion     string
	Region           string
	RouteID          string
	QualityClass     int
	Capabilities     []ModelCapability
	MaxContextTokens int64
	MaxOutputTokens  int64
	// EmbeddingDimensions is the vector width this route is served at; zero
	// leaves the model's own width. An index is built against it.
	EmbeddingDimensions int
}

// ModelCandidateSet is an immutable catalog view stamped with its generation.
type ModelCandidateSet struct {
	Generation int64
	Candidates []ModelCandidate
}

// CapacitySnapshot is the last health report published for one route.
// Draining routes admit nothing new; streams already running continue until
// DrainDeadline, after which the gateway ends them with an interrupted partial completion.
type CapacitySnapshot struct {
	Provider      string
	Model         string
	Region        string
	RouteID       string
	Healthy       bool
	Draining      bool
	DrainDeadline time.Time
	// Warm reports the model is loaded; a cold route ranks after warm ones.
	Warm bool
	// Owner names the serving control-plane unit that currently owns the route.
	Owner               string
	PredictedQueueDelay time.Duration
	TimeToFirstToken    time.Duration
	TimePerOutputToken  time.Duration
	// ServiceRate is the live decode throughput in tokens per second.
	ServiceRate     float64
	PrefillCapacity int64
	DecodeCapacity  int64
	// KVPressure is the provider-reported cache pressure in [0,1] when known.
	KVPressure float64
	ObservedAt time.Time
	Generation int64
}

// RoutingPolicy is the tenant's explicit routing and degradation preference.
type RoutingPolicy struct {
	// AllowedRegions restricts residency; empty allows every region.
	AllowedRegions []string
	// MinQualityClass rejects candidates below this class.
	MinQualityClass int
	// Fallbacks are tried in order when no preferred candidate is feasible; never implicit.
	Fallbacks []ModelReference
	// MaxSnapshotAge treats older capacity snapshots as unknown; zero uses the router default.
	MaxSnapshotAge time.Duration
	// PreferAffinity scores route stickiness while latency stays within budget.
	PreferAffinity bool
	// AllowUnknownCapacity admits routes with no fresh capacity snapshot; default is fail closed.
	AllowUnknownCapacity bool
}

// ServingSample is one route-attributed observation feeding serving-signal aggregation.
// Zero durations and counts mean "not observed", never "observed as zero".
type ServingSample struct {
	Selection          ModelSelection
	QueueWait          time.Duration
	TimeToFirstToken   time.Duration
	TimePerOutputToken time.Duration
	// PrefillTokens is the estimated prompt work admitted to the route.
	PrefillTokens int64
	// DecodeTokens is the requested output budget admitted to the route.
	DecodeTokens int64
	// AdmissionRejected marks a tenant-level admission rejection before any route work.
	AdmissionRejected bool
	// CapacityOutcome is a bounded outcome label such as "granted", "rejected", or "canceled".
	CapacityOutcome string
	// KVPressure is the provider-reported cache pressure in [0,1] when known.
	KVPressure float64
}
