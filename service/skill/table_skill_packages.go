package skill

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/nauticana/keel/common"
	"github.com/nauticana/keel/port"
	"github.com/nauticana/keel/storage"

	"github.com/nauticana/scout/contract"
	"github.com/nauticana/scout/domain"
	"github.com/nauticana/scout/internal/txn"
)

const (
	qSkillSourceGet           = "scout_skill_source_get"
	qSkillSourceVersions      = "scout_skill_source_versions"
	qSkillSourceUpsert        = "scout_skill_source_upsert"
	qSkillSourceVersionClear  = "scout_skill_source_version_clear"
	qSkillSourceVersionInsert = "scout_skill_source_version_insert"
	qSkillVersionIDs          = "scout_skill_version_ids"
	qSkillProfileName         = "scout_skill_profile_name"
	qSkillBoundArtifacts      = "scout_skill_bound_artifacts"
	qSkillSourceList          = "scout_skill_source_list"

	// maxListedVersions bounds Versions to the newest versions of one skill.
	maxListedVersions = 100

	defaultArtifactURLSeconds = 900
)

var skillPackageQueries = map[string]string{
	qSkillSourceGet: `
SELECT digest
  FROM skill_source
 WHERE partner_id = ? AND source_id = ?`,
	qSkillSourceVersions: `
SELECT skill_id, skill_version
  FROM skill_source_version
 WHERE partner_id = ? AND source_id = ?
 ORDER BY skill_id`,
	qSkillSourceUpsert: `
INSERT INTO skill_source (partner_id, source_id, locator, digest, imported_at)
VALUES (?, ?, ?, ?, CURRENT_TIMESTAMP)
ON CONFLICT (partner_id, source_id) DO UPDATE SET locator = EXCLUDED.locator, digest = EXCLUDED.digest, imported_at = EXCLUDED.imported_at`,
	qSkillSourceVersionClear: `
DELETE FROM skill_source_version
 WHERE partner_id = ? AND source_id = ?`,
	qSkillSourceVersionInsert: `
INSERT INTO skill_source_version (partner_id, source_id, skill_id, skill_version)
VALUES (?, ?, ?, ?)`,
	qSkillSourceList: `
SELECT source_id, locator, digest, imported_at
  FROM skill_source
 WHERE partner_id = ?
 ORDER BY source_id`,
	qSkillProfileName: `
SELECT display_name
  FROM skill_profile
 WHERE partner_id = ? AND skill_id = ?`,
	qSkillVersionIDs: `
SELECT skill_version
  FROM skill_version
 WHERE partner_id = ? AND skill_id = ?
 ORDER BY created_at DESC, skill_version DESC
 LIMIT ` + fmt.Sprint(maxListedVersions),
	qSkillBoundArtifacts: `
SELECT f.skill_id, f.skill_version, f.file_path, f.kind_code, f.sha256, f.size_bytes, f.media_type, f.signature, f.path_keys
  FROM agent_skill_binding b
  JOIN skill_file f ON f.partner_id = b.partner_id AND f.skill_id = b.skill_id AND f.skill_version = b.skill_version
 WHERE b.partner_id = ? AND b.agent_id = ? AND b.agent_version = ? AND f.kind_code = ?
 ORDER BY f.skill_id, f.file_path COLLATE "C"`,
}

// SourceBinding is a skill source the server reads itself, with the locator its imports record.
type SourceBinding struct {
	Locator string
	Source  contract.SkillSource
}

// TableSkillPackages is the SkillPackages over the skill registry, skill_source, and
// skill_source_version. Artifact bytes live in Storage under a tenant-scoped key named by
// their SHA-256, so a version's artifacts are immutable with it and shared by equal content.
type TableSkillPackages struct {
	DB       port.DatabaseRepository
	Registry contract.SkillRegistry
	Storage  storage.ObjectStorage
	Reader   PackageReader
	// URLSeconds is how long an artifact download URL lives (agent_skill_url_seconds); zero takes 900.
	URLSeconds int
	// Principals and Roles authorize AGENT_SKILL at the tenant-wide value.
	Principals contract.PrincipalResolver
	Roles      contract.PrincipalAuthorizer
	// Readable are the sources the server reads itself, by source id, for ImportSource.
	Readable map[string]SourceBinding
	// Reviews, when set, holds imports of the tenants it names for a second person.
	Reviews contract.SkillImportReviews
	// Kinds serves TypeSkills, Loads serves LoadCount, and Catalog names the import origin of a
	// version copied from the platform catalog; each is optional.
	Kinds   contract.AgentTypeCatalog
	Loads   contract.SkillLoads
	Catalog contract.SkillCatalog

	once sync.Once
	qs   port.QueryService
}

