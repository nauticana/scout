package skill

import (
	"bytes"
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/nauticana/keel/common"
	"github.com/nauticana/keel/port"

	"github.com/nauticana/scout/contract"
	"github.com/nauticana/scout/domain"
	"github.com/nauticana/scout/internal/jsonschema"
	"github.com/nauticana/scout/internal/txn"
)

const (
	qSkillProfileEnsure  = "scout_skill_profile_ensure"
	qSkillProfileLock    = "scout_skill_profile_lock"
	qSkillToolProfileGet = "scout_skill_tool_profile_get"
	qSkillUseToolSchema  = "scout_skill_use_tool_schema"
	qSkillVersionGet     = "scout_skill_version_get"
	qSkillVersionInsert  = "scout_skill_version_insert"
	qSkillToolList       = "scout_skill_tool_list"
	qSkillToolInsert     = "scout_skill_tool_insert"
	qSkillExampleList    = "scout_skill_example_list"
	qSkillExampleInsert  = "scout_skill_example_insert"
	qSkillRequireList    = "scout_skill_require_list"
	qSkillRequireInsert  = "scout_skill_require_insert"
	qSkillOriginGet      = "scout_skill_origin_get"
	qSkillOriginRequires = "scout_skill_origin_requires"
	qSkillCopiesOf       = "scout_skill_copies_of"
	qSkillBoundList      = "scout_skill_bound_list"
	qSkillBoundTools     = "scout_skill_bound_tools"
	qSkillBoundExamples  = "scout_skill_bound_examples"
	qSkillBoundRequires  = "scout_skill_bound_requires"
	qSkillBindingGet     = "scout_skill_binding_get"
	qSkillBindingInsert  = "scout_skill_binding_insert"
	qSkillFileList       = "scout_skill_file_list"
	qSkillFileInsert     = "scout_skill_file_insert"

	skillVersionColumns = `v.skill_id, v.skill_version, p.display_name, v.summary, v.instructions, v.input_schema, v.golden_set_id, v.golden_set_version, v.origin_skill_id, v.origin_skill_version, v.created_at`

	maxSkillIdentifier  = 80
	maxSkillDisplayName = 200
	maxSkillSummary     = 400
	maxSkillPathKeys    = 400
	maxSkillMediaType   = 100
	maxSkillSignature   = 200
)

