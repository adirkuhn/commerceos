package repositories

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/adirkuhn/commerceos/domain/banking"
)

// The provider payout booking part of BankingRepo
// (banking.PayoutBookingRepository): the shop's payments a payout's lines
// can be linked to, the bank rows that could have received a payout, and
// writing the links.

var _ banking.PayoutBookingRepository = (*BankingRepo)(nil)

func (r *BankingRepo) PaymentCandidates(ctx context.Context, ledgerAccountID string, from, to time.Time) ([]banking.PaymentCandidate, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []struct {
		ID                string
		PaidOn            time.Time
		AmountMinor       int64
		TransactionID     string
		PaymentExternalID string
	}
	// invoice_payments_ledger_account_idx finds the payments booked on
	// the provider; the order's ids come with them.
	if err := tx.Raw(`SELECT p.id, p.paid_on, p.amount_minor,
			COALESCE(so.transaction_id, '') AS transaction_id, COALESCE(so.payment_external_id, '') AS payment_external_id
		FROM invoice_payments p
		JOIN invoices i ON i.id = p.invoice_id
		LEFT JOIN sales_orders so ON so.id = i.sales_order_id
		WHERE p.ledger_account_id = ? AND p.paid_on BETWEEN ? AND ?
		  AND NOT EXISTS (SELECT 1 FROM provider_payout_lines l WHERE l.invoice_payment_id = p.id)
		ORDER BY p.paid_on, p.created_at, p.id`,
		ledgerAccountID, from.Format(time.DateOnly), to.Format(time.DateOnly)).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("bankingRepo.PaymentCandidates: %w", err)
	}
	out := make([]banking.PaymentCandidate, len(rows))
	for i, row := range rows {
		c := banking.PaymentCandidate{ID: row.ID, PaidOn: row.PaidOn, AmountMinor: row.AmountMinor}
		for _, ref := range []string{row.TransactionID, row.PaymentExternalID} {
			if ref != "" {
				c.Refs = append(c.Refs, ref)
			}
		}
		out[i] = c
	}
	return out, nil
}

func (r *BankingRepo) PayoutRowCandidates(ctx context.Context, providerAccountID string, amounts []int64, from, to time.Time) ([]banking.PayoutRowCandidate, error) {
	if len(amounts) == 0 {
		return nil, nil
	}
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	// The row is a named embedded field: GORM skips an anonymous one of
	// an unexported type.
	var rows []struct {
		Row                 bankTransactionModel `gorm:"embedded"`
		AllocatedToProvider bool
		Claimed             bool
	}
	// Per bank account, its rows of the days (bank_transactions_account_
	// date_idx), then the amounts.
	if err := tx.Raw(`SELECT `+transactionColumns+`,
			EXISTS (SELECT 1 FROM bank_allocations a WHERE a.transaction_id = bank_transactions.id
				AND a.counter_account_id = ? AND a.amount_minor = bank_transactions.amount_minor) AS allocated_to_provider,
			EXISTS (SELECT 1 FROM provider_payouts pp WHERE pp.bank_transaction_id = bank_transactions.id) AS claimed
		FROM bank_transactions
		WHERE account_id IN (SELECT id FROM financial_accounts WHERE kind = 'bank' AND id <> ?)
		  AND booking_date BETWEEN ? AND ? AND amount_minor IN ? AND payout_of IS NULL
		ORDER BY booking_date, created_at, id`,
		providerAccountID, providerAccountID, from.Format(time.DateOnly), to.Format(time.DateOnly), amounts).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("bankingRepo.PayoutRowCandidates: %w", err)
	}
	out := make([]banking.PayoutRowCandidate, len(rows))
	for i, row := range rows {
		out[i] = banking.PayoutRowCandidate{Transaction: transactionFromModel(row.Row),
			AllocatedToProvider: row.AllocatedToProvider, Claimed: row.Claimed}
	}
	return out, nil
}

func (r *BankingRepo) UnmatchedPayouts(ctx context.Context, amounts []int64, from, to time.Time) ([]banking.ProviderPayout, error) {
	if len(amounts) == 0 {
		return nil, nil
	}
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	// Per provider account, its payouts of the days
	// (provider_payouts_account_idx), their lines summed once.
	var ids []string
	if err := tx.Raw(`SELECT p.id
		FROM provider_payouts p
		JOIN provider_payout_lines l ON l.payout_id = p.id
		WHERE p.account_id IN (SELECT id FROM financial_accounts WHERE kind = 'payment_provider')
		  AND p.paid_on BETWEEN ? AND ? AND p.bank_transaction_id IS NULL
		GROUP BY p.id
		HAVING SUM(l.gross_minor - l.fee_minor) IN ?
		ORDER BY MIN(p.paid_on), p.id`, from.Format(time.DateOnly), to.Format(time.DateOnly), amounts).Scan(&ids).Error; err != nil {
		return nil, fmt.Errorf("bankingRepo.UnmatchedPayouts: %w", err)
	}
	return r.PayoutsByIDs(ctx, ids)
}

func (r *BankingRepo) LinkLines(ctx context.Context, links []banking.LineLink) error {
	if len(links) == 0 {
		return nil
	}
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	values := make([]string, len(links))
	args := make([]any, 0, len(links)*3)
	for i, l := range links {
		values[i] = "(?::uuid, ?::uuid, ?::uuid)"
		args = append(args, l.LineID, l.InvoicePaymentID, l.TransactionID)
	}
	if err := tx.Exec(`UPDATE provider_payout_lines l
		SET invoice_payment_id = COALESCE(v.payment, l.invoice_payment_id), transaction_id = COALESCE(v.tx, l.transaction_id)
		FROM (VALUES `+strings.Join(values, ", ")+`) AS v(id, payment, tx)
		WHERE l.id = v.id`, args...).Error; err != nil {
		return fmt.Errorf("bankingRepo.LinkLines: %w", err)
	}
	return nil
}

func (r *BankingRepo) SetPayoutRows(ctx context.Context, payoutID string, bankTransactionID, feeTransactionID *string) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	res := tx.Model(&providerPayoutModel{}).Where("id = ?", payoutID).
		Updates(map[string]any{"bank_transaction_id": bankTransactionID, "fee_transaction_id": feeTransactionID})
	if res.Error != nil {
		return fmt.Errorf("bankingRepo.SetPayoutRows: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return banking.ErrProviderPayoutNotFound
	}
	return nil
}

func (r *BankingRepo) RowsByKeys(ctx context.Context, accountID string, keys []string) (map[string]string, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for start := 0; start < len(keys); start += keyChunk {
		chunk := keys[start:min(start+keyChunk, len(keys))]
		var rows []struct{ DedupeKey, ID string }
		if err := tx.Raw(`SELECT dedupe_key, id FROM bank_transactions WHERE account_id = ? AND dedupe_key IN ?
			UNION SELECT dedupe_key, transaction_id FROM bank_transaction_sources WHERE account_id = ? AND dedupe_key IN ?`,
			accountID, chunk, accountID, chunk).Scan(&rows).Error; err != nil {
			return nil, fmt.Errorf("bankingRepo.RowsByKeys: %w", err)
		}
		for _, row := range rows {
			out[row.DedupeKey] = row.ID
		}
	}
	return out, nil
}
