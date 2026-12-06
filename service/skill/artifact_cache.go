package skill

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"

	"github.com/nauticana/keel/common"

	"github.com/nauticana/scout/domain"
)

// ArtifactCache keeps a worker's copy of releases' skill artifacts at Dir/<skill>/<version>/<path>.
// Sync makes each version folder a manifest names equal to it: a file with the recorded size
// and hash is kept, the rest is fetched and installed only with that size and hash, and other
// files in those folders are removed. Folders of versions the manifest does not name are left
// alone, so releases with different artifact versions run side by side; the worker removes a
// version folder no live release names.
type ArtifactCache struct {
	Dir string
	// PublicKey, when set, refuses an artifact without a valid ed25519 signature of its SignedMessage.
	PublicKey ed25519.PublicKey
	// MaxBytes bounds one artifact (agent_skill_file_max_bytes).
	MaxBytes int64
	// HTTP downloads artifacts; nil takes a client without a timeout, so bound Sync's context.
	HTTP *http.Client
}

// Sync installs the manifest Artifacts returned. Every file operation goes through an os.Root,
// so no name or symlink reaches outside Dir.
func (cache *ArtifactCache) Sync(ctx context.Context, links []domain.SkillArtifactLink) error {
	if cache.Dir == "" || cache.MaxBytes <= 0 {
		return fmt.Errorf("%w: artifact cache needs a folder and a positive size bound", domain.ErrNotReady)
	}
	if err := os.MkdirAll(cache.Dir, 0o700); err != nil {
		return err
	}
	root, err := os.OpenRoot(cache.Dir)
	if err != nil {
		return err
	}
	defer root.Close() //nolint:errcheck // nothing written through the handle itself
	keep, folders := map[string]bool{}, map[string]bool{}
	for _, link := range links {
		name, err := cache.local(link, link.File.Path)
		if err != nil {
			return err
		}
		keep[filepath.ToSlash(name)] = true
		folders[path.Join(link.SkillID, link.Version)] = true
		if err = cache.verify(link.File); err != nil {
			return err
		}
		if cache.installed(root, name, link.File) {
			continue
		}
		if err = cache.fetch(ctx, root, link, name); err != nil {
			return fmt.Errorf("artifact %s of skill %s@%s: %w", link.File.Path, link.SkillID, link.Version, err)
		}
	}
	for folder := range folders {
		err = fs.WalkDir(root.FS(), folder, func(name string, entry fs.DirEntry, err error) error {
			if errors.Is(err, fs.ErrNotExist) || err == nil && (entry.IsDir() || keep[name]) {
				return nil
			}
			if err != nil {
				return err
			}
			return root.Remove(name)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// installed reports whether name is a regular file with the manifest's size and hash.
func (cache *ArtifactCache) installed(root *os.Root, name string, file domain.SkillFile) bool {
	info, err := root.Lstat(name)
	if err != nil || !info.Mode().IsRegular() || info.Size() != file.SizeBytes {
		return false
	}
	have, err := root.ReadFile(name)
	return err == nil && common.Sha256Hex(string(have)) == file.SHA256
}

// Path resolves a path relative to the link's version folder, refusing one that leaves it.
func (cache *ArtifactCache) Path(link domain.SkillArtifactLink, name string) (string, error) {
	local, err := cache.local(link, name)
	if err != nil {
		return "", err
	}
	return filepath.Join(cache.Dir, local), nil
}

func (*ArtifactCache) local(link domain.SkillArtifactLink, name string) (string, error) {
	for _, part := range []string{link.SkillID, link.Version, name} {
		if !filepath.IsLocal(filepath.FromSlash(part)) {
			return "", fmt.Errorf("%w: %q leaves the artifact folder", domain.ErrValidation, part)
		}
	}
	return filepath.Join(link.SkillID, link.Version, filepath.FromSlash(name)), nil
}

// CheckPaths refuses arguments whose declared path keys, at any depth, name anything but a
// relative path inside the artifact's version folder.
func (cache *ArtifactCache) CheckPaths(link domain.SkillArtifactLink, arguments []byte) error {
	if len(link.File.PathKeys) == 0 {
		return nil
	}
	var tree any
	if err := json.Unmarshal(arguments, &tree); err != nil {
		return fmt.Errorf("%w: tool arguments: %w", domain.ErrValidation, err)
	}
	return cache.checkNode(link, tree)
}

func (cache *ArtifactCache) checkNode(link domain.SkillArtifactLink, node any) error {
	switch value := node.(type) {
	case map[string]any:
		for key, child := range value {
			if slices.Contains(link.File.PathKeys, key) {
				name, ok := child.(string)
				if !ok {
					return fmt.Errorf("%w: %q must be a path", domain.ErrValidation, key)
				}
				if _, err := cache.Path(link, name); err != nil {
					return err
				}
			}
			if err := cache.checkNode(link, child); err != nil {
				return err
			}
		}
	case []any:
		for _, child := range value {
			if err := cache.checkNode(link, child); err != nil {
				return err
			}
		}
	}
	return nil
}

func (cache *ArtifactCache) verify(file domain.SkillFile) error {
	if cache.PublicKey == nil {
		return nil
	}
	signature, err := base64.StdEncoding.DecodeString(file.Signature)
	if err != nil || !ed25519.Verify(cache.PublicKey, file.SignedMessage(), signature) {
		return fmt.Errorf("%w: artifact %s is not signed by the pinned key", domain.ErrForbidden, file.Path)
	}
	return nil
}

func (cache *ArtifactCache) fetch(ctx context.Context, root *os.Root, link domain.SkillArtifactLink, name string) error {
	if address, err := url.Parse(link.URL); err != nil || address.Scheme != "https" {
		return fmt.Errorf("%w: the artifact link is not https", domain.ErrValidation)
	}
	if link.File.SizeBytes > cache.MaxBytes {
		return fmt.Errorf("%w: %d bytes is over %d", domain.ErrValidation, link.File.SizeBytes, cache.MaxBytes)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, link.URL, nil)
	if err != nil {
		return errors.New("the artifact request cannot be built")
	}
	client := http.Client{}
	if cache.HTTP != nil {
		client = *cache.HTTP
	}
	client.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		if next.URL.Scheme != "https" || len(via) >= 10 {
			return errors.New("the artifact redirect is not https or too long")
		}
		return nil
	}
	response, err := client.Do(request)
	if err != nil {
		return errors.New("the artifact download failed") // the URL carries a signature; keep it out
	}
	defer response.Body.Close() //nolint:errcheck // read-only body
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("storage answered %d", response.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, link.File.SizeBytes+1))
	if err != nil {
		return err
	}
	if int64(len(data)) != link.File.SizeBytes || common.Sha256Hex(string(data)) != link.File.SHA256 {
		return fmt.Errorf("%w: the downloaded bytes do not have the recorded size and hash", domain.ErrConflict)
	}
	if err = root.MkdirAll(filepath.Dir(name), 0o700); err != nil {
		return err
	}
	partial := name + "." + rand.Text() + ".part"
	if err = root.WriteFile(partial, data, 0o600); err != nil {
		return err
	}
	return root.Rename(partial, name)
}
