package repositories

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/adirkuhn/commerceos/domain/bankfile"
	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

type financialAccountModel struct {
	ID                  string `gorm:"primaryKey;type:uuid;default:gen_random_uuid()"`
	TenantID            string `gorm:"type:uuid"`
	Name                string
	Kind                string
	Provider            string
	IBAN                string `gorm:"column:iban"`
	Currency            string
	Active              bool
	OpeningBalanceMinor int64
	OpeningDate         *time.Time `gorm:"type:date"`
	LedgerAccountID     *string    `gorm:"type:uuid"`
	CreatedAt           time.Time
	UpdatedAt           time.Time
}

func (financialAccountModel) TableName() string { return "financial_accounts" }

type bankTransactionModel struct {
	ID               string     `gorm:"primaryKey;type:uuid;default:gen_random_uuid()"`
	TenantID         string     `gorm:"type:uuid"`
	AccountID        string     `gorm:"type:uuid"`
	BookingDate      time.Time  `gorm:"type:date"`
	ValueDate        *time.Time `gorm:"type:date"`
	AmountMinor      int64
	CounterpartyName string
	CounterpartyIBAN string `gorm:"column:counterparty_iban"`
	Description      string
	BankReference    string
	Source           string
	ImportID         *string `gorm:"type:uuid"`
	DedupeKey        string
	PayoutOf         *string `gorm:"type:uuid"`
	// LinkedMinor is read only: linkedSQL works it out.
	LinkedMinor int64 `gorm:"->;column:linked_minor"`
	// Format and Provider are read only: its import's, where a query
	// joins it.
	Format   string `gorm:"->;column:import_format"`
	Provider string `gorm:"->;column:import_provider"`
	// BookkeepingImport is read only: whether a bookkeeping import's link
	// points at the row, where a query reads it (bookkeepingImportSQL).
	BookkeepingImport bool `gorm:"->;column:bookkeeping_import"`
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

func (bankTransactionModel) TableName() string { return "bank_transactions" }

type bankImportModel struct {
	ID        string `gorm:"primaryKey;type:uuid;default:gen_random_uuid()"`
	TenantID  string `gorm:"type:uuid"`
	AccountID string `gorm:"type:uuid"`
	Format    string
	Provider  *string
	FileName  string
	Added     int
	Skipped   int
	Adopted   int
	CreatedBy *string `gorm:"type:uuid"`
	CreatedAt time.Time
}

func (bankImportModel) TableName() string { return "bank_imports" }

type bankCSVMappingModel struct {
	AccountID          string `gorm:"primaryKey;type:uuid"`
	TenantID           string `gorm:"type:uuid"`
	Delimiter          string
	DecimalComma       bool
	DateFormat         string
	SkipRows           int
	DateColumn         int
	AmountColumn       *int
	DebitColumn        *int
	CreditColumn       *int
	CounterpartyColumn *int
	IBANColumn         *int `gorm:"column:iban_column"`
	DescriptionColumn  *int
	ReferenceColumn    *int
	PayoutColumn       *int
	FeeColumn          *int
	TypeColumn         *int
	UpdatedAt          time.Time
}

func (bankCSVMappingModel) TableName() string { return "bank_csv_mappings" }

// BankingRepo keeps financial accounts and their transactions.
type BankingRepo struct{ db *gorm.DB }

func NewBankingRepo(db *gorm.DB) *BankingRepo { return &BankingRepo{db: db} }

const bankListMax = 200

func (r *BankingRepo) tx(ctx context.Context) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("bankingRepo: operation called outside a transaction")
	}
	return tx.WithContext(ctx), nil
}

func bankingWriteErr(op string, err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch {
		case pgErr.Code == "23505" && pgErr.ConstraintName == "financial_accounts_iban_idx":
			return banking.ErrIBANTaken
		case pgErr.Code == "23503" && strings.Contains(pgErr.ConstraintName, "bank_transactions"):
			return banking.ErrHasTransactions
		}
	}
	return fmt.Errorf("bankingRepo.%s: %w", op, err)
}

