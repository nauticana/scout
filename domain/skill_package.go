package domain

import (
	"crypto/sha256"
	"fmt"
	"strings"
)

// SkillAuthorizationObject is the keel authorization object skill packages are imported and
// read under, at the tenant-wide value SkillAuthorizationValue.
const (
	SkillAuthorizationObject = "AGENT_SKILL"
	SkillAuthorizationValue  = "tenant"
)

// SkillAction is an AGENT_SKILL action. IMPORT registers procedures; IMPORT_ARTIFACT is also
// needed to register a version that carries artifacts, because a worker runs them.
type SkillAction string

const (
	SkillActionView           SkillAction = "VIEW"
	SkillActionImport         SkillAction = "IMPORT"
	SkillActionImportArtifact SkillAction = "IMPORT_ARTIFACT"
)

// SkillFileKind is the role of one member of a skill version.
type SkillFileKind string

const (
	// SkillFileProcedure is the markdown file the version's procedure was read from.
	SkillFileProcedure SkillFileKind = "P"
	// SkillFileArtifact is any other package file, such as a script or a JSON preset, that a
	// worker outside the platform runs or reads; its bytes live in object storage.
	SkillFileArtifact SkillFileKind = "A"
)

// Valid reports whether the kind is one of the seeded codes.
func (kind SkillFileKind) Valid() bool {
	return kind == SkillFileProcedure || kind == SkillFileArtifact
}

// SkillFile is one hashed member of a skill version, immutable with it.
type SkillFile struct {
	// Path is relative to the package folder, such as SKILL.md or scripts/render.py.
	Path      string
	Kind      SkillFileKind
	SHA256    string
	SizeBytes int64
	MediaType string
	// Signature is the base64 ed25519 signature of SignedMessage; empty when unsigned.
	Signature string
	// PathKeys are the argument keys whose values the artifact opens as paths below its folder.
	PathKeys []string
}

// SignedMessage is what an artifact's signature covers: the SHA-256 of its path, content hash,
// and path keys, so signed bytes cannot be re-homed or stripped of their path checks.
func (file SkillFile) SignedMessage() []byte {
	sum := sha256.Sum256([]byte(file.Path + "\n" + file.SHA256 + "\n" + strings.Join(file.PathKeys, ",")))
	return sum[:]
}

// SkillSourceLimits bounds reading a skill source: one file, the file count, and all files together
// (agent_skill_file_max_bytes, agent_skill_source_max_files, agent_skill_source_max_bytes).
type SkillSourceLimits struct {
	MaxFileBytes int
	MaxFiles     int
	MaxBytes     int
}

// Resolved replaces each zero with its default (16 MiB, 256 files, 64 MiB) and refuses a negative.
func (limits SkillSourceLimits) Resolved() (SkillSourceLimits, error) {
	if limits.MaxFileBytes < 0 || limits.MaxFiles < 0 || limits.MaxBytes < 0 {
		return limits, fmt.Errorf("%w: skill source limits cannot be negative", ErrValidation)
	}
	if limits.MaxFileBytes == 0 {
		limits.MaxFileBytes = 16 << 20
	}
	if limits.MaxFiles == 0 {
		limits.MaxFiles = 256
	}
	if limits.MaxBytes == 0 {
		limits.MaxBytes = 64 << 20
	}
	return limits, nil
}

// SkillSourceFile is one file a skill source holds, its path relative to the source root.
type SkillSourceFile struct {
	Path string
	Data []byte
}

// SkillImport reports what importing a source registers, or would register on a dry run.
type SkillImport struct {
	SourceID string
	// Digest is "sha256:<hex>" over the source's files; an import of the recorded digest is a no-op.
	Digest    string
	Unchanged bool
	DryRun    bool
	// Skills are the versions the source defines; Registered are those new to the tenant.
	Skills     []SkillReference
	Registered []SkillReference
	// Added, Changed, and Removed are sorted "<skill>/<path>" members against the last import.
	Added, Changed, Removed []string
}

// SkillDiff compares two versions of one skill.
type SkillDiff struct {
	SkillID  string
	From, To string
	Fields   []string
	Added    []string
	Changed  []string
	Removed  []string
}

// SkillArtifactLink is one artifact of a release's bound skill with a short-lived download URL.
type SkillArtifactLink struct {
	SkillID string
	Version string
	File    SkillFile
	URL     string
}
