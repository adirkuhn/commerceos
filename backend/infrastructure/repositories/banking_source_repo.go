package repositories

import (
	"context"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/adirkuhn/commerceos/domain/banking"
)

// The bank transaction sources part of BankingRepo: the keys other
// sources gave a row they adopted, the rows a source could adopt, and
// merging a row stored twice (banking.SourceRepository), plus the
// balances a bank reports (banking.BalanceRepository).

var (
	_ banking.SourceRepository  = (*BankingRepo)(nil)
	_ banking.BalanceRepository = (*BankingRepo)(nil)
)

type bankTransactionSourceModel struct {
	TenantID      string `gorm:"type:uuid"`
	AccountID     string `gorm:"primaryKey;type:uuid"`
	TransactionID string `gorm:"type:uuid"`
	Source        string
	DedupeKey     string  `gorm:"primaryKey"`
	ImportID      *string `gorm:"type:uuid"`
	CreatedAt     time.Time
}

func (bankTransactionSourceModel) TableName() string { return "bank_transaction_sources" }

// importLinkTransaction is the kind of a bookkeeping import's link from
// its bank transaction to the row here.
const importLinkTransaction = "financial_mutation"

// keyChunk bounds the keys of one lookup.
const keyChunk = 1000

// adopt gives each adopted row the incoming key (and the bank's reference
// when it had none), and returns how many it gave a key: a key some row
// took meanwhile is skipped.
func (r *BankingRepo) adopt(tx *gorm.DB, imp *banking.Import, adopt []banking.Adoption) (int, error) {
	if len(adopt) == 0 {
		return 0, nil
	}
	rows := make([]bankTransactionSourceModel, len(adopt))
	var values []string
	var args []any
	for i, a := range adopt {
		rows[i] = bankTransactionSourceModel{TenantID: imp.TenantID, AccountID: imp.AccountID, TransactionID: a.TransactionID,
			Source: string(a.Incoming.Source), DedupeKey: a.Incoming.DedupeKey, ImportID: &imp.ID, CreatedAt: imp.CreatedAt}
		if a.Incoming.BankReference != "" {
			values = append(values, "(?::uuid, ?)")
			args = append(args, a.TransactionID, a.Incoming.BankReference)
		}
	}
	res := tx.Clauses(clause.OnConflict{DoNothing: true}).CreateInBatches(&rows, 500)
	if res.Error != nil {
		return 0, fmt.Errorf("bankingRepo.adopt: %w", res.Error)
	}
	if len(values) > 0 {
		if err := tx.Exec(`UPDATE bank_transactions t SET bank_reference = v.ref
			FROM (VALUES `+strings.Join(values, ", ")+`) AS v(id, ref)
			WHERE t.id = v.id AND t.bank_reference = ''`, args...).Error; err != nil {
			return 0, fmt.Errorf("bankingRepo.adopt reference: %w", err)
		}
	}
	return int(res.RowsAffected), nil
}

func (r *BankingRepo) KnownKeys(ctx context.Context, accountID string, keys []string) (map[string]bool, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for start := 0; start < len(keys); start += keyChunk {
		chunk := keys[start:min(start+keyChunk, len(keys))]
		var found []string
		if err := tx.Raw(`SELECT dedupe_key FROM bank_transactions WHERE account_id = ? AND dedupe_key IN ?
			UNION SELECT dedupe_key FROM bank_transaction_sources WHERE account_id = ? AND dedupe_key IN ?`,
			accountID, chunk, accountID, chunk).Scan(&found).Error; err != nil {
			return nil, fmt.Errorf("bankingRepo.KnownKeys: %w", err)
		}
		for _, k := range found {
			out[k] = true
		}
	}
	return out, nil
}

func (r *BankingRepo) Unclaimed(ctx context.Context, accountID string, feed banking.Transaction, from, to time.Time) ([]banking.Transaction, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	// A statement file's feed is its format, a live connection's its
	// provider: another format's or provider's rows are another feed's,
	// and so are the keys it left (see banking.SameFeed).
	q := tx.Table("bank_transactions t").Select("t.*, COALESCE(i.format, '') AS import_format, COALESCE(i.provider, '') AS import_provider").
		Joins("LEFT JOIN bank_imports i ON i.id = t.import_id").
		Where(`t.account_id = ? AND t.booking_date BETWEEN ? AND ? AND t.payout_of IS NULL
			AND NOT (t.source = ? AND `+sameFeedSQL("t", "i")+`)
			AND NOT EXISTS (SELECT 1 FROM bank_transaction_sources s LEFT JOIN bank_imports si ON si.id = s.import_id
				WHERE s.transaction_id = t.id AND s.source = ? AND `+sameFeedSQL("s", "si")+`)`,
			accountID, from.Format(time.DateOnly), to.Format(time.DateOnly),
			string(feed.Source), feed.Format, providerOrNil(feed.Provider),
			string(feed.Source), feed.Format, providerOrNil(feed.Provider))
	if feed.Source == banking.SourceManual {
		// A bookkeeping import's rows are typed in; the key it gives a row
		// it adopts is its own link to it. It adopts only rows a statement
		// or a connection brought: a row typed by hand is left to the
		// duplicates list to propose (SuspectRows).
		q = q.Where(`NOT EXISTS (SELECT 1 FROM moneybird_import_links l
			WHERE l.tenant_id = t.tenant_id AND l.kind = ? AND l.target_id = t.id::text)`, importLinkTransaction)
	}
	var rows []bankTransactionModel
	if err := q.Order("t.booking_date, t.created_at, t.id").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("bankingRepo.Unclaimed: %w", err)
	}
	out := transactionsFromModels(rows)
	return out, nil
}