var _ contract.SkillPackages = (*TableSkillPackages)(nil)

func (packages *TableSkillPackages) init(ctx context.Context) error {
	if packages.DB == nil || packages.Registry == nil || packages.Principals == nil || packages.Roles == nil {
		return fmt.Errorf("%w: skill packages need a database, a skill registry, a principal resolver, and a role authorizer", domain.ErrNotReady)
	}
	packages.once.Do(func() { packages.qs = packages.DB.GetQueryService(ctx, skillPackageQueries) })
	return nil
}

// Import reads the source, registers its new versions after storing their artifacts, and
// records which versions the source defines. Registering artifacts needs IMPORT_ARTIFACT. Where
// the tenant reviews imports, it holds the files for a second person instead and reports Pending.
func (packages *TableSkillPackages) Import(ctx context.Context, actor domain.StudioActor, sourceID, locator string, source contract.SkillSource, dryRun bool) (domain.SkillImport, error) {
	if err := packages.init(ctx); err != nil {
		return domain.SkillImport{}, err
	}
	sourceID, locator = strings.TrimSpace(sourceID), strings.TrimSpace(locator)
	if sourceID == "" || len(sourceID) > maxSkillIdentifier || locator == "" || source == nil {
		return domain.SkillImport{}, fmt.Errorf("%w: a skill import needs a source id of at most %d characters, a locator, and a source", domain.ErrValidation, maxSkillIdentifier)
	}
	if err := packages.authorize(ctx, actor, domain.SkillActionImport); err != nil {
		return domain.SkillImport{}, err
	}
	files, err := source.Files(ctx)
	if err != nil {
		return domain.SkillImport{}, err
	}
	parsed, report, err := packages.plan(ctx, actor.TenantID, sourceID, files)
	report.DryRun = dryRun
	if err != nil || dryRun || report.Unchanged {
		return report, err
	}
	for _, skill := range parsed.Skills {
		fresh := slices.Contains(report.Registered, domain.SkillReference{SkillID: skill.SkillID, Version: skill.Version})
		if fresh && slices.ContainsFunc(skill.Files, func(file domain.SkillFile) bool { return file.Kind == domain.SkillFileArtifact }) {
			if err = packages.authorize(ctx, actor, domain.SkillActionImportArtifact); err != nil {
				return report, err
			}
			break
		}
	}
	if packages.Reviews != nil {
		required, err := packages.Reviews.Required(ctx, actor.TenantID)
		if err != nil {
			return report, err
		}
		if required {
			report.Pending = true
			return report, packages.Reviews.Hold(ctx, actor, sourceID, locator, parsed.Digest, files)
		}
	}
	return report, packages.apply(ctx, actor.TenantID, sourceID, locator, parsed, report)
}

// ImportSource imports one of the Readable sources.
func (packages *TableSkillPackages) ImportSource(ctx context.Context, actor domain.StudioActor, sourceID string, dryRun bool) (domain.SkillImport, error) {
	binding, found := packages.Readable[sourceID]
	if !found {
		return domain.SkillImport{}, fmt.Errorf("%w: skill source %q is not one the server reads", domain.ErrNotFound, sourceID)
	}
	return packages.Import(ctx, actor, sourceID, binding.Locator, binding.Source, dryRun)
}