var skillRegistryQueries = map[string]string{
	qSkillProfileEnsure: `
INSERT INTO skill_profile (partner_id, skill_id, display_name)
VALUES (?, ?, ?)
ON CONFLICT (partner_id, skill_id) DO NOTHING`,
	qSkillProfileLock: `
SELECT display_name
  FROM skill_profile
 WHERE partner_id = ? AND skill_id = ?
   FOR UPDATE`,
	qSkillToolProfileGet: `
SELECT tool_id
  FROM tool_profile
 WHERE partner_id = ? AND tool_id = ?`,
	qSkillUseToolSchema: `
SELECT input_schema
  FROM tool_version
 WHERE partner_id = ? AND tool_id = ? AND tool_version = ?`,
	qSkillVersionGet: `
SELECT ` + skillVersionColumns + `
  FROM skill_version v
  JOIN skill_profile p ON p.partner_id = v.partner_id AND p.skill_id = v.skill_id
 WHERE v.partner_id = ? AND v.skill_id = ? AND v.skill_version = ?`,
	qSkillVersionInsert: `
INSERT INTO skill_version (partner_id, skill_id, skill_version, summary, instructions, input_schema, golden_set_id, golden_set_version,
                           origin_skill_id, origin_skill_version)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (partner_id, skill_id, skill_version) DO NOTHING`,
	qSkillToolList: `
SELECT tool_id
  FROM skill_tool
 WHERE partner_id = ? AND skill_id = ? AND skill_version = ?
 ORDER BY tool_id COLLATE "C"`,
	qSkillToolInsert: `
INSERT INTO skill_tool (partner_id, skill_id, skill_version, tool_id)
VALUES (?, ?, ?, ?)
ON CONFLICT (partner_id, skill_id, skill_version, tool_id) DO NOTHING`,
	qSkillExampleList: `
SELECT request
  FROM skill_example
 WHERE partner_id = ? AND skill_id = ? AND skill_version = ?
 ORDER BY example_no`,
	qSkillExampleInsert: `
INSERT INTO skill_example (partner_id, skill_id, skill_version, example_no, request)
VALUES (?, ?, ?, ?, ?)
ON CONFLICT (partner_id, skill_id, skill_version, example_no) DO NOTHING`,
	qSkillRequireList: `
SELECT required_skill_id, required_skill_version
  FROM skill_requirement
 WHERE partner_id = ? AND skill_id = ? AND skill_version = ?
 ORDER BY required_skill_id COLLATE "C"`,
	qSkillRequireInsert: `
INSERT INTO skill_requirement (partner_id, skill_id, skill_version, required_skill_id, required_skill_version)
VALUES (?, ?, ?, ?, ?)
ON CONFLICT (partner_id, skill_id, skill_version, required_skill_id) DO NOTHING`,
	qSkillOriginGet: `
SELECT skill_version
  FROM skill_catalog_version
 WHERE skill_id = ? AND skill_version = ?`,
	qSkillOriginRequires: `
SELECT required_skill_id, required_skill_version
  FROM skill_catalog_requirement
 WHERE skill_id = ? AND skill_version = ?
 ORDER BY required_skill_id COLLATE "C"`,
	qSkillCopiesOf: `
SELECT skill_id, skill_version
  FROM skill_version
 WHERE partner_id = ? AND origin_skill_id = ? AND origin_skill_version = ?
 ORDER BY skill_id, skill_version`,
	qSkillBoundList: `
SELECT ` + skillVersionColumns + `
  FROM agent_skill_binding b
  JOIN skill_version v ON v.partner_id = b.partner_id AND v.skill_id = b.skill_id AND v.skill_version = b.skill_version
  JOIN skill_profile p ON p.partner_id = v.partner_id AND p.skill_id = v.skill_id
 WHERE b.partner_id = ? AND b.agent_id = ? AND b.agent_version = ?
 ORDER BY v.skill_id`,
	qSkillBoundTools: `
SELECT t.skill_id, t.tool_id
  FROM agent_skill_binding b
  JOIN skill_tool t ON t.partner_id = b.partner_id AND t.skill_id = b.skill_id AND t.skill_version = b.skill_version
 WHERE b.partner_id = ? AND b.agent_id = ? AND b.agent_version = ?
 ORDER BY t.skill_id, t.tool_id COLLATE "C"`,
	qSkillBoundExamples: `
SELECT e.skill_id, e.request
  FROM agent_skill_binding b
  JOIN skill_example e ON e.partner_id = b.partner_id AND e.skill_id = b.skill_id AND e.skill_version = b.skill_version
 WHERE b.partner_id = ? AND b.agent_id = ? AND b.agent_version = ?
 ORDER BY e.skill_id, e.example_no`,
	qSkillBoundRequires: `
SELECT r.skill_id, r.required_skill_id, r.required_skill_version
  FROM agent_skill_binding b
  JOIN skill_requirement r ON r.partner_id = b.partner_id AND r.skill_id = b.skill_id AND r.skill_version = b.skill_version
 WHERE b.partner_id = ? AND b.agent_id = ? AND b.agent_version = ?
 ORDER BY r.skill_id, r.required_skill_id COLLATE "C"`,
	qSkillBindingGet: `
SELECT skill_version
  FROM agent_skill_binding
 WHERE partner_id = ? AND agent_id = ? AND agent_version = ? AND skill_id = ?`,
	qSkillFileList: `
SELECT file_path, kind_code, sha256, size_bytes, media_type, signature, path_keys
  FROM skill_file
 WHERE partner_id = ? AND skill_id = ? AND skill_version = ?
 ORDER BY file_path COLLATE "C"`,
	qSkillFileInsert: `
INSERT INTO skill_file (partner_id, skill_id, skill_version, file_path, kind_code, sha256, size_bytes, media_type, signature, path_keys)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (partner_id, skill_id, skill_version, file_path) DO NOTHING`,
	qSkillBindingInsert: `
INSERT INTO agent_skill_binding (partner_id, agent_id, agent_version, skill_id, skill_version)
VALUES (?, ?, ?, ?, ?)
ON CONFLICT (partner_id, agent_id, agent_version, skill_id) DO NOTHING`,
}

const skillRegistryCatalogID = "scout.skill.registry"

// TableSkillRegistry is the SkillRegistry over skill_profile, skill_version, skill_tool,
// skill_example, skill_requirement, skill_file, and agent_skill_binding, and the release writer that
// binds a published definition's skills. Versions and bindings are immutable: repeating identical content
// is a no-op, different content under the same key is ErrConflict.
type TableSkillRegistry struct {
	DB port.DatabaseRepository

	once sync.Once
	qs   port.QueryService
}

var _ contract.SkillRegistry = (*TableSkillRegistry)(nil)

func (registry *TableSkillRegistry) init(ctx context.Context) error {
	if registry.DB == nil {
		return fmt.Errorf("skill registry: database is required")
	}
	registry.once.Do(func() { registry.qs = registry.DB.GetQueryService(ctx, skillRegistryQueries) })
	if registry.qs == nil {
		return fmt.Errorf("skill registry: query service is required")
	}
	return nil
}

