package modelgateway

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/nauticana/scout/contract"
	"github.com/nauticana/scout/domain"
	"github.com/nauticana/scout/internal/clk"
)

// Capacity outcome labels the gateway reports as serving samples.
const (
	CapacityOutcomeGranted   = "granted"
	CapacityOutcomeRejected  = "rejected"
	CapacityOutcomeCompleted = "completed"
	CapacityOutcomeFailed    = "failed"
	CapacityOutcomeCanceled  = "canceled"
)

// Gateway applies admission and capacity controls around model providers and
// carries the full route identity of the selection through every call.
type Gateway struct {
	RateLimiter contract.TenantRateLimiter
	Providers   contract.ModelProviderRegistry
	Capacity    contract.CapacityScheduler
	// Catalog confirms route capabilities; a request needing tools, constrained
	// output, or any explicit capability is refused without it.
	Catalog contract.ModelCandidateCatalog
	// Observer receives one StageModel observation per call when set.
	Observer contract.ObservationRecorder
	// Signals receives admission and completion samples per route when set.
	Signals contract.ServingSignalObserver
	// PromptTokens estimates prompt work for serving samples; nil uses EstimatePromptTokens.
	PromptTokens func([]byte) int64
	// MediaTokens estimates media input for serving samples.
	MediaTokens MediaTokens
	// Media resolves the access URL of each media reference; a request carrying media is refused without it.
	Media contract.MediaResolver
	Now   func() time.Time
}

// NewGateway builds a governed provider entry point.
func NewGateway(rateLimiter contract.TenantRateLimiter, providers contract.ModelProviderRegistry, capacity contract.CapacityScheduler) (*Gateway, error) {
	if rateLimiter == nil || providers == nil || capacity == nil {
		return nil, fmt.Errorf("model gateway: rate limiter, provider registry, and capacity scheduler are required")
	}
	return &Gateway{RateLimiter: rateLimiter, Providers: providers, Capacity: capacity}, nil
}

func (gateway *Gateway) now() time.Time {
	return clk.Now(gateway.Now)
}

// Generate performs one governed model invocation and settles its capacity lease.
func (gateway *Gateway) Generate(ctx context.Context, selection domain.ModelSelection, request domain.ModelRequest) (domain.ModelResult, error) {
	call, err := gateway.admit(ctx, selection, request)
	if err != nil {
		return domain.ModelResult{}, err
	}
	request = call.request
	provider, err := gateway.Providers.ProviderFor(ctx, selection)
	if err != nil {
		call.reject(ctx, err)
		return domain.ModelResult{}, err
	}
	lease, selected, err := gateway.acquire(ctx, call, selection, request)
	if err != nil {
		return domain.ModelResult{}, err
	}
	result, callErr := provider.Generate(ctx, selected, request)
	result.Usage = result.Usage.AttributedTo(selectionReference(selected))
	if callErr == nil {
		callErr = call.contract.checkResult(result)
	}
	releaseErr := lease.Release(context.WithoutCancel(ctx), result.Usage)
	call.finish(context.WithoutCancel(ctx), result.Usage, callErr)
	return result, errors.Join(callErr, releaseErr)
}

// Stream performs one governed streaming invocation and returns a lease-owning stream.
func (gateway *Gateway) Stream(ctx context.Context, selection domain.ModelSelection, request domain.ModelRequest) (contract.ModelStream, error) {
	call, err := gateway.admit(ctx, selection, request)
	if err != nil {
		return nil, err
	}
	request = call.request
	provider, err := gateway.Providers.ProviderFor(ctx, selection)
	if err != nil {
		call.reject(ctx, err)
		return nil, err
	}
	lease, selected, err := gateway.acquire(ctx, call, selection, request)
	if err != nil {
		return nil, err
	}
	stream, err := provider.Stream(ctx, selected, request)
	if err == nil && stream == nil {
		err = fmt.Errorf("model provider returned a nil stream")
	}
	if err != nil {
		call.finish(context.WithoutCancel(ctx), domain.Usage{}, err)
		return nil, errors.Join(err, lease.Release(context.WithoutCancel(ctx), domain.Usage{}))
	}
	return &leasedModelStream{stream: &contractStream{stream: stream, contract: call.contract}, lease: lease, call: call, releaseCtx: context.WithoutCancel(ctx)}, nil
}

