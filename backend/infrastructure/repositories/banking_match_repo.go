package repositories

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/domain/banking"
)

// linkedSQL is how much of a bank_transactions row is matched, with its
// sign: what invoice payments took in, less what incoming document
// payments paid out, plus what is allocated to categories and transfers.
const linkedSQL = `(COALESCE((SELECT SUM(ip.amount_minor) FROM invoice_payments ip WHERE ip.bank_transaction_id = bank_transactions.id), 0)
	- COALESCE((SELECT SUM(dp.amount_minor) FROM incoming_document_payments dp WHERE dp.bank_transaction_id = bank_transactions.id), 0)
	+ COALESCE((SELECT SUM(ba.amount_minor) FROM bank_allocations ba WHERE ba.transaction_id = bank_transactions.id), 0))`

const transactionColumns = "bank_transactions.*, " + linkedSQL + " AS linked_minor"

// providerPaidAt is when an order was paid: its paid date, or for a sale
// paid when made (a till sale has no paid date) its order date.
const providerPaidAt = `COALESCE(so.date_paid, so.occurred_at)`

// providerPaidBefore and providerPaidFrom are providerPaidAt < ? and >= ?
// on the plain columns: row level security keeps a COALESCE from an
// index, these two read sales_orders_date_paid_idx and
// sales_orders_tenant_occurred_idx.
const (
	providerPaidBefore = `(so.date_paid < @to OR (so.date_paid IS NULL AND so.occurred_at < @to))`
	providerPaidFrom   = `(so.date_paid >= @from OR (so.date_paid IS NULL AND so.occurred_at >= @from))`
)

// providerOrdersFrom joins an order (so) to where it came from and to how
// the shop set its payment method (pm: none when not set, or set without
// a place for its money), matched by channel and code in any case.
const providerOrdersFrom = `sales_orders so
	LEFT JOIN sales_order_origins o ON o.tenant_id = so.tenant_id AND o.sales_order_id = so.id
	LEFT JOIN payment_methods pm ON pm.tenant_id = so.tenant_id AND pm.channel = o.origin
		AND lower(pm.code) = lower(so.payment_method) AND (pm.account_id IS NOT NULL OR pm.not_paid_at_checkout)`

// providerOrdersWhere picks the orders paid through the payment provider
// of the financial account fa, to tell what a payout covers. Orders are
// not booked, so they are no part of the account's balance.
// An order counts for the account its payment method's money goes into
// (Settings, Payment methods; #92), paid on its paid date or, made paid
// (processing, shipped, completed), on its order date. A method the shop
// has not set yet is guessed as before: Stripe and Revolut from the
// webhook that confirmed the payment, and a WooCommerce order paid online
// (not by bank transfer, cheque or cash on delivery) through the shop's
// Woo payment gateway.
const providerOrdersWhere = `so.tenant_id = fa.tenant_id AND fa.kind = 'payment_provider'
	AND so.currency_code = fa.currency
	AND so.status NOT IN ('pending', 'cancelled', 'failed', 'refunded')
	AND (fa.opening_date IS NULL OR ` + providerPaidAt + ` >= fa.opening_date)
	AND ((pm.account_id = fa.id AND (so.date_paid IS NOT NULL OR so.status IN ('processing', 'shipped', 'completed')))
		OR (pm.tenant_id IS NULL AND so.date_paid IS NOT NULL
			AND ((fa.provider IN ('stripe', 'revolut') AND so.payment_provider = fa.provider)
				OR (fa.provider = 'woo' AND so.source = 'woocommerce' AND so.payment_method NOT IN ('', 'bacs', 'cheque', 'cod')))))`

type bankAllocationModel struct {
	ID               string `gorm:"primaryKey;type:uuid;default:gen_random_uuid()"`
	TenantID         string `gorm:"type:uuid"`
	TransactionID    string `gorm:"type:uuid"`
	AmountMinor      int64
	LedgerAccountID  *string `gorm:"type:uuid"`
	CounterAccountID *string `gorm:"type:uuid"`
	Note             string
	BankLink         string
	RuleID           *string `gorm:"type:uuid"`
	CreatedBy        *string `gorm:"type:uuid"`
	CreatedAt        time.Time
}

func (bankAllocationModel) TableName() string { return "bank_allocations" }

type bankRuleModel struct {
	ID                   string `gorm:"primaryKey;type:uuid;default:gen_random_uuid()"`
	TenantID             string `gorm:"type:uuid"`
	Name                 string
	Position             int
	Active               bool
	Direction            string
	CounterpartyContains string
	CounterpartyIBAN     string `gorm:"column:counterparty_iban"`
	DescriptionContains  string
	MinAmountMinor       *int64
	MaxAmountMinor       *int64
	LedgerAccountID      *string `gorm:"type:uuid"`
	CounterAccountID     *string `gorm:"type:uuid"`
	Auto                 bool
	CreatedAt            time.Time
	UpdatedAt            time.Time
}