// Register publishes one immutable version, creating the skill profile with it. The
// profile row is locked because a version spans three tables.
func (registry *TableSkillRegistry) Register(ctx context.Context, tenantID int64, skill domain.SkillDefinition) error {
	if err := registry.init(ctx); err != nil {
		return err
	}
	if tenantID <= 0 {
		return fmt.Errorf("%w: tenant is required", domain.ErrValidation)
	}
	if skill.Origin != nil {
		return fmt.Errorf("%w: a tenant skill names no external origin; the catalog version it derives from does", domain.ErrValidation)
	}
	skill, err := normalize(skill)
	if err != nil {
		return err
	}
	return txn.New(registry.DB, skillRegistryQueries, "skill registration").Run(ctx, func(tx port.TxQueryService) error {
		if err := ensureProfile(ctx, tx, qSkillProfileEnsure, qSkillProfileLock, skill.DisplayName, tenantID, skill.SkillID); err != nil {
			return err
		}
		existing, found, err := readVersion(ctx, tx, tenantID, skill.SkillID, skill.Version)
		if err != nil {
			return err
		}
		if found {
			if !sameSkill(existing, skill) {
				return fmt.Errorf("%w: skill %s@%s is already registered with different content", domain.ErrConflict, skill.SkillID, skill.Version)
			}
			return nil
		}
		if skill, err = insertVersion(ctx, tx, tenantID, skill); err != nil {
			return err
		}
		stored, found, err := readVersion(ctx, tx, tenantID, skill.SkillID, skill.Version)
		if err != nil {
			return err
		}
		if !found || !sameSkill(stored, skill) {
			return fmt.Errorf("%w: skill %s@%s was concurrently registered with different content", domain.ErrConflict, skill.SkillID, skill.Version)
		}
		return nil
	})
}

// EnsureProfile creates a tenant skill profile before its first version, refusing an
// existing profile with a different display name as Register does.
func (registry *TableSkillRegistry) EnsureProfile(ctx context.Context, tenantID int64, skillID, displayName string) error {
	if err := registry.init(ctx); err != nil {
		return err
	}
	if tenantID <= 0 {
		return fmt.Errorf("%w: tenant is required", domain.ErrValidation)
	}
	skillID, displayName, err := normalizeProfile(skillID, displayName)
	if err != nil {
		return err
	}
	return ensureProfile(ctx, registry.qs, qSkillProfileEnsure, qSkillProfileLock, displayName, tenantID, skillID)
}

// insertVersion writes the version and returns it with the requirements its catalog origin adds.
func insertVersion(ctx context.Context, tx port.QueryService, tenantID int64, skill domain.SkillDefinition) (domain.SkillDefinition, error) {
	var goldenSetID, goldenSetVersion any
	if skill.EvalSet != nil {
		goldenSetID, goldenSetVersion = skill.EvalSet.GoldenSetID, skill.EvalSet.SetVersion
	}
	var originID, originVersion any
	if origin := skill.DerivedFrom; origin != nil {
		found, err := tx.Query(ctx, qSkillOriginGet, origin.SkillID, origin.Version)
		if err != nil {
			return skill, fmt.Errorf("read catalog skill %s@%s: %w", origin.SkillID, origin.Version, err)
		}
		if len(found.Rows) == 0 {
			return skill, fmt.Errorf("%w: skill %s@%s derives from unregistered catalog skill %s@%s", domain.ErrNotFound,
				skill.SkillID, skill.Version, origin.SkillID, origin.Version)
		}
		originID, originVersion = origin.SkillID, origin.Version
	}
	if _, err := tx.Query(ctx, qSkillVersionInsert, tenantID, skill.SkillID, skill.Version, skill.Summary, skill.Procedure,
		nullIfBlank(string(skill.InputSchema)), goldenSetID, goldenSetVersion, originID, originVersion); err != nil {
		return skill, fmt.Errorf("insert skill version %s@%s: %w", skill.SkillID, skill.Version, err)
	}
	origins := make(map[domain.SkillReference]domain.SkillReference, len(skill.Requires))
	for _, required := range skill.Requires {
		found, err := tx.Query(ctx, qSkillVersionGet, tenantID, required.SkillID, required.Version)
		if err != nil {
			return skill, fmt.Errorf("read required skill %s@%s: %w", required.SkillID, required.Version, err)
		}
		if len(found.Rows) == 0 {
			return skill, fmt.Errorf("%w: skill %s@%s requires unregistered skill %s@%s", domain.ErrNotFound,
				skill.SkillID, skill.Version, required.SkillID, required.Version)
		}
		if origin := scanSkillVersion(found.Rows[0]).DerivedFrom; origin != nil {
			origins[*origin] = required
		}
	}
	if skill.DerivedFrom != nil {
		var err error
		if skill.Requires, err = catalogRequirements(ctx, tx, tenantID, skill, origins); err != nil {
			return skill, err
		}
	}
	for _, required := range skill.Requires {
		if _, err := tx.Query(ctx, qSkillRequireInsert, tenantID, skill.SkillID, skill.Version, required.SkillID, required.Version); err != nil {
			return skill, fmt.Errorf("insert requirement %s of skill %s@%s: %w", required.SkillID, skill.SkillID, skill.Version, err)
		}
	}
	for _, toolID := range skill.Tools {
		profile, err := tx.Query(ctx, qSkillToolProfileGet, tenantID, toolID)
		if err != nil {
			return skill, fmt.Errorf("read tool profile %q: %w", toolID, err)
		}
		if len(profile.Rows) == 0 {
			return skill, fmt.Errorf("%w: skill %s@%s uses unregistered tool %q", domain.ErrNotFound, skill.SkillID, skill.Version, toolID)
		}
		if _, err = tx.Query(ctx, qSkillToolInsert, tenantID, skill.SkillID, skill.Version, toolID); err != nil {
			return skill, fmt.Errorf("insert tool %q of skill %s@%s: %w", toolID, skill.SkillID, skill.Version, err)
		}
	}
	for _, file := range skill.Files {
		if _, err := tx.Query(ctx, qSkillFileInsert, tenantID, skill.SkillID, skill.Version, file.Path, string(file.Kind), file.SHA256,
			file.SizeBytes, file.MediaType, nullIfBlank(file.Signature), nullIfBlank(strings.Join(file.PathKeys, ","))); err != nil {
			return skill, fmt.Errorf("insert file %s of skill %s@%s: %w", file.Path, skill.SkillID, skill.Version, err)
		}
	}
	for i, request := range skill.Examples {
		if _, err := tx.Query(ctx, qSkillExampleInsert, tenantID, skill.SkillID, skill.Version, i+1, request); err != nil {
			return skill, fmt.Errorf("insert example %d of skill %s@%s: %w", i+1, skill.SkillID, skill.Version, err)
		}
	}
	return skill, nil
}

