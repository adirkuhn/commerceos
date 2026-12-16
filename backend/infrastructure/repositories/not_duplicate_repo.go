package repositories

import (
	"context"
	"errors"
	"fmt"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/domain/dedupe"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

// NotDuplicateRepo keeps the pairs of records the shop said are not
// duplicates (dedupe.NotDuplicateStore), for every kind of record.
type NotDuplicateRepo struct{}

var _ dedupe.NotDuplicateStore = NotDuplicateRepo{}

func NewNotDuplicateRepo() NotDuplicateRepo { return NotDuplicateRepo{} }

func (NotDuplicateRepo) tx(ctx context.Context) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("notDuplicateRepo: operation called outside a transaction")
	}
	return tx.WithContext(ctx), nil
}

// MarkNotDuplicate implements dedupe.NotDuplicateStore.
func (r NotDuplicateRepo) MarkNotDuplicate(ctx context.Context, entity string, p dedupe.Pair) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	p = dedupe.PairOf(p.A, p.B)
	if err := tx.Exec(`INSERT INTO not_duplicate_pairs (tenant_id, entity, first_id, second_id) VALUES (?, ?, ?, ?) ON CONFLICT DO NOTHING`,
		tenant.IDFromContext(ctx), entity, p.A, p.B).Error; err != nil {
		return fmt.Errorf("notDuplicateRepo.MarkNotDuplicate: %w", err)
	}
	return nil
}

// NotDuplicates implements dedupe.NotDuplicateStore.
func (r NotDuplicateRepo) NotDuplicates(ctx context.Context, entity string) (dedupe.NotDuplicates, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []struct{ FirstID, SecondID string }
	if err := tx.Raw(`SELECT first_id::text AS first_id, second_id::text AS second_id FROM not_duplicate_pairs WHERE tenant_id = ? AND entity = ?`,
		tenant.IDFromContext(ctx), entity).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("notDuplicateRepo.NotDuplicates: %w", err)
	}
	out := make(dedupe.NotDuplicates, len(rows))
	for _, row := range rows {
		out[dedupe.PairOf(row.FirstID, row.SecondID)] = true
	}
	return out, nil
}
