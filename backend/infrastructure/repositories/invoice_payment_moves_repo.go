package repositories

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

// PaymentMovesRepo finds payments booked on a ledger account and moves
// them to another (#325).
type PaymentMovesRepo struct{}

func NewPaymentMovesRepo() *PaymentMovesRepo { return &PaymentMovesRepo{} }

var _ invoices.PaymentMoves = (*PaymentMovesRepo)(nil)

func paymentMovesTx(ctx context.Context) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("paymentMovesRepo: operation called outside a transaction")
	}
	return tx.WithContext(ctx), nil
}

// inPayoutSQL: the payment is linked to a provider payout line.
const inPayoutSQL = "EXISTS (SELECT 1 FROM provider_payout_lines pl WHERE pl.invoice_payment_id = ip.id)"

type bookedPaymentRow struct {
	ID           string
	InvoiceID    string
	Number       string
	SalesOrderID *string
	PaidOn       time.Time
	AmountMinor  int64
	Currency     string
	InPayout     bool
}

func (PaymentMovesRepo) BookedOn(ctx context.Context, ledgerAccountID string, f invoices.PaymentMoveFilter, limit int) ([]invoices.BookedPayment, bool, error) {
	tx, err := paymentMovesTx(ctx)
	if err != nil {
		return nil, false, err
	}
	q := tx.Table("invoice_payments ip").Joins("JOIN invoices i ON i.id = ip.invoice_id").
		Select("ip.id, ip.invoice_id, i.number, i.sales_order_id, ip.paid_on, ip.amount_minor, i.currency, "+inPayoutSQL+" AS in_payout").
		Where("ip.ledger_account_id = ? AND ip.bank_transaction_id IS NULL", ledgerAccountID).
		Where("ip.paid_on >= ? AND ip.paid_on <= ?", f.From, f.To)
	if f.Currency != "" {
		q = q.Where("i.currency = ?", f.Currency)
	}
	if f.WithoutOrder {
		q = q.Where("i.sales_order_id IS NULL")
	}
	if p := strings.TrimSpace(f.NumberPrefix); p != "" {
		q = q.Where("i.number LIKE ? ESCAPE '\\'", likePrefix(p))
	}
	if len(f.Sources) > 0 {
		q = q.Where("(SELECT soo.origin FROM sales_order_origins soo WHERE soo.sales_order_id = i.sales_order_id) IN ?", f.Sources)
	}
	if len(f.PaymentMethods) > 0 {
		methods := make([]string, len(f.PaymentMethods))
		for i, m := range f.PaymentMethods {
			methods[i] = strings.ToLower(strings.TrimSpace(m))
		}
		q = q.Where("(SELECT LOWER(so.payment_method) FROM sales_orders so WHERE so.id = i.sales_order_id) IN ?", methods)
	}
	var rows []bookedPaymentRow
	if err := q.Order("ip.paid_on, ip.id").Limit(limit + 1).Scan(&rows).Error; err != nil {
		return nil, false, fmt.Errorf("paymentMovesRepo.BookedOn: %w", err)
	}
	more := len(rows) > limit
	if more {
		rows = rows[:limit]
	}
	out := make([]invoices.BookedPayment, len(rows))
	for i, r := range rows {
		out[i] = invoices.BookedPayment{PaymentID: r.ID, InvoiceID: r.InvoiceID, InvoiceNumber: r.Number, SalesOrderID: r.SalesOrderID,
			PaidOn: r.PaidOn, AmountMinor: r.AmountMinor, Currency: r.Currency, InPayout: r.InPayout}
	}
	return out, more, nil
}

func (PaymentMovesRepo) Move(ctx context.Context, paymentID, from, to string) (string, bool, error) {
	tx, err := paymentMovesTx(ctx)
	if err != nil {
		return "", false, err
	}
	var moved []struct{ InvoiceID string }
	err = tx.Raw(`UPDATE invoice_payments ip SET ledger_account_id = ?
		WHERE ip.id = ? AND ip.ledger_account_id = ? AND ip.bank_transaction_id IS NULL AND NOT `+inPayoutSQL+`
		RETURNING ip.invoice_id`, to, paymentID, from).Scan(&moved).Error
	if err != nil {
		return "", false, fmt.Errorf("paymentMovesRepo.Move: %w", err)
	}
	if len(moved) == 0 {
		return "", false, nil
	}
	return moved[0].InvoiceID, true, nil
}

func (PaymentMovesRepo) InPayout(ctx context.Context, paymentID string) (bool, error) {
	tx, err := paymentMovesTx(ctx)
	if err != nil {
		return false, err
	}
	var in bool
	if err := tx.Raw("SELECT "+inPayoutSQL+" FROM invoice_payments ip WHERE ip.id = ?", paymentID).Scan(&in).Error; err != nil {
		return false, fmt.Errorf("paymentMovesRepo.InPayout: %w", err)
	}
	return in, nil
}

// likePrefix is a LIKE pattern for values starting with p.
func likePrefix(p string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(p) + "%"
}