// catalogRequirements adds the tenant copy of each catalog version the origin requires to a
// derived skill's requirements: the copy the skill already names, else the tenant's only copy.
func catalogRequirements(ctx context.Context, tx port.QueryService, tenantID int64, skill domain.SkillDefinition, named map[domain.SkillReference]domain.SkillReference) ([]domain.SkillReference, error) {
	origin := *skill.DerivedFrom
	result, err := tx.Query(ctx, qSkillOriginRequires, origin.SkillID, origin.Version)
	if err != nil {
		return nil, fmt.Errorf("list requirements of catalog skill %s@%s: %w", origin.SkillID, origin.Version, err)
	}
	requires := slices.Clone(skill.Requires)
	for _, required := range scanReferences(result.Rows) {
		if _, found := named[required]; found {
			continue
		}
		copies, err := tx.Query(ctx, qSkillCopiesOf, tenantID, required.SkillID, required.Version)
		if err != nil {
			return nil, fmt.Errorf("list copies of catalog skill %s@%s: %w", required.SkillID, required.Version, err)
		}
		switch len(copies.Rows) {
		case 0:
			return nil, fmt.Errorf("%w: skill %s@%s derives from %s@%s, which requires catalog skill %s@%s, of which the tenant has no copy",
				domain.ErrNotFound, skill.SkillID, skill.Version, origin.SkillID, origin.Version, required.SkillID, required.Version)
		case 1:
			requires = append(requires, scanReferences(copies.Rows)[0])
		default:
			return nil, fmt.Errorf("%w: skill %s@%s must name which copy of catalog skill %s@%s it requires",
				domain.ErrConflict, skill.SkillID, skill.Version, required.SkillID, required.Version)
		}
	}
	slices.SortFunc(requires, func(a, b domain.SkillReference) int { return strings.Compare(a.SkillID, b.SkillID) })
	for i := 1; i < len(requires); i++ {
		if requires[i].SkillID == requires[i-1].SkillID {
			return nil, fmt.Errorf("%w: skill %s@%s requires skill %s at two versions", domain.ErrConflict, skill.SkillID, skill.Version, requires[i].SkillID)
		}
	}
	return requires, nil
}

// Get returns one version owned by the tenant; another tenant's skill is ErrNotFound.
func (registry *TableSkillRegistry) Get(ctx context.Context, tenantID int64, skillID, version string) (domain.SkillDefinition, error) {
	if err := registry.init(ctx); err != nil {
		return domain.SkillDefinition{}, err
	}
	if tenantID <= 0 || strings.TrimSpace(skillID) == "" || strings.TrimSpace(version) == "" {
		return domain.SkillDefinition{}, fmt.Errorf("%w: tenant, skill, and version are required", domain.ErrValidation)
	}
	skill, found, err := readVersion(ctx, registry.qs, tenantID, skillID, version)
	if err != nil {
		return domain.SkillDefinition{}, err
	}
	if !found {
		return domain.SkillDefinition{}, fmt.Errorf("%w: skill %s@%s", domain.ErrNotFound, skillID, version)
	}
	return skill, nil
}

