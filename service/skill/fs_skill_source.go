package skill

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"

	"github.com/nauticana/scout/contract"
	"github.com/nauticana/scout/domain"
)

// FSSkillSource reads every regular file of a file system, such as an embedded folder or an
// uploaded zip archive, within Limits; reading stops at the first bound it passes.
type FSSkillSource struct {
	FS     fs.FS
	Limits domain.SkillSourceLimits
}

var _ contract.SkillSource = FSSkillSource{}

func (source FSSkillSource) Files(ctx context.Context) ([]domain.SkillSourceFile, error) {
	limits, err := source.Limits.Resolved()
	if err != nil {
		return nil, err
	}
	if source.FS == nil {
		return nil, fmt.Errorf("%w: skill source needs a file system", domain.ErrNotReady)
	}
	var files []domain.SkillSourceFile
	budget := limits.MaxBytes
	err = fs.WalkDir(source.FS, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		if err = ctx.Err(); err != nil {
			return err
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("%w: %s is not a regular file", domain.ErrValidation, name)
		}
		if len(files) == limits.MaxFiles {
			return fmt.Errorf("%w: the source holds more than %d files", domain.ErrValidation, limits.MaxFiles)
		}
		file, err := source.FS.Open(name)
		if err != nil {
			return fmt.Errorf("open %s: %w", name, err)
		}
		data, err := readBounded(file, name, min(limits.MaxFileBytes, budget))
		if err != nil {
			return err
		}
		budget -= len(data)
		files = append(files, domain.SkillSourceFile{Path: name, Data: data})
		return nil
	})
	return files, err
}

// readBounded reads and closes a source file, refusing one larger than limit bytes.
func readBounded(file io.ReadCloser, name string, limit int) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(file, int64(limit)+1))
	if err = errors.Join(err, file.Close()); err != nil {
		return nil, fmt.Errorf("read %s: %w", name, err)
	}
	if len(data) > limit {
		return nil, fmt.Errorf("%w: %s passes the source's size limits", domain.ErrValidation, name)
	}
	return data, nil
}