// plan parses the files and reports what importing them would register and change; it writes nothing.
func (packages *TableSkillPackages) plan(ctx context.Context, tenantID int64, sourceID string, files []domain.SkillSourceFile) (SkillPackage, domain.SkillImport, error) {
	parsed, err := packages.Reader.Read(files)
	if err != nil {
		return parsed, domain.SkillImport{}, err
	}
	report := domain.SkillImport{SourceID: sourceID, Digest: parsed.Digest}
	recorded, err := packages.qs.Query(ctx, qSkillSourceGet, tenantID, sourceID)
	if err != nil {
		return parsed, report, fmt.Errorf("read skill source %s: %w", sourceID, err)
	}
	report.Unchanged = len(recorded.Rows) == 1 && strings.TrimSpace(common.AsString(recorded.Rows[0][0])) == parsed.Digest
	previous, err := packages.Imported(ctx, tenantID, sourceID)
	if err != nil {
		return parsed, report, err
	}
	for i, skill := range parsed.Skills {
		// A profile's display name is fixed, so a later heading does not rename the skill.
		profile, err := packages.qs.Query(ctx, qSkillProfileName, tenantID, skill.SkillID)
		if err != nil {
			return parsed, report, fmt.Errorf("read skill profile %s: %w", skill.SkillID, err)
		}
		if len(profile.Rows) == 1 {
			parsed.Skills[i].DisplayName = common.AsString(profile.Rows[0][0])
		}
		reference := domain.SkillReference{SkillID: skill.SkillID, Version: skill.Version}
		report.Skills = append(report.Skills, reference)
		if _, err = packages.Registry.Get(ctx, tenantID, skill.SkillID, skill.Version); errors.Is(err, domain.ErrNotFound) {
			report.Registered = append(report.Registered, reference)
		} else if err != nil {
			return parsed, report, err
		}
	}
	return parsed, report, packages.compareSource(ctx, tenantID, previous, parsed.Skills, &report)
}

// apply registers the planned versions and records the source's import.
func (packages *TableSkillPackages) apply(ctx context.Context, tenantID int64, sourceID, locator string, parsed SkillPackage, report domain.SkillImport) error {
	if err := packages.register(ctx, tenantID, parsed, report.Registered); err != nil {
		return err
	}
	return txn.New(packages.DB, skillPackageQueries, "skill source import").Run(ctx, func(tx port.TxQueryService) error {
		if _, err := tx.Query(ctx, qSkillSourceUpsert, tenantID, sourceID, locator, parsed.Digest); err != nil {
			return fmt.Errorf("record skill source %s: %w", sourceID, err)
		}
		if _, err := tx.Query(ctx, qSkillSourceVersionClear, tenantID, sourceID); err != nil {
			return fmt.Errorf("clear skill source %s: %w", sourceID, err)
		}
		for _, skill := range report.Skills {
			if _, err := tx.Query(ctx, qSkillSourceVersionInsert, tenantID, sourceID, skill.SkillID, skill.Version); err != nil {
				return fmt.Errorf("record skill %s@%s of source %s: %w", skill.SkillID, skill.Version, sourceID, err)
			}
		}
		return nil
	})
}

// register stores the artifacts of the new versions, then registers them; a stored
// object no registration names is harmless because its key is its content.
func (packages *TableSkillPackages) register(ctx context.Context, tenantID int64, parsed SkillPackage, fresh []domain.SkillReference) error {
	for _, skill := range parsed.Skills {
		if !slices.Contains(fresh, domain.SkillReference{SkillID: skill.SkillID, Version: skill.Version}) {
			continue
		}
		for _, file := range skill.Files {
			if file.Kind != domain.SkillFileArtifact {
				continue
			}
			if packages.Storage == nil {
				return fmt.Errorf("%w: skill %s carries artifacts but no object storage is composed", domain.ErrNotReady, skill.SkillID)
			}
			key := packages.key(tenantID, file.SHA256)
			err := packages.Storage.PutObjectIfAbsent(ctx, key, bytes.NewReader(parsed.Blobs[file.SHA256]), file.MediaType, nil)
			if errors.Is(err, storage.ErrExists) {
				var stored *storage.ObjectInfo
				if stored, err = packages.Storage.StatObject(ctx, key); err == nil && stored.Size != file.SizeBytes {
					err = fmt.Errorf("%w: the stored object has another size", domain.ErrConflict)
				}
			}
			if err != nil {
				return fmt.Errorf("store %s of skill %s: %w", file.Path, skill.SkillID, err)
			}
		}
		if err := packages.Registry.Register(ctx, tenantID, skill); err != nil {
			return err
		}
	}
	return nil
}