// List returns only the versions bound to the pinned agent version.
func (registry *TableSkillRegistry) List(ctx context.Context, tenantID int64, agentID, agentVersion string) ([]domain.SkillDefinition, error) {
	if err := registry.init(ctx); err != nil {
		return nil, err
	}
	if tenantID <= 0 || strings.TrimSpace(agentID) == "" || strings.TrimSpace(agentVersion) == "" {
		return nil, fmt.Errorf("%w: tenant, agent, and agent version are required", domain.ErrValidation)
	}
	result, err := registry.qs.Query(ctx, qSkillBoundList, tenantID, agentID, agentVersion)
	if err != nil {
		return nil, fmt.Errorf("list skills of %s@%s: %w", agentID, agentVersion, err)
	}
	skills := make([]domain.SkillDefinition, 0, len(result.Rows))
	index := make(map[string]int, len(result.Rows))
	for _, row := range result.Rows {
		skill := scanSkillVersion(row)
		index[skill.SkillID] = len(skills)
		skills = append(skills, skill)
	}
	for query, assign := range map[string]func(*domain.SkillDefinition, []any){
		qSkillBoundTools: func(skill *domain.SkillDefinition, row []any) {
			skill.Tools = append(skill.Tools, common.AsString(row[1]))
		},
		qSkillBoundExamples: func(skill *domain.SkillDefinition, row []any) {
			skill.Examples = append(skill.Examples, common.AsString(row[1]))
		},
		qSkillBoundRequires: func(skill *domain.SkillDefinition, row []any) {
			skill.Requires = append(skill.Requires, domain.SkillReference{SkillID: common.AsString(row[1]), Version: common.AsString(row[2])})
		},
	} {
		rows, err := registry.qs.Query(ctx, query, tenantID, agentID, agentVersion)
		if err != nil {
			return nil, fmt.Errorf("list skill details of %s@%s: %w", agentID, agentVersion, err)
		}
		for _, row := range rows.Rows {
			if at, ok := index[common.AsString(row[0])]; ok {
				assign(&skills[at], row)
			}
		}
	}
	return skills, nil
}

// WriteRelease binds the skills a definition names inside the caller's publish
// transaction. Every tool and required skill a bound skill uses must be bound to
// the same release, and so must use_skill, or the agent could load a procedure it
// cannot follow.
func (registry *TableSkillRegistry) WriteRelease(ctx context.Context, tx port.TxQueryService, tenantID int64, definition domain.AgentDefinition) error {
	if len(definition.Skills) == 0 {
		return nil
	}
	catalog, ok := tx.(port.TxQueryCatalog)
	if !ok {
		return fmt.Errorf("%w: the publish transaction cannot bind another query catalog", domain.ErrNotReady)
	}
	qs := catalog.QueryService(skillRegistryCatalogID, skillRegistryQueries)
	boundTools := make(map[string]string, len(definition.Tools))
	for _, tool := range definition.Tools {
		boundTools[tool.ToolID] = tool.Version
	}
	useSkillVersion, ok := boundTools[domain.UseSkillToolID]
	if !ok {
		return fmt.Errorf("%w: %s@%s binds skills but not the %s tool", domain.ErrValidation, definition.AgentID, definition.Version, domain.UseSkillToolID)
	}
	listed, err := useSkillEnum(ctx, qs, tenantID, useSkillVersion)
	if err != nil {
		return err
	}
	boundSkills := make(map[string]string, len(definition.Skills))
	for _, reference := range definition.Skills {
		boundSkills[reference.SkillID] = reference.Version
	}
	for _, reference := range definition.Skills {
		if listed != nil && !slices.Contains(listed, reference.SkillID) {
			return fmt.Errorf("%w: %s@%s does not enumerate skill %s, which %s@%s binds", domain.ErrValidation,
				domain.UseSkillToolID, useSkillVersion, reference.SkillID, definition.AgentID, definition.Version)
		}
		skill, found, err := readVersion(ctx, qs, tenantID, reference.SkillID, reference.Version)
		if err != nil {
			return err
		}
		if !found {
			return fmt.Errorf("%w: skill %s@%s", domain.ErrNotFound, reference.SkillID, reference.Version)
		}
		for _, toolID := range skill.Tools {
			if _, ok := boundTools[toolID]; !ok {
				return fmt.Errorf("%w: skill %s@%s uses tool %q, which %s@%s does not bind", domain.ErrValidation,
					reference.SkillID, reference.Version, toolID, definition.AgentID, definition.Version)
			}
		}
		for _, required := range skill.Requires {
			if boundSkills[required.SkillID] != required.Version {
				return fmt.Errorf("%w: skill %s@%s requires skill %s@%s, which %s@%s does not bind", domain.ErrValidation,
					reference.SkillID, reference.Version, required.SkillID, required.Version, definition.AgentID, definition.Version)
			}
		}
		if err = bindSkill(ctx, qs, tenantID, definition.AgentID, definition.Version, reference); err != nil {
			return err
		}
	}
	return nil
}

// useSkillEnum reads the skill ids the bound use_skill version enumerates; nil for an open contract.
func useSkillEnum(ctx context.Context, qs port.QueryService, tenantID int64, version string) ([]string, error) {
	res, err := qs.Query(ctx, qSkillUseToolSchema, tenantID, domain.UseSkillToolID, version)
	if err != nil {
		return nil, fmt.Errorf("read %s@%s: %w", domain.UseSkillToolID, version, err)
	}
	if len(res.Rows) == 0 {
		return nil, fmt.Errorf("%w: tool %s@%s", domain.ErrNotFound, domain.UseSkillToolID, version)
	}
	return enumeratedSkills([]byte(common.AsString(res.Rows[0][0])))
}

