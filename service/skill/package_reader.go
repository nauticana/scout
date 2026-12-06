package skill

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/nauticana/keel/common"
	"gopkg.in/yaml.v3"

	"github.com/nauticana/scout/domain"
)

// PackageFile marks a package folder; its procedure is the skill the folder's artifacts belong to.
const PackageFile = "SKILL.md"

const (
	signatureSuffix = ".sig"
	maxFilePath     = 400
)

// PackageReader turns a skill source's files into skill versions. A folder holding SKILL.md is
// a package; every markdown file in it that opens with front matter (name, description,
// optional tools, and on SKILL.md optional path_keys per artifact) is a procedure of its own
// skill, and every other file is an artifact of the SKILL.md skill. "<file>.sig" holds the
// base64 ed25519 signature of <file>'s domain.SkillFile.SignedMessage. A version is derived from
// its file records, so unchanged files keep their version. A skill's display name is the first
// "# " heading of the procedure that first registers it.
type PackageReader struct {
	Limits domain.SkillSourceLimits
}

// SkillPackage is what a source defines: its versions, the artifact bytes by SHA-256, and a
// digest over every file.
type SkillPackage struct {
	Skills []domain.SkillDefinition
	Blobs  map[string][]byte
	Digest string
}

type frontMatter struct {
	Name        string              `yaml:"name"`
	Description string              `yaml:"description"`
	Tools       []string            `yaml:"tools"`
	PathKeys    map[string][]string `yaml:"path_keys"`
}

// Read checks and parses the files; an error names the file at fault.
func (reader PackageReader) Read(files []domain.SkillSourceFile) (SkillPackage, error) {
	limits, err := reader.Limits.Resolved()
	if err != nil {
		return SkillPackage{}, err
	}
	if len(files) == 0 || len(files) > limits.MaxFiles {
		return SkillPackage{}, fmt.Errorf("%w: a skill source holds 1 to %d files, not %d", domain.ErrValidation, limits.MaxFiles, len(files))
	}
	byPath := make(map[string][]byte, len(files))
	var roots []string
	total := 0
	for _, file := range files {
		name := file.Path
		_, listed := byPath[name]
		total += len(file.Data)
		switch {
		case !validFilePath(name):
			return SkillPackage{}, fmt.Errorf("%w: %q is not a clean relative path", domain.ErrValidation, name)
		case len(file.Data) > limits.MaxFileBytes:
			return SkillPackage{}, fmt.Errorf("%w: %s is larger than %d bytes", domain.ErrValidation, name, limits.MaxFileBytes)
		case total > limits.MaxBytes:
			return SkillPackage{}, fmt.Errorf("%w: the source is larger than %d bytes", domain.ErrValidation, limits.MaxBytes)
		case listed:
			return SkillPackage{}, fmt.Errorf("%w: %s is listed twice", domain.ErrValidation, name)
		}
		byPath[name] = file.Data
		if path.Base(name) == PackageFile {
			roots = append(roots, path.Dir(name))
		}
	}
	if len(roots) == 0 {
		return SkillPackage{}, fmt.Errorf("%w: the source holds no %s", domain.ErrValidation, PackageFile)
	}
	members := make(map[string][]string, len(roots))
	for name := range byPath {
		if signed, isSignature := strings.CutSuffix(name, signatureSuffix); isSignature {
			if _, found := byPath[signed]; found {
				continue
			}
		}
		var owners []string
		for _, root := range roots {
			if root == "." || strings.HasPrefix(name, root+"/") {
				owners = append(owners, root)
			}
		}
		if len(owners) != 1 {
			return SkillPackage{}, fmt.Errorf("%w: %s must sit in exactly one package folder, not %d", domain.ErrValidation, name, len(owners))
		}
		members[owners[0]] = append(members[owners[0]], name)
	}
	result := SkillPackage{Blobs: map[string][]byte{}}
	for _, root := range roots {
		skills, err := reader.readPackage(root, members[root], byPath, result.Blobs)
		if err != nil {
			return SkillPackage{}, err
		}
		result.Skills = append(result.Skills, skills...)
	}
	slices.SortFunc(result.Skills, func(a, b domain.SkillDefinition) int { return strings.Compare(a.SkillID, b.SkillID) })
	for i := 1; i < len(result.Skills); i++ {
		if result.Skills[i].SkillID == result.Skills[i-1].SkillID {
			return SkillPackage{}, fmt.Errorf("%w: skill %s is defined twice", domain.ErrValidation, result.Skills[i].SkillID)
		}
	}
	result.Digest = sourceDigest(byPath)
	return result, nil
}

