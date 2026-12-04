package controlplane

import (
	"context"
	"fmt"
	"strconv"

	"github.com/nauticana/keel/common"
	keelmodel "github.com/nauticana/keel/model"
	keelport "github.com/nauticana/keel/port"

	"github.com/nauticana/scout/domain"
	"github.com/nauticana/scout/internal/changelog"
)

const modelAccessTable = "tenant_model_access"

// modelAccessChange is the change-log entry of one tenant_model_access row.
type modelAccessChange struct {
	tenantID  int64
	reference domain.ModelReference
}

func (change modelAccessChange) entry(action string) keelmodel.TableChangeLog {
	return keelmodel.TableChangeLog{TableName: modelAccessTable, Action: action, PartnerID: change.tenantID,
		RecordKey: strconv.FormatInt(change.tenantID, 10) + "/" + change.reference.ProviderID + "/" + change.reference.ModelID}
}

func (change modelAccessChange) row(priorityClass string) map[string]any {
	return map[string]any{"partner_id": change.tenantID, "provider_id": change.reference.ProviderID, "model_id": change.reference.ModelID,
		"priority_class_code": priorityClass}
}

// granted is an insert when the model had no class before, else an update of its class.
func (change modelAccessChange) granted(previousClass, priorityClass string) keelmodel.TableChangeLog {
	entry := change.entry(keelmodel.ChangeInsert)
	if previousClass != "" {
		entry.Action, entry.OldData = keelmodel.ChangeUpdate, change.row(previousClass)
	}
	entry.NewData = change.row(priorityClass)
	return entry
}

func (change modelAccessChange) revoked(previousClass string) keelmodel.TableChangeLog {
	entry := change.entry(keelmodel.ChangeDelete)
	entry.OldData = change.row(previousClass)
	return entry
}

// grantTx runs an insert-if-absent grant inside the caller's transaction and records the row it added.
func (change modelAccessChange) grantTx(ctx context.Context, db keelport.DatabaseRepository, tx keelport.TxQueryService, query string) error {
	result, err := tx.Query(ctx, query, change.tenantID, change.reference.ProviderID, change.reference.ModelID)
	if err != nil {
		return fmt.Errorf("grant model %s/%s: %w", change.reference.ProviderID, change.reference.ModelID, err)
	}
	if result == nil || len(result.Rows) == 0 {
		return nil
	}
	return changelog.Recorder{DB: db}.Record(ctx, change.granted("", common.AsString(result.Rows[0][0])))
}