func (bankRuleModel) TableName() string { return "bank_rules" }

func matchWriteErr(op string, err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch {
		case pgErr.Code == "23505" && strings.Contains(pgErr.ConstraintName, "bank_rules"):
			return banking.ErrRuleNameTaken
		case strings.Contains(pgErr.Message, "BANK_TRANSFER_SAME_ACCOUNT"):
			return banking.ErrTransferSameAccount
		case pgErr.Code == "23503" && strings.Contains(pgErr.ConstraintName, "ledger"):
			return banking.ErrAllocationTarget
		case pgErr.Code == "23503" && strings.Contains(pgErr.ConstraintName, "counter"):
			return banking.ErrAllocationTarget
		}
	}
	return fmt.Errorf("bankingRepo.%s: %w", op, err)
}

func (r *BankingRepo) LockTransaction(ctx context.Context, id string) (*banking.Transaction, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	// Lock the row first; the matched sum is read after, so it sees every
	// match committed before the lock was taken.
	var locked []string
	if err := tx.Raw("SELECT id FROM bank_transactions WHERE id = ? FOR UPDATE", id).Scan(&locked).Error; err != nil {
		return nil, fmt.Errorf("bankingRepo.LockTransaction: %w", err)
	}
	if len(locked) == 0 {
		return nil, banking.ErrTransactionNotFound
	}
	return r.GetTransaction(ctx, id)
}

func (r *BankingRepo) TransactionsByIDs(ctx context.Context, ids []string) ([]banking.Transaction, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []bankTransactionModel
	if err := tx.Select(transactionColumns).Where("id IN ?", ids).Order("booking_date, id").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("bankingRepo.TransactionsByIDs: %w", err)
	}
	out := make([]banking.Transaction, len(rows))
	for i, m := range rows {
		out[i] = transactionFromModel(m)
	}
	return out, nil
}

func (r *BankingRepo) Allocations(ctx context.Context, transactionID string) ([]banking.Allocation, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []bankAllocationModel
	if err := tx.Where("transaction_id = ?", transactionID).Order("created_at, id").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("bankingRepo.Allocations: %w", err)
	}
	out := make([]banking.Allocation, len(rows))
	for i, m := range rows {
		out[i] = banking.Allocation{ID: m.ID, TenantID: m.TenantID, TransactionID: m.TransactionID, AmountMinor: m.AmountMinor,
			LedgerAccountID: m.LedgerAccountID, CounterAccountID: m.CounterAccountID, Note: m.Note, Via: banking.Via(m.BankLink),
			RuleID: m.RuleID, CreatedBy: m.CreatedBy, CreatedAt: m.CreatedAt}
	}
	return out, nil
}

func (r *BankingRepo) AddAllocation(ctx context.Context, a *banking.Allocation) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	m := bankAllocationModel{TenantID: a.TenantID, TransactionID: a.TransactionID, AmountMinor: a.AmountMinor,
		LedgerAccountID: a.LedgerAccountID, CounterAccountID: a.CounterAccountID, Note: a.Note, BankLink: string(a.Via),
		RuleID: a.RuleID, CreatedBy: a.CreatedBy, CreatedAt: a.CreatedAt}
	if m.CreatedAt.IsZero() {
		m.CreatedAt = time.Now().UTC()
	}
	if err := tx.Create(&m).Error; err != nil {
		return matchWriteErr("AddAllocation", err)
	}
	a.ID, a.CreatedAt = m.ID, m.CreatedAt
	return nil
}

func (r *BankingRepo) DeleteAllocation(ctx context.Context, transactionID, id string) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	res := tx.Where("id = ? AND transaction_id = ?", id, transactionID).Delete(&bankAllocationModel{})
	if res.Error != nil {
		return fmt.Errorf("bankingRepo.DeleteAllocation: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return banking.ErrLinkNotFound
	}
	return nil
}

type linkedPaymentRow struct {
	Kind        string
	PaymentID   string
	TargetID    string
	Label       string
	AmountMinor int64
	BankLink    string
}