func (reader PackageReader) readPackage(root string, names []string, byPath map[string][]byte, blobs map[string][]byte) ([]domain.SkillDefinition, error) {
	slices.Sort(names)
	main := -1
	var pathKeys map[string][]string
	var skills []domain.SkillDefinition
	var artifacts []domain.SkillFile
	for _, name := range names {
		data, rel := byPath[name], name
		if root != "." {
			rel = strings.TrimPrefix(name, root+"/")
		}
		file := domain.SkillFile{Path: rel, SHA256: common.Sha256Hex(string(data)), SizeBytes: int64(len(data)), MediaType: mediaType(rel)}
		if signature, signed := byPath[name+signatureSuffix]; signed {
			file.Signature = strings.TrimSpace(string(signature))
			if _, err := base64.StdEncoding.DecodeString(file.Signature); err != nil {
				return nil, fmt.Errorf("%w: %s%s is not base64", domain.ErrValidation, name, signatureSuffix)
			}
		}
		if path.Ext(rel) != ".md" || !bytes.HasPrefix(data, []byte("---\n")) && !bytes.HasPrefix(data, []byte("---\r\n")) {
			if rel == PackageFile {
				return nil, fmt.Errorf("%w: %s opens with no front matter", domain.ErrValidation, name)
			}
			file.Kind = domain.SkillFileArtifact
			artifacts = append(artifacts, file)
			blobs[file.SHA256] = data
			continue
		}
		file.Kind = domain.SkillFileProcedure
		skill, head, err := parseProcedure(data)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		skill.Files = []domain.SkillFile{file}
		skills = append(skills, skill)
		if rel == PackageFile {
			main, pathKeys = len(skills)-1, head.PathKeys
		}
	}
	for at, keys := range pathKeys {
		i := slices.IndexFunc(artifacts, func(file domain.SkillFile) bool { return file.Path == at })
		if i < 0 {
			return nil, fmt.Errorf("%w: %s/%s names path keys of %s, which is not an artifact", domain.ErrValidation, root, PackageFile, at)
		}
		artifacts[i].PathKeys = keys
	}
	skills[main].Files = append(skills[main].Files, artifacts...)
	for i := range skills {
		skills[i].Version = filesVersion(skills[i].Files)
	}
	return skills, nil
}

// parseProcedure reads front matter and a procedure whose first "# " heading is the display name.
func parseProcedure(data []byte) (domain.SkillDefinition, frontMatter, error) {
	var head frontMatter
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	matter, body, ok := strings.Cut(strings.TrimPrefix(text, "---\n"), "\n---\n")
	if !ok {
		return domain.SkillDefinition{}, head, fmt.Errorf("%w: front matter is not closed", domain.ErrValidation)
	}
	if err := yaml.Unmarshal([]byte(matter), &head); err != nil {
		return domain.SkillDefinition{}, head, fmt.Errorf("%w: front matter: %w", domain.ErrValidation, err)
	}
	skill := domain.SkillDefinition{SkillID: strings.TrimSpace(head.Name), Summary: strings.TrimSpace(head.Description), Procedure: strings.TrimSpace(body), Tools: head.Tools}
	for line := range strings.SplitSeq(skill.Procedure, "\n") {
		if title, found := strings.CutPrefix(line, "# "); found {
			skill.DisplayName = strings.TrimSpace(title)
			break
		}
	}
	if skill.SkillID == "" || skill.Summary == "" || skill.Procedure == "" {
		return skill, head, fmt.Errorf("%w: a procedure needs a name, a description, and a body", domain.ErrValidation)
	}
	return skill, head, nil
}

// filesVersion is the first 12 hex digits of the SHA-256 over the version's file records.
func filesVersion(files []domain.SkillFile) string {
	encoded, _ := json.Marshal(files)
	return common.Sha256Hex(string(encoded))[:12]
}

func sourceDigest(byPath map[string][]byte) string {
	var lines strings.Builder
	for _, name := range slices.Sorted(maps.Keys(byPath)) {
		lines.WriteString(name + "\x00" + common.Sha256Hex(string(byPath[name])) + "\n")
	}
	return "sha256:" + common.Sha256Hex(lines.String())
}

func validFilePath(name string) bool {
	return len(name) <= maxFilePath && fs.ValidPath(name) && name != "." && !strings.ContainsAny(name, "\\\x00")
}

// mediaTypes is fixed in code so a version never depends on the host's MIME table.
var mediaTypes = map[string]string{
	".md": "text/markdown", ".txt": "text/plain", ".py": "text/x-python", ".sh": "text/x-shellscript", ".js": "text/javascript",
	".json": "application/json", ".yaml": "application/yaml", ".yml": "application/yaml", ".csv": "text/csv", ".html": "text/html",
}

func mediaType(name string) string {
	if media, known := mediaTypes[path.Ext(name)]; known {
		return media
	}
	return "application/octet-stream"
}
