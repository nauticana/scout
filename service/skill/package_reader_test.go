package skill

import (
	"errors"
	"strings"
	"testing"

	"github.com/nauticana/scout/domain"
)

var testReader = PackageReader{Limits: domain.SkillSourceLimits{MaxFileBytes: 1 << 16, MaxFiles: 16, MaxBytes: 1 << 17}}

const renderProcedure = "---\nname: render\ndescription: Render an edit list.\ntools: [crawl]\npath_keys:\n  scripts/render.py: [asset, output]\n---\n# Render\n\nRun scripts/render.py with the preset."

func renderFiles() []domain.SkillSourceFile {
	return []domain.SkillSourceFile{
		{Path: "render/SKILL.md", Data: []byte(renderProcedure)},
		{Path: "render/references/titles.md", Data: []byte("---\nname: titles\ndescription: Title a clip.\n---\nUse short titles.")},
		{Path: "render/scripts/render.py", Data: []byte("print('render')\n")},
		{Path: "render/scripts/render.py.sig", Data: []byte("c2lnbmF0dXJl\n")},
		{Path: "render/presets/vertical.json", Data: []byte(`{"width":1080}`)},
		{Path: "render/NOTES.md", Data: []byte("plain notes")},
	}
}

func TestReadSplitsProceduresFromArtifacts(t *testing.T) {
	parsed, err := testReader.Read(renderFiles())
	if err != nil {
		t.Fatal(err)
	}
	if len(parsed.Skills) != 2 || parsed.Skills[0].SkillID != "render" || parsed.Skills[1].SkillID != "titles" {
		t.Fatalf("skills = %+v", parsed.Skills)
	}
	render := parsed.Skills[0]
	if render.DisplayName != "Render" || render.Summary != "Render an edit list." || len(render.Tools) != 1 || len(render.Version) != 12 {
		t.Fatalf("render = %+v", render)
	}
	kinds := map[string]domain.SkillFileKind{}
	for _, file := range render.Files {
		kinds[file.Path] = file.Kind
		if file.Path == "scripts/render.py" && (file.Signature != "c2lnbmF0dXJl" || strings.Join(file.PathKeys, ",") != "asset,output" || file.MediaType != "text/x-python") {
			t.Fatalf("script = %+v", file)
		}
	}
	want := map[string]domain.SkillFileKind{"SKILL.md": domain.SkillFileProcedure, "scripts/render.py": domain.SkillFileArtifact,
		"presets/vertical.json": domain.SkillFileArtifact, "NOTES.md": domain.SkillFileArtifact}
	if len(kinds) != len(want) {
		t.Fatalf("render files = %v", kinds)
	}
	for name, kind := range want {
		if kinds[name] != kind {
			t.Fatalf("render files = %v, want %v", kinds, want)
		}
	}
	if titles := parsed.Skills[1]; len(titles.Files) != 1 || titles.Files[0].Path != "references/titles.md" || titles.DisplayName != "" {
		t.Fatalf("titles = %+v", titles)
	}
	if len(parsed.Blobs) != 3 || !strings.HasPrefix(parsed.Digest, "sha256:") {
		t.Fatalf("blobs %d, digest %q", len(parsed.Blobs), parsed.Digest)
	}
}

func TestReadVersionFollowsContentOnly(t *testing.T) {
	first, _ := testReader.Read(renderFiles())
	moved := renderFiles()
	for i := range moved {
		moved[i].Path = "edit/" + moved[i].Path
	}
	second, err := testReader.Read(moved)
	if err != nil || second.Skills[0].Version != first.Skills[0].Version || second.Digest == first.Digest {
		t.Fatalf("a moved package keeps its versions and changes the source digest: %v", err)
	}
	changed := renderFiles()
	changed[2].Data = []byte("print('v2')\n")
	third, _ := testReader.Read(changed)
	if third.Skills[0].Version == first.Skills[0].Version || third.Skills[1].Version != first.Skills[1].Version {
		t.Fatal("a changed artifact versions only the skill it belongs to")
	}
}

func TestReadRefusesMalformedSources(t *testing.T) {
	for name, files := range map[string][]domain.SkillSourceFile{
		"no package":           {{Path: "x/run.py", Data: []byte("x")}},
		"outside a package":    append(renderFiles(), domain.SkillSourceFile{Path: "loose.py", Data: []byte("x")}),
		"nested package":       append(renderFiles(), domain.SkillSourceFile{Path: "render/inner/SKILL.md", Data: []byte(renderProcedure)}),
		"no front matter":      {{Path: "a/SKILL.md", Data: []byte("# Just text")}},
		"unclosed front":       {{Path: "a/SKILL.md", Data: []byte("---\nname: a\n")}},
		"no description":       {{Path: "a/SKILL.md", Data: []byte("---\nname: a\n---\nbody")}},
		"repeated skill":       {{Path: "a/SKILL.md", Data: []byte(renderProcedure)}, {Path: "b/SKILL.md", Data: []byte(renderProcedure)}},
		"unclean path":         {{Path: "a/../SKILL.md", Data: []byte(renderProcedure)}},
		"leading dot-dot":      {{Path: "../a/SKILL.md", Data: []byte(renderProcedure)}},
		"path keys of nothing": {{Path: "a/SKILL.md", Data: []byte(renderProcedure)}},
		"oversized":            {{Path: "a/SKILL.md", Data: make([]byte, testReader.Limits.MaxFileBytes+1)}},
		"bad signature":        {{Path: "a/SKILL.md", Data: []byte("---\nname: a\ndescription: d\n---\nb")}, {Path: "a/x.py", Data: []byte("x")}, {Path: "a/x.py.sig", Data: []byte("%%")}},
	} {
		if _, err := testReader.Read(files); !errors.Is(err, domain.ErrValidation) {
			t.Fatalf("%s: want ErrValidation, got %v", name, err)
		}
	}
	full := make([]byte, testReader.Limits.MaxFileBytes)
	if _, err := testReader.Read([]domain.SkillSourceFile{{Path: "a/SKILL.md", Data: full}, {Path: "a/b", Data: full}, {Path: "a/c", Data: full}}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("files within the per-file bound but over the total are refused, got %v", err)
	}
	if _, err := (PackageReader{}).Read(renderFiles()); err != nil {
		t.Fatalf("zero limits take the defaults, got %v", err)
	}
	if _, err := (PackageReader{Limits: domain.SkillSourceLimits{MaxFiles: -1}}).Read(renderFiles()); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("a negative limit is refused, got %v", err)
	}
}

func TestReadKeepsDotFilesOfARootPackage(t *testing.T) {
	parsed, err := testReader.Read([]domain.SkillSourceFile{
		{Path: "SKILL.md", Data: []byte("---\nname: a\ndescription: d\npath_keys:\n  .config/preset.json: [asset]\n---\nbody")},
		{Path: ".config/preset.json", Data: nil},
		{Path: "notes.unknownext", Data: []byte("x")},
	})
	if err != nil {
		t.Fatal(err)
	}
	files := parsed.Skills[0].Files
	if len(files) != 3 {
		t.Fatalf("files = %+v", files)
	}
	for _, file := range files {
		switch file.Path {
		case ".config/preset.json":
			if len(file.PathKeys) != 1 || file.MediaType != "application/json" {
				t.Fatalf("preset = %+v", file)
			}
		case "notes.unknownext":
			if file.MediaType != "application/octet-stream" {
				t.Fatalf("an unknown extension takes the fixed default, got %q", file.MediaType)
			}
		}
	}
}
