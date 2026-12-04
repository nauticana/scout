package fake

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/nauticana/keel/storage"
)

func TestObjectStorageReportsStoredSizeAndTypeAndSignsUploads(t *testing.T) {
	ctx := context.Background()
	store := &ObjectStorage{Name: "bucket"}
	if err := store.PutObject(ctx, "a/b", bytes.NewReader([]byte("12345")), "video/mp4", nil); err != nil {
		t.Fatal(err)
	}
	info, err := store.StatObject(ctx, "a/b")
	if err != nil || info.Size != 5 || info.ContentType != "video/mp4" {
		t.Fatalf("stat = %+v, %v", info, err)
	}
	if err := store.DeleteObject(ctx, "a/b"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.StatObject(ctx, "a/b"); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("stat after delete: %v", err)
	}
	upload, err := store.GetSignedUploadURL(ctx, "a/c", "image/png", 60)
	if err != nil || upload.URL != store.PublicURL("a/c") || upload.Headers["Content-Type"] != "image/png" || upload.Headers["If-None-Match"] != "*" {
		t.Fatalf("upload = %+v, %v", upload, err)
	}
	for _, seconds := range []int{0, storage.MaxSignedURLSeconds + 1} {
		if _, err := store.GetSignedUploadURL(ctx, "a/c", "image/png", seconds); !errors.Is(err, storage.ErrInvalidExpiry) {
			t.Fatalf("expiry %d: %v", seconds, err)
		}
	}
}
