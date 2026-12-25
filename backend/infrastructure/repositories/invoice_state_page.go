package repositories

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/domain/invoices"
)

// The payment state of an invoice is not stored: invoices.Invoice works it
// out (Totals, Settlement). A list by state works it out here in one
// set-based query instead, so it reads only the page's invoices in full
// (#300). The SQL follows the Go rule step by step; the parity test
// (invoice_state_page_integration_test.go) holds them together.

// roundDivSQL is invoices' roundDiv in SQL: n / d rounded half away from
// zero. Postgres divides bigints toward zero, as Go does, so the same
// steps give the same answer, below zero included.
func roundDivSQL(n, d string) string {
	return fmt.Sprintf("(CASE WHEN ((%[1]s) < 0) <> ((%[2]s) < 0) THEN -((-(%[1]s) + (%[2]s) / 2) / (%[2]s)) ELSE ((%[1]s) + (%[2]s) / 2) / (%[2]s) END)", n, d)
}

// settledSQL ends in the CTE settled: per invoice of base (the first ?,
// settledBase) its sort keys, due date and balance -- gross, plus its
// issued credit notes (the second ?, issuedNotes), less its payments.
var settledSQL = `WITH base AS (?), issued_notes AS (?),
notes AS (
	SELECT c.id, c.tenant_id, c.credits_invoice_id AS invoice_id, c.prices_include_tax
	FROM issued_notes c JOIN base b ON b.id = c.credits_invoice_id AND c.tenant_id = b.tenant_id),
docs AS (
	SELECT id, tenant_id, prices_include_tax FROM base
	UNION ALL SELECT id, tenant_id, prices_include_tax FROM notes),
rates AS (
	-- Per document and VAT rate: the typed lines' amounts (Line.Amount)
	-- and the copied lines' net + VAT as charged (Totals).
	SELECT l.invoice_id, d.prices_include_tax AS incl, l.vat_rate_basis_points::bigint AS rate,
		coalesce(sum(` + roundDivSQL("l.quantity_milli * l.unit_price_minor", "1000") + `)
			FILTER (WHERE l.net_minor IS NULL OR l.vat_minor IS NULL), 0)::bigint AS typed,
		coalesce(sum(l.net_minor + l.vat_minor)
			FILTER (WHERE l.net_minor IS NOT NULL AND l.vat_minor IS NOT NULL), 0)::bigint AS copied
	FROM invoice_lines l JOIN docs d ON d.id = l.invoice_id AND l.tenant_id = d.tenant_id
	GROUP BY l.invoice_id, d.prices_include_tax, l.vat_rate_basis_points),
gross AS (
	-- Prices with VAT: the typed sum is the gross already (its VAT is
	-- taken out of it). Without: the VAT is added, rounded once a rate.
	SELECT invoice_id, sum(CASE WHEN incl THEN typed ELSE typed + ` + roundDivSQL("typed * rate", "10000") + ` END + copied)::bigint AS gross
	FROM rates GROUP BY invoice_id),
credited AS (
	SELECT n.invoice_id, sum(g.gross)::bigint AS credited
	FROM notes n JOIN gross g ON g.invoice_id = n.id GROUP BY n.invoice_id),
paid AS (
	SELECT p.invoice_id, sum(p.amount_minor)::bigint AS paid
	FROM invoice_payments p JOIN base b ON b.id = p.invoice_id AND p.tenant_id = b.tenant_id
	GROUP BY p.invoice_id),
settled AS (
	SELECT b.id, b.issue_date, b.number, b.created_at, b.due_date,
		coalesce(g.gross, 0) + coalesce(c.credited, 0) - coalesce(p.paid, 0) AS balance
	FROM base b
	LEFT JOIN gross g ON g.invoice_id = b.id
	LEFT JOIN credited c ON c.invoice_id = b.id
	LEFT JOIN paid p ON p.invoice_id = b.id)
`

// stateSQL is Settlement's state of a row of settled, on the day ?.
const stateSQL = `CASE WHEN balance = 0 THEN 'paid' WHEN balance < 0 THEN 'refund_due'
	WHEN due_date IS NOT NULL AND ?::date > due_date THEN 'overdue' ELSE 'open' END`