// compareSource lists the members added, changed, and removed against the source's last import.
func (packages *TableSkillPackages) compareSource(ctx context.Context, tenantID int64, previous []domain.SkillReference, skills []domain.SkillDefinition, report *domain.SkillImport) error {
	before := map[string][]domain.SkillFile{}
	for _, reference := range previous {
		old, err := packages.Registry.Get(ctx, tenantID, reference.SkillID, reference.Version)
		if err != nil {
			return err
		}
		before[reference.SkillID] = old.Files
	}
	for _, skill := range skills {
		added, changed, removed := packages.compareFiles(skill.SkillID+"/", before[skill.SkillID], skill.Files)
		report.Added, report.Changed, report.Removed = append(report.Added, added...), append(report.Changed, changed...), append(report.Removed, removed...)
		delete(before, skill.SkillID)
	}
	for skillID, files := range before {
		_, _, removed := packages.compareFiles(skillID+"/", files, nil)
		report.Removed = append(report.Removed, removed...)
	}
	slices.Sort(report.Added)
	slices.Sort(report.Changed)
	slices.Sort(report.Removed)
	return nil
}

func (*TableSkillPackages) compareFiles(prefix string, from, to []domain.SkillFile) (added, changed, removed []string) {
	old := make(map[string]domain.SkillFile, len(from))
	for _, file := range from {
		old[file.Path] = file
	}
	for _, file := range to {
		previous, found := old[file.Path]
		switch {
		case !found:
			added = append(added, prefix+file.Path)
		case !sameFile(previous, file):
			changed = append(changed, prefix+file.Path)
		}
		delete(old, file.Path)
	}
	for _, path := range slices.Sorted(maps.Keys(old)) {
		removed = append(removed, prefix+path)
	}
	return added, changed, removed
}

// Imported returns the versions the source's last import defined.
func (packages *TableSkillPackages) Imported(ctx context.Context, tenantID int64, sourceID string) ([]domain.SkillReference, error) {
	if err := packages.init(ctx); err != nil {
		return nil, err
	}
	if tenantID <= 0 || strings.TrimSpace(sourceID) == "" {
		return nil, fmt.Errorf("%w: tenant and source are required", domain.ErrValidation)
	}
	result, err := packages.qs.Query(ctx, qSkillSourceVersions, tenantID, sourceID)
	if err != nil {
		return nil, fmt.Errorf("list skills of source %s: %w", sourceID, err)
	}
	return scanReferences(result.Rows), nil
}

// Versions returns up to the newest hundred versions of the skill with their files.
func (packages *TableSkillPackages) Versions(ctx context.Context, actor domain.StudioActor, skillID string) ([]domain.SkillDefinition, error) {
	if err := packages.init(ctx); err != nil {
		return nil, err
	}
	if err := packages.authorize(ctx, actor, domain.SkillActionView); err != nil {
		return nil, err
	}
	if strings.TrimSpace(skillID) == "" {
		return nil, fmt.Errorf("%w: skill is required", domain.ErrValidation)
	}
	result, err := packages.qs.Query(ctx, qSkillVersionIDs, actor.TenantID, skillID)
	if err != nil {
		return nil, fmt.Errorf("list versions of skill %s: %w", skillID, err)
	}
	versions := make([]domain.SkillDefinition, 0, len(result.Rows))
	for _, row := range result.Rows {
		skill, err := packages.Registry.Get(ctx, actor.TenantID, skillID, common.AsString(row[0]))
		if err != nil {
			return nil, err
		}
		if packages.Catalog != nil && skill.DerivedFrom != nil {
			source, err := packages.Catalog.Get(ctx, skill.DerivedFrom.SkillID, skill.DerivedFrom.Version)
			if err != nil {
				return nil, err
			}
			skill.Origin = source.Origin
		}
		versions = append(versions, skill)
	}
	return versions, nil
}