func bindSkill(ctx context.Context, tx port.QueryService, tenantID int64, agentID, agentVersion string, skill domain.SkillReference) error {
	bound, err := tx.Query(ctx, qSkillBindingGet, tenantID, agentID, agentVersion, skill.SkillID)
	if err != nil {
		return fmt.Errorf("read binding of skill %s: %w", skill.SkillID, err)
	}
	if len(bound.Rows) > 0 {
		if pinned := common.AsString(bound.Rows[0][0]); pinned != skill.Version {
			return fmt.Errorf("%w: %s@%s already binds skill %s at %s", domain.ErrConflict, agentID, agentVersion, skill.SkillID, pinned)
		}
		return nil
	}
	if _, err = tx.Query(ctx, qSkillBindingInsert, tenantID, agentID, agentVersion, skill.SkillID, skill.Version); err != nil {
		return fmt.Errorf("bind skill %s@%s: %w", skill.SkillID, skill.Version, err)
	}
	bound, err = tx.Query(ctx, qSkillBindingGet, tenantID, agentID, agentVersion, skill.SkillID)
	if err != nil {
		return fmt.Errorf("read inserted binding of skill %s: %w", skill.SkillID, err)
	}
	if len(bound.Rows) != 1 || common.AsString(bound.Rows[0][0]) != skill.Version {
		return fmt.Errorf("%w: %s@%s concurrently bound skill %s at another version", domain.ErrConflict, agentID, agentVersion, skill.SkillID)
	}
	return nil
}

func readVersion(ctx context.Context, qs port.QueryService, tenantID int64, skillID, version string) (domain.SkillDefinition, bool, error) {
	result, err := qs.Query(ctx, qSkillVersionGet, tenantID, skillID, version)
	if err != nil {
		return domain.SkillDefinition{}, false, fmt.Errorf("read skill version %s@%s: %w", skillID, version, err)
	}
	if len(result.Rows) == 0 {
		return domain.SkillDefinition{}, false, nil
	}
	skill, err := completeVersion(ctx, qs, tenantID, scanSkillVersion(result.Rows[0]))
	return skill, err == nil, err
}

// completeVersion adds the tool, example, requirement, and file rows to a scanned version row.
func completeVersion(ctx context.Context, qs port.QueryService, tenantID int64, skill domain.SkillDefinition) (domain.SkillDefinition, error) {
	tools, err := qs.Query(ctx, qSkillToolList, tenantID, skill.SkillID, skill.Version)
	if err != nil {
		return skill, fmt.Errorf("list tools of skill %s@%s: %w", skill.SkillID, skill.Version, err)
	}
	for _, row := range tools.Rows {
		skill.Tools = append(skill.Tools, common.AsString(row[0]))
	}
	examples, err := qs.Query(ctx, qSkillExampleList, tenantID, skill.SkillID, skill.Version)
	if err != nil {
		return skill, fmt.Errorf("list examples of skill %s@%s: %w", skill.SkillID, skill.Version, err)
	}
	for _, row := range examples.Rows {
		skill.Examples = append(skill.Examples, common.AsString(row[0]))
	}
	requires, err := qs.Query(ctx, qSkillRequireList, tenantID, skill.SkillID, skill.Version)
	if err != nil {
		return skill, fmt.Errorf("list requirements of skill %s@%s: %w", skill.SkillID, skill.Version, err)
	}
	for _, row := range requires.Rows {
		skill.Requires = append(skill.Requires, domain.SkillReference{SkillID: common.AsString(row[0]), Version: common.AsString(row[1])})
	}
	files, err := qs.Query(ctx, qSkillFileList, tenantID, skill.SkillID, skill.Version)
	if err != nil {
		return skill, fmt.Errorf("list files of skill %s@%s: %w", skill.SkillID, skill.Version, err)
	}
	for _, row := range files.Rows {
		skill.Files = append(skill.Files, scanSkillFile(row))
	}
	return skill, nil
}

// scanSkillFile reads file_path, kind_code, sha256, size_bytes, media_type, signature, path_keys.
func scanSkillFile(row []any) domain.SkillFile {
	file := domain.SkillFile{
		Path: common.AsString(row[0]), Kind: domain.SkillFileKind(strings.TrimSpace(common.AsString(row[1]))), SHA256: strings.TrimSpace(common.AsString(row[2])),
		SizeBytes: common.AsInt64(row[3]), MediaType: common.AsString(row[4]), Signature: common.AsString(row[5]),
	}
	if keys := common.AsString(row[6]); keys != "" {
		file.PathKeys = strings.Split(keys, ",")
	}
	return file
}

func scanSkillVersion(row []any) domain.SkillDefinition {
	skill := domain.SkillDefinition{
		SkillID: common.AsString(row[0]), Version: common.AsString(row[1]), DisplayName: common.AsString(row[2]),
		Summary: common.AsString(row[3]), Procedure: common.AsString(row[4]),
	}
	if inputSchema := common.AsString(row[5]); inputSchema != "" {
		skill.InputSchema = []byte(inputSchema)
	}
	if goldenSetID := common.AsString(row[6]); goldenSetID != "" {
		skill.EvalSet = &domain.GoldenSetReference{GoldenSetID: goldenSetID, SetVersion: common.AsInt64(row[7])}
	}
	if originID := common.AsString(row[8]); originID != "" {
		skill.DerivedFrom = &domain.SkillReference{SkillID: originID, Version: common.AsString(row[9])}
	}
	skill.RegisteredAt = common.AsTime(row[10])
	return skill
}