// accountSummaryRow names its account field: GORM skips an embedded
// field of an unexported type, which left every column but the sums empty.
type accountSummaryRow struct {
	Account         financialAccountModel `gorm:"embedded"`
	LedgerMinor     *int64
	StatementMinor    int64
	BeforeStartMinor  int64
	OpeningEntryMinor int64
	SinceStartMinor   int64
	Statements      int
	Booked          int
	LastImportAt    *time.Time
}

// summarySQL reads every account's figures (banking.Figures) in one
// statement, each sum through an index on the account:
//   - ledger_minor: the balance of its ledger account, less the entries
//     dated before the books start other than the opening balance and
//     its reversal (before_start, read once); null without a ledger
//     account.
//   - statement_minor: its transactions from its opening date on;
//     before_start_minor the part of them dated before the books start.
//   - opening_entry_minor: what the opening balance entries (and their
//     reversals) put on its ledger account (#327).
//   - since_start_minor: its transactions less the transfers out of it to
//     other accounts (a provider's payouts), from the day its opening
//     balance is dated on: its opening date, else the books' start. An
//     opening date before the books start still counts from that date --
//     the opening balance is what it held then, so what moved since
//     belongs to the balance (#74).
//   - statements / booked: its transactions; the payments booked straight
//     on its ledger account and the transfers to it.
const summarySQL = `WITH before_start AS MATERIALIZED (
		SELECT l.ledger_account_id, SUM(l.amount_minor) AS minor
		FROM bookkeeping_settings bs
		JOIN journal_entries e ON e.tenant_id = bs.tenant_id AND e.entry_date < bs.books_from AND e.entry_date < ?
		JOIN journal_lines l ON l.entry_id = e.id
		LEFT JOIN journal_entries o ON o.id = e.reverses_entry_id
		WHERE e.kind <> 'opening' AND o.kind IS DISTINCT FROM 'opening'
			AND l.ledger_account_id IN (SELECT ledger_account_id FROM financial_accounts WHERE ledger_account_id IS NOT NULL)
		GROUP BY l.ledger_account_id)
	SELECT fa.*,
		CASE WHEN fa.ledger_account_id IS NOT NULL THEN
			COALESCE((SELECT SUM(l.amount_minor) FROM journal_lines l
				WHERE l.tenant_id = fa.tenant_id AND l.ledger_account_id = fa.ledger_account_id), 0)
			- COALESCE((SELECT b.minor FROM before_start b WHERE b.ledger_account_id = fa.ledger_account_id), 0)
		END AS ledger_minor,
		COALESCE(st.statement_minor, 0) AS statement_minor,
		COALESCE(st.before_start_minor, 0) AS before_start_minor,
		CASE WHEN fa.ledger_account_id IS NULL THEN 0 ELSE
			COALESCE((SELECT SUM(l.amount_minor) FROM journal_lines l
				JOIN journal_entries e ON e.id = l.entry_id
				LEFT JOIN journal_entries o ON o.id = e.reverses_entry_id
				WHERE l.tenant_id = fa.tenant_id AND l.ledger_account_id = fa.ledger_account_id
					AND (e.kind = 'opening' OR o.kind = 'opening')), 0) END AS opening_entry_minor,
		COALESCE(st.since_start_minor, 0) - COALESCE(tr.since_start_minor, 0) AS since_start_minor,
		st.n AS statements,
		tr.n + CASE WHEN fa.ledger_account_id IS NULL THEN 0 ELSE
			(SELECT COUNT(*) FROM invoice_payments ip WHERE ip.ledger_account_id = fa.ledger_account_id)
			+ (SELECT COUNT(*) FROM incoming_document_payments dp WHERE dp.ledger_account_id = fa.ledger_account_id) END AS booked,
		(SELECT MAX(i.created_at) FROM bank_imports i WHERE i.account_id = fa.id) AS last_import_at
	FROM financial_accounts fa
	LEFT JOIN bookkeeping_settings bs ON bs.tenant_id = fa.tenant_id
	CROSS JOIN LATERAL (SELECT COALESCE(fa.opening_date, bs.books_from) AS day) since
	CROSS JOIN LATERAL (SELECT COUNT(*) AS n,
			SUM(t.amount_minor) FILTER (WHERE fa.opening_date IS NULL OR t.booking_date >= fa.opening_date) AS statement_minor,
			SUM(t.amount_minor) FILTER (WHERE (fa.opening_date IS NULL OR t.booking_date >= fa.opening_date)
				AND t.booking_date < bs.books_from) AS before_start_minor,
			SUM(t.amount_minor) FILTER (WHERE since.day IS NULL OR t.booking_date >= since.day) AS since_start_minor
		FROM bank_transactions t WHERE t.tenant_id = fa.tenant_id AND t.account_id = fa.id) st
	CROSS JOIN LATERAL (SELECT COUNT(*) AS n,
			SUM(a.amount_minor) FILTER (WHERE since.day IS NULL OR t.booking_date >= since.day) AS since_start_minor
		FROM bank_allocations a JOIN bank_transactions t ON t.id = a.transaction_id
		WHERE a.tenant_id = fa.tenant_id AND a.counter_account_id = fa.id) tr`

