package repositories

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/domain/customers"
	"github.com/adirkuhn/commerceos/domain/statements"
	"github.com/adirkuhn/commerceos/domain/vatreturn"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

// FinancialReportsRepo reads what the financial reports need beyond the
// journal's balances and entries: each VAT code's movements, and the
// names of the customers and suppliers the journal lines name.
type FinancialReportsRepo struct{ db *gorm.DB }

func NewFinancialReportsRepo(db *gorm.DB) *FinancialReportsRepo { return &FinancialReportsRepo{db: db} }

func (r *FinancialReportsRepo) tx(ctx context.Context) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("financialReportsRepo: operation called outside a transaction")
	}
	return tx.WithContext(ctx), nil
}

// VATMovements sums each VAT code's journal lines dated from through to,
// per side (by the line's account role, as the VAT return reads them).
// Every entry counts by its own date, a filed correction's included.
func (r *FinancialReportsRepo) VATMovements(ctx context.Context, from, to time.Time) ([]statements.VATMovement, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []struct {
		CodeID string
		Side   string
		Amount int64
	}
	if err := tx.Raw(`SELECT l.vat_code_id AS code_id, `+sideSQL+` AS side, SUM(l.amount_minor) AS amount
		FROM journal_lines l
		JOIN journal_entries e ON e.id = l.entry_id
		JOIN ledger_accounts a ON a.id = l.ledger_account_id
		WHERE l.vat_code_id IS NOT NULL AND e.entry_date BETWEEN ? AND ?
		GROUP BY l.vat_code_id, side`, from, to).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("financialReportsRepo.VATMovements: %w", err)
	}
	out := make([]statements.VATMovement, len(rows))
	for i, m := range rows {
		out[i] = statements.VATMovement{CodeID: m.CodeID, Side: vatreturn.Side(m.Side), AmountMinor: m.Amount}
	}
	return out, nil
}

// CustomerNames are the display names of the customers with these ids.
func (r *FinancialReportsRepo) CustomerNames(ctx context.Context, ids []string) (map[string]string, error) {
	out := map[string]string{}
	if len(ids) == 0 {
		return out, nil
	}
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []struct {
		ID, CustomerType, CompanyName, FirstName, LastName, BillingCompany, Email string
	}
	if err := tx.Raw(`SELECT id, customer_type, company_name, first_name, last_name, billing_company, email
		FROM customers WHERE id IN ?`, ids).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("financialReportsRepo.CustomerNames: %w", err)
	}
	for _, c := range rows {
		cu := customers.Customer{Type: customers.Type(c.CustomerType), CompanyName: c.CompanyName, FirstName: c.FirstName,
			LastName: c.LastName, Email: c.Email}
		cu.Billing.Company = c.BillingCompany
		out[c.ID] = cu.DisplayName()
	}
	return out, nil
}

// SupplierNames are the names of the suppliers with these ids.
func (r *FinancialReportsRepo) SupplierNames(ctx context.Context, ids []string) (map[string]string, error) {
	out := map[string]string{}
	if len(ids) == 0 {
		return out, nil
	}
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []struct{ ID, Name string }
	if err := tx.Raw(`SELECT id, name FROM suppliers WHERE id IN ?`, ids).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("financialReportsRepo.SupplierNames: %w", err)
	}
	for _, s := range rows {
		out[s.ID] = s.Name
	}
	return out, nil
}
