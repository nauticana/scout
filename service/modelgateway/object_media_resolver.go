package modelgateway

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/nauticana/keel/storage"

	"github.com/nauticana/scout/contract"
	"github.com/nauticana/scout/domain"
)

const (
	defaultMediaURLSeconds      = 900
	defaultMediaDigestAttribute = "sha256"
)

// ObjectMediaResolver resolves media kept in one keel object storage bucket. The object must sit
// under the tenant's key prefix, hold the referenced size and content type, and carry the
// referenced digest in its DigestAttribute, which whoever stores the object records.
type ObjectMediaResolver struct {
	Storage storage.ObjectStorage
	// KeyPrefix is the prefix every object key of the tenant starts with; an empty answer refuses the tenant.
	KeyPrefix func(tenantID int64) string
	// DigestAttribute names the object attribute holding the SHA-256 hex digest; empty takes "sha256".
	DigestAttribute string
	// URLSeconds is how long an access URL lives; zero takes 900.
	URLSeconds int
}

var _ contract.MediaResolver = (*ObjectMediaResolver)(nil)

func (resolver *ObjectMediaResolver) ResolveMedia(ctx context.Context, tenant domain.TenantContext, media domain.MediaReference) (string, error) {
	if resolver.Storage == nil || resolver.KeyPrefix == nil {
		return "", fmt.Errorf("%w: media resolver needs object storage and a tenant key prefix", domain.ErrNotReady)
	}
	if resolver.URLSeconds < 0 {
		return "", fmt.Errorf("%w: media URL lifetime cannot be negative", domain.ErrValidation)
	}
	address, err := domain.ParseObjectAddress(media.URI)
	if err != nil {
		return "", err
	}
	prefix := resolver.KeyPrefix(tenant.TenantID)
	if tenant.TenantID <= 0 || prefix == "" || address.Bucket != resolver.Storage.Bucket() || !strings.HasPrefix(address.Key, prefix) ||
		strings.Contains("/"+address.Key+"/", "/../") {
		return "", fmt.Errorf("%w: media %q is outside tenant %d's objects", domain.ErrForbidden, media.URI, tenant.TenantID)
	}
	info, err := resolver.Storage.StatObject(ctx, address.Key)
	if errors.Is(err, storage.ErrNotFound) {
		return "", fmt.Errorf("%w: media %q", domain.ErrNotFound, media.URI)
	}
	if err != nil {
		return "", fmt.Errorf("media %q: %w", media.URI, err)
	}
	if info.Size != media.SizeBytes || info.ContentType != "" && info.ContentType != media.ContentType {
		return "", fmt.Errorf("%w: media %q is stored as %d bytes of %q", domain.ErrValidation, media.URI, info.Size, info.ContentType)
	}
	attributes, err := resolver.Storage.GetObjectAttributes(ctx, address.Key)
	if err != nil {
		return "", fmt.Errorf("media %q: %w", media.URI, err)
	}
	attribute := resolver.DigestAttribute
	if attribute == "" {
		attribute = defaultMediaDigestAttribute
	}
	if attributes[attribute] != media.Digest {
		return "", fmt.Errorf("%w: media %q does not carry the referenced digest", domain.ErrValidation, media.URI)
	}
	seconds := resolver.URLSeconds
	if seconds == 0 {
		seconds = defaultMediaURLSeconds
	}
	accessURL, err := resolver.Storage.GetSignedURL(ctx, address.Key, seconds)
	if err != nil {
		return "", fmt.Errorf("media %q: %w", media.URI, err)
	}
	return accessURL, nil
}
