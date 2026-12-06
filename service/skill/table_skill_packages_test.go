package skill

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nauticana/keel/storage"

	"github.com/nauticana/scout/domain"
	"github.com/nauticana/scout/fake"
)

var skillActor = domain.StudioActor{TenantID: 1, Principal: domain.PrincipalRef{Kind: domain.PrincipalHuman, ID: "7"}}

// newPackages grants the actor the listed AGENT_SKILL actions over the registry fake.
func newPackages(actions ...domain.SkillAction) (*skillTableFake, *TableSkillPackages, *fake.ObjectStorage) {
	tables, registry := newRegistry()
	store := &fake.ObjectStorage{Name: "skills"}
	return tables, &TableSkillPackages{
		DB: skillTableDB{fake: tables}, Registry: registry, Storage: store, Reader: testReader,
		Principals: fake.PrincipalResolverFunc(func(_ context.Context, tenantID int64, ref domain.PrincipalRef) (domain.Principal, error) {
			return domain.Principal{TenantID: tenantID, Kind: ref.Kind, ID: ref.ID}, nil
		}),
		Roles: fake.PrincipalAuthorizerFunc(func(_ context.Context, _ domain.Principal, object, action, value string) (domain.AuthorizationGrant, error) {
			allowed := object == domain.SkillAuthorizationObject && value == domain.SkillAuthorizationValue && slices.Contains(actions, domain.SkillAction(action))
			return domain.AuthorizationGrant{Allowed: allowed}, nil
		}),
	}, store
}

func TestImportRegistersStoresAndRecordsTheSource(t *testing.T) {
	tables, packages, store := newPackages(domain.SkillActionImport, domain.SkillActionImportArtifact, domain.SkillActionView)
	ctx := context.Background()
	plan, err := packages.Import(ctx, skillActor, "editing", "bucket:skills", FileList(renderFiles()), true)
	if err != nil || len(plan.Registered) != 2 || len(plan.Added) != 5 || len(store.Objects) != 0 || len(tables.committed.versions) != 0 {
		t.Fatalf("dry run = %+v, %v; it must write nothing", plan, err)
	}
	report, err := packages.Import(ctx, skillActor, "editing", "bucket:skills", FileList(renderFiles()), false)
	if err != nil || len(report.Registered) != 2 || len(store.Objects) != 3 {
		t.Fatalf("import = %+v, %v, objects %d", report, err, len(store.Objects))
	}
	render, err := packages.Registry.Get(ctx, 1, "render", report.Skills[0].Version)
	if err != nil || len(render.Files) != 4 {
		t.Fatalf("render = %+v, %v", render, err)
	}
	imported, err := packages.Imported(ctx, 1, "editing")
	if err != nil || !slices.Equal(imported, report.Skills) {
		t.Fatalf("imported = %v, %v", imported, err)
	}
	again, err := packages.Import(ctx, skillActor, "editing", "bucket:skills", FileList(renderFiles()), false)
	if err != nil || !again.Unchanged || len(again.Registered) != 0 || len(again.Added)+len(again.Changed)+len(again.Removed) != 0 {
		t.Fatalf("an unchanged source is a no-op, got %+v, %v", again, err)
	}
	changed := renderFiles()[:5]
	changed[2].Data = []byte("print('v2')\n")
	drift, err := packages.Import(ctx, skillActor, "editing", "bucket:skills", FileList(changed), true)
	if err != nil || !slices.Equal(drift.Changed, []string{"render/scripts/render.py"}) || !slices.Equal(drift.Removed, []string{"render/NOTES.md"}) || len(drift.Registered) != 1 {
		t.Fatalf("drift = %+v, %v", drift, err)
	}
	if _, err = packages.Import(ctx, skillActor, "editing", "bucket:skills", FileList(changed), false); err != nil {
		t.Fatal(err)
	}
	versions, err := packages.Versions(ctx, skillActor, "render")
	if err != nil || len(versions) != 2 {
		t.Fatalf("versions = %d, %v", len(versions), err)
	}
	now, _ := packages.Imported(ctx, 1, "editing")
	diff, err := packages.Diff(ctx, skillActor, "render", report.Skills[0].Version, now[0].Version)
	if err != nil || len(diff.Fields) != 0 || !slices.Equal(diff.Changed, []string{"scripts/render.py"}) || !slices.Equal(diff.Removed, []string{"NOTES.md"}) {
		t.Fatalf("diff = %+v, %v", diff, err)
	}
}