func (gateway *Gateway) validate(selection domain.ModelSelection, request domain.ModelRequest) error {
	if gateway.RateLimiter == nil || gateway.Providers == nil || gateway.Capacity == nil {
		return fmt.Errorf("model gateway: rate limiter, provider registry, and capacity scheduler are required")
	}
	if request.TenantContext.TenantID <= 0 || strings.TrimSpace(request.RequestID) == "" {
		return fmt.Errorf("%w: tenant and request id are required", domain.ErrValidation)
	}
	if strings.TrimSpace(selection.Provider) == "" || strings.TrimSpace(selection.Model) == "" {
		return fmt.Errorf("%w: model provider and model are required", domain.ErrValidation)
	}
	if request.MaxOutputTokens <= 0 {
		return fmt.Errorf("%w: max output tokens must be positive", domain.ErrValidation)
	}
	return nil
}

// admit validates and rate-limits; a rejection is observed as an admission rejection.
func (gateway *Gateway) admit(ctx context.Context, selection domain.ModelSelection, request domain.ModelRequest) (*modelCall, error) {
	if err := gateway.validate(selection, request); err != nil {
		return nil, err
	}
	compiled, err := compileModelContract(request)
	if err != nil {
		return nil, err
	}
	if err := checkCapabilities(ctx, gateway.Catalog, selection, request); err != nil {
		return nil, err
	}
	if request.PromptCache {
		var err error
		if request.PromptCache, err = routeCaches(ctx, gateway.Catalog, selection, request.TenantContext); err != nil {
			return nil, err
		}
	}
	call := &modelCall{gateway: gateway, selection: selection, request: request, started: gateway.now(), contract: compiled,
		prefillTokens: inputTokens(gateway.PromptTokens, gateway.MediaTokens, request)}
	if err := gateway.RateLimiter.AllowModelCall(ctx, request); err != nil {
		call.admissionRejected(ctx, err)
		return nil, err
	}
	// Media is resolved after the rate limit, so a refused caller costs no storage calls.
	if call.request, err = gateway.resolveMedia(ctx, request); err != nil {
		call.reject(ctx, err)
		return nil, err
	}
	return call, nil
}

// acquire binds capacity to the selection, preserving every routing field and stamping the pool.
func (gateway *Gateway) acquire(ctx context.Context, call *modelCall, selection domain.ModelSelection, request domain.ModelRequest) (contract.CapacityLease, domain.ModelSelection, error) {
	lease, err := gateway.Capacity.Acquire(ctx, request, selection)
	if err != nil {
		call.reject(ctx, err)
		return nil, domain.ModelSelection{}, err
	}
	if lease == nil || strings.TrimSpace(lease.Pool()) == "" {
		invalidErr := fmt.Errorf("%w: capacity scheduler returned an invalid lease", domain.ErrNotReady)
		if lease != nil {
			invalidErr = errors.Join(invalidErr, lease.Release(context.WithoutCancel(ctx), domain.Usage{}))
		}
		call.reject(ctx, invalidErr)
		return nil, domain.ModelSelection{}, invalidErr
	}
	selection.CapacityPool = lease.Pool()
	call.granted(ctx, selection)
	return lease, selection, nil
}

var _ contract.ModelGateway = (*Gateway)(nil)

// resolveMedia gives every media reference its access URL on a copy of the request.
func (gateway *Gateway) resolveMedia(ctx context.Context, request domain.ModelRequest) (domain.ModelRequest, error) {
	if len(request.InputMedia()) == 0 {
		return request, nil
	}
	if gateway.Media == nil {
		return request, fmt.Errorf("%w: no media resolver to read input media", domain.ErrCapabilityUnsupported)
	}
	resolve := func(media []domain.MediaReference) ([]domain.MediaReference, error) {
		resolved := slices.Clone(media)
		for index := range resolved {
			accessURL, err := gateway.Media.ResolveMedia(ctx, request.TenantContext, resolved[index])
			if err == nil && strings.TrimSpace(accessURL) == "" {
				err = fmt.Errorf("%w: media resolver returned no access URL", domain.ErrNotReady)
			}
			if err != nil {
				return nil, err
			}
			resolved[index].AccessURL = accessURL
		}
		return resolved, nil
	}
	var err error
	if request.Media, err = resolve(request.Media); err != nil {
		return request, err
	}
	request.Messages = slices.Clone(request.Messages)
	for index := range request.Messages {
		if request.Messages[index].Media, err = resolve(request.Messages[index].Media); err != nil {
			return request, err
		}
	}
	return request, nil
}
