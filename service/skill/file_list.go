package skill

import (
	"context"

	"github.com/nauticana/scout/contract"
	"github.com/nauticana/scout/domain"
)

// FileList is a skill source already in memory, such as one uploaded procedure file.
type FileList []domain.SkillSourceFile

var _ contract.SkillSource = FileList(nil)

func (list FileList) Files(context.Context) ([]domain.SkillSourceFile, error) { return list, nil }
