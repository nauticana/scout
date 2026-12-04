// Package changelog hands the rows Scout writes by named SQL to keel's change log.
package changelog

import (
	"context"
	"fmt"

	"github.com/nauticana/keel/common"
	keelmodel "github.com/nauticana/keel/model"
	keelport "github.com/nauticana/keel/port"

	"github.com/nauticana/scout/domain"
	"github.com/nauticana/scout/internal/txn"
)

// Recorder records row changes of the tables whose keel table_setting.log_changes is set, before
// the write commits, so a failed record undoes the write. The repository's TableLogger is any
// logging mechanism, so the log can hold the record of a write whose commit then failed.
type Recorder struct {
	DB keelport.DatabaseRepository
}

// Logs reports whether the table's changes are recorded.
func (recorder Recorder) Logs(table string) bool {
	if recorder.DB == nil {
		return false
	}
	definition := recorder.DB.GetTableDefinition(table)
	return definition != nil && definition.LogChanges
}

// Record hands one change to the change log when its table logs changes; the caller's write is
// still uncommitted. CreatedBy and RequestID default to the caller session and request of ctx.
// A logged table without a change log refuses the change as domain.ErrNotReady.
func (recorder Recorder) Record(ctx context.Context, change keelmodel.TableChangeLog) error {
	if !recorder.Logs(change.TableName) {
		return nil
	}
	logger := recorder.DB.ChangeLog()
	if logger == nil {
		return fmt.Errorf("%w: %s logs changes but no change log is configured", domain.ErrNotReady, change.TableName)
	}
	if change.CreatedBy == 0 {
		session, _ := common.CallerSessionFromContext(ctx)
		change.CreatedBy = int(session.UserID)
	}
	if change.RequestID == "" {
		change.RequestID = common.RequestIDFromContext(ctx)
	}
	if err := logger.LogChange(ctx, &change); err != nil {
		return fmt.Errorf("record %s change %s: %w", change.TableName, change.RecordKey, err)
	}
	return nil
}

// Write runs one named write that returns the rows it changed and records the change of each
// returned row. A logged table's write and its records share a transaction named name; any other
// table's write runs on qs as it is.
func (recorder Recorder) Write(ctx context.Context, qs keelport.QueryService, queries map[string]string, name, table, query string,
	args []any, change func(row []any) keelmodel.TableChangeLog) (*keelmodel.QueryResult, error) {
	if !recorder.Logs(table) {
		return qs.Query(ctx, query, args...)
	}
	return txn.Value(ctx, txn.New(recorder.DB, queries, name), func(tx keelport.TxQueryService) (*keelmodel.QueryResult, error) {
		result, err := tx.Query(ctx, query, args...)
		if err != nil {
			return nil, err
		}
		for _, row := range result.Rows {
			if err := recorder.Record(ctx, change(row)); err != nil {
				return nil, err
			}
		}
		return result, nil
	})
}