func (r *BankingRepo) summaries(tx *gorm.DB, where string, args ...any) ([]banking.Summary, error) {
	// The latest books start, as a value, lets the planner read the few
	// entries before it through the date index (none without a start).
	var start struct{ BooksFrom *time.Time }
	if err := tx.Raw(`SELECT MAX(books_from) AS books_from FROM bookkeeping_settings`).Scan(&start).Error; err != nil {
		return nil, fmt.Errorf("bankingRepo.summaries books start: %w", err)
	}
	q := summarySQL
	if where != "" {
		q += " WHERE " + where
	}
	var rows []accountSummaryRow
	if err := tx.Raw(q+" ORDER BY fa.active DESC, fa.kind, fa.name, fa.id", append([]any{start.BooksFrom}, args...)...).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("bankingRepo.summaries: %w", err)
	}
	out := make([]banking.Summary, len(rows))
	for i, row := range rows {
		out[i] = banking.NewSummary(accountFromModel(row.Account), banking.Figures{LedgerMinor: row.LedgerMinor, StatementMinor: row.StatementMinor,
			BeforeStartMinor: row.BeforeStartMinor, OpeningEntryMinor: row.OpeningEntryMinor,
			SinceStartMinor: row.SinceStartMinor, Statements: row.Statements, Booked: row.Booked}, row.LastImportAt)
	}
	return out, nil
}

func (r *BankingRepo) ListAccounts(ctx context.Context) ([]banking.Summary, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	return r.summaries(tx, "")
}

func (r *BankingRepo) GetAccount(ctx context.Context, id string) (*banking.Summary, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	list, err := r.summaries(tx, "fa.id = ?", id)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, banking.ErrNotFound
	}
	return &list[0], nil
}

func (r *BankingRepo) AccountByIBAN(ctx context.Context, iban string) (*banking.Account, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var m financialAccountModel
	err = tx.Where("iban = ? AND iban <> ''", iban).Take(&m).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("bankingRepo.AccountByIBAN: %w", err)
	}
	a := accountFromModel(m)
	return &a, nil
}

func (r *BankingRepo) CreateAccount(ctx context.Context, a *banking.Account) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	m := accountToModel(a)
	if err := tx.Create(&m).Error; err != nil {
		return bankingWriteErr("CreateAccount", err)
	}
	a.ID = m.ID
	return nil
}

