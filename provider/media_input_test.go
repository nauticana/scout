package provider

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/nauticana/scout/domain"
)

func mediaRequest(contentType, accessURL string) domain.ModelRequest {
	media := domain.MediaReference{ObjectRef: domain.ObjectRef{URI: "object://media/t7/item", Digest: strings.Repeat("a", 64)},
		ContentType: contentType, SizeBytes: 4, AccessURL: accessURL}
	return domain.ModelRequest{Prompt: []byte("describe"), MaxOutputTokens: 10, Media: []domain.MediaReference{media}}
}

func TestAdaptersSendResolvedMediaByURL(t *testing.T) {
	const link = "https://signed.example/item"
	selection := domain.ModelSelection{Model: "m"}
	contents, _, err := (&Google{}).contentParams(mediaRequest("video/mp4", link))
	if err != nil || len(contents) != 1 || len(contents[0].Parts) != 2 || contents[0].Parts[1].FileData.FileURI != link || contents[0].Parts[1].FileData.MIMEType != "video/mp4" {
		t.Fatalf("google contents = %+v, %v", contents, err)
	}
	for name, build := range map[string]func(domain.ModelRequest) (any, error){
		"anthropic": func(r domain.ModelRequest) (any, error) { return (&Anthropic{}).messageParams(selection, r) },
		"openai":    func(r domain.ModelRequest) (any, error) { return (&OpenAI{}).completionParams(selection, r) },
		"responses": func(r domain.ModelRequest) (any, error) {
			r.Search = &domain.SearchGrounding{}
			return (&OpenAI{}).responseParams(selection, r)
		},
	} {
		params, err := build(mediaRequest("image/png", link))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		body, err := json.Marshal(params)
		if err != nil || !strings.Contains(string(body), link) || !strings.Contains(string(body), "describe") {
			t.Fatalf("%s body = %s, %v", name, body, err)
		}
		if _, err := build(mediaRequest("video/mp4", link)); !errors.Is(err, domain.ErrCapabilityUnsupported) {
			t.Fatalf("%s video: error = %v, want ErrCapabilityUnsupported", name, err)
		}
		if _, err := build(mediaRequest("image/png", "")); !errors.Is(err, domain.ErrCapabilityUnsupported) {
			t.Fatalf("%s unresolved: error = %v, want ErrCapabilityUnsupported", name, err)
		}
	}
	if _, _, err := (&Google{}).contentParams(mediaRequest("video/mp4", "")); !errors.Is(err, domain.ErrCapabilityUnsupported) {
		t.Fatalf("google unresolved: error = %v", err)
	}
}
