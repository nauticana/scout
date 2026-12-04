package domain

import (
	"fmt"
	"strings"
)

// MediaReference names one stored image or video a model request hands the model to read. The
// bytes stay in object storage: the ObjectRef is the tenant-scoped object and its SHA-256 hex
// digest, and DurationMillis the playing time of a video, zero for an image.
type MediaReference struct {
	ObjectRef
	ContentType    string
	SizeBytes      int64
	DurationMillis int64
	// AccessURL is the short-lived link the gateway resolves for the adapter; a caller leaves it empty.
	AccessURL string `json:"-"`
}

// InputCapability is the capability a route must declare to read the media, by its content type.
func (media MediaReference) InputCapability() (ModelCapability, error) {
	kind, subtype, found := strings.Cut(media.ContentType, "/")
	if found && subtype != "" && media.ContentType == strings.ToLower(media.ContentType) && !strings.ContainsAny(media.ContentType, " \t\r\n;*") {
		switch kind {
		case "image":
			return CapabilityImageInput, nil
		case "video":
			return CapabilityVideoInput, nil
		}
	}
	return "", fmt.Errorf("%w: media content type %q is not a lowercase image or video type", ErrValidation, media.ContentType)
}

// DurationSeconds is the playing time in whole seconds, a started second counting whole.
func (media MediaReference) DurationSeconds() int64 {
	seconds := max(0, media.DurationMillis/1000)
	if media.DurationMillis%1000 > 0 {
		seconds++
	}
	return seconds
}

// Validate rejects a reference that does not name one digested, sized image or video, and one
// that already carries an access URL.
func (media MediaReference) Validate() error {
	capability, err := media.InputCapability()
	if err != nil {
		return err
	}
	if err := media.ObjectRef.Validate(); err != nil {
		return err
	}
	switch {
	case media.SizeBytes <= 0:
		return fmt.Errorf("%w: media %q needs a positive size", ErrValidation, media.URI)
	case capability == CapabilityVideoInput && media.DurationMillis <= 0:
		return fmt.Errorf("%w: video %q needs a positive duration", ErrValidation, media.URI)
	case capability == CapabilityImageInput && media.DurationMillis != 0:
		return fmt.Errorf("%w: image %q cannot carry a duration", ErrValidation, media.URI)
	case media.AccessURL != "":
		return fmt.Errorf("%w: media %q carries an access URL, which only the gateway sets", ErrValidation, media.URI)
	}
	return nil
}
