package api

// Skill package routes: POST import takes a zip archive (application/zip) or one SKILL.md
// (text/markdown or text/plain) with ?source_id=&dry_run=; GET versions takes ?skill_id=;
// GET diff takes ?skill_id=&from=&to=.
const (
	StudioSkillImportPath   = StudioBasePath + "skills/import"
	StudioSkillVersionsPath = StudioBasePath + "skills/versions"
	StudioSkillDiffPath     = StudioBasePath + "skills/diff"
)

// SkillReference names one skill version.
type SkillReference struct {
	SkillID string `json:"skill_id"`
	Version string `json:"version"`
}

// SkillImport is what an import registered, or would register on a dry run, and the
// "<skill>/<path>" members added, changed, and removed against the source's last import.
type SkillImport struct {
	SourceID   string           `json:"source_id"`
	Digest     string           `json:"digest"`
	Unchanged  bool             `json:"unchanged"`
	DryRun     bool             `json:"dry_run"`
	Skills     []SkillReference `json:"skills"`
	Registered []SkillReference `json:"registered"`
	Added      []string         `json:"added"`
	Changed    []string         `json:"changed"`
	Removed    []string         `json:"removed"`
}

// SkillFile is one hashed member of a skill version; kind is a skill_file_kind code.
type SkillFile struct {
	Path      string   `json:"path"`
	Kind      string   `json:"kind"`
	SHA256    string   `json:"sha256"`
	SizeBytes int64    `json:"size_bytes"`
	MediaType string   `json:"media_type"`
	Signed    bool     `json:"signed"`
	PathKeys  []string `json:"path_keys,omitempty"`
}

// SkillVersion is one immutable skill version with its members.
type SkillVersion struct {
	SkillID     string      `json:"skill_id"`
	Version     string      `json:"version"`
	DisplayName string      `json:"display_name"`
	Summary     string      `json:"summary"`
	Procedure   string      `json:"procedure"`
	Tools       []string    `json:"tools"`
	Files       []SkillFile `json:"files"`
}

// SkillDiff names the fields and member paths that differ between two versions.
type SkillDiff struct {
	SkillID string   `json:"skill_id"`
	From    string   `json:"from"`
	To      string   `json:"to"`
	Fields  []string `json:"fields"`
	Added   []string `json:"added"`
	Changed []string `json:"changed"`
	Removed []string `json:"removed"`
}
