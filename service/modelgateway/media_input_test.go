package modelgateway

import (
	"bytes"
	"context"
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/nauticana/scout/contract"
	"github.com/nauticana/scout/domain"
	"github.com/nauticana/scout/fake"
)

var mediaDigest = strings.Repeat("ab", 32)

func rideVideo() domain.MediaReference {
	return domain.MediaReference{ObjectRef: domain.ObjectRef{URI: "object://media/t7/ride.mp4", Digest: mediaDigest},
		ContentType: "video/mp4", SizeBytes: 4, DurationMillis: 2500}
}

func TestInputMediaRequiresItsCapabilityAndAResolver(t *testing.T) {
	request := validModelRequest()
	request.Media = []domain.MediaReference{rideVideo()}
	request.Messages = []domain.ModelMessage{{Role: domain.ModelRoleUser, Media: []domain.MediaReference{{
		ObjectRef: domain.ObjectRef{URI: "object://media/t7/frame.png", Digest: mediaDigest}, ContentType: "image/png", SizeBytes: 9}}}}
	required := RequiredCapabilities(request)
	if len(required) != 2 || required[0] != domain.CapabilityVideoInput || required[1] != domain.CapabilityImageInput {
		t.Fatalf("required = %q", required)
	}
	resolver := fake.MediaResolverFunc(func(_ context.Context, _ domain.TenantContext, media domain.MediaReference) (string, error) {
		return "https://signed.example/" + media.URI, nil
	})
	// A route that reads images only cannot take the video.
	gateway, invoked := contractGateway(t, []domain.ModelCapability{domain.CapabilityImageInput}, domain.ModelResult{})
	gateway.Media = resolver
	if _, err := gateway.Generate(context.Background(), contractSelection, request); !errors.Is(err, domain.ErrCapabilityUnsupported) || *invoked != 0 {
		t.Fatalf("image-only route: error = %v, invoked = %v", err, *invoked)
	}
	gateway, invoked = contractGateway(t, []domain.ModelCapability{domain.CapabilityImageInput, domain.CapabilityVideoInput}, domain.ModelResult{})
	if _, err := gateway.Generate(context.Background(), contractSelection, request); !errors.Is(err, domain.ErrCapabilityUnsupported) || *invoked != 0 {
		t.Fatalf("no resolver: error = %v, invoked = %v", err, *invoked)
	}
	gateway.Media = fake.MediaResolverFunc(func(context.Context, domain.TenantContext, domain.MediaReference) (string, error) {
		return "", domain.ErrForbidden
	})
	if _, err := gateway.Stream(context.Background(), contractSelection, request); !errors.Is(err, domain.ErrForbidden) || *invoked != 0 {
		t.Fatalf("refused media: error = %v, invoked = %v", err, *invoked)
	}
}

func TestGatewayHandsTheProviderResolvedMediaAndLeavesTheCallersRequest(t *testing.T) {
	var sent domain.ModelRequest
	registry := NewProviderRegistry()
	if err := registry.Register("provider", &fake.ModelProvider{
		GenerateFunc: func(_ context.Context, _ domain.ModelSelection, request domain.ModelRequest) (domain.ModelResult, error) {
			sent = request
			return domain.ModelResult{Output: []byte("ok")}, nil
		},
		StreamFunc: func(context.Context, domain.ModelSelection, domain.ModelRequest) (contract.ModelStream, error) {
			return nil, nil
		},
	}); err != nil {
		t.Fatal(err)
	}
	gateway, _ := contractGateway(t, []domain.ModelCapability{domain.CapabilityVideoInput}, domain.ModelResult{})
	gateway.Providers = registry
	gateway.Media = fake.MediaResolverFunc(func(_ context.Context, tenant domain.TenantContext, _ domain.MediaReference) (string, error) {
		if tenant.TenantID != 7 {
			t.Fatalf("tenant = %d", tenant.TenantID)
		}
		return "https://signed.example/ride", nil
	})
	request := validModelRequest()
	request.Media = []domain.MediaReference{rideVideo()}
	request.Messages = []domain.ModelMessage{{Role: domain.ModelRoleUser, Text: []byte("and this"), Media: []domain.MediaReference{rideVideo()}}}
	if _, err := gateway.Generate(context.Background(), contractSelection, request); err != nil {
		t.Fatal(err)
	}
	if sent.Media[0].AccessURL != "https://signed.example/ride" || sent.Messages[0].Media[0].AccessURL != "https://signed.example/ride" {
		t.Fatalf("provider media = %+v %+v", sent.Media, sent.Messages)
	}
	if request.Media[0].AccessURL != "" || request.Messages[0].Media[0].AccessURL != "" {
		t.Fatalf("caller's request was resolved in place: %+v", request)
	}
}

