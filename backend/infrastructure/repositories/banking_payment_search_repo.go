package repositories

import (
	"context"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/domain/banking"
)

// foundTransactionRow is a transaction with its account's name. The
// transaction is a named embedded field: GORM skips an anonymous one of
// an unexported type.
type foundTransactionRow struct {
	Transaction bankTransactionModel `gorm:"embedded"`
	AccountName string               `gorm:"->;column:account_name"`
}

// foundColumns reads a transaction with what is matched of it and its
// account's name.
const foundColumns = "bank_transactions.*, " + linkedSQL + " AS linked_minor, fa.name AS account_name"

// paymentSearch starts a query over the shop's transactions on its
// accounts in currency, going one way: every condition but the tenant's
// reads an index on (tenant_id, …) or the text search.
func (r *BankingRepo) paymentSearch(ctx context.Context, currency string, moneyIn bool) (*gorm.DB, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	q := ownTenant(ctx, tx.Model(&bankTransactionModel{})).
		Joins("JOIN financial_accounts fa ON fa.tenant_id = bank_transactions.tenant_id AND fa.id = bank_transactions.account_id").
		Where("fa.currency = ?", currency)
	if moneyIn {
		q = q.Where("bank_transactions.amount_minor > 0")
	} else {
		q = q.Where("bank_transactions.amount_minor < 0")
	}
	return q, nil
}

// textIDsSQL finds the transactions whose text holds one of the patterns,
// given as one string, space-separated (each is letters and digits only).
const textIDsSQL = "bank_transactions.id IN (SELECT public.bank_transaction_text_ids(string_to_array(?, ' ')))"

func foundFromRows(rows []foundTransactionRow) []banking.FoundTransaction {
	out := make([]banking.FoundTransaction, len(rows))
	for i, m := range rows {
		out[i] = banking.FoundTransaction{Transaction: transactionFromModel(m.Transaction), AccountName: m.AccountName}
	}
	return out
}

const foundOrder = "bank_transactions.booking_date DESC, bank_transactions.created_at DESC, bank_transactions.id"

// FindTransactions lists the transactions f asks for, newest first,
// matched or not.
func (r *BankingRepo) FindTransactions(ctx context.Context, f banking.PaymentFilter) ([]banking.FoundTransaction, int, error) {
	q, err := r.paymentSearch(ctx, f.Currency, f.MoneyIn)
	if err != nil {
		return nil, 0, err
	}
	// The amount is bounded on the column as stored (negative going
	// out), so the index serves it.
	lo, hi := f.AmountMin, f.AmountMax
	if !f.MoneyIn {
		lo, hi = neg(f.AmountMax), neg(f.AmountMin)
	}
	if lo != nil {
		q = q.Where("bank_transactions.amount_minor >= ?", *lo)
	}
	if hi != nil {
		q = q.Where("bank_transactions.amount_minor <= ?", *hi)
	}
	if f.From != nil {
		q = q.Where("bank_transactions.booking_date >= ?", f.From.Format(time.DateOnly))
	}
	if f.To != nil {
		q = q.Where("bank_transactions.booking_date <= ?", f.To.Format(time.DateOnly))
	}
	if key := banking.SearchKey(f.Text); key != "" {
		q = q.Where(textIDsSQL, key)
	} else if strings.TrimSpace(f.Text) != "" {
		// Only punctuation: nothing to find.
		return []banking.FoundTransaction{}, 0, nil
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("bankingRepo.FindTransactions count: %w", err)
	}
	per := f.PerPage
	if per <= 0 || per > bankListMax {
		per = 50
	}
	page := max(f.Page, 1)
	var rows []foundTransactionRow
	if err := q.Select(foundColumns).Order(foundOrder).Limit(per).Offset((page - 1) * per).Find(&rows).Error; err != nil {
		return nil, 0, fmt.Errorf("bankingRepo.FindTransactions: %w", err)
	}
	return foundFromRows(rows), int(total), nil
}

func neg(n *int64) *int64 {
	if n == nil {
		return nil
	}
	v := -*n
	return &v
}

// PaymentLeads are the not fully matched transactions of f's amount,
// from f's IBAN, or whose text holds one of f's mentions, newest first.
func (r *BankingRepo) PaymentLeads(ctx context.Context, f banking.LeadFilter) ([]banking.FoundTransaction, error) {
	q, err := r.paymentSearch(ctx, f.Currency, f.MoneyIn)
	if err != nil {
		return nil, err
	}
	conds := []string{"bank_transactions.amount_minor = ?"}
	args := []any{f.AmountMinor}
	if f.IBAN != "" {
		conds = append(conds, "(bank_transactions.counterparty_iban <> '' AND bank_transactions.counterparty_iban = ?)")
		args = append(args, f.IBAN)
	}
	if len(f.Mentions) > 0 {
		conds = append(conds, textIDsSQL)
		args = append(args, strings.Join(f.Mentions, " "))
	}
	q = q.Where("("+strings.Join(conds, " OR ")+")", args...).Where("bank_transactions.amount_minor <> " + linkedSQL)
	limit := f.Limit
	if limit <= 0 {
		limit = 200
	}
	var rows []foundTransactionRow
	if err := q.Select(foundColumns).Order(foundOrder).Limit(limit).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("bankingRepo.PaymentLeads: %w", err)
	}
	return foundFromRows(rows), nil
}