// sameFeedSQL is banking.SameFeed for a row (or source key) of the
// incoming feed's source, row being its source column and imp its import:
// a file's of the same format, a live connection's of the same provider
// (one read before providers were recorded is another feed). It takes the
// feed's format and provider (NULL for none) as arguments.
func sameFeedSQL(row, imp string) string {
	return `(` + row + `.source <> 'file' OR ` + imp + `.format IS NOT DISTINCT FROM ?::text)
		AND (` + row + `.source <> 'api' OR ` + imp + `.provider IS NOT DISTINCT FROM ?::text)`
}

// bookkeepingImportSQL tells whether a bookkeeping import's link points
// at the row t (through moneybird_import_links_target_idx): of the rows
// typed in, those an import brought are another feed than those typed by
// hand (banking.SameFeed).
func bookkeepingImportSQL(t string) string {
	return `EXISTS (SELECT 1 FROM moneybird_import_links l
		WHERE l.tenant_id = ` + t + `.tenant_id AND l.kind = '` + importLinkTransaction + `' AND l.target_id = ` + t + `.id::text)`
}

func (r *BankingRepo) SuspectRows(ctx context.Context, accountID string) ([]banking.Transaction, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	// Another feed's row (see banking.SameFeed): another source, another
	// file format, another connection provider, a typed row against one a
	// bookkeeping import brought.
	var rows []bankTransactionModel
	if err := tx.Select(transactionColumns+", COALESCE(i.format, '') AS import_format, COALESCE(i.provider, '') AS import_provider, "+
		bookkeepingImportSQL("bank_transactions")+" AS bookkeeping_import").
		Joins("LEFT JOIN bank_imports i ON i.id = bank_transactions.import_id").
		Where(`bank_transactions.account_id = ? AND bank_transactions.payout_of IS NULL AND EXISTS (
			SELECT 1 FROM bank_transactions o LEFT JOIN bank_imports oi ON oi.id = o.import_id
			WHERE o.tenant_id = bank_transactions.tenant_id AND o.account_id = bank_transactions.account_id
			  AND o.booking_date BETWEEN bank_transactions.booking_date - ?::int AND bank_transactions.booking_date + ?::int
			  AND o.amount_minor = bank_transactions.amount_minor AND o.payout_of IS NULL
			  AND (o.source <> bank_transactions.source
			    OR (o.source = 'file' AND oi.format IS DISTINCT FROM i.format)
			    OR (o.source = 'api' AND oi.provider IS DISTINCT FROM i.provider)
			    OR (o.source = 'manual' AND `+bookkeepingImportSQL("o")+` <> `+bookkeepingImportSQL("bank_transactions")+`)))`,
			accountID, banking.MatchDays, banking.MatchDays).
		Order("bank_transactions.booking_date, bank_transactions.created_at, bank_transactions.id").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("bankingRepo.SuspectRows: %w", err)
	}
	return transactionsFromModels(rows), nil
}