// Diff names the fields and files that differ between two versions of one skill.
func (packages *TableSkillPackages) Diff(ctx context.Context, actor domain.StudioActor, skillID, from, to string) (domain.SkillDiff, error) {
	if err := packages.init(ctx); err != nil {
		return domain.SkillDiff{}, err
	}
	if err := packages.authorize(ctx, actor, domain.SkillActionView); err != nil {
		return domain.SkillDiff{}, err
	}
	old, err := packages.Registry.Get(ctx, actor.TenantID, skillID, from)
	if err != nil {
		return domain.SkillDiff{}, err
	}
	current, err := packages.Registry.Get(ctx, actor.TenantID, skillID, to)
	if err != nil {
		return domain.SkillDiff{}, err
	}
	diff := domain.SkillDiff{SkillID: skillID, From: from, To: to}
	for field, same := range map[string]bool{
		"summary":   old.Summary == current.Summary,
		"procedure": old.Procedure == current.Procedure, "tools": slices.Equal(old.Tools, current.Tools),
		"input_schema": bytes.Equal(old.InputSchema, current.InputSchema), "examples": slices.Equal(old.Examples, current.Examples),
		"requires": slices.Equal(old.Requires, current.Requires),
	} {
		if !same {
			diff.Fields = append(diff.Fields, field)
		}
	}
	slices.Sort(diff.Fields)
	diff.Added, diff.Changed, diff.Removed = packages.compareFiles("", old.Files, current.Files)
	return diff, nil
}

// Artifacts links every artifact of the skills the principal's pinned release binds, so a
// worker runs exactly what the release was published with.
func (packages *TableSkillPackages) Artifacts(ctx context.Context, principal domain.Principal) ([]domain.SkillArtifactLink, error) {
	if err := packages.init(ctx); err != nil {
		return nil, err
	}
	if principal.TenantID <= 0 || strings.TrimSpace(principal.ID) == "" || strings.TrimSpace(principal.Release) == "" {
		return nil, fmt.Errorf("%w: skill artifacts need a principal with a tenant and a pinned release", domain.ErrValidation)
	}
	seconds := packages.URLSeconds
	if seconds == 0 {
		seconds = defaultArtifactURLSeconds
	}
	result, err := packages.qs.Query(ctx, qSkillBoundArtifacts, principal.TenantID, principal.ID, principal.Release, string(domain.SkillFileArtifact))
	if err != nil {
		return nil, fmt.Errorf("list skill artifacts of %s@%s: %w", principal.ID, principal.Release, err)
	}
	if len(result.Rows) > 0 && packages.Storage == nil {
		return nil, fmt.Errorf("%w: skill artifacts are bound but no object storage is composed", domain.ErrNotReady)
	}
	links := make([]domain.SkillArtifactLink, 0, len(result.Rows))
	for _, row := range result.Rows {
		link := domain.SkillArtifactLink{SkillID: common.AsString(row[0]), Version: common.AsString(row[1]), File: scanSkillFile(row[2:])}
		if link.URL, err = packages.Storage.GetSignedURL(ctx, packages.key(principal.TenantID, link.File.SHA256), seconds); err != nil {
			return nil, fmt.Errorf("link %s of skill %s: %w", link.File.Path, link.SkillID, err)
		}
		links = append(links, link)
	}
	return links, nil
}

// TypeSkills returns the versions the agent type's descriptor offers, ordered by skill id.
func (packages *TableSkillPackages) TypeSkills(ctx context.Context, actor domain.StudioActor, agentTypeID string) ([]domain.SkillDefinition, error) {
	if err := packages.init(ctx); err != nil {
		return nil, err
	}
	if packages.Kinds == nil {
		return nil, fmt.Errorf("%w: skill packages compose no agent type catalog", domain.ErrNotReady)
	}
	if err := packages.authorize(ctx, actor, domain.SkillActionView); err != nil {
		return nil, err
	}
	descriptor, err := packages.Kinds.Get(ctx, actor.TenantID, agentTypeID)
	if err != nil {
		return nil, err
	}
	skills := make([]domain.SkillDefinition, 0, len(descriptor.Skills))
	for _, reference := range descriptor.Skills {
		skill, err := packages.Registry.Get(ctx, actor.TenantID, reference.SkillID, reference.Version)
		if err != nil {
			return nil, err
		}
		skills = append(skills, skill)
	}
	slices.SortFunc(skills, func(a, b domain.SkillDefinition) int { return strings.Compare(a.SkillID, b.SkillID) })
	return skills, nil
}

