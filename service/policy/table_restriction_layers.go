package policy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	keelcache "github.com/nauticana/keel/cache"
	"github.com/nauticana/keel/common"
	keelmodel "github.com/nauticana/keel/model"
	"github.com/nauticana/keel/port"

	"github.com/nauticana/scout/contract"
	"github.com/nauticana/scout/domain"
	"github.com/nauticana/scout/internal/changelog"
	"github.com/nauticana/scout/internal/txn"
	"github.com/nauticana/scout/service/observability"
)

const (
	qPlatformLayerInsert   = "scout_platform_restriction_layer_insert"
	qPlatformCurrentRead   = "scout_platform_restriction_current_read"
	qPlatformCurrentLock   = "scout_platform_restriction_current_lock"
	qPlatformCurrentInsert = "scout_platform_restriction_current_insert"
	qPlatformCurrentSwap   = "scout_platform_restriction_current_swap"
	qTenantLayerInsert     = "scout_tenant_restriction_layer_insert"
	qTenantCurrentRead     = "scout_tenant_restriction_current_read"
	qTenantCurrentLock     = "scout_tenant_restriction_current_lock"
	qTenantCurrentInsert   = "scout_tenant_restriction_current_insert"
	qTenantCurrentSwap     = "scout_tenant_restriction_current_swap"

	platformLayerKey = "platform"

	// DefaultRestrictionTTL is how long a read layer is reused before the store is asked again.
	DefaultRestrictionTTL = 5 * time.Second
	// DefaultRestrictionEntries bounds the cached tenant layers.
	DefaultRestrictionEntries = 4096
)

var restrictionQueries = map[string]string{
	qPlatformLayerInsert: `
INSERT INTO platform_restriction_layer (layer_digest, denials, guardrail_rules)
VALUES (?, ?, ?)
ON CONFLICT (layer_digest) DO NOTHING`,
	qPlatformCurrentRead: `
SELECT l.layer_digest, l.denials, l.guardrail_rules
  FROM platform_current_restriction c
  JOIN platform_restriction_layer l ON l.layer_digest = c.layer_digest`,
	qPlatformCurrentLock: `
SELECT layer_digest
  FROM platform_current_restriction
   FOR UPDATE`,
	qPlatformCurrentInsert: `
INSERT INTO platform_current_restriction (layer_digest)
VALUES (?)
ON CONFLICT (singleton) DO NOTHING
RETURNING layer_digest`,
	qPlatformCurrentSwap: `
UPDATE platform_current_restriction
   SET layer_digest = ?, updated_at = CURRENT_TIMESTAMP
 WHERE layer_digest = ?
RETURNING layer_digest`,
	qTenantLayerInsert: `
INSERT INTO tenant_restriction_layer (partner_id, layer_digest, denials, guardrail_rules)
VALUES (?, ?, ?, ?)
ON CONFLICT (partner_id, layer_digest) DO NOTHING`,
	qTenantCurrentRead: `
SELECT l.layer_digest, l.denials, l.guardrail_rules
  FROM tenant_current_restriction c
  JOIN tenant_restriction_layer l ON l.partner_id = c.partner_id AND l.layer_digest = c.layer_digest
 WHERE c.partner_id = ?`,
	qTenantCurrentLock: `
SELECT layer_digest
  FROM tenant_current_restriction
 WHERE partner_id = ?
   FOR UPDATE`,
	qTenantCurrentInsert: `
INSERT INTO tenant_current_restriction (partner_id, layer_digest)
VALUES (?, ?)
ON CONFLICT (partner_id) DO NOTHING
RETURNING layer_digest`,
	qTenantCurrentSwap: `
UPDATE tenant_current_restriction
   SET layer_digest = ?, updated_at = CURRENT_TIMESTAMP
 WHERE partner_id = ? AND layer_digest = ?
RETURNING layer_digest`,
}

// TxAuditSink records a decision inside the caller's transaction.
type TxAuditSink interface {
	RecordTx(ctx context.Context, tx port.TxQueryService, decision domain.DecisionRecord) error
}

var _ TxAuditSink = (*observability.TableAuditSink)(nil)

// TableRestrictionLayers stores the platform and tenant restriction layers and
// reads the ones in force. Reads are cached for TTL in this process, so a
// replaced layer reaches running agents within TTL without a redeploy or
// republish. A layer never written is empty.
type TableRestrictionLayers struct {
	DB port.DatabaseRepository
	// Rules validates guardrail rules at write time; required to write any.
	Rules contract.GuardrailRuleCompiler
	// Audit records every change in the transaction that makes it; required to write.
	Audit TxAuditSink
	// TTL defaults to DefaultRestrictionTTL; Entries to DefaultRestrictionEntries.
	TTL     time.Duration
	Entries int

	once  sync.Once
	qs    port.QueryService
	cache *keelcache.LRU[int64, domain.RestrictionLayer]
}

var (
	_ contract.RestrictionLayerReader = (*TableRestrictionLayers)(nil)
	_ contract.RestrictionLayerWriter = (*TableRestrictionLayers)(nil)
)

