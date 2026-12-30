package repositories

import (
	"context"
	"fmt"

	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

var _ customersDomain.LanguageSetter = (*CustomerRepo)(nil)

type customerLanguageChangeRow struct {
	ID     string
	Before string
}

// SetLanguages writes document_language for each of ids that differs, in
// one statement, as set by hand (it no longer follows orders); the subquery locks the rows and reads their language
// before the change.
func (r *CustomerRepo) SetLanguages(ctx context.Context, ids []string, language string) ([]customersDomain.LanguageChange, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []customerLanguageChangeRow
	if err := tx.Raw(`UPDATE customers c SET document_language = ?, document_language_from_order = false, date_modified = now()
		FROM (SELECT id, document_language FROM customers WHERE tenant_id = ? AND id IN ? AND document_language <> ? FOR UPDATE) old
		WHERE c.id = old.id
		RETURNING c.id, old.document_language AS before`,
		language, tenant.IDFromContext(ctx), ids, language).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("customerRepo.SetLanguages: %w", err)
	}
	out := make([]customersDomain.LanguageChange, len(rows))
	for i, row := range rows {
		out[i] = customersDomain.LanguageChange{ID: row.ID, Before: row.Before}
	}
	return out, nil
}

type followedLanguageRow struct{ Before string }

// FollowOrderLanguage writes document_language when it is empty or came
// from an order, and marks it as from an order; the subquery locks the
// row and reads its language before the change.
func (r *CustomerRepo) FollowOrderLanguage(ctx context.Context, id, language string) (string, bool, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return "", false, err
	}
	var rows []followedLanguageRow
	if err := tx.Raw(`UPDATE customers c SET document_language = ?, document_language_from_order = true, date_modified = now()
		FROM (SELECT id, document_language FROM customers WHERE tenant_id = ? AND id = ? AND document_language <> ?
			AND (document_language = '' OR document_language_from_order) FOR UPDATE) old
		WHERE c.id = old.id
		RETURNING old.document_language AS before`,
		language, tenant.IDFromContext(ctx), id, language).Scan(&rows).Error; err != nil {
		return "", false, fmt.Errorf("customerRepo.FollowOrderLanguage: %w", err)
	}
	if len(rows) == 0 {
		return "", false, nil
	}
	return rows[0].Before, true, nil
}