func TestImportFailsClosed(t *testing.T) {
	ctx := context.Background()
	_, procedures, _ := newPackages(domain.SkillActionImport)
	if _, err := procedures.Import(ctx, skillActor, "editing", "x", FileList(renderFiles()), true); err != nil {
		t.Fatalf("IMPORT alone plans an import with artifacts, got %v", err)
	}
	if _, err := procedures.Import(ctx, skillActor, "editing", "x", FileList(renderFiles()), false); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("registering artifacts needs IMPORT_ARTIFACT, got %v", err)
	}
	onlyText := []domain.SkillSourceFile{{Path: "a/SKILL.md", Data: []byte("---\nname: a\ndescription: d\n---\nbody")}}
	if _, err := procedures.Import(ctx, skillActor, "text", "x", FileList(onlyText), false); err != nil {
		t.Fatalf("IMPORT registers procedures without artifacts, got %v", err)
	}
	_, none, _ := newPackages()
	for name, call := range map[string]func() error{
		"import": func() error {
			_, err := none.Import(ctx, skillActor, "editing", "x", FileList(renderFiles()), true)
			return err
		},
		"versions": func() error { _, err := none.Versions(ctx, skillActor, "render"); return err },
		"diff":     func() error { _, err := none.Diff(ctx, skillActor, "render", "a", "b"); return err },
	} {
		if err := call(); !errors.Is(err, domain.ErrForbidden) {
			t.Fatalf("%s without a grant: want ErrForbidden, got %v", name, err)
		}
	}
	if _, err := none.Import(ctx, domain.StudioActor{TenantID: 1}, "editing", "x", FileList(renderFiles()), true); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("a zero actor is refused, got %v", err)
	}
}

func TestArtifactsLinkOnlyTheReleasesBoundArtifacts(t *testing.T) {
	tables, packages, _ := newPackages(domain.SkillActionImport, domain.SkillActionImportArtifact)
	ctx := context.Background()
	report, err := packages.Import(ctx, skillActor, "editing", "x", FileList(renderFiles()), false)
	if err != nil {
		t.Fatal(err)
	}
	tables.committed.bindings["1wingmate7render"] = report.Skills[0].Version
	links, err := packages.Artifacts(ctx, domain.Principal{TenantID: 1, ID: "wingmate", Release: "7"})
	if err != nil || len(links) != 3 {
		t.Fatalf("links = %+v, %v", links, err)
	}
	for _, link := range links {
		if link.File.Kind != domain.SkillFileArtifact || link.URL == "" || link.SkillID != "render" {
			t.Fatalf("link = %+v", link)
		}
	}
	if links, err = packages.Artifacts(ctx, domain.Principal{TenantID: 1, ID: "wingmate", Release: "8"}); err != nil || len(links) != 0 {
		t.Fatalf("another release binds nothing, got %v, %v", links, err)
	}
	packages.URLSeconds = -1
	if _, err = packages.Artifacts(ctx, domain.Principal{TenantID: 1, ID: "wingmate", Release: "7"}); !errors.Is(err, storage.ErrInvalidExpiry) {
		t.Fatalf("a URL lifetime outside the provider range is refused, got %v", err)
	}
	if _, err = packages.Artifacts(ctx, domain.Principal{TenantID: 1, ID: "wingmate"}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("an unpinned principal is refused, got %v", err)
	}
}

func TestImportKeepsTheDisplayNameWhenAHeadingChanges(t *testing.T) {
	_, packages, _ := newPackages(domain.SkillActionImport, domain.SkillActionImportArtifact)
	ctx := context.Background()
	if _, err := packages.Import(ctx, skillActor, "editing", "x", FileList(renderFiles()), false); err != nil {
		t.Fatal(err)
	}
	renamed := renderFiles()
	renamed[0].Data = []byte(strings.Replace(renderProcedure, "# Render", "# Render clips", 1))
	report, err := packages.Import(ctx, skillActor, "editing", "x", FileList(renamed), false)
	if err != nil || len(report.Registered) != 1 || !slices.Equal(report.Changed, []string{"render/SKILL.md"}) {
		t.Fatalf("a changed heading registers a new version, got %+v, %v", report, err)
	}
	stored, err := packages.Registry.Get(ctx, 1, "render", report.Skills[0].Version)
	if err != nil || stored.DisplayName != "Render" {
		t.Fatalf("the skill keeps its first display name, got %q, %v", stored.DisplayName, err)
	}
}

