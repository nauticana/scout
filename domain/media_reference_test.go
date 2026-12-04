package domain

import (
	"errors"
	"strings"
	"testing"
)

func TestMediaReferenceNamesOneDigestedImageOrVideo(t *testing.T) {
	video := MediaReference{ObjectRef: ObjectRef{URI: "object://media/t7/ride.mp4", Digest: strings.Repeat("0f", 32)}, ContentType: "video/mp4", SizeBytes: 1, DurationMillis: 1001}
	if err := video.Validate(); err != nil || video.DurationSeconds() != 2 {
		t.Fatalf("video: %v, %d seconds", err, video.DurationSeconds())
	}
	if capability, err := video.InputCapability(); err != nil || capability != CapabilityVideoInput || !capability.Valid() {
		t.Fatalf("capability = %q, %v", capability, err)
	}
	for name, mutate := range map[string]func(*MediaReference){
		"uppercase digest": func(m *MediaReference) { m.Digest = strings.Repeat("0F", 32) },
		"prefixed digest":  func(m *MediaReference) { m.Digest = "sha256:" + m.Digest },
		"spaced URI":       func(m *MediaReference) { m.URI = "object://media/t7/ride 1.mp4" },
		"parameters":       func(m *MediaReference) { m.ContentType = "video/mp4; codecs=avc1" },
		"wildcard":         func(m *MediaReference) { m.ContentType = "video/*" },
		"uppercase type":   func(m *MediaReference) { m.ContentType = "Video/MP4" },
		"negative size":    func(m *MediaReference) { m.SizeBytes = -1 },
	} {
		media := video
		mutate(&media)
		if err := media.Validate(); !errors.Is(err, ErrValidation) {
			t.Errorf("%s: error = %v, want ErrValidation", name, err)
		}
	}
	request := ModelRequest{Media: []MediaReference{video}, Messages: []ModelMessage{{Role: ModelRoleUser, Media: []MediaReference{video}}, {Role: ModelRoleAssistant}}}
	if got := request.InputMedia(); len(got) != 2 || len(request.Media) != 1 {
		t.Fatalf("input media = %d, request media = %d", len(got), len(request.Media))
	}
}