func (r *BankingRepo) UpdateAccount(ctx context.Context, a *banking.Account) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	m := accountToModel(a)
	res := tx.Model(&financialAccountModel{}).Where("id = ?", a.ID).Select("*").Omit("id", "tenant_id", "created_at", "ledger_account_id").Updates(&m)
	if res.Error != nil {
		return bankingWriteErr("UpdateAccount", res.Error)
	}
	if res.RowsAffected == 0 {
		return banking.ErrNotFound
	}
	return nil
}

// DeleteAccount removes an account without transactions, and the ledger
// account made for it (not the chart's own bank or cash account).
func (r *BankingRepo) DeleteAccount(ctx context.Context, id string) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	var m financialAccountModel
	if err := tx.Where("id = ?", id).Take(&m).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return banking.ErrNotFound
		}
		return fmt.Errorf("bankingRepo.DeleteAccount: %w", err)
	}
	if err := tx.Where("account_id = ?", id).Delete(&bankImportModel{}).Error; err != nil {
		return bankingWriteErr("DeleteAccount imports", err)
	}
	if err := tx.Delete(&financialAccountModel{}, "id = ?", id).Error; err != nil {
		return bankingWriteErr("DeleteAccount", err)
	}
	if m.LedgerAccountID != nil {
		if err := tx.Exec(`DELETE FROM ledger_accounts WHERE id = ? AND role = ''`, *m.LedgerAccountID).Error; err != nil {
			return fmt.Errorf("bankingRepo.DeleteAccount ledger: %w", err)
		}
	}
	return nil
}

// HasBookings tells whether journal lines are booked on the ledger account
// made for the account -- the one DeleteAccount removes (no role), whose
// lines would block that delete. The chart's own bank or cash account
// stays, so lines there do not count.
func (r *BankingRepo) HasBookings(ctx context.Context, id string) (bool, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return false, err
	}
	var booked bool
	err = tx.Raw(`SELECT EXISTS (
		SELECT 1 FROM financial_accounts fa
		JOIN ledger_accounts la ON la.id = fa.ledger_account_id AND la.role = ''
		JOIN journal_lines jl ON jl.ledger_account_id = la.id
		WHERE fa.id = ?)`, id).Scan(&booked).Error
	if err != nil {
		return false, fmt.Errorf("bankingRepo.HasBookings: %w", err)
	}
	return booked, nil
}

// Code ranges for the liquid-assets accounts made for financial accounts:
// cash under 1000, everything else under 1100 (the chart's own cash and
// bank accounts).
func ledgerCodeBase(k banking.Kind) int {
	if k == banking.KindCash {
		return 1000
	}
	return 1100
}

func (r *BankingRepo) LinkLedger(ctx context.Context, a *banking.Account) error {
	if a.LedgerAccountID != nil {
		return nil
	}
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	var setUp bool
	if err := tx.Raw(`SELECT EXISTS (SELECT 1 FROM chart_setups)`).Scan(&setUp).Error; err != nil {
		return fmt.Errorf("bankingRepo.LinkLedger chart: %w", err)
	}
	if !setUp {
		return nil
	}
	var id string
	if role := map[banking.Kind]string{banking.KindBank: "bank", banking.KindCash: "cash"}[a.Kind]; role != "" {
		err := tx.Raw(`SELECT la.id FROM ledger_accounts la
			WHERE la.role = ? AND la.type = 'liquid_assets'
			  AND NOT EXISTS (SELECT 1 FROM financial_accounts fa WHERE fa.ledger_account_id = la.id)`, role).Scan(&id).Error
		if err != nil {
			return fmt.Errorf("bankingRepo.LinkLedger role: %w", err)
		}
	}
	if id == "" {
		if id, err = r.newLedgerAccount(tx, a); err != nil {
			return err
		}
	}
	if err := tx.Model(&financialAccountModel{}).Where("id = ?", a.ID).Update("ledger_account_id", id).Error; err != nil {
		return bankingWriteErr("LinkLedger", err)
	}
	a.LedgerAccountID = &id
	return nil
}

