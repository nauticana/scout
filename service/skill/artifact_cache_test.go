package skill

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nauticana/keel/common"

	"github.com/nauticana/scout/domain"
)

func TestArtifactCacheInstallsVerifiesAndPrunes(t *testing.T) {
	served := map[string][]byte{"/render.py": []byte("print('render')\n"), "/tampered": []byte("evil")}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(served[r.URL.Path]) }))
	defer server.Close()
	public, private, _ := ed25519.GenerateKey(nil)
	sha := common.Sha256Hex(string(served["/render.py"]))
	link := domain.SkillArtifactLink{SkillID: "render", Version: "abc", URL: server.URL + "/render.py", File: domain.SkillFile{
		Path: "scripts/render.py", Kind: domain.SkillFileArtifact, SHA256: sha, SizeBytes: 16,
		PathKeys: []string{"asset"},
	}}
	link.File.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(private, link.File.SignedMessage()))
	dir := t.TempDir()
	stale := filepath.Join(dir, "render", "abc", "gone.py")
	other := filepath.Join(dir, "render", "older", "scripts", "render.py")
	_ = os.MkdirAll(filepath.Dir(other), 0o700)
	_ = os.WriteFile(other, []byte("x"), 0o600)
	_ = os.MkdirAll(filepath.Dir(stale), 0o700)
	_ = os.WriteFile(stale, []byte("x"), 0o600)
	cache := &ArtifactCache{Dir: dir, PublicKey: public, MaxBytes: 1 << 10, HTTP: server.Client()}
	ctx := context.Background()
	if err := cache.Sync(ctx, []domain.SkillArtifactLink{link}); err != nil {
		t.Fatal(err)
	}
	installed, err := os.ReadFile(filepath.Join(dir, "render", "abc", "scripts", "render.py"))
	if err != nil || string(installed) != "print('render')\n" {
		t.Fatalf("installed = %q, %v", installed, err)
	}
	if _, err = os.Stat(stale); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a file the manifest does not name must be removed, got %v", err)
	}
	if _, err = os.Stat(other); err != nil {
		t.Fatalf("another version's folder must survive, got %v", err)
	}
	rehomed := link
	rehomed.File.Path, rehomed.File.PathKeys = "scripts/other.py", nil
	if err = cache.Sync(ctx, []domain.SkillArtifactLink{rehomed}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("signed bytes under another path or without their path keys are refused, got %v", err)
	}
	tampered := link
	tampered.URL = server.URL + "/tampered"
	tampered.Version = "def"
	if err = cache.Sync(ctx, []domain.SkillArtifactLink{tampered}); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("bytes with another hash are refused, got %v", err)
	}
	unsigned := link
	unsigned.File.Signature = ""
	if err = cache.Sync(ctx, []domain.SkillArtifactLink{unsigned}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("a pinned key refuses an unsigned artifact, got %v", err)
	}
	escaping := link
	escaping.File.Path = "../escape.py"
	if err = cache.Sync(ctx, []domain.SkillArtifactLink{escaping}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("a path leaving the folder is refused, got %v", err)
	}
	target := filepath.Join(dir, "render", "abc", "scripts", "render.py")
	outside := filepath.Join(t.TempDir(), "outside.py")
	_ = os.WriteFile(outside, served["/render.py"], 0o600)
	_ = os.Remove(target)
	if err = os.Symlink(outside, target); err != nil {
		t.Fatal(err)
	}
	if err = cache.Sync(ctx, []domain.SkillArtifactLink{link}); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Lstat(target); err != nil || !info.Mode().IsRegular() {
		t.Fatalf("a symlinked artifact must be replaced by a regular file, got %v %v", info, err)
	}
	wrongSize := link
	wrongSize.Version, wrongSize.File.SizeBytes = "size", 15
	if err = cache.Sync(ctx, []domain.SkillArtifactLink{wrongSize}); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("bytes of another size are refused, got %v", err)
	}
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(served["/render.py"]) }))
	defer plain.Close()
	redirecting := httptest.NewTLSServer(http.RedirectHandler(plain.URL+"/render.py", http.StatusFound))
	defer redirecting.Close()
	downgraded := link
	downgraded.Version, downgraded.URL = "redirect", redirecting.URL+"/render.py"
	redirectCache := &ArtifactCache{Dir: dir, PublicKey: public, MaxBytes: 1 << 10, HTTP: redirecting.Client()}
	if err = redirectCache.Sync(ctx, []domain.SkillArtifactLink{downgraded}); err == nil || !strings.Contains(err.Error(), "download failed") {
		t.Fatalf("a redirect to http is refused, got %v", err)
	}
	for arguments, ok := range map[string]bool{
		`{"asset":"clips/a.mp4"}`:                  true,
		`{"steps":[{"asset":"../../etc/passwd"}]}`: false,
		`{"asset":"/etc/passwd"}`:                  false,
		`{"asset":3}`:                              false,
		`{"other":"/anything"}`:                    true,
	} {
		if err = cache.CheckPaths(link, []byte(arguments)); (err == nil) != ok {
			t.Fatalf("CheckPaths(%s) = %v, want ok %v", arguments, err, ok)
		}
	}
}
