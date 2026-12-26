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
// one statement; the subquery locks the rows and reads their language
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
	if err := tx.Raw(`UPDATE customers c SET document_language = ?, date_modified = now()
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

// FillLanguage writes document_language only when it is empty.
func (r *CustomerRepo) FillLanguage(ctx context.Context, id, language string) (bool, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return false, err
	}
	res := tx.Exec(`UPDATE customers SET document_language = ?, date_modified = now()
		WHERE tenant_id = ? AND id = ? AND document_language = ''`, language, tenant.IDFromContext(ctx), id)
	if res.Error != nil {
		return false, fmt.Errorf("customerRepo.FillLanguage: %w", res.Error)
	}
	return res.RowsAffected > 0, nil
}