// LinkUnlinked books every financial account that has no ledger account
// yet on one (see LinkLedger): those made before the chart was set up,
// or kept through a chart reset.
func (r *BankingRepo) LinkUnlinked(ctx context.Context) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	var rows []financialAccountModel
	if err := tx.Where("ledger_account_id IS NULL").Order("created_at, id").Find(&rows).Error; err != nil {
		return fmt.Errorf("bankingRepo.LinkUnlinked: %w", err)
	}
	for _, m := range rows {
		a := &banking.Account{ID: m.ID, TenantID: m.TenantID, Name: m.Name, Kind: banking.Kind(m.Kind)}
		if err := r.LinkLedger(ctx, a); err != nil {
			return err
		}
	}
	return nil
}

func (r *BankingRepo) newLedgerAccount(tx *gorm.DB, a *banking.Account) (string, error) {
	var codes []string
	if err := tx.Raw(`SELECT code FROM ledger_accounts`).Scan(&codes).Error; err != nil {
		return "", fmt.Errorf("bankingRepo.LinkLedger codes: %w", err)
	}
	taken := make(map[string]bool, len(codes))
	for _, c := range codes {
		taken[c] = true
	}
	base := ledgerCodeBase(a.Kind)
	code := ""
	for n := base + 1; n < base+100; n++ {
		if c := strconv.Itoa(n); !taken[c] {
			code = c
			break
		}
	}
	if code == "" {
		return "", errors.New("bankingRepo.LinkLedger: no free ledger code")
	}
	var id string
	err := tx.Raw(`INSERT INTO ledger_accounts (tenant_id, code, name, type, position)
		VALUES (?, ?, ?, 'liquid_assets', ?) RETURNING id`, a.TenantID, code, a.Name, 0).Scan(&id).Error
	if err != nil {
		return "", fmt.Errorf("bankingRepo.LinkLedger create: %w", err)
	}
	return id, nil
}

func (r *BankingRepo) ListTransactions(ctx context.Context, f banking.Filter) ([]banking.Transaction, int, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, 0, err
	}
	q := ownTenant(ctx, tx.Model(&bankTransactionModel{}))
	if f.State != "" {
		switch f.State {
		case "open":
			q = q.Where("amount_minor <> " + linkedSQL)
		case string(banking.Unmatched):
			q = q.Where(linkedSQL + " = 0")
		case string(banking.Partly):
			q = q.Where(linkedSQL + " NOT IN (0, amount_minor)")
		case string(banking.Matched):
			q = q.Where("amount_minor = " + linkedSQL)
		}
	}
	if f.AccountID != "" {
		q = q.Where("account_id = ?", f.AccountID)
	}
	if f.From != nil {
		q = q.Where("booking_date >= ?", f.From.Format(time.DateOnly))
	}
	if f.To != nil {
		q = q.Where("booking_date <= ?", f.To.Format(time.DateOnly))
	}
	switch f.Direction {
	case "in":
		q = q.Where("amount_minor > 0")
	case "out":
		q = q.Where("amount_minor < 0")
	}
	if s := strings.TrimSpace(f.Text); s != "" {
		like := "%" + escapeLike(s) + "%"
		q = q.Where("counterparty_name ILIKE ? OR description ILIKE ? OR bank_reference ILIKE ? OR counterparty_iban ILIKE ?", like, like, like, like)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("bankingRepo.ListTransactions count: %w", err)
	}
	per := f.PerPage
	if per <= 0 || per > bankListMax {
		per = 50
	}
	page := f.Page
	if page < 1 {
		page = 1
	}
	var rows []bankTransactionModel
	if err := q.Select(transactionColumns).Order("booking_date DESC, created_at DESC, id").Limit(per).Offset((page - 1) * per).Find(&rows).Error; err != nil {
		return nil, 0, fmt.Errorf("bankingRepo.ListTransactions: %w", err)
	}
	out := make([]banking.Transaction, len(rows))
	for i, m := range rows {
		out[i] = transactionFromModel(m)
	}
	return out, int(total), nil
}