func (store *TableRestrictionLayers) init(ctx context.Context) error {
	if store.DB == nil {
		return fmt.Errorf("restriction layers: database is required")
	}
	if store.TTL < 0 || store.Entries < 0 {
		return fmt.Errorf("%w: restriction layer TTL and entries cannot be negative", domain.ErrValidation)
	}
	store.once.Do(func() {
		store.qs = store.DB.GetQueryService(ctx, restrictionQueries)
		entries := store.Entries
		if entries <= 0 {
			entries = DefaultRestrictionEntries
		}
		store.cache = keelcache.NewLRU[int64, domain.RestrictionLayer](entries, nil)
	})
	if store.qs == nil {
		return fmt.Errorf("restriction layers: query service is required")
	}
	return nil
}

func (store *TableRestrictionLayers) ttl() time.Duration {
	if store.TTL > 0 {
		return store.TTL
	}
	return DefaultRestrictionTTL
}

// Layers returns the platform layer and the tenant's; the platform is cached under key 0.
func (store *TableRestrictionLayers) Layers(ctx context.Context, tenantID int64) (domain.RestrictionLayers, error) {
	if tenantID <= 0 {
		return domain.RestrictionLayers{}, fmt.Errorf("%w: tenant is required", domain.ErrValidation)
	}
	if err := store.init(ctx); err != nil {
		return domain.RestrictionLayers{}, err
	}
	platform, err := store.read(ctx, 0, qPlatformCurrentRead)
	if err != nil {
		return domain.RestrictionLayers{}, fmt.Errorf("read platform restriction layer: %w", err)
	}
	tenant, err := store.read(ctx, tenantID, qTenantCurrentRead, tenantID)
	if err != nil {
		return domain.RestrictionLayers{}, fmt.Errorf("read restriction layer of tenant %d: %w", tenantID, err)
	}
	return domain.RestrictionLayers{Platform: platform, Tenant: tenant}, nil
}

func (store *TableRestrictionLayers) read(ctx context.Context, key int64, query string, args ...any) (domain.RestrictionLayer, error) {
	if cached, ok := store.cache.Get(key); ok {
		return cached, nil
	}
	result, err := store.qs.Query(ctx, query, args...)
	if err != nil {
		return domain.RestrictionLayer{}, err
	}
	var layer domain.RestrictionLayer
	if len(result.Rows) > 0 {
		row := result.Rows[0]
		if layer, err = decodeLayer(common.AsString(row[0]), common.AsString(row[1]), common.AsString(row[2])); err != nil {
			return domain.RestrictionLayer{}, err
		}
	}
	store.cache.Set(key, layer, store.ttl())
	return layer, nil
}

// ReplacePlatform swaps the platform layer; only a service principal writes it.
func (store *TableRestrictionLayers) ReplacePlatform(ctx context.Context, actor domain.Principal, layer domain.RestrictionLayer, expectedDigest string) (string, error) {
	return store.replace(ctx, actor, 0, layer, expectedDigest)
}

// ReplaceTenant swaps one tenant's layer for a service principal or a person of that tenant.
func (store *TableRestrictionLayers) ReplaceTenant(ctx context.Context, actor domain.Principal, tenantID int64, layer domain.RestrictionLayer, expectedDigest string) (string, error) {
	if tenantID <= 0 {
		return "", fmt.Errorf("%w: tenant is required", domain.ErrValidation)
	}
	return store.replace(ctx, actor, tenantID, layer, expectedDigest)
}

// restrictionWriter admits a service principal to either layer and a person, by user account
// id, only to the layer of their own tenant; tenant 0 is the platform.
func restrictionWriter(actor domain.Principal, tenantID int64) (domain.Principal, error) {
	actor.ID = strings.TrimSpace(actor.ID)
	switch {
	case actor.Kind == domain.PrincipalService && actor.ID != "":
		return actor, nil
	case tenantID == 0:
		return actor, fmt.Errorf("%w: only a service principal may replace the platform restriction layer", domain.ErrForbidden)
	case actor.Kind == domain.PrincipalHuman && userAccountID(actor.ID) && actor.TenantID == tenantID:
		return actor, nil
	}
	return actor, fmt.Errorf("%w: only a service principal or a person of tenant %d may replace its restriction layer", domain.ErrForbidden, tenantID)
}

// userAccountID reports whether id is a person's decimal user account id.
func userAccountID(id string) bool {
	value, err := strconv.ParseInt(id, 10, 64)
	return err == nil && value > 0
}

