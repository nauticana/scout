package api

import "time"

// Skill package routes: POST import takes a zip archive (application/zip) or one SKILL.md
// (text/markdown or text/plain) with ?source_id=&dry_run=; GET versions takes ?skill_id=;
// GET diff takes ?skill_id=&from=&to=; GET skills takes ?agent_type=; GET loads takes
// ?agent_name=&version=&skill_id=&from=&to= with RFC 3339 times; GET review takes
// ?source_id=&digest=. The review routes exist where the product mounts import reviews.
const (
	StudioSkillsPath            = StudioBasePath + "skills"
	StudioSkillImportPath       = StudioBasePath + "skills/import"
	StudioSkillVersionsPath     = StudioBasePath + "skills/versions"
	StudioSkillDiffPath         = StudioBasePath + "skills/diff"
	StudioSkillLoadsPath        = StudioBasePath + "skills/loads"
	StudioSkillSourcesPath      = StudioBasePath + "skills/sources"
	StudioSkillSourceImportPath = StudioBasePath + "skills/sources/import"
	StudioSkillReviewsPath      = StudioBasePath + "skills/reviews"
	StudioSkillReviewPath       = StudioBasePath + "skills/review"
	StudioSkillReviewDecidePath = StudioBasePath + "skills/reviews/decide"
)

// ToolReference names one tool version.
type ToolReference struct {
	ToolID  string `json:"tool_id"`
	Version string `json:"version"`
}

// SkillReference names one skill version.
type SkillReference struct {
	SkillID string `json:"skill_id"`
	Version string `json:"version"`
}

// SkillImport is what an import registered, or would register on a dry run, and the
// "<skill>/<path>" members added, changed, and removed against the source's last import.
// A pending import wrote nothing and waits for a second person's approval.
type SkillImport struct {
	SourceID   string           `json:"source_id"`
	Digest     string           `json:"digest"`
	Unchanged  bool             `json:"unchanged"`
	DryRun     bool             `json:"dry_run"`
	Pending    bool             `json:"pending"`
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

// SkillOrigin is the external source a platform catalog version was imported from; kind is a
// skill_origin_kind code.
type SkillOrigin struct {
	Kind     string `json:"kind"`
	Locator  string `json:"locator"`
	Revision string `json:"revision,omitempty"`
	Digest   string `json:"digest,omitempty"`
	License  string `json:"license,omitempty"`
}

// SkillVersion is one immutable skill version with its members. derived_from is the platform
// catalog version it was copied from, and origin is that version's external source.
type SkillVersion struct {
	SkillID      string          `json:"skill_id"`
	Version      string          `json:"version"`
	DisplayName  string          `json:"display_name"`
	Summary      string          `json:"summary"`
	Procedure    string          `json:"procedure"`
	Tools        []string        `json:"tools"`
	Files        []SkillFile     `json:"files"`
	RegisteredAt time.Time       `json:"registered_at"`
	DerivedFrom  *SkillReference `json:"derived_from,omitempty"`
	Origin       *SkillOrigin    `json:"origin,omitempty"`
}

// SkillLoadCount is a release's settled runs in a window and those that loaded the skill.
type SkillLoadCount struct {
	Settled int64 `json:"settled"`
	Loaded  int64 `json:"loaded"`
}

// SkillSource is one skill source: its last import, and whether the server reads it itself,
// so POST sources/import can import it or, on a dry run, report its drift.
type SkillSource struct {
	SourceID   string           `json:"source_id"`
	Locator    string           `json:"locator"`
	Digest     string           `json:"digest"`
	ImportedAt *time.Time       `json:"imported_at,omitempty"`
	Readable   bool             `json:"readable"`
	Skills     []SkillReference `json:"skills"`
}

// SkillSourceImportRequest imports a source the server reads itself.
type SkillSourceImportRequest struct {
	SourceID string `json:"source_id"`
	DryRun   bool   `json:"dry_run"`
}

// SkillImportReview is a held import of one exact source content; status is a
// skill_import_review_status code. GET review adds, while it is pending, the report and the
// versions approval would register.
type SkillImportReview struct {
	SourceID    string         `json:"source_id"`
	Digest      string         `json:"digest"`
	Locator     string         `json:"locator"`
	Status      string         `json:"status"`
	RequestedBy PrincipalRef   `json:"requested_by"`
	RequestedAt time.Time      `json:"requested_at"`
	DecidedBy   *PrincipalRef  `json:"decided_by,omitempty"`
	DecidedAt   *time.Time     `json:"decided_at,omitempty"`
	Report      *SkillImport   `json:"report,omitempty"`
	Skills      []SkillVersion `json:"skills,omitempty"`
}

// SkillImportDecision approves or rejects a pending review.
type SkillImportDecision struct {
	SourceID string `json:"source_id"`
	Digest   string `json:"digest"`
	Approve  bool   `json:"approve"`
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