func (r *BankingRepo) Payments(ctx context.Context, transactionID string) ([]banking.LinkedPayment, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []linkedPaymentRow
	if err := tx.Raw(`
		SELECT 'invoice' AS kind, p.id AS payment_id, i.id AS target_id, i.number AS label, p.amount_minor, p.bank_link
		FROM invoice_payments p JOIN invoices i ON i.id = p.invoice_id
		WHERE p.bank_transaction_id = ?
		UNION ALL
		SELECT 'incoming', p.id, d.id, d.reference, -p.amount_minor, p.bank_link
		FROM incoming_document_payments p JOIN incoming_documents d ON d.id = p.document_id
		WHERE p.bank_transaction_id = ?
		ORDER BY 1, 2`, transactionID, transactionID).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("bankingRepo.Payments: %w", err)
	}
	out := make([]banking.LinkedPayment, len(rows))
	for i, row := range rows {
		out[i] = banking.LinkedPayment{Kind: banking.Target(row.Kind), PaymentID: row.PaymentID, TargetID: row.TargetID,
			Label: row.Label, AmountMinor: row.AmountMinor, Via: banking.Via(row.BankLink)}
	}
	return out, nil
}

func (r *BankingRepo) PaidLinks(ctx context.Context, paymentIDs []string) ([]banking.PaidLink, error) {
	if len(paymentIDs) == 0 {
		return nil, nil
	}
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var out []banking.PaidLink
	if err := tx.Raw(`
		SELECT p.id AS payment_id, t.id AS transaction_id, fa.id AS account_id, fa.name AS account_name, t.booking_date
		FROM (SELECT id, bank_transaction_id FROM invoice_payments WHERE id IN ?
			UNION ALL SELECT id, bank_transaction_id FROM incoming_document_payments WHERE id IN ?) p
		JOIN bank_transactions t ON t.id = p.bank_transaction_id
		JOIN financial_accounts fa ON fa.id = t.account_id`, paymentIDs, paymentIDs).Scan(&out).Error; err != nil {
		return nil, fmt.Errorf("bankingRepo.PaidLinks: %w", err)
	}
	for i := range out {
		out[i].BookingDate = out[i].BookingDate.UTC()
	}
	return out, nil
}

func (r *BankingRepo) ibans(ctx context.Context, table string, ids []string) (map[string]string, error) {
	out := map[string]string{}
	if len(ids) == 0 {
		return out, nil
	}
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []struct {
		ID   string
		IBAN string `gorm:"column:iban"`
	}
	if err := tx.Table(table).Select("id, iban").Where("id IN ? AND iban <> ''", ids).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("bankingRepo.ibans %s: %w", table, err)
	}
	for _, row := range rows {
		out[row.ID] = row.IBAN
	}
	return out, nil
}

func (r *BankingRepo) CustomerIBANs(ctx context.Context, ids []string) (map[string]string, error) {
	return r.ibans(ctx, "customers", ids)
}

func (r *BankingRepo) SupplierIBANs(ctx context.Context, ids []string) (map[string]string, error) {
	return r.ibans(ctx, "suppliers", ids)
}

func (r *BankingRepo) CategoriesUsed(ctx context.Context, iban, name string, limit int) ([]banking.CategoryUse, error) {
	iban, name = strings.TrimSpace(iban), strings.TrimSpace(name)
	if iban == "" && name == "" {
		return nil, nil
	}
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	q := tx.Table("bank_allocations a").Joins("JOIN bank_transactions t ON t.id = a.transaction_id").
		Select("a.ledger_account_id, COUNT(*) AS times").Where("a.ledger_account_id IS NOT NULL")
	if iban != "" {
		q = q.Where("t.counterparty_iban = ?", iban)
	} else {
		q = q.Where("lower(t.counterparty_name) = lower(?)", name)
	}
	var out []banking.CategoryUse
	if err := q.Group("a.ledger_account_id").Order("times DESC, a.ledger_account_id").Limit(limit).Scan(&out).Error; err != nil {
		return nil, fmt.Errorf("bankingRepo.CategoriesUsed: %w", err)
	}
	return out, nil
}

func ruleFromModel(m bankRuleModel) banking.Rule {
	return banking.Rule{ID: m.ID, TenantID: m.TenantID, Name: m.Name, Position: m.Position, Active: m.Active, Direction: m.Direction,
		CounterpartyContains: m.CounterpartyContains, CounterpartyIBAN: m.CounterpartyIBAN, DescriptionContains: m.DescriptionContains,
		MinAmountMinor: m.MinAmountMinor, MaxAmountMinor: m.MaxAmountMinor, LedgerAccountID: m.LedgerAccountID,
		CounterAccountID: m.CounterAccountID, Auto: m.Auto, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt}
}