func (r *BankingRepo) GetTransaction(ctx context.Context, id string) (*banking.Transaction, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var m bankTransactionModel
	if err := tx.Select(transactionColumns).Where("id = ?", id).Take(&m).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, banking.ErrTransactionNotFound
		}
		return nil, fmt.Errorf("bankingRepo.GetTransaction: %w", err)
	}
	t := transactionFromModel(m)
	return &t, nil
}

func (r *BankingRepo) CreateTransaction(ctx context.Context, t *banking.Transaction) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	m := transactionToModel(t)
	if err := tx.Create(&m).Error; err != nil {
		return bankingWriteErr("CreateTransaction", err)
	}
	t.ID = m.ID
	return nil
}

func (r *BankingRepo) UpdateTransaction(ctx context.Context, t *banking.Transaction) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	res := tx.Model(&bankTransactionModel{}).Where("id = ? AND source = 'manual'", t.ID).Updates(map[string]any{
		"booking_date": t.BookingDate, "amount_minor": t.AmountMinor, "counterparty_name": t.CounterpartyName,
		"counterparty_iban": t.CounterpartyIBAN, "description": t.Description, "updated_at": t.UpdatedAt,
	})
	if res.Error != nil {
		return bankingWriteErr("UpdateTransaction", res.Error)
	}
	if res.RowsAffected == 0 {
		return banking.ErrTransactionNotFound
	}
	return nil
}

func (r *BankingRepo) DeleteTransaction(ctx context.Context, id string) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	res := tx.Where("id = ? AND source = 'manual'", id).Delete(&bankTransactionModel{})
	if res.Error != nil {
		return bankingWriteErr("DeleteTransaction", res.Error)
	}
	if res.RowsAffected == 0 {
		return banking.ErrTransactionNotFound
	}
	return nil
}

func (r *BankingRepo) AddImported(ctx context.Context, imp *banking.Import, ts []banking.Transaction, adopt []banking.Adoption) ([]banking.Transaction, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	im := bankImportModel{TenantID: imp.TenantID, AccountID: imp.AccountID, Format: imp.Format, Provider: providerOrNil(imp.Provider), FileName: imp.FileName, CreatedBy: imp.CreatedBy, CreatedAt: imp.CreatedAt}
	if err := tx.Create(&im).Error; err != nil {
		return nil, bankingWriteErr("AddImported import", err)
	}
	imp.ID = im.ID
	adopted, err := r.adopt(tx, imp, adopt)
	if err != nil {
		return nil, err
	}
	added := 0
	if len(ts) > 0 {
		rows := make([]bankTransactionModel, len(ts))
		for i := range ts {
			ts[i].ImportID = &im.ID
			rows[i] = transactionToModel(&ts[i])
		}
		res := tx.Clauses(clause.OnConflict{
			Columns:     []clause.Column{{Name: "account_id"}, {Name: "dedupe_key"}},
			TargetWhere: clause.Where{Exprs: []clause.Expression{clause.Expr{SQL: "dedupe_key <> ''"}}},
			DoNothing:   true,
		}).CreateInBatches(&rows, 500)
		if res.Error != nil {
			return nil, bankingWriteErr("AddImported transactions", res.Error)
		}
		added = int(res.RowsAffected)
	}
	imp.Added, imp.Adopted = added, adopted
	imp.Skipped += len(ts) - added + len(adopt) - adopted
	if err := tx.Model(&bankImportModel{}).Where("id = ?", im.ID).
		Updates(map[string]any{"added": imp.Added, "skipped": imp.Skipped, "adopted": imp.Adopted}).Error; err != nil {
		return nil, fmt.Errorf("bankingRepo.AddImported counts: %w", err)
	}
	// A row already on the account keeps its own import, so the rows of
	// this import are exactly the ones added.
	var rows []bankTransactionModel
	if err := tx.Select(transactionColumns).Where("import_id = ?", im.ID).Order("booking_date, id").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("bankingRepo.AddImported read: %w", err)
	}
	out := make([]banking.Transaction, len(rows))
	for i, m := range rows {
		out[i] = transactionFromModel(m)
	}
	return out, nil
}

