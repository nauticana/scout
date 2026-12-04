package guardrail

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/nauticana/scout/domain"
)

func video(millis, size int64) domain.MediaReference {
	return domain.MediaReference{ObjectRef: domain.ObjectRef{URI: "object://media/t7/ride.mp4", Digest: strings.Repeat("a", 64)},
		ContentType: "video/mp4", SizeBytes: size, DurationMillis: millis}
}

func TestInputMediaIsRefusedWithoutABlockingMediaAllowlist(t *testing.T) {
	h := newHarness(t, EnforcerConfig{})
	withMedia := request("pick the best moments")
	withMedia.Media = []domain.MediaReference{video(30_000, 1000)}
	flagged := rules(t, rule("release.media", domain.GuardrailKindMediaAllowlist, domain.GuardrailActionFlag, `{"content_types":["video/*"]}`))
	for name, config := range map[string]domain.GuardrailConfig{"no rule": {}, "flag only": flagged} {
		_, err := h.enforcer.BeforeModel(context.Background(), config, withMedia)
		var violation *ViolationError
		if !errors.As(err, &violation) || !errors.Is(err, domain.ErrForbidden) || violation.Stage != domain.GuardrailStageInput {
			t.Fatalf("%s: error = %v, want an input violation", name, err)
		}
	}
	// Media in a later message is input media too.
	inMessage := request("continue")
	inMessage.Messages = []domain.ModelMessage{{Role: domain.ModelRoleUser, Media: []domain.MediaReference{video(1000, 10)}}}
	if _, err := h.enforcer.BeforeModel(context.Background(), domain.GuardrailConfig{}, inMessage); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("message media: error = %v, want ErrForbidden", err)
	}
	if _, err := h.enforcer.BeforeModel(context.Background(), domain.GuardrailConfig{}, request("text only")); err != nil {
		t.Fatalf("text only: %v", err)
	}
}

func TestMediaAllowlistAdmitsOnlyListedBoundedMedia(t *testing.T) {
	h := newHarness(t, EnforcerConfig{})
	config := rules(t, rule("release.media", domain.GuardrailKindMediaAllowlist, domain.GuardrailActionBlock,
		`{"content_types":["video/mp4","image/*"],"max_bytes":1000,"max_seconds":30,"max_items":2}`))
	image := domain.MediaReference{ContentType: "image/png", SizeBytes: 10}
	cases := []struct {
		name    string
		media   []domain.MediaReference
		allowed bool
	}{
		{"listed video and wildcard image", []domain.MediaReference{video(30_000, 1000), image}, true},
		{"unlisted type", []domain.MediaReference{{ContentType: "video/webm", SizeBytes: 10, DurationMillis: 1000}}, false},
		{"too large", []domain.MediaReference{video(1000, 1001)}, false},
		{"a started second over", []domain.MediaReference{video(30_001, 10)}, false},
		{"too many", []domain.MediaReference{image, image, image}, false},
		{"unsized", []domain.MediaReference{{ContentType: "image/png"}}, false},
	}
	for _, item := range cases {
		withMedia := request("look")
		withMedia.Media = item.media
		_, err := h.enforcer.BeforeModel(context.Background(), config, withMedia)
		var violation *ViolationError
		if item.allowed && err != nil {
			t.Errorf("%s: %v", item.name, err)
		}
		if !item.allowed && (!errors.As(err, &violation) || len(violation.RuleIDs) != 1 || violation.RuleIDs[0] != "release.media") {
			t.Errorf("%s: error = %v, want a release.media violation", item.name, err)
		}
	}
}

func TestMediaAllowlistRejectsMalformedParams(t *testing.T) {
	h := newHarness(t, EnforcerConfig{})
	for _, params := range []string{`{}`, `{"content_types":["text/plain"]}`, `{"content_types":["*/*"]}`, `{"content_types":["Video/MP4"]}`,
		`{"content_types":["video/mp4"],"max_bytes":0}`, `{"content_types":["video/mp4"],"max_items":-1}`} {
		config := rules(t, rule("release.media", domain.GuardrailKindMediaAllowlist, domain.GuardrailActionBlock, params))
		if _, err := h.compiler.Compile(context.Background(), config); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("%s: error = %v, want ErrValidation", params, err)
		}
	}
}