// LoadCount counts the release's runs settled in [from, to) and those that loaded the skill.
func (packages *TableSkillPackages) LoadCount(ctx context.Context, actor domain.StudioActor, agentID, agentVersion, skillID string, from, to time.Time) (domain.SkillRunCount, error) {
	if err := packages.init(ctx); err != nil {
		return domain.SkillRunCount{}, err
	}
	if packages.Loads == nil {
		return domain.SkillRunCount{}, fmt.Errorf("%w: skill packages compose no skill loads", domain.ErrNotReady)
	}
	if err := packages.authorize(ctx, actor, domain.SkillActionView); err != nil {
		return domain.SkillRunCount{}, err
	}
	return packages.Loads.Runs(ctx, actor.TenantID, agentID, agentVersion, skillID, from, to)
}

// Sources lists the tenant's imported sources, then those the server reads that were never imported.
func (packages *TableSkillPackages) Sources(ctx context.Context, actor domain.StudioActor) ([]domain.SkillSourceStatus, error) {
	if err := packages.init(ctx); err != nil {
		return nil, err
	}
	if err := packages.authorize(ctx, actor, domain.SkillActionView); err != nil {
		return nil, err
	}
	result, err := packages.qs.Query(ctx, qSkillSourceList, actor.TenantID)
	if err != nil {
		return nil, fmt.Errorf("list skill sources: %w", err)
	}
	sources := make([]domain.SkillSourceStatus, 0, len(result.Rows)+len(packages.Readable))
	listed := map[string]bool{}
	for _, row := range result.Rows {
		source := domain.SkillSourceStatus{
			SourceID: common.AsString(row[0]), Locator: common.AsString(row[1]), Digest: strings.TrimSpace(common.AsString(row[2])), ImportedAt: common.AsTime(row[3]),
		}
		_, source.Readable = packages.Readable[source.SourceID]
		if source.Skills, err = packages.Imported(ctx, actor.TenantID, source.SourceID); err != nil {
			return nil, err
		}
		listed[source.SourceID] = true
		sources = append(sources, source)
	}
	for _, sourceID := range slices.Sorted(maps.Keys(packages.Readable)) {
		if !listed[sourceID] {
			sources = append(sources, domain.SkillSourceStatus{SourceID: sourceID, Locator: packages.Readable[sourceID].Locator, Readable: true})
		}
	}
	return sources, nil
}

func (*TableSkillPackages) key(tenantID int64, sha256 string) string {
	return fmt.Sprintf("scout/skill/%d/%s", tenantID, sha256)
}

// authorize resolves the actor, a person or a service, and fails closed unless it holds action
// on AGENT_SKILL at the tenant-wide value.
func (packages *TableSkillPackages) authorize(ctx context.Context, actor domain.StudioActor, action domain.SkillAction) error {
	if actor.TenantID <= 0 || strings.TrimSpace(actor.Principal.ID) == "" ||
		(actor.Principal.Kind != domain.PrincipalHuman && actor.Principal.Kind != domain.PrincipalService) {
		return fmt.Errorf("%w: a skill actor is a person or a service of a tenant", domain.ErrValidation)
	}
	principal, err := packages.Principals.Resolve(ctx, actor.TenantID, actor.Principal)
	if err != nil {
		return err
	}
	grant, err := packages.Roles.Authorize(ctx, principal, domain.SkillAuthorizationObject, string(action), domain.SkillAuthorizationValue)
	if err != nil {
		return fmt.Errorf("authorize %s %s: %w", domain.SkillAuthorizationObject, action, err)
	}
	if !grant.Allowed {
		return fmt.Errorf("%w: %s %s on %s", domain.ErrForbidden, domain.SkillAuthorizationObject, action, domain.SkillAuthorizationValue)
	}
	return nil
}