func (r *BankingRepo) Merge(ctx context.Context, keep, drop banking.Transaction) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	steps := []struct {
		name, sql string
		args      []any
	}{
		{"invoice payments", `UPDATE invoice_payments SET bank_transaction_id = ? WHERE bank_transaction_id = ?`, []any{keep.ID, drop.ID}},
		{"incoming payments", `UPDATE incoming_document_payments SET bank_transaction_id = ? WHERE bank_transaction_id = ?`, []any{keep.ID, drop.ID}},
		{"allocations", `UPDATE bank_allocations SET transaction_id = ? WHERE transaction_id = ?`, []any{keep.ID, drop.ID}},
		{"provider fee", `UPDATE bank_transactions SET payout_of = ? WHERE payout_of = ?`, []any{keep.ID, drop.ID}},
		// What a bookkeeping import's record became here: a uuid names one
		// row whatever the link's kind.
		{"import links", `UPDATE moneybird_import_links SET target_id = ? WHERE target_id = ?`, []any{keep.ID, drop.ID}},
		{"source keys", `UPDATE bank_transaction_sources SET transaction_id = ? WHERE transaction_id = ?`, []any{keep.ID, drop.ID}},
		{"reference", `UPDATE bank_transactions SET bank_reference = CASE WHEN bank_reference = '' THEN ? ELSE bank_reference END,
			updated_at = NOW() WHERE id = ?`, []any{drop.BankReference, keep.ID}},
	}
	for _, s := range steps {
		if err := tx.Exec(s.sql, s.args...).Error; err != nil {
			return bankingWriteErr("Merge "+s.name, err)
		}
	}
	res := tx.Exec(`DELETE FROM bank_transactions WHERE id = ?`, drop.ID)
	if res.Error != nil {
		return bankingWriteErr("Merge delete", res.Error)
	}
	if res.RowsAffected == 0 {
		return banking.ErrTransactionNotFound
	}
	// The removed row's own key stays with the account, on the row kept,
	// so the source that brought it skips it next time.
	if drop.DedupeKey != "" && drop.Source != banking.SourceManual {
		m := bankTransactionSourceModel{TenantID: keep.TenantID, AccountID: keep.AccountID, TransactionID: keep.ID,
			Source: string(drop.Source), DedupeKey: drop.DedupeKey, ImportID: drop.ImportID, CreatedAt: time.Now().UTC()}
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&m).Error; err != nil {
			return bankingWriteErr("Merge key", err)
		}
	}
	return nil
}

func (r *BankingRepo) Span(ctx context.Context, accountID string) (banking.Span, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return banking.Span{}, err
	}
	var row struct {
		First, Last *time.Time
		Count       int
	}
	if err := tx.Raw(`SELECT MIN(booking_date) AS first, MAX(booking_date) AS last, COUNT(*) AS count
		FROM bank_transactions WHERE account_id = ?`, accountID).Scan(&row).Error; err != nil {
		return banking.Span{}, fmt.Errorf("bankingRepo.Span: %w", err)
	}
	return banking.Span{First: datePtr(row.First), Last: datePtr(row.Last), Count: row.Count}, nil
}

func (r *BankingRepo) SaveReportedBalance(ctx context.Context, accountID string, b banking.ReportedBalance) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	if err := tx.Exec(`UPDATE bank_connection_accounts SET reported_balance_minor = ?, reported_balance_on = ?, reported_balance_types = NULL WHERE account_id = ?`,
		b.AmountMinor, b.On.Format(time.DateOnly), accountID).Error; err != nil {
		return fmt.Errorf("bankingRepo.SaveReportedBalance: %w", err)
	}
	return nil
}

func (r *BankingRepo) ReportedBalance(ctx context.Context, accountID string) (*banking.ReportedBalance, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []struct {
		ReportedBalanceMinor int64
		ReportedBalanceOn    time.Time
	}
	if err := tx.Raw(`SELECT reported_balance_minor, reported_balance_on FROM bank_connection_accounts
		WHERE account_id = ? AND reported_balance_on IS NOT NULL`, accountID).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("bankingRepo.ReportedBalance: %w", err)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return &banking.ReportedBalance{AmountMinor: rows[0].ReportedBalanceMinor, On: *datePtr(&rows[0].ReportedBalanceOn)}, nil
}

func (r *BankingRepo) SaveUnusableBalance(ctx context.Context, accountID string, types []string) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	if err := tx.Exec(`UPDATE bank_connection_accounts SET reported_balance_minor = NULL, reported_balance_on = NULL, reported_balance_types = ?
		WHERE account_id = ?`, strings.Join(types, ","), accountID).Error; err != nil {
		return fmt.Errorf("bankingRepo.SaveUnusableBalance: %w", err)
	}
	return nil
}

func (r *BankingRepo) UnusableBalanceTypes(ctx context.Context, accountID string) ([]string, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []string
	if err := tx.Raw(`SELECT reported_balance_types FROM bank_connection_accounts
		WHERE account_id = ? AND reported_balance_types IS NOT NULL AND reported_balance_types <> ''`, accountID).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("bankingRepo.UnusableBalanceTypes: %w", err)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return strings.Split(rows[0], ","), nil
}

func (r *BankingRepo) StatementBalance(ctx context.Context, accountID string, on time.Time) (int64, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return 0, err
	}
	var out []int64
	if err := tx.Raw(`SELECT fa.opening_balance_minor + COALESCE((SELECT SUM(t.amount_minor) FROM bank_transactions t
			WHERE t.account_id = fa.id AND t.booking_date <= ?), 0)
		FROM financial_accounts fa WHERE fa.id = ?`, on.Format(time.DateOnly), accountID).Scan(&out).Error; err != nil {
		return 0, fmt.Errorf("bankingRepo.StatementBalance: %w", err)
	}
	if len(out) == 0 {
		return 0, banking.ErrNotFound
	}
	return out[0], nil
}

func transactionsFromModels(rows []bankTransactionModel) []banking.Transaction {
	out := make([]banking.Transaction, len(rows))
	for i, m := range rows {
		out[i] = transactionFromModel(m)
	}
	return out
}