func (store *TableRestrictionLayers) replace(ctx context.Context, actor domain.Principal, tenantID int64, layer domain.RestrictionLayer, expectedDigest string) (string, error) {
	actor, err := restrictionWriter(actor, tenantID)
	if err != nil {
		return "", err
	}
	if store.Audit == nil {
		return "", fmt.Errorf("%w: restriction layer changes need an audit sink", domain.ErrNotReady)
	}
	if err = store.init(ctx); err != nil {
		return "", err
	}
	encoded, err := encodeLayer(ctx, store.Rules, layer)
	if err != nil {
		return "", err
	}
	payload, err := json.Marshal(map[string]any{"previous_digest": expectedDigest, "layer_digest": encoded.layer.Digest,
		"denials": len(encoded.layer.Denials), "guardrails": len(encoded.layer.Guardrails)})
	if err != nil {
		return "", fmt.Errorf("encode restriction audit: %w", err)
	}
	resource := domain.RestrictionPlatform
	if tenantID > 0 {
		resource = domain.RestrictionTenant
	}
	audit := domain.DecisionRecord{
		TenantID: tenantID, Principal: domain.PrincipalRef{Kind: actor.Kind, ID: actor.ID},
		Category: domain.DecisionCategoryRestriction, Action: "replace", Resource: string(resource),
		PolicyVersion: encoded.layer.Digest, Outcome: domain.DecisionAllow, Payload: payload,
	}
	current, changed, err := store.swap(ctx, tenantID, encoded, expectedDigest, audit)
	if changed {
		store.cache.Delete(tenantID)
	}
	return current, err
}

// pointerChange is the change-log entry of the current-restriction row moving from previous to digest.
func (store *TableRestrictionLayers) pointerChange(tenantID int64, previous, digest string) keelmodel.TableChangeLog {
	change := keelmodel.TableChangeLog{TableName: "platform_current_restriction", RecordKey: "true", Action: keelmodel.ChangeInsert,
		NewData: map[string]any{"layer_digest": digest}}
	if tenantID > 0 {
		change.TableName, change.RecordKey, change.PartnerID = "tenant_current_restriction", strconv.FormatInt(tenantID, 10), tenantID
	}
	if previous != "" {
		change.Action, change.OldData = keelmodel.ChangeUpdate, map[string]any{"layer_digest": previous}
	}
	return change
}

var errLayerRaced = errors.New("restriction layer raced")

// swap stores the version, moves the pointer when it still holds expectedDigest,
// and records audit in the same transaction.
func (store *TableRestrictionLayers) swap(ctx context.Context, tenantID int64, encoded encodedLayer, expectedDigest string, audit domain.DecisionRecord) (string, bool, error) {
	digest := encoded.layer.Digest
	insertLayer, lock, insertCurrent, swap, read := qPlatformLayerInsert, qPlatformCurrentLock, qPlatformCurrentInsert, qPlatformCurrentSwap, qPlatformCurrentRead
	layerArgs, keyArgs := []any{digest, string(encoded.denials), string(encoded.guardrails)}, []any{}
	if tenantID > 0 {
		insertLayer, lock, insertCurrent, swap, read = qTenantLayerInsert, qTenantCurrentLock, qTenantCurrentInsert, qTenantCurrentSwap, qTenantCurrentRead
		layerArgs, keyArgs = append([]any{tenantID}, layerArgs...), []any{tenantID}
	}
	current, moved := "", false
	err := txn.New(store.DB, restrictionQueries, "restriction layer swap").Run(ctx, func(tx port.TxQueryService) error {
		locked, err := tx.Query(ctx, lock, keyArgs...)
		if err != nil {
			return fmt.Errorf("lock restriction layer: %w", err)
		}
		if len(locked.Rows) > 0 {
			current = common.AsString(locked.Rows[0][0])
		}
		if current == digest {
			return nil
		}
		if current != expectedDigest {
			return fmt.Errorf("%w: restriction layer is at %q, not %q", domain.ErrConflict, current, expectedDigest)
		}
		if _, err := tx.Query(ctx, insertLayer, layerArgs...); err != nil {
			return fmt.Errorf("insert restriction layer: %w", err)
		}
		var result *keelmodel.QueryResult
		if current == "" {
			result, err = tx.Query(ctx, insertCurrent, append(keyArgs, digest)...)
		} else {
			result, err = tx.Query(ctx, swap, append([]any{digest}, append(keyArgs, current)...)...)
		}
		if err != nil {
			return fmt.Errorf("move restriction layer: %w", err)
		}
		if len(result.Rows) == 0 {
			// Only a first write races past the row lock; the swap rolls back and reports what won.
			return errLayerRaced
		}
		if err := store.Audit.RecordTx(ctx, tx, audit); err != nil {
			return fmt.Errorf("audit restriction layer change: %w", err)
		}
		if err := (changelog.Recorder{DB: store.DB}).Record(ctx, store.pointerChange(tenantID, current, digest)); err != nil {
			return err
		}
		current, moved = digest, true
		return nil
	})
	if err == nil {
		return current, moved, nil
	}
	// An identity match: a raced swap whose rollback failed too is an error.
	if err != errLayerRaced {
		if !errors.Is(err, domain.ErrConflict) {
			current = ""
		}
		return current, false, err
	}
	now, err := store.qs.Query(ctx, read, keyArgs...)
	if err != nil {
		return "", false, fmt.Errorf("read concurrently written restriction layer: %w", err)
	}
	if len(now.Rows) > 0 {
		current = common.AsString(now.Rows[0][0])
	}
	if current == digest {
		return current, false, nil
	}
	return current, false, fmt.Errorf("%w: restriction layer was written concurrently", domain.ErrConflict)
}
