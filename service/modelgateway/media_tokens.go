package modelgateway

import (
	"math"

	"github.com/nauticana/scout/domain"
)

const (
	defaultImageTokens          = 1024
	defaultVideoTokensPerSecond = 300
)

// MediaTokens estimates the input tokens of a request's media before the call, for routing and
// budget reservation; the provider's reported usage settles the call. A zero field takes its
// default: 1024 tokens an image, 300 tokens a second of video.
type MediaTokens struct {
	Image          int64
	VideoPerSecond int64
}

// Estimate sums the media's tokens, a started second of video counting whole, saturating at
// math.MaxInt64. Media it cannot classify counts as nothing; the gateway refuses it.
func (tokens MediaTokens) Estimate(media []domain.MediaReference) int64 {
	image, video := tokens.Image, tokens.VideoPerSecond
	if image <= 0 {
		image = defaultImageTokens
	}
	if video <= 0 {
		video = defaultVideoTokensPerSecond
	}
	var total int64
	for _, item := range media {
		var cost int64
		switch capability, _ := item.InputCapability(); capability {
		case domain.CapabilityImageInput:
			cost = image
		case domain.CapabilityVideoInput:
			seconds := item.DurationSeconds()
			if seconds > math.MaxInt64/video {
				return math.MaxInt64
			}
			cost = seconds * video
		}
		if total > math.MaxInt64-cost {
			return math.MaxInt64
		}
		total += cost
	}
	return total
}
