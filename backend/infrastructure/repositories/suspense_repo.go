package repositories

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/domain/suspense"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

// SuspenseRepo reads what waits on the suspense account (suspense.Reader).
type SuspenseRepo struct{ db *gorm.DB }

var _ suspense.Reader = (*SuspenseRepo)(nil)

func NewSuspenseRepo(db *gorm.DB) *SuspenseRepo { return &SuspenseRepo{db: db} }

func (r *SuspenseRepo) tx(ctx context.Context) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("suspenseRepo: operation called outside a transaction")
	}
	return tx.WithContext(ctx), nil
}

// waitingSQL is every payment that waits for its bank transaction: on a
// sales invoice (money in, money_in = amount) or an incoming document
// (money out, money_in = -amount). RLS scopes both tables to the tenant.
const waitingSQL = `
SELECT 'invoice' AS kind, ip.id, ip.invoice_id AS document_id, i.number AS document_label,
       i.customer_id::text AS party_id, i.bill_to_name AS party_name, ip.paid_on, ip.amount_minor,
       ip.amount_minor AS money_in, i.currency, ip.note, ip.created_at
  FROM invoice_payments ip JOIN invoices i ON i.id = ip.invoice_id
 WHERE ip.bank_transaction_id IS NULL AND ip.ledger_account_id IS NULL
UNION ALL
SELECT 'incoming', dp.id, dp.document_id, d.reference,
       d.supplier_id::text, COALESCE(s.name, ''), dp.paid_on, dp.amount_minor,
       -dp.amount_minor, d.currency, '' , dp.created_at
  FROM incoming_document_payments dp JOIN incoming_documents d ON d.id = dp.document_id
  LEFT JOIN suppliers s ON s.id = d.supplier_id
 WHERE dp.bank_transaction_id IS NULL AND dp.ledger_account_id IS NULL`

type waitingRow struct {
	Kind          string
	ID            string
	DocumentID    string
	DocumentLabel string
	PartyID       *string
	PartyName     string
	PaidOn        time.Time
	AmountMinor   int64
	Currency      string
	Note          string
}

func (w waitingRow) payment() suspense.Payment {
	return suspense.Payment{Kind: suspense.PaymentKind(w.Kind), ID: w.ID, DocumentID: w.DocumentID, DocumentLabel: w.DocumentLabel,
		PartyID: w.PartyID, PartyName: w.PartyName, PaidOn: w.PaidOn.UTC(), AmountMinor: w.AmountMinor, Currency: w.Currency, Note: w.Note}
}

// where narrows waitingSQL (as w) by f.
func waitingWhere(f suspense.Filter) (string, []any) {
	var conds []string
	var args []any
	add := func(c string, a ...any) { conds = append(conds, c); args = append(args, a...) }
	switch f.Direction {
	case "in":
		add("w.money_in > 0")
	case "out":
		add("w.money_in < 0")
	}
	if f.Since != nil {
		add("w.paid_on >= ?", f.Since.Format(time.DateOnly))
	}
	if f.From != nil {
		add("w.paid_on >= ?", f.From.Format(time.DateOnly))
	}
	if f.To != nil {
		add("w.paid_on <= ?", f.To.Format(time.DateOnly))
	}
	if s := strings.TrimSpace(f.Text); s != "" {
		like := "%" + escapeLike(s) + "%"
		add("(w.document_label ILIKE ? OR w.party_name ILIKE ? OR w.note ILIKE ?)", like, like, like)
	}
	if len(conds) == 0 {
		return "", nil
	}
	return " WHERE " + strings.Join(conds, " AND "), args
}

func (r *SuspenseRepo) WaitingPayments(ctx context.Context, f suspense.Filter) ([]suspense.Payment, int, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, 0, err
	}
	where, args := waitingWhere(f)
	var total int64
	if err := tx.Raw("SELECT COUNT(*) FROM ("+waitingSQL+") w"+where, args...).Scan(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("suspenseRepo.WaitingPayments count: %w", err)
	}
	per, page := max(f.PerPage, 1), max(f.Page, 1)
	var rows []waitingRow
	q := "SELECT * FROM (" + waitingSQL + ") w" + where + " ORDER BY w.paid_on DESC, w.created_at DESC, w.id LIMIT ? OFFSET ?"
	if err := tx.Raw(q, append(args, per, (page-1)*per)...).Scan(&rows).Error; err != nil {
		return nil, 0, fmt.Errorf("suspenseRepo.WaitingPayments: %w", err)
	}
	out := make([]suspense.Payment, len(rows))
	for i, w := range rows {
		out[i] = w.payment()
	}
	return out, int(total), nil
}

func (r *SuspenseRepo) WaitingPayment(ctx context.Context, kind suspense.PaymentKind, id string) (suspense.Payment, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return suspense.Payment{}, err
	}
	var rows []waitingRow
	if err := tx.Raw("SELECT * FROM ("+waitingSQL+") w WHERE w.kind = ? AND w.id::text = ?", string(kind), id).Scan(&rows).Error; err != nil {
		return suspense.Payment{}, fmt.Errorf("suspenseRepo.WaitingPayment: %w", err)
	}
	if len(rows) == 0 {
		return suspense.Payment{}, suspense.ErrPaymentNotFound
	}
	return rows[0].payment(), nil
}

func (r *SuspenseRepo) PaymentTotals(ctx context.Context, since *time.Time) (suspense.Totals, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return suspense.Totals{}, err
	}
	where, args := waitingWhere(suspense.Filter{Since: since})
	var t struct {
		Count   int
		MoneyIn int64
	}
	if err := tx.Raw("SELECT COUNT(*) AS count, COALESCE(SUM(w.money_in), 0) AS money_in FROM ("+waitingSQL+") w"+where, args...).
		Scan(&t).Error; err != nil {
		return suspense.Totals{}, fmt.Errorf("suspenseRepo.PaymentTotals: %w", err)
	}
	return suspense.Totals{Count: t.Count, MoneyInMinor: t.MoneyIn}, nil
}

// BankTotals counts the bank transactions not fully matched, by what is
// still open (amount less what is matched), in the account's currency.
func (r *SuspenseRepo) BankTotals(ctx context.Context, since *time.Time) (suspense.Totals, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return suspense.Totals{}, err
	}
	q := "SELECT COUNT(*) AS count, COALESCE(SUM(o.open), 0) AS money_in FROM (SELECT amount_minor - " + linkedSQL +
		" AS open FROM bank_transactions WHERE TRUE"
	var args []any
	if since != nil {
		q += " AND booking_date >= ?"
		args = append(args, since.Format(time.DateOnly))
	}
	q += ") o WHERE o.open <> 0"
	var t struct {
		Count   int
		MoneyIn int64
	}
	if err := tx.Raw(q, args...).Scan(&t).Error; err != nil {
		return suspense.Totals{}, fmt.Errorf("suspenseRepo.BankTotals: %w", err)
	}
	return suspense.Totals{Count: t.Count, MoneyInMinor: t.MoneyIn}, nil
}
