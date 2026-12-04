package changelog

import (
	"context"
	"errors"
	"testing"

	"github.com/nauticana/keel/common"
	"github.com/nauticana/keel/keeltest"
	keelmodel "github.com/nauticana/keel/model"

	"github.com/nauticana/scout/domain"
	"github.com/nauticana/scout/fake"
)

func loggedDatabase(log *fake.ChangeLog) *keeltest.Database {
	db := keeltest.NewDatabase()
	db.Tables = map[string]*keelmodel.TableDefinition{"logged": {TableName: "logged", LogChanges: true}, "plain": {TableName: "plain"}}
	if log != nil {
		db.Changes = log
	}
	return db
}

func change(table string) func([]any) keelmodel.TableChangeLog {
	return func(row []any) keelmodel.TableChangeLog {
		return keelmodel.TableChangeLog{TableName: table, RecordKey: common.AsString(row[0]), Action: keelmodel.ChangeInsert}
	}
}

func TestWriteRecordsALoggedTablesRowsBeforeItCommits(t *testing.T) {
	log := &fake.ChangeLog{}
	db := loggedDatabase(log)
	db.Tx.Rows("write", []any{"k1"}, []any{"k2"})
	ctx := common.WithRequestID(common.WithCallerSession(context.Background(), common.CallerSession{UserID: 9}), "req-1")
	result, err := Recorder{DB: db}.Write(ctx, db.Queries, nil, "test write", "logged", "write", []any{1}, change("logged"))
	if err != nil || len(result.Rows) != 2 || !db.Tx.Committed || len(db.Queries.Calls["write"]) != 0 {
		t.Fatalf("write = %+v, %v; committed = %v", result, err, db.Tx.Committed)
	}
	if len(log.Changes) != 2 || log.Changes[1].RecordKey != "k2" || log.Changes[0].CreatedBy != 9 || log.Changes[0].RequestID != "req-1" {
		t.Fatalf("changes = %+v", log.Changes)
	}
}

func TestWriteLeavesAnUnloggedTableOutOfTheChangeLog(t *testing.T) {
	log := &fake.ChangeLog{}
	db := loggedDatabase(log)
	db.Queries.Rows("write", []any{"k1"})
	for _, table := range []string{"plain", "unknown"} {
		if _, err := (Recorder{DB: db}).Write(context.Background(), db.Queries, nil, "test write", table, "write", nil, change(table)); err != nil {
			t.Fatalf("%s: %v", table, err)
		}
	}
	if len(log.Changes) != 0 || len(db.Tx.Calls["write"]) != 0 || len(db.Queries.Calls["write"]) != 2 {
		t.Fatalf("changes = %+v, tx calls = %v", log.Changes, db.Tx.Calls)
	}
}

func TestAFailedRecordUndoesTheWrite(t *testing.T) {
	failure := errors.New("log down")
	db := loggedDatabase(&fake.ChangeLog{Err: failure})
	db.Tx.Rows("write", []any{"k1"})
	if _, err := (Recorder{DB: db}).Write(context.Background(), db.Queries, nil, "test write", "logged", "write", nil, change("logged")); !errors.Is(err, failure) || db.Tx.Committed || !db.Tx.RolledBack {
		t.Fatalf("error = %v, committed = %v, rolled back = %v", err, db.Tx.Committed, db.Tx.RolledBack)
	}
	unconfigured := loggedDatabase(nil)
	unconfigured.Tx.Rows("write", []any{"k1"})
	if _, err := (Recorder{DB: unconfigured}).Write(context.Background(), unconfigured.Queries, nil, "test write", "logged", "write", nil, change("logged")); !errors.Is(err, domain.ErrNotReady) || unconfigured.Tx.Committed {
		t.Fatalf("no change log: error = %v, committed = %v", err, unconfigured.Tx.Committed)
	}
	if (Recorder{}).Logs("logged") {
		t.Fatal("a recorder without a database logs nothing")
	}
}