func (r *BankingRepo) ListImports(ctx context.Context, accountID string, limit int) ([]banking.Import, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []bankImportModel
	if err := tx.Where("account_id = ?", accountID).Order("created_at DESC, id").Limit(limit).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("bankingRepo.ListImports: %w", err)
	}
	out := make([]banking.Import, len(rows))
	for i, m := range rows {
		out[i] = banking.Import{ID: m.ID, TenantID: m.TenantID, AccountID: m.AccountID, Format: m.Format, Provider: providerOf(m.Provider), FileName: m.FileName,
			Added: m.Added, Skipped: m.Skipped, Adopted: m.Adopted, CreatedBy: m.CreatedBy, CreatedAt: m.CreatedAt}
	}
	return out, nil
}

func (r *BankingRepo) GetImport(ctx context.Context, id string) (*banking.Import, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var m bankImportModel
	if err := tx.Where("id = ?", id).Take(&m).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, banking.ErrImportNotFound
		}
		return nil, fmt.Errorf("bankingRepo.GetImport: %w", err)
	}
	return &banking.Import{ID: m.ID, TenantID: m.TenantID, AccountID: m.AccountID, Format: m.Format, Provider: providerOf(m.Provider), FileName: m.FileName,
		Added: m.Added, Skipped: m.Skipped, Adopted: m.Adopted, CreatedBy: m.CreatedBy, CreatedAt: m.CreatedAt}, nil
}

func (r *BankingRepo) DeleteImport(ctx context.Context, id string) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	var used int64
	if err := tx.Model(&bankTransactionModel{}).Where("import_id = ? AND "+linkedSQL+" <> 0", id).Count(&used).Error; err != nil {
		return fmt.Errorf("bankingRepo.DeleteImport: %w", err)
	}
	if used > 0 {
		return banking.ErrImportInUse
	}
	if err := tx.Where("import_id = ?", id).Delete(&bankTransactionModel{}).Error; err != nil {
		return fmt.Errorf("bankingRepo.DeleteImport transactions: %w", err)
	}
	res := tx.Where("id = ?", id).Delete(&bankImportModel{})
	if res.Error != nil {
		return fmt.Errorf("bankingRepo.DeleteImport: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return banking.ErrImportNotFound
	}
	return nil
}

func (r *BankingRepo) Mapping(ctx context.Context, accountID string) (*bankfile.CSVMapping, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var m bankCSVMappingModel
	err = tx.Where("account_id = ?", accountID).Take(&m).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("bankingRepo.Mapping: %w", err)
	}
	delim := ','
	if rs := []rune(m.Delimiter); len(rs) == 1 {
		delim = rs[0]
	}
	return &bankfile.CSVMapping{Delimiter: delim, DecimalComma: m.DecimalComma, DateFormat: m.DateFormat, SkipRows: m.SkipRows,
		Date: m.DateColumn, Amount: m.AmountColumn, Debit: m.DebitColumn, Credit: m.CreditColumn, Counterparty: m.CounterpartyColumn,
		IBAN: m.IBANColumn, Description: m.DescriptionColumn, Reference: m.ReferenceColumn, Payout: m.PayoutColumn, Fee: m.FeeColumn,
		Type: m.TypeColumn}, nil
}

