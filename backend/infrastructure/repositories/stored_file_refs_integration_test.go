//go:build integration

package repositories_test

import (
	"context"
	"database/sql"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	appstoredfiles "github.com/adirkuhn/commerceos/application/storedfiles"
	invDomain "github.com/adirkuhn/commerceos/domain/inventory"
	"github.com/adirkuhn/commerceos/domain/storedfiles"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

const publicBase = "https://media.example.com/"

// keyMover copies nothing: a file's private reference is its key.
type keyMover struct{ deleted []string }

func (m *keyMover) PrivateRef(tenantID, url string) (string, error) {
	key, ok := strings.CutPrefix(url, publicBase)
	if !ok || !strings.HasPrefix(key, tenantID+"/") {
		return "", storedfiles.ErrNotMovable
	}
	return storedfiles.PrivatePrefix + key, nil
}
func (m *keyMover) CopyToPrivate(_ context.Context, tenantID, url string) (string, error) {
	return m.PrivateRef(tenantID, url)
}
func (m *keyMover) ArchivePublic(_ context.Context, ref string) error {
	m.deleted = append(m.deleted, ref)
	return nil
}
func (m *keyMover) PublicURL(ref string) string {
	return publicBase + strings.TrimPrefix(ref, storedfiles.PrivatePrefix)
}

func seedDiscard(t *testing.T, db *gorm.DB, ctx context.Context, skuID, warehouseID string, photo *string) string {
	t.Helper()
	var id string
	err := tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		now := time.Now()
		movement := invDomain.StockMovement{TenantID: tenant.IDFromContext(ctx), SKUID: skuID, WarehouseID: warehouseID,
			Type: invDomain.MovementTypeLost, QuantityDelta: -1, OccurredAt: now, CreatedAt: now}
		if err := repositories.NewStockMovementRepo(db).Create(ctx, &movement); err != nil {
			return err
		}
		d := invDomain.DiscardRecord{TenantID: tenant.IDFromContext(ctx), SKUID: skuID, WarehouseID: warehouseID,
			MovementID: movement.ID, Type: invDomain.MovementTypeLost, Quantity: 1, PhotoURL: photo, DiscardedAt: now, CreatedAt: now}
		if err := repositories.NewDiscardRecordRepo(db).Create(ctx, &d); err != nil {
			return err
		}
		id = d.ID
		return nil
	})
	require.NoError(t, err)
	return id
}

func TestStoredFileRefs_Integration_everyLocationLists(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	repo := repositories.NewStoredFileRefRepo(db)
	err := tenant.WithTenant(tenant.WithSuperAdmin(context.Background()), db, func(ctx context.Context) error {
		for _, loc := range storedfiles.Locations {
			_, err := repo.ListPublic(ctx, loc, "", 10)
			require.NoError(t, err, loc)
			_, err = repo.ListPrivate(ctx, loc, "", 10)
			require.NoError(t, err, loc)
		}
		n, err := repo.CountReferences(ctx, publicBase+"x")
		require.NoError(t, err)
		assert.Zero(t, n)
		return nil
	})
	require.NoError(t, err)
}

func TestStoredFileRefs_Integration_moveUpdatesTheRowsAndRecordsTheirEvents(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	tenantID, ctx := newTestTenant()
	photo := publicBase + tenantID + "/photo.jpg"
	foreign := "https://elsewhere.example.com/" + tenantID + "/x.jpg"
	skuID, warehouseID := seedProductSKUWarehouse(t, db, ctx)
	withPhoto := seedDiscard(t, db, ctx, skuID, warehouseID, &photo)
	noPhoto := seedDiscard(t, db, ctx, skuID, warehouseID, nil)
	foreignPhoto := seedDiscard(t, db, ctx, skuID, warehouseID, &foreign)
	sha := strings.Repeat("ab", 32)
	thumb := publicBase + tenantID + "/thumbnail.jpg"
	require.NoError(t, db.Exec(`INSERT INTO incoming_file_thumbnails (tenant_id, sha256, url) VALUES (?, ?, ?)`, tenantID, sha, thumb).Error)

	mover := &keyMover{}
	uc := appstoredfiles.NewMoveUseCase(db, repositories.NewStoredFileRefRepo(db), mover, repositories.NewOutboxRepository(db))

	dry, err := uc.Execute(context.Background(), appstoredfiles.Options{BatchSize: 1})
	require.NoError(t, err)
	assert.Equal(t, appstoredfiles.Counts{Found: 2, Movable: 1, NotMovable: 1}, dry.Counts[storedfiles.DiscardPhoto])
	assert.Equal(t, appstoredfiles.Counts{Found: 1, Movable: 1}, dry.Counts[storedfiles.IncomingThumbnail])

	report, err := uc.Execute(context.Background(), appstoredfiles.Options{Apply: true, ArchivePublic: true, BatchSize: 1})
	require.NoError(t, err)
	assert.Equal(t, 1, report.Counts[storedfiles.DiscardPhoto].Moved)
	assert.Equal(t, 1, report.Counts[storedfiles.DiscardPhoto].NotMovable)
	assert.Equal(t, 1, report.Counts[storedfiles.IncomingThumbnail].Moved)

	value := func(query string, args ...any) *string {
		var out sql.NullString
		require.NoError(t, db.Raw(query, args...).Row().Scan(&out))
		if !out.Valid {
			return nil
		}
		return &out.String
	}
	assert.Equal(t, "private:"+tenantID+"/photo.jpg", *value(`SELECT photo_url FROM discard_records WHERE id = ?`, withPhoto))
	assert.Nil(t, value(`SELECT photo_url FROM discard_records WHERE id = ?`, noPhoto))
	assert.Equal(t, foreign, *value(`SELECT photo_url FROM discard_records WHERE id = ?`, foreignPhoto))
	assert.Equal(t, "private:"+tenantID+"/thumbnail.jpg", *value(`SELECT url FROM incoming_file_thumbnails WHERE sha256 = ?`, sha))
	assert.ElementsMatch(t, []string{"private:" + tenantID + "/photo.jpg", "private:" + tenantID + "/thumbnail.jpg"}, mover.deleted)

	var subjects []string
	require.NoError(t, db.Raw(`SELECT subject FROM outbox_messages WHERE payload->>'tenant_id' = ?`, tenantID).Scan(&subjects).Error)
	assert.Contains(t, subjects, "inventory.discard_record.photo_made_private")

	again, err := uc.Execute(context.Background(), appstoredfiles.Options{Apply: true, BatchSize: 1})
	require.NoError(t, err)
	assert.Zero(t, again.Counts[storedfiles.DiscardPhoto].Moved, "already private")
	assert.Equal(t, 1, again.Counts[storedfiles.DiscardPhoto].Found, "only the other host's photo is still public")
}

func TestStoredFileRefs_Integration_replaceOnlyWhileTheRowStillPointsThere(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	tenantID, ctx := newTestTenant()
	photo := publicBase + tenantID + "/p.jpg"
	skuID, warehouseID := seedProductSKUWarehouse(t, db, ctx)
	id := seedDiscard(t, db, ctx, skuID, warehouseID, &photo)
	repo := repositories.NewStoredFileRefRepo(db)

	err := tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		ok, err := repo.Replace(ctx, storedfiles.Ref{Location: storedfiles.DiscardPhoto, TenantID: tenantID, Key: id, Value: publicBase + tenantID + "/other.jpg"}, "private:x")
		require.NoError(t, err)
		assert.False(t, ok)
		n, err := repo.CountReferences(ctx, photo)
		require.NoError(t, err)
		assert.Equal(t, int64(1), n)
		return nil
	})
	require.NoError(t, err)
}