// invoiceOrder is List's order, by the columns of invoices or of a CTE
// carrying them.
const invoiceOrder = "issue_date DESC NULLS FIRST, number DESC NULLS FIRST, created_at DESC, id DESC"

// settledBase is the invoices f matches that have a payment state: issued,
// not credit notes.
func settledBase(ctx context.Context, tx *gorm.DB, f invoices.Filter) *gorm.DB {
	return invoiceFilter(ownTenant(ctx, tx.Model(&invoiceModel{})), f).
		Where("status = ? AND credits_invoice_id IS NULL", string(invoices.Issued)).
		Select("id, tenant_id, issue_date, number, created_at, due_date, prices_include_tax")
}

// issuedNotes is the shop's issued credit notes, read through the
// tenant's index.
func issuedNotes(ctx context.Context, tx *gorm.DB) *gorm.DB {
	return ownTenant(ctx, tx.Model(&invoiceModel{})).
		Where("status = ? AND credits_invoice_id IS NOT NULL", string(invoices.Issued)).
		Select("id, tenant_id, credits_invoice_id, prices_include_tax")
}

func (r *InvoiceRepo) StatePage(ctx context.Context, f invoices.Filter, state invoices.PaymentState, today time.Time) ([]string, int, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, 0, err
	}
	per := f.PerPage
	if per <= 0 {
		per = invoicePageSize
	}
	var rows []struct {
		Total int
		ID    *string
	}
	q := settledSQL + `, matched AS (
	SELECT id, issue_date, number, created_at FROM settled WHERE (` + stateSQL + `) = ?)
SELECT t.total, p.id FROM (SELECT count(*) AS total FROM matched) t
LEFT JOIN LATERAL (SELECT * FROM matched ORDER BY ` + invoiceOrder + ` LIMIT ? OFFSET ?) p ON true
ORDER BY p.issue_date DESC NULLS FIRST, p.number DESC NULLS FIRST, p.created_at DESC, p.id DESC`
	if err := tx.Raw(q, settledBase(ctx, tx, f), issuedNotes(ctx, tx), today.Format(time.DateOnly), string(state), per, max(f.Page-1, 0)*per).
		Scan(&rows).Error; err != nil {
		return nil, 0, fmt.Errorf("invoiceRepo.StatePage: %w", err)
	}
	if len(rows) == 0 {
		return []string{}, 0, nil
	}
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		if row.ID != nil {
			ids = append(ids, *row.ID)
		}
	}
	return ids, rows[0].Total, nil
}

// settledState is one invoice's balance and state as the store works them
// out (for the parity test).
type settledState struct {
	ID      string
	Balance int64
	State   string
}

// settledStates is every invoice of f with a payment state, its balance
// and its state on today.
func (r *InvoiceRepo) settledStates(ctx context.Context, f invoices.Filter, today time.Time) ([]settledState, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []settledState
	if err := tx.Raw(settledSQL+`SELECT id, balance, `+stateSQL+` AS state FROM settled ORDER BY `+invoiceOrder,
		settledBase(ctx, tx, f), issuedNotes(ctx, tx), today.Format(time.DateOnly)).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("invoiceRepo settled states: %w", err)
	}
	return rows, nil
}

func (r *InvoiceRepo) ListByIDs(ctx context.Context, ids []string) ([]invoices.Invoice, error) {
	if len(ids) == 0 {
		return []invoices.Invoice{}, nil
	}
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []invoiceModel
	if err := ownTenant(ctx, tx.Model(&invoiceModel{})).Where("id IN ?", ids).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("invoiceRepo.ListByIDs: %w", err)
	}
	at := make(map[string]int, len(ids))
	for i, id := range ids {
		if _, ok := at[id]; !ok {
			at[id] = i
		}
	}
	ordered := make([]invoiceModel, len(ids))
	found := make([]bool, len(ids))
	for _, m := range rows {
		i := at[m.ID]
		ordered[i], found[i] = m, true
	}
	kept := ordered[:0]
	for i, m := range ordered {
		if found[i] {
			kept = append(kept, m)
		}
	}
	return r.withLines(tx, kept)
}