func (r *BankingRepo) SaveMapping(ctx context.Context, accountID string, c bankfile.CSVMapping) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	var tenantID string
	if err := tx.Raw(`SELECT tenant_id FROM financial_accounts WHERE id = ?`, accountID).Scan(&tenantID).Error; err != nil {
		return fmt.Errorf("bankingRepo.SaveMapping: %w", err)
	}
	if tenantID == "" {
		return banking.ErrNotFound
	}
	m := bankCSVMappingModel{AccountID: accountID, TenantID: tenantID, Delimiter: string(c.Delimiter), DecimalComma: c.DecimalComma,
		DateFormat: c.DateFormat, SkipRows: c.SkipRows, DateColumn: c.Date, AmountColumn: c.Amount, DebitColumn: c.Debit,
		CreditColumn: c.Credit, CounterpartyColumn: c.Counterparty, IBANColumn: c.IBAN, DescriptionColumn: c.Description,
		ReferenceColumn: c.Reference, PayoutColumn: c.Payout, FeeColumn: c.Fee, TypeColumn: c.Type, UpdatedAt: time.Now().UTC()}
	if err := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "account_id"}}, UpdateAll: true}).Create(&m).Error; err != nil {
		return fmt.Errorf("bankingRepo.SaveMapping: %w", err)
	}
	return nil
}

func accountToModel(a *banking.Account) financialAccountModel {
	return financialAccountModel{ID: a.ID, TenantID: a.TenantID, Name: a.Name, Kind: string(a.Kind), Provider: string(a.Provider),
		IBAN: a.IBAN, Currency: a.Currency, Active: a.Active, OpeningBalanceMinor: a.OpeningBalanceMinor, OpeningDate: a.OpeningDate,
		LedgerAccountID: a.LedgerAccountID, CreatedAt: a.CreatedAt, UpdatedAt: a.UpdatedAt}
}

func accountFromModel(m financialAccountModel) banking.Account {
	return banking.Account{ID: m.ID, TenantID: m.TenantID, Name: m.Name, Kind: banking.Kind(m.Kind), Provider: banking.Provider(m.Provider),
		IBAN: m.IBAN, Currency: m.Currency, Active: m.Active, OpeningBalanceMinor: m.OpeningBalanceMinor, OpeningDate: m.OpeningDate,
		LedgerAccountID: m.LedgerAccountID, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt}
}

func transactionToModel(t *banking.Transaction) bankTransactionModel {
	return bankTransactionModel{ID: t.ID, TenantID: t.TenantID, AccountID: t.AccountID, BookingDate: t.BookingDate, ValueDate: t.ValueDate,
		AmountMinor: t.AmountMinor, CounterpartyName: t.CounterpartyName, CounterpartyIBAN: t.CounterpartyIBAN, Description: t.Description,
		BankReference: t.BankReference, Source: string(t.Source), ImportID: t.ImportID, DedupeKey: t.DedupeKey, PayoutOf: t.PayoutOf,
		CreatedAt: t.CreatedAt, UpdatedAt: t.UpdatedAt}
}

func transactionFromModel(m bankTransactionModel) banking.Transaction {
	return banking.Transaction{ID: m.ID, TenantID: m.TenantID, AccountID: m.AccountID, BookingDate: m.BookingDate, ValueDate: m.ValueDate,
		AmountMinor: m.AmountMinor, CounterpartyName: m.CounterpartyName, CounterpartyIBAN: m.CounterpartyIBAN, Description: m.Description,
		BankReference: m.BankReference, Source: banking.Source(m.Source), ImportID: m.ImportID, DedupeKey: m.DedupeKey, PayoutOf: m.PayoutOf, LinkedMinor: m.LinkedMinor,
		Format: m.Format, Provider: banking.FeedProvider(m.Provider), BookkeepingImport: m.BookkeepingImport, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt}
}

// providerOrNil stores no provider ("", a file's import) as NULL.
func providerOrNil(p banking.FeedProvider) *string {
	if p == "" {
		return nil
	}
	s := string(p)
	return &s
}

func providerOf(p *string) banking.FeedProvider {
	if p == nil {
		return ""
	}
	return banking.FeedProvider(*p)
}
