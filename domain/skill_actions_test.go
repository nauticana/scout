package domain

import (
	"slices"
	"strings"
	"testing"
)

// AGENT_SKILL seeds exactly the Go actions; IMPORT_ARTIFACT is held only by SUPER, so a tenant
// grants running worker code deliberately.
func TestSkillActionsAgreeWithTheirSeedAndGrants(t *testing.T) {
	actions := map[string][]string{}
	var seeded []string
	for _, line := range readSchemaFile(t, "seed/skill/skill.yml") {
		row, ok := strings.CutPrefix(strings.TrimSpace(line), "- [")
		if !ok {
			continue
		}
		fields := strings.Split(strings.TrimSuffix(row, "]"), ",")
		for i := range fields {
			fields[i] = strings.TrimSpace(fields[i])
		}
		switch {
		case len(fields) == 3 && fields[0] == SkillAuthorizationObject:
			seeded = append(seeded, fields[1])
		case len(fields) == 4 && fields[1] == SkillAuthorizationObject:
			actions[fields[0]] = append(actions[fields[0]], fields[2])
		}
	}
	want := codes(SkillActionView, SkillActionImport, SkillActionImportArtifact, SkillActionApproveImport)
	if !slices.Equal(sortedCopy(seeded), sortedCopy(want)) {
		t.Fatalf("seeded actions %v, Go actions %v", seeded, want)
	}
	if got := sortedCopy(actions["SUPER"]); !slices.Equal(got, sortedCopy(want)) {
		t.Fatalf("SUPER holds %v, want every action", got)
	}
	if got := sortedCopy(actions["AGENT_ADMIN"]); !slices.Equal(got, sortedCopy(codes(SkillActionView, SkillActionImport, SkillActionApproveImport))) {
		t.Fatalf("AGENT_ADMIN holds %v, want VIEW, IMPORT, and APPROVE_IMPORT", got)
	}
}