// normalizeProfile trims a skill id and display name; a blank display name is the id.
func normalizeProfile(skillID, displayName string) (string, string, error) {
	skillID, displayName = strings.TrimSpace(skillID), strings.TrimSpace(displayName)
	if displayName == "" {
		displayName = skillID
	}
	switch {
	case skillID == "":
		return skillID, displayName, fmt.Errorf("%w: skill id is required", domain.ErrValidation)
	case len([]rune(skillID)) > maxSkillIdentifier:
		return skillID, displayName, fmt.Errorf("%w: skill id and version are limited to %d characters", domain.ErrValidation, maxSkillIdentifier)
	case len([]rune(displayName)) > maxSkillDisplayName:
		return skillID, displayName, fmt.Errorf("%w: skill display name is limited to %d characters", domain.ErrValidation, maxSkillDisplayName)
	}
	return skillID, displayName, nil
}

// ensureProfile creates a skill profile, locks it, and refuses one registered under
// another display name. key is the profile key without the display name.
func ensureProfile(ctx context.Context, qs port.QueryService, ensure, lock, displayName string, key ...any) error {
	skillID := key[len(key)-1]
	if _, err := qs.Query(ctx, ensure, append(slices.Clone(key), displayName)...); err != nil {
		return fmt.Errorf("ensure skill profile %q: %w", skillID, err)
	}
	profile, err := qs.Query(ctx, lock, key...)
	if err != nil {
		return fmt.Errorf("read skill profile %q: %w", skillID, err)
	}
	if len(profile.Rows) != 1 || common.AsString(profile.Rows[0][0]) != displayName {
		return fmt.Errorf("%w: skill %s is already registered with a different display name", domain.ErrConflict, skillID)
	}
	return nil
}

// normalize validates the definition and canonicalizes it, so equal skills
// compare equal however they were formatted.
func normalize(skill domain.SkillDefinition) (domain.SkillDefinition, error) {
	var err error
	if skill.SkillID, skill.DisplayName, err = normalizeProfile(skill.SkillID, skill.DisplayName); err != nil {
		return skill, err
	}
	skill.Version, skill.Summary = strings.TrimSpace(skill.Version), strings.TrimSpace(skill.Summary)
	skill.Procedure = strings.TrimSpace(skill.Procedure)
	switch {
	case skill.Version == "" || skill.Summary == "" || skill.Procedure == "":
		return skill, fmt.Errorf("%w: skill id, version, summary, and procedure are required", domain.ErrValidation)
	case len([]rune(skill.Version)) > maxSkillIdentifier:
		return skill, fmt.Errorf("%w: skill id and version are limited to %d characters", domain.ErrValidation, maxSkillIdentifier)
	case len([]rune(skill.Summary)) > maxSkillSummary || strings.ContainsAny(skill.Summary, "\r\n"):
		return skill, fmt.Errorf("%w: a skill summary is one line of at most %d characters", domain.ErrValidation, maxSkillSummary)
	case skill.EvalSet != nil && (strings.TrimSpace(skill.EvalSet.GoldenSetID) == "" || skill.EvalSet.SetVersion <= 0):
		return skill, fmt.Errorf("%w: a skill's eval set needs a golden set id and a positive version", domain.ErrValidation)
	}
	tools := make([]string, 0, len(skill.Tools))
	for _, toolID := range skill.Tools {
		toolID = strings.TrimSpace(toolID)
		if toolID == "" || toolID == domain.UseSkillToolID {
			return skill, fmt.Errorf("%w: skill %s lists an empty tool id or %s", domain.ErrValidation, skill.SkillID, domain.UseSkillToolID)
		}
		tools = append(tools, toolID)
	}
	slices.Sort(tools)
	skill.Tools = slices.Compact(tools)
	examples := make([]string, 0, len(skill.Examples))
	for _, request := range skill.Examples {
		if request = strings.TrimSpace(request); request == "" {
			return skill, fmt.Errorf("%w: skill %s has an empty example request", domain.ErrValidation, skill.SkillID)
		}
		examples = append(examples, request)
	}
	skill.Examples = examples
	requires := make([]domain.SkillReference, 0, len(skill.Requires))
	for _, required := range skill.Requires {
		required = domain.SkillReference{SkillID: strings.TrimSpace(required.SkillID), Version: strings.TrimSpace(required.Version)}
		if required.SkillID == "" || required.Version == "" || required.SkillID == skill.SkillID {
			return skill, fmt.Errorf("%w: skill %s requires an empty skill reference or itself", domain.ErrValidation, skill.SkillID)
		}
		requires = append(requires, required)
	}
	slices.SortFunc(requires, func(a, b domain.SkillReference) int { return strings.Compare(a.SkillID, b.SkillID) })
	for i := 1; i < len(requires); i++ {
		if requires[i].SkillID == requires[i-1].SkillID {
			return skill, fmt.Errorf("%w: skill %s requires skill %s more than once", domain.ErrValidation, skill.SkillID, requires[i].SkillID)
		}
	}
	skill.Requires = requires
	if origin := skill.DerivedFrom; origin != nil {
		trimmed := domain.SkillReference{SkillID: strings.TrimSpace(origin.SkillID), Version: strings.TrimSpace(origin.Version)}
		if trimmed.SkillID == "" || trimmed.Version == "" {
			return skill, fmt.Errorf("%w: skill %s derives from an empty catalog reference", domain.ErrValidation, skill.SkillID)
		}
		skill.DerivedFrom = &trimmed
	}
	if skill.Origin != nil {
		origin, err := skill.Origin.Normalized()
		if err != nil {
			return skill, fmt.Errorf("skill %s@%s: %w", skill.SkillID, skill.Version, err)
		}
		skill.Origin = &origin
	}
	if skill.Files, err = normalizeFiles(skill.SkillID, skill.Files); err != nil {
		return skill, err
	}
	if len(skill.InputSchema) > 0 {
		if _, err := jsonschema.Compile(skill.InputSchema); err != nil {
			return skill, fmt.Errorf("%w: input schema of skill %s@%s: %w", domain.ErrValidation, skill.SkillID, skill.Version, err)
		}
		canonical, err := jsonschema.Canonical(skill.InputSchema)
		if err != nil {
			return skill, fmt.Errorf("%w: input schema of skill %s@%s: %w", domain.ErrValidation, skill.SkillID, skill.Version, err)
		}
		skill.InputSchema = canonical
	}
	return skill, nil
}

