package skill

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/nauticana/keel/storage"

	"github.com/nauticana/scout/contract"
	"github.com/nauticana/scout/domain"
)

// ObjectSkillSource reads the objects under Prefix of a bucket within Limits. An empty prefix
// is refused, so a missing setting never lists the whole bucket.
type ObjectSkillSource struct {
	Storage storage.ObjectStorage
	Prefix  string
	Limits  domain.SkillSourceLimits
}

var _ contract.SkillSource = ObjectSkillSource{}

func (source ObjectSkillSource) Files(ctx context.Context) ([]domain.SkillSourceFile, error) {
	limits, err := source.Limits.Resolved()
	if err != nil {
		return nil, err
	}
	prefix := strings.Trim(source.Prefix, "/")
	if source.Storage == nil || prefix == "" {
		return nil, fmt.Errorf("%w: skill source needs a bucket and a prefix", domain.ErrNotReady)
	}
	prefix += "/"
	keys, err := source.Storage.ListObjects(ctx, prefix, limits.MaxFiles+1)
	if err != nil {
		return nil, fmt.Errorf("list %s: %w", prefix, err)
	}
	if len(keys) > limits.MaxFiles {
		return nil, fmt.Errorf("%w: %s holds more than %d objects", domain.ErrValidation, prefix, limits.MaxFiles)
	}
	slices.Sort(keys)
	files := make([]domain.SkillSourceFile, 0, len(keys))
	budget := limits.MaxBytes
	for _, key := range keys {
		if strings.HasSuffix(key, "/") { // a folder marker, not a file
			continue
		}
		object, err := source.Storage.GetObject(ctx, key)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", key, err)
		}
		data, err := readBounded(object, key, min(limits.MaxFileBytes, budget))
		if err != nil {
			return nil, err
		}
		budget -= len(data)
		files = append(files, domain.SkillSourceFile{Path: strings.TrimPrefix(key, prefix), Data: data})
	}
	return files, nil
}