func TestGatewayRefusesMalformedMedia(t *testing.T) {
	for name, mutate := range map[string]func(*domain.MediaReference){
		"supplied access URL": func(m *domain.MediaReference) { m.AccessURL = "https://attacker.example/x" },
		"no digest":           func(m *domain.MediaReference) { m.Digest = "" },
		"not an object URI":   func(m *domain.MediaReference) { m.URI = "ride.mp4" },
		"no size":             func(m *domain.MediaReference) { m.SizeBytes = 0 },
		"video without time":  func(m *domain.MediaReference) { m.DurationMillis = 0 },
		"image with time":     func(m *domain.MediaReference) { m.ContentType = "image/png" },
		"audio":               func(m *domain.MediaReference) { m.ContentType = "audio/mpeg" },
	} {
		gateway, invoked := contractGateway(t, []domain.ModelCapability{domain.CapabilityVideoInput, domain.CapabilityImageInput}, domain.ModelResult{})
		gateway.Media = fake.MediaResolverFunc(func(context.Context, domain.TenantContext, domain.MediaReference) (string, error) {
			return "https://signed.example/x", nil
		})
		media := rideVideo()
		mutate(&media)
		request := validModelRequest()
		request.Media = []domain.MediaReference{media}
		if _, err := gateway.Generate(context.Background(), contractSelection, request); !errors.Is(err, domain.ErrValidation) || *invoked != 0 {
			t.Errorf("%s: error = %v, invoked = %v", name, err, *invoked)
		}
	}
	gateway, _ := contractGateway(t, []domain.ModelCapability{domain.CapabilityVideoInput}, domain.ModelResult{})
	request := validModelRequest()
	request.Messages = []domain.ModelMessage{{Role: domain.ModelRoleAssistant, Text: []byte("x"), Media: []domain.MediaReference{rideVideo()}}}
	if _, err := gateway.Generate(context.Background(), contractSelection, request); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("assistant media: error = %v", err)
	}
}

func TestMediaTokensCountAStartedSecondAndSaturate(t *testing.T) {
	image := domain.MediaReference{ContentType: "image/png"}
	if got := (MediaTokens{}).Estimate([]domain.MediaReference{rideVideo(), image}); got != 3*300+1024 {
		t.Fatalf("default estimate = %d", got)
	}
	if got := (MediaTokens{Image: 10, VideoPerSecond: 2}).Estimate([]domain.MediaReference{rideVideo(), image}); got != 16 {
		t.Fatalf("configured estimate = %d", got)
	}
	long := rideVideo()
	long.DurationMillis = math.MaxInt64
	if got := (MediaTokens{VideoPerSecond: 65536}).Estimate([]domain.MediaReference{long, image}); got != math.MaxInt64 {
		t.Fatalf("overflow estimate = %d", got)
	}
	request := validModelRequest()
	request.Prompt, request.Media = []byte("12345678"), []domain.MediaReference{image}
	if got := inputTokens(nil, MediaTokens{}, request); got != 2+1024 {
		t.Fatalf("input tokens = %d", got)
	}
}

func TestObjectMediaResolverSignsOnlyTheTenantsMatchingObject(t *testing.T) {
	ctx := context.Background()
	store := &fake.ObjectStorage{Name: "media"}
	if err := store.PutObject(ctx, "t7/ride.mp4", bytes.NewReader([]byte("ride")), "video/mp4", map[string]string{"sha256": mediaDigest}); err != nil {
		t.Fatal(err)
	}
	if err := store.PutObject(ctx, "t7/bare.mp4", bytes.NewReader([]byte("ride")), "video/mp4", nil); err != nil {
		t.Fatal(err)
	}
	resolver := &ObjectMediaResolver{Storage: store, KeyPrefix: func(tenantID int64) string {
		if tenantID == 7 {
			return "t7/"
		}
		return ""
	}}
	tenant := domain.TenantContext{TenantID: 7}
	if got, err := resolver.ResolveMedia(ctx, tenant, rideVideo()); err != nil || got != store.PublicURL("t7/ride.mp4") {
		t.Fatalf("resolve = %q, %v", got, err)
	}
	cases := []struct {
		name   string
		tenant int64
		mutate func(*domain.MediaReference)
		want   error
	}{
		{"another tenant's object", 7, func(m *domain.MediaReference) { m.URI = "object://media/t8/ride.mp4" }, domain.ErrForbidden},
		{"a tenant without a prefix", 8, func(*domain.MediaReference) {}, domain.ErrForbidden},
		{"another bucket", 7, func(m *domain.MediaReference) { m.URI = "object://other/t7/ride.mp4" }, domain.ErrForbidden},
		{"path escape", 7, func(m *domain.MediaReference) { m.URI = "object://media/t7/../t8/ride.mp4" }, domain.ErrForbidden},
		{"missing object", 7, func(m *domain.MediaReference) { m.URI = "object://media/t7/gone.mp4" }, domain.ErrNotFound},
		{"other size", 7, func(m *domain.MediaReference) { m.SizeBytes = 5 }, domain.ErrValidation},
		{"other content type", 7, func(m *domain.MediaReference) { m.ContentType = "video/webm" }, domain.ErrValidation},
		{"other digest", 7, func(m *domain.MediaReference) { m.Digest = strings.Repeat("cd", 32) }, domain.ErrValidation},
		{"object without a digest", 7, func(m *domain.MediaReference) { m.URI = "object://media/t7/bare.mp4" }, domain.ErrValidation},
	}
	for _, item := range cases {
		media := rideVideo()
		item.mutate(&media)
		if _, err := resolver.ResolveMedia(ctx, domain.TenantContext{TenantID: item.tenant}, media); !errors.Is(err, item.want) {
			t.Errorf("%s: error = %v, want %v", item.name, err, item.want)
		}
	}
	if _, err := (&ObjectMediaResolver{}).ResolveMedia(ctx, tenant, rideVideo()); !errors.Is(err, domain.ErrNotReady) {
		t.Fatalf("zero resolver: error = %v", err)
	}
}
