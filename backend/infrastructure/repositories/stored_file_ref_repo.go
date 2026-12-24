package repositories

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/domain/storedfiles"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

// fileColumn is where one location keeps its file: the table, the
// column, and the SQL of the row's key, owner and own id. Every value
// here is a constant of this file, never input.
type fileColumn struct {
	table, value, key, owner, row string
}

var fileColumns = map[storedfiles.Location]fileColumn{
	storedfiles.IncomingAttachment:      {"incoming_document_attachments", "url", "id::text", "document_id::text", "id::text"},
	storedfiles.IncomingThumbnail:       {"incoming_file_thumbnails", "url", "tenant_id::text || ':' || sha256", "''", "''"},
	storedfiles.ExternalInvoiceOriginal: {"invoices", "file_url", "id::text", "id::text", "''"},
	storedfiles.PurchaseOrderDocument:   {"purchase_order_documents", "file_url", "id::text", "id::text", "''"},
	storedfiles.ReceivingInvoice:        {"receiving_records", "invoice_file_url", "id::text", "id::text", "''"},
	storedfiles.PayoutFile:              {"delivery_payout_files", "url", "id::text", "payout_id::text", "id::text"},
	storedfiles.DiscardPhoto:            {"discard_records", "photo_url", "id::text", "id::text", "''"},
}

// StoredFileRefRepo reads and changes the columns business documents'
// files are kept in (cmd/move-private-files).
type StoredFileRefRepo struct{ db *gorm.DB }

func NewStoredFileRefRepo(db *gorm.DB) *StoredFileRefRepo { return &StoredFileRefRepo{db: db} }

var _ storedfiles.Repository = (*StoredFileRefRepo)(nil)

func (r *StoredFileRefRepo) tx(ctx context.Context) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("storedFileRefRepo: operation called outside a transaction")
	}
	return tx.WithContext(ctx), nil
}

func column(loc storedfiles.Location) (fileColumn, error) {
	c, ok := fileColumns[loc]
	if !ok {
		return fileColumn{}, fmt.Errorf("storedFileRefRepo: unknown location %q", loc)
	}
	return c, nil
}

// likePrivate matches a private reference (the prefix has no LIKE
// wildcards).
var likePrivate = strings.ReplaceAll(storedfiles.PrivatePrefix, "_", `\_`) + "%"

func (r *StoredFileRefRepo) list(ctx context.Context, loc storedfiles.Location, private bool, after string, limit int) ([]storedfiles.Ref, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	c, err := column(loc)
	if err != nil {
		return nil, err
	}
	match := "NOT LIKE"
	if private {
		match = "LIKE"
	}
	var rows []struct {
		TenantID string
		Key      string
		OwnerID  string
		RowID    string
		Value    string
	}
	query := fmt.Sprintf(`SELECT tenant_id::text AS tenant_id, %[2]s AS key, %[3]s AS owner_id, %[4]s AS row_id, %[5]s AS value
		FROM %[1]s
		WHERE %[5]s IS NOT NULL AND %[5]s <> '' AND %[5]s %[6]s ? AND %[2]s > ?
		ORDER BY %[2]s
		LIMIT ?`, c.table, c.key, c.owner, c.row, c.value, match)
	if err := tx.Raw(query, likePrivate, after, limit).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("storedFileRefRepo.list %s: %w", loc, err)
	}
	out := make([]storedfiles.Ref, len(rows))
	for i, row := range rows {
		out[i] = storedfiles.Ref{Location: loc, TenantID: row.TenantID, Key: row.Key, OwnerID: row.OwnerID, RowID: row.RowID, Value: row.Value}
	}
	return out, nil
}

func (r *StoredFileRefRepo) ListPublic(ctx context.Context, loc storedfiles.Location, after string, limit int) ([]storedfiles.Ref, error) {
	return r.list(ctx, loc, false, after, limit)
}

func (r *StoredFileRefRepo) ListPrivate(ctx context.Context, loc storedfiles.Location, after string, limit int) ([]storedfiles.Ref, error) {
	return r.list(ctx, loc, true, after, limit)
}

func (r *StoredFileRefRepo) Replace(ctx context.Context, ref storedfiles.Ref, value string) (bool, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return false, err
	}
	c, err := column(ref.Location)
	if err != nil {
		return false, err
	}
	res := tx.Exec(fmt.Sprintf(`UPDATE %s SET %s = ? WHERE %s = ? AND %s = ?`, c.table, c.value, c.key, c.value), value, ref.Key, ref.Value)
	if res.Error != nil {
		return false, fmt.Errorf("storedFileRefRepo.Replace %s: %w", ref.Location, res.Error)
	}
	return res.RowsAffected == 1, nil
}

func (r *StoredFileRefRepo) CountReferences(ctx context.Context, value string) (int64, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return 0, err
	}
	var total int64
	for _, loc := range storedfiles.Locations {
		c := fileColumns[loc]
		var n int64
		if err := tx.Raw(fmt.Sprintf(`SELECT count(*) FROM %s WHERE %s = ?`, c.table, c.value), value).Scan(&n).Error; err != nil {
			return 0, fmt.Errorf("storedFileRefRepo.CountReferences %s: %w", loc, err)
		}
		total += n
	}
	return total, nil
}