func TestObjectSkillSourceSkipsFolderMarkersAndBoundsTheTotal(t *testing.T) {
	store := &fake.ObjectStorage{Name: "skills"}
	ctx := context.Background()
	for key, data := range map[string]string{"skills/": "", "skills/render/": "", "skills/render/SKILL.md": renderProcedure, "skills/render/scripts/render.py": "print()", "other/x": "x"} {
		if err := store.PutObject(ctx, key, strings.NewReader(data), "text/plain", nil); err != nil {
			t.Fatal(err)
		}
	}
	files, err := ObjectSkillSource{Storage: store, Prefix: "/skills/"}.Files(ctx)
	if err != nil || len(files) != 2 || files[0].Path != "render/SKILL.md" {
		t.Fatalf("files = %+v, %v", files, err)
	}
	tight := domain.SkillSourceLimits{MaxBytes: len(renderProcedure) + 3}
	if _, err = (ObjectSkillSource{Storage: store, Prefix: "skills", Limits: tight}).Files(ctx); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("a source over its total bound is refused, got %v", err)
	}
	if _, err = (ObjectSkillSource{Storage: store}).Files(ctx); !errors.Is(err, domain.ErrNotReady) {
		t.Fatalf("an empty prefix is refused, got %v", err)
	}
}

func TestPackagesServeTypeSkillsLoadsSourcesAndOrigins(t *testing.T) {
	_, packages, store := newPackages(domain.SkillActionImport, domain.SkillActionImportArtifact, domain.SkillActionView)
	ctx := context.Background()
	for key, data := range map[string]string{"skills/render/SKILL.md": renderProcedure, "skills/render/scripts/render.py": "print()"} {
		if err := store.PutObject(ctx, key, strings.NewReader(data), "text/plain", nil); err != nil {
			t.Fatal(err)
		}
	}
	packages.Readable = map[string]SourceBinding{
		"bucket": {Locator: "bucket:skills", Source: ObjectSkillSource{Storage: store, Prefix: "skills"}},
		"idle":   {Locator: "bucket:idle", Source: FileList(nil)},
	}
	drift, err := packages.ImportSource(ctx, skillActor, "bucket", true)
	if err != nil || len(drift.Registered) != 1 || !drift.DryRun {
		t.Fatalf("drift of a source the server reads = %+v, %v", drift, err)
	}
	report, err := packages.ImportSource(ctx, skillActor, "bucket", false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = packages.ImportSource(ctx, skillActor, "elsewhere", true); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("a source the server does not read is ErrNotFound, got %v", err)
	}
	sources, err := packages.Sources(ctx, skillActor)
	if err != nil || len(sources) != 2 || sources[0].SourceID != "bucket" || !sources[0].Readable || sources[0].Locator != "bucket:skills" ||
		sources[0].ImportedAt.IsZero() || len(sources[0].Skills) != 1 || sources[1].SourceID != "idle" || sources[1].Digest != "" {
		t.Fatalf("sources = %+v, %v", sources, err)
	}
	packages.Kinds = fakeAgentTypeCatalog{"editor": {AgentTypeID: "editor", Skills: report.Skills}}
	offered, err := packages.TypeSkills(ctx, skillActor, "editor")
	if err != nil || len(offered) != 1 || offered[0].Summary != "Render an edit list." || offered[0].RegisteredAt.IsZero() {
		t.Fatalf("type skills = %+v, %v", offered, err)
	}
	packages.Loads = fakeSkillLoads{count: domain.SkillRunCount{Settled: 9, Loaded: 4}}
	count, err := packages.LoadCount(ctx, skillActor, "wingmate", "7", "render", testRegisteredAt, testRegisteredAt.Add(time.Hour))
	if err != nil || count.Loaded != 4 {
		t.Fatalf("load count = %+v, %v", count, err)
	}
	copied := auditSkill("copy")
	copied.EvalSet, copied.DerivedFrom = nil, &domain.SkillReference{SkillID: "audit", Version: "1"}
	if err = packages.Registry.Register(ctx, 1, copied); err != nil {
		t.Fatal(err)
	}
	packages.Catalog = fakeSkillCatalog{origin: domain.SkillOrigin{Kind: domain.SkillOriginRepository, Locator: "https://example.test/skills", Revision: "abc"}}
	versions, err := packages.Versions(ctx, skillActor, "audit")
	if err != nil || len(versions) != 1 || versions[0].Origin == nil || versions[0].Origin.Revision != "abc" {
		t.Fatalf("a catalog copy names its import origin, got %+v, %v", versions, err)
	}
	_, none, _ := newPackages()
	none.Kinds, none.Loads = packages.Kinds, packages.Loads
	for name, call := range map[string]func() error{
		"type skills": func() error { _, err := none.TypeSkills(ctx, skillActor, "editor"); return err },
		"load count": func() error {
			_, err := none.LoadCount(ctx, skillActor, "a", "1", "s", time.Time{}, time.Time{})
			return err
		},
		"sources": func() error { _, err := none.Sources(ctx, skillActor); return err },
	} {
		if err := call(); !errors.Is(err, domain.ErrForbidden) {
			t.Fatalf("%s without VIEW: want ErrForbidden, got %v", name, err)
		}
	}
}