func sameSkill(stored, offered domain.SkillDefinition) bool {
	return stored.DisplayName == offered.DisplayName && stored.Summary == offered.Summary && stored.Procedure == offered.Procedure &&
		bytes.Equal(stored.InputSchema, offered.InputSchema) && slices.Equal(stored.Tools, offered.Tools) &&
		slices.Equal(stored.Examples, offered.Examples) && slices.Equal(stored.Requires, offered.Requires) &&
		samePointer(stored.EvalSet, offered.EvalSet) && samePointer(stored.DerivedFrom, offered.DerivedFrom) &&
		samePointer(stored.Origin, offered.Origin) && slices.EqualFunc(stored.Files, offered.Files, sameFile)
}

func sameFile(stored, offered domain.SkillFile) bool {
	return stored.Path == offered.Path && stored.Kind == offered.Kind && stored.SHA256 == offered.SHA256 && stored.SizeBytes == offered.SizeBytes &&
		stored.MediaType == offered.MediaType && stored.Signature == offered.Signature && slices.Equal(stored.PathKeys, offered.PathKeys)
}

// normalizeFiles orders the files by path and refuses a version without exactly one procedure
// file, a malformed hash or path, and path keys on anything but an artifact.
func normalizeFiles(skillID string, files []domain.SkillFile) ([]domain.SkillFile, error) {
	if len(files) == 0 {
		return nil, nil
	}
	files = slices.Clone(files)
	slices.SortFunc(files, func(a, b domain.SkillFile) int { return strings.Compare(a.Path, b.Path) })
	procedures := 0
	for i, file := range files {
		keys := strings.Join(file.PathKeys, ",")
		switch {
		case !validFilePath(file.Path) || i > 0 && files[i-1].Path == file.Path:
			return nil, fmt.Errorf("%w: skill %s has a repeated or malformed file path %q", domain.ErrValidation, skillID, file.Path)
		case !file.Kind.Valid():
			return nil, fmt.Errorf("%w: skill %s file %s has kind %q", domain.ErrValidation, skillID, file.Path, file.Kind)
		case len(file.SHA256) != 64 || strings.Trim(file.SHA256, "0123456789abcdef") != "" || file.SizeBytes < 0:
			return nil, fmt.Errorf("%w: skill %s file %s needs a lowercase hex SHA-256 and a size", domain.ErrValidation, skillID, file.Path)
		case file.MediaType == "" || len(file.MediaType) > maxSkillMediaType || len(file.Signature) > maxSkillSignature:
			return nil, fmt.Errorf("%w: skill %s file %s needs a media type and a signature of at most %d characters", domain.ErrValidation, skillID, file.Path, maxSkillSignature)
		case len(keys) > maxSkillPathKeys || len(file.PathKeys) > 0 && file.Kind != domain.SkillFileArtifact ||
			slices.ContainsFunc(file.PathKeys, func(key string) bool { return strings.TrimSpace(key) != key || key == "" || strings.Contains(key, ",") }):
			return nil, fmt.Errorf("%w: skill %s file %s has malformed path keys", domain.ErrValidation, skillID, file.Path)
		}
		if file.Kind == domain.SkillFileProcedure {
			procedures++
		}
	}
	if procedures != 1 {
		return nil, fmt.Errorf("%w: skill %s needs exactly one procedure file, not %d", domain.ErrValidation, skillID, procedures)
	}
	return files, nil
}

func samePointer[T comparable](stored, offered *T) bool {
	if stored == nil || offered == nil {
		return stored == offered
	}
	return *stored == *offered
}
