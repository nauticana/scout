package controlplane

import (
	"context"
	"errors"
	"testing"

	keelmodel "github.com/nauticana/keel/model"

	"github.com/nauticana/scout/domain"
	"github.com/nauticana/scout/fake"
)

func TestModelAccessRecordsGrantsRegrantsAndRevokes(t *testing.T) {
	query := &studioQueryFake{rows: map[string][][]any{qModelAccessGrant: {{nil}}}, args: map[string][]any{}}
	log := &fake.ChangeLog{}
	access := &ModelAccess{DB: studioDBFake{qs: query, changes: log}}
	ctx := context.Background()
	reference := domain.ModelReference{ProviderID: "openai", ModelID: "gpt"}
	if err := access.Grant(ctx, 7, reference, ""); err != nil {
		t.Fatal(err)
	}
	query.rows[qModelAccessGrant] = [][]any{{string(domain.PriorityStandard)}}
	if err := access.Grant(ctx, 7, reference, domain.PriorityBatch); err != nil {
		t.Fatal(err)
	}
	query.rows[qModelAccessRevoke] = [][]any{{string(domain.PriorityBatch)}}
	if err := access.Revoke(ctx, 7, reference); err != nil {
		t.Fatal(err)
	}
	// Revoking a model that was never granted changes no row.
	query.rows[qModelAccessRevoke] = nil
	if err := access.Revoke(ctx, 7, reference); err != nil {
		t.Fatal(err)
	}
	if len(log.Changes) != 3 {
		t.Fatalf("changes = %+v", log.Changes)
	}
	for index, want := range []struct {
		action   string
		old, new any
	}{{keelmodel.ChangeInsert, nil, "S"}, {keelmodel.ChangeUpdate, "S", "B"}, {keelmodel.ChangeDelete, "B", nil}} {
		got := log.Changes[index]
		if got.TableName != "tenant_model_access" || got.RecordKey != "7/openai/gpt" || got.PartnerID != 7 || got.Action != want.action ||
			got.OldData["priority_class_code"] != want.old || got.NewData["priority_class_code"] != want.new {
			t.Fatalf("change %d = %+v", index, got)
		}
	}
	log.Err = errors.New("log down")
	if err := access.Grant(ctx, 7, reference, ""); !errors.Is(err, log.Err) {
		t.Fatalf("error = %v, want the record failure", err)
	}
}