func ruleToModel(r *banking.Rule) bankRuleModel {
	return bankRuleModel{ID: r.ID, TenantID: r.TenantID, Name: r.Name, Position: r.Position, Active: r.Active, Direction: r.Direction,
		CounterpartyContains: r.CounterpartyContains, CounterpartyIBAN: r.CounterpartyIBAN, DescriptionContains: r.DescriptionContains,
		MinAmountMinor: r.MinAmountMinor, MaxAmountMinor: r.MaxAmountMinor, LedgerAccountID: r.LedgerAccountID,
		CounterAccountID: r.CounterAccountID, Auto: r.Auto, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
}

func (r *BankingRepo) ListRules(ctx context.Context) ([]banking.Rule, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []bankRuleModel
	if err := tx.Order("position, name, id").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("bankingRepo.ListRules: %w", err)
	}
	out := make([]banking.Rule, len(rows))
	for i, m := range rows {
		out[i] = ruleFromModel(m)
	}
	return out, nil
}

func (r *BankingRepo) GetRule(ctx context.Context, id string) (*banking.Rule, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var m bankRuleModel
	if err := tx.Where("id = ?", id).Take(&m).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, banking.ErrRuleNotFound
		}
		return nil, fmt.Errorf("bankingRepo.GetRule: %w", err)
	}
	out := ruleFromModel(m)
	return &out, nil
}

func (r *BankingRepo) CreateRule(ctx context.Context, rule *banking.Rule) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	m := ruleToModel(rule)
	m.ID = ""
	if err := tx.Create(&m).Error; err != nil {
		return matchWriteErr("CreateRule", err)
	}
	rule.ID = m.ID
	return nil
}

func (r *BankingRepo) UpdateRule(ctx context.Context, rule *banking.Rule) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	m := ruleToModel(rule)
	res := tx.Model(&bankRuleModel{}).Where("id = ?", rule.ID).Select("*").Omit("id", "tenant_id", "created_at").Updates(&m)
	if res.Error != nil {
		return matchWriteErr("UpdateRule", res.Error)
	}
	if res.RowsAffected == 0 {
		return banking.ErrRuleNotFound
	}
	return nil
}

func (r *BankingRepo) DeleteRule(ctx context.Context, id string) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	res := tx.Where("id = ?", id).Delete(&bankRuleModel{})
	if res.Error != nil {
		return fmt.Errorf("bankingRepo.DeleteRule: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return banking.ErrRuleNotFound
	}
	return nil
}

func (r *BankingRepo) ProviderOrders(ctx context.Context, a banking.Account, from *time.Time, to time.Time) ([]banking.ProviderOrder, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	q := tx.Table(providerOrdersFrom).Joins("JOIN financial_accounts fa ON fa.id = ?", a.ID).
		Select("so.id AS order_id, so.number, "+providerPaidAt+" AS paid_at, so.total_minor_units AS total_minor, so.currency_code AS currency").
		Where("so.tenant_id = ?", a.TenantID).Where(providerOrdersWhere).Where(providerPaidBefore, sql.Named("to", to.AddDate(0, 0, 1)))
	if from != nil {
		q = q.Where(providerPaidFrom, sql.Named("from", from.AddDate(0, 0, 1)))
	}
	var out []banking.ProviderOrder
	if err := q.Order(providerPaidAt + ", so.id").Limit(500).Scan(&out).Error; err != nil {
		return nil, fmt.Errorf("bankingRepo.ProviderOrders: %w", err)
	}
	return out, nil
}

func (r *BankingRepo) LastPayoutBefore(ctx context.Context, providerAccountID, transactionID string, before time.Time) (*time.Time, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var out []time.Time
	if err := tx.Raw(`SELECT MAX(t.booking_date) FROM bank_allocations a JOIN bank_transactions t ON t.id = a.transaction_id
		WHERE a.counter_account_id = ? AND t.id <> ? AND t.booking_date <= ? HAVING MAX(t.booking_date) IS NOT NULL`,
		providerAccountID, transactionID, before.Format(time.DateOnly)).Scan(&out).Error; err != nil {
		return nil, fmt.Errorf("bankingRepo.LastPayoutBefore: %w", err)
	}
	if len(out) == 0 {
		return nil, nil
	}
	d := out[0].UTC()
	return &d, nil
}

func (r *BankingRepo) PaymentFeesAccount(ctx context.Context) (string, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return "", err
	}
	var ids []string
	if err := tx.Raw(`SELECT id FROM ledger_accounts WHERE role = 'payment_fees' LIMIT 1`).Scan(&ids).Error; err != nil {
		return "", fmt.Errorf("bankingRepo.PaymentFeesAccount: %w", err)
	}
	if len(ids) == 0 {
		return "", nil
	}
	return ids[0], nil
}

func (r *BankingRepo) PayoutFee(ctx context.Context, payoutID string) (*banking.Transaction, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []bankTransactionModel
	if err := tx.Select(transactionColumns).Where("payout_of = ?", payoutID).Limit(1).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("bankingRepo.PayoutFee: %w", err)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	t := transactionFromModel(rows[0])
	return &t, nil
}
