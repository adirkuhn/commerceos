package repositories

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/domain/journal"
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/domain/periods"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

type journalEntryModel struct {
	ID              string `gorm:"primaryKey;type:uuid;default:gen_random_uuid()"`
	TenantID        string `gorm:"type:uuid"`
	Kind            string
	EntryDate       time.Time `gorm:"type:date"`
	Description     string
	SourceType      *string
	SourceID        *string `gorm:"type:uuid"`
	SourceVersion   *int
	DocumentDate    *time.Time `gorm:"type:date"`
	ReversesEntryID *string    `gorm:"type:uuid"`
	CreatedAt       time.Time
}

func (journalEntryModel) TableName() string { return "journal_entries" }

type journalLineModel struct {
	ID              string `gorm:"primaryKey;type:uuid;default:gen_random_uuid()"`
	TenantID        string `gorm:"type:uuid"`
	EntryID         string `gorm:"type:uuid"`
	Position        int
	LedgerAccountID string `gorm:"type:uuid"`
	AmountMinor     int64
	Description     string
	VATCodeID       *string `gorm:"type:uuid"`
	CustomerID      *string `gorm:"type:uuid"`
	SupplierID      *string `gorm:"type:uuid"`
	// ForeignCurrency and ForeignAmountMinor are NULL for a line in the
	// shop's own currency.
	ForeignCurrency    *string
	ForeignAmountMinor *int64
}

func (journalLineModel) TableName() string { return "journal_lines" }

// journalEntryRow is an entry with the id of its reversal. Its fields are
// spelled out: GORM does not fill an embedded unexported struct.
type journalEntryRow struct {
	ID              string
	TenantID        string
	Kind            string
	EntryDate       time.Time
	Description     string
	SourceType      *string
	SourceID        *string
	SourceVersion   *int
	DocumentDate    *time.Time
	ReversesEntryID *string
	CreatedAt       time.Time
	ReversedBy      *string
	SourceParent    *string
	// The filed VAT period the document date falls in, if any.
	CorrectsPeriodID    *string
	CorrectsPeriodStart *time.Time
	CorrectsPeriodEnd   *time.Time
}

// JournalRepo stores journal entries and answers the journal's reports;
// RLS scopes everything to the tenant in ctx.
type JournalRepo struct{ db *gorm.DB }

func NewJournalRepo(db *gorm.DB) *JournalRepo { return &JournalRepo{db: db} }

func (r *JournalRepo) tx(ctx context.Context) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("journalRepo: operation called outside a transaction")
	}
	return tx.WithContext(ctx), nil
}

func journalWriteErr(op string, err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch {
		case pgErr.Code == "23505" && pgErr.ConstraintName == "journal_entries_reverses_idx":
			return journal.ErrAlreadyReversed
		case pgErr.Code == "23503" && strings.Contains(pgErr.ConstraintName, "ledger_account"):
			return journal.ErrUnknownAccount
		case strings.HasPrefix(pgErr.Message, "UNBALANCED_ENTRY"):
			return journal.ErrUnbalanced
		case strings.HasPrefix(pgErr.Message, "JOURNAL_APPEND_ONLY"):
			return journal.ErrAppendOnly
		case strings.HasPrefix(pgErr.Message, "PERIOD_LOCKED"):
			return periods.ErrLocked
		case strings.HasPrefix(pgErr.Message, "BEFORE_BOOKS_START"):
			return periods.ErrBeforeBooks
		}
	}
	return fmt.Errorf("journalRepo.%s: %w", op, err)
}

// balanceTriggers are checked at commit; Insert checks them at once so a
// bad entry fails here, then defers them again for the next entry.
const balanceTriggers = "journal_entries_balanced, journal_lines_balanced"

func (r *JournalRepo) Insert(ctx context.Context, e *journal.Entry) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	m := journalEntryModel{TenantID: e.TenantID, Kind: string(e.Kind), EntryDate: e.Date, Description: e.Description, CreatedAt: e.CreatedAt}
	if e.Source != nil {
		m.SourceType, m.SourceID, m.SourceVersion = &e.Source.Type, &e.Source.ID, &e.Source.Version
	}
	if e.ReversesID != "" {
		m.ReversesEntryID = &e.ReversesID
	}
	if !e.DocumentDate.IsZero() {
		d := e.DocumentDate
		m.DocumentDate = &d
	}
	if err := tx.Create(&m).Error; err != nil {
		return journalWriteErr("Insert", err)
	}
	lines := make([]journalLineModel, len(e.Lines))
	for i, l := range e.Lines {
		lines[i] = journalLineModel{TenantID: e.TenantID, EntryID: m.ID, Position: l.Position, LedgerAccountID: l.AccountID,
			AmountMinor: l.AmountMinor, Description: l.Description, VATCodeID: l.VATCodeID, CustomerID: l.CustomerID, SupplierID: l.SupplierID}
		if l.ForeignCurrency != "" {
			cur, amount := l.ForeignCurrency, l.ForeignAmountMinor
			lines[i].ForeignCurrency, lines[i].ForeignAmountMinor = &cur, &amount
		}
	}
	if len(lines) > 0 {
		if err := tx.Create(&lines).Error; err != nil {
			return journalWriteErr("Insert lines", err)
		}
	}
	if err := tx.Exec("SET CONSTRAINTS " + balanceTriggers + " IMMEDIATE").Error; err != nil {
		return journalWriteErr("Insert check", err)
	}
	if err := tx.Exec("SET CONSTRAINTS " + balanceTriggers + " DEFERRED").Error; err != nil {
		return journalWriteErr("Insert defer", err)
	}
	e.ID = m.ID
	for i := range e.Lines {
		e.Lines[i].ID = lines[i].ID
	}
	return nil
}

const reversedBySQL = `(SELECT r.id FROM journal_entries r WHERE r.reverses_entry_id = journal_entries.id) AS reversed_by,
	CASE journal_entries.source_type
		WHEN 'invoice_payment' THEN (SELECT p.invoice_id::text FROM invoice_payments p WHERE p.id = journal_entries.source_id)
		WHEN 'incoming_payment' THEN (SELECT p.document_id::text FROM incoming_document_payments p WHERE p.id = journal_entries.source_id)
		WHEN 'bank_transaction' THEN (SELECT t.account_id::text FROM bank_transactions t WHERE t.id = journal_entries.source_id)
		WHEN 'asset_depreciation' THEN (SELECT m.asset_id::text FROM fixed_asset_months m WHERE m.id = journal_entries.source_id)
	END AS source_parent,
	(SELECT v.id::text FROM vat_periods v WHERE v.tenant_id = journal_entries.tenant_id AND v.filed_at IS NOT NULL
		AND journal_entries.document_date BETWEEN v.start_date AND v.end_date LIMIT 1) AS corrects_period_id,
	(SELECT v.start_date FROM vat_periods v WHERE v.tenant_id = journal_entries.tenant_id AND v.filed_at IS NOT NULL
		AND journal_entries.document_date BETWEEN v.start_date AND v.end_date LIMIT 1) AS corrects_period_start,
	(SELECT v.end_date FROM vat_periods v WHERE v.tenant_id = journal_entries.tenant_id AND v.filed_at IS NOT NULL
		AND journal_entries.document_date BETWEEN v.start_date AND v.end_date LIMIT 1) AS corrects_period_end`

func notFoundOr(op string, err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return journal.ErrNotFound
	}
	return fmt.Errorf("journalRepo.%s: %w", op, err)
}

func (r *JournalRepo) Get(ctx context.Context, id string) (*journal.Entry, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := uuid.Parse(id); err != nil {
		return nil, journal.ErrNotFound
	}
	var rows []journalEntryRow
	if err := tx.Table("journal_entries").Select("journal_entries.*, "+reversedBySQL).Where("id = ?", id).Scan(&rows).Error; err != nil {
		return nil, notFoundOr("Get", err)
	}
	if len(rows) == 0 {
		return nil, journal.ErrNotFound
	}
	out, err := r.withLines(tx, rows)
	if err != nil {
		return nil, err
	}
	return &out[0], nil
}

func (r *JournalRepo) withLines(tx *gorm.DB, rows []journalEntryRow) ([]journal.Entry, error) {
	out := make([]journal.Entry, len(rows))
	if len(rows) == 0 {
		return out, nil
	}
	ids := make([]string, len(rows))
	at := make(map[string]int, len(rows))
	for i, m := range rows {
		ids[i] = m.ID
		at[m.ID] = i
		e := journal.Entry{ID: m.ID, TenantID: m.TenantID, Kind: journal.Kind(m.Kind), Date: m.EntryDate.UTC(),
			Description: m.Description, CreatedAt: m.CreatedAt, Lines: []journal.Line{}}
		if m.SourceType != nil && m.SourceID != nil && m.SourceVersion != nil {
			e.Source = &journal.Source{Type: *m.SourceType, ID: *m.SourceID, Version: *m.SourceVersion}
			if m.SourceParent != nil {
				e.Source.ParentID = *m.SourceParent
			}
		}
		if m.ReversesEntryID != nil {
			e.ReversesID = *m.ReversesEntryID
		}
		if m.ReversedBy != nil {
			e.ReversedByID = *m.ReversedBy
		}
		if m.DocumentDate != nil {
			e.DocumentDate = calendarDay(*m.DocumentDate)
		}
		if m.CorrectsPeriodID != nil && m.CorrectsPeriodStart != nil && m.CorrectsPeriodEnd != nil {
			e.CorrectsVATPeriod = &journal.PeriodRef{ID: *m.CorrectsPeriodID, Start: calendarDay(*m.CorrectsPeriodStart), End: calendarDay(*m.CorrectsPeriodEnd)}
		}
		out[i] = e
	}
	var lines []journalLineModel
	if err := tx.Where("entry_id IN ?", ids).Order("entry_id, position").Find(&lines).Error; err != nil {
		return nil, fmt.Errorf("journalRepo.lines: %w", err)
	}
	for _, l := range lines {
		e := &out[at[l.EntryID]]
		line := journal.Line{ID: l.ID, Position: l.Position, AccountID: l.LedgerAccountID,
			AmountMinor: l.AmountMinor, Description: l.Description, VATCodeID: l.VATCodeID, CustomerID: l.CustomerID, SupplierID: l.SupplierID}
		if l.ForeignCurrency != nil && l.ForeignAmountMinor != nil {
			line.ForeignCurrency, line.ForeignAmountMinor = *l.ForeignCurrency, *l.ForeignAmountMinor
		}
		e.Lines = append(e.Lines, line)
	}
	return out, nil
}

func (r *JournalRepo) FindBySource(ctx context.Context, src journal.Source) (*journal.Entry, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var ids []string
	if err := tx.Table("journal_entries").Where("source_type = ? AND source_id = ? AND source_version = ?", src.Type, src.ID, src.Version).
		Pluck("id", &ids).Error; err != nil {
		return nil, fmt.Errorf("journalRepo.FindBySource: %w", err)
	}
	if len(ids) == 0 {
		return nil, nil
	}
	return r.Get(ctx, ids[0])
}

func (r *JournalRepo) LatestBySource(ctx context.Context, sourceType, sourceID string) (*journal.Entry, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := uuid.Parse(sourceID); err != nil {
		return nil, nil
	}
	var ids []string
	if err := tx.Table("journal_entries").Where("source_type = ? AND source_id = ?", sourceType, sourceID).
		Order("source_version DESC").Limit(1).Pluck("id", &ids).Error; err != nil {
		return nil, fmt.Errorf("journalRepo.LatestBySource: %w", err)
	}
	if len(ids) == 0 {
		return nil, nil
	}
	return r.Get(ctx, ids[0])
}

func (r *JournalRepo) CurrentOpening(ctx context.Context) (*journal.Entry, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var ids []string
	if err := tx.Table("journal_entries AS e").
		Where("e.kind = 'opening' AND NOT EXISTS (SELECT 1 FROM journal_entries r WHERE r.reverses_entry_id = e.id)").
		Order("e.created_at DESC").Limit(1).Pluck("e.id", &ids).Error; err != nil {
		return nil, fmt.Errorf("journalRepo.CurrentOpening: %w", err)
	}
	if len(ids) == 0 {
		return nil, nil
	}
	return r.Get(ctx, ids[0])
}

func (r *JournalRepo) LockOpening(ctx context.Context) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(?, 0))", "journal_opening:"+tenant.IDFromContext(ctx)).Error; err != nil {
		return fmt.Errorf("journalRepo.LockOpening: %w", err)
	}
	return nil
}

func journalPage(p, per int) (int, int) {
	if per <= 0 || per > 200 {
		per = 50
	}
	if p <= 0 {
		p = 1
	}
	return per, (p - 1) * per
}

func (r *JournalRepo) List(ctx context.Context, f journal.Filter) ([]journal.Entry, int, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, 0, err
	}
	q := ownTenant(ctx, tx.Table("journal_entries"))
	if f.From != nil {
		q = q.Where("entry_date >= ?", *f.From)
	}
	if f.To != nil {
		q = q.Where("entry_date <= ?", *f.To)
	}
	if f.Kind != "" {
		q = q.Where("kind = ?", string(f.Kind))
	}
	if f.AccountID != "" {
		q = q.Where("EXISTS (SELECT 1 FROM journal_lines l WHERE l.entry_id = journal_entries.id AND l.ledger_account_id = ?)", f.AccountID)
	}
	if f.SourceType != "" || f.SourceID != "" {
		if _, err := uuid.Parse(f.SourceID); err != nil {
			return []journal.Entry{}, 0, nil
		}
		q = q.Where(`((source_type = ? AND source_id = ?) OR reverses_entry_id IN
			(SELECT s.id FROM journal_entries s WHERE s.source_type = ? AND s.source_id = ?))`, f.SourceType, f.SourceID, f.SourceType, f.SourceID)
	}
	if t := strings.TrimSpace(f.Text); t != "" {
		like := "%" + escapeLike(t) + "%"
		q = q.Where("(description ILIKE ? OR EXISTS (SELECT 1 FROM journal_lines l WHERE l.entry_id = journal_entries.id AND l.description ILIKE ?))", like, like)
	}
	var total int64
	if err := q.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		return nil, 0, notFoundOr("List count", err)
	}
	limit, offset := journalPage(f.Page, f.PerPage)
	var rows []journalEntryRow
	if err := q.Select("journal_entries.*, " + reversedBySQL).Order("entry_date DESC, created_at DESC, id").
		Limit(limit).Offset(offset).Scan(&rows).Error; err != nil {
		return nil, 0, notFoundOr("List", err)
	}
	out, err := r.withLines(tx, rows)
	return out, int(total), err
}

type accountLineRow struct {
	EntryID          string
	Kind             string
	EntryDate        time.Time
	EntryDescription string
	Description      string
	AmountMinor      int64
	Running          int64
}

func (r *JournalRepo) AccountLines(ctx context.Context, q journal.AccountQuery) (journal.AccountLedger, error) {
	var out journal.AccountLedger
	tx, err := r.tx(ctx)
	if err != nil {
		return out, err
	}
	where, args := "l.ledger_account_id = ?", []any{q.AccountID}
	if q.From != nil {
		opening, oargs := "l.ledger_account_id = ? AND e.entry_date < ?", []any{q.AccountID, *q.From}
		if q.YearStart != nil {
			opening, oargs = opening+" AND e.entry_date >= ?", append(oargs, *q.YearStart)
		}
		if err := tx.Raw(`SELECT COALESCE(SUM(l.amount_minor), 0) FROM journal_lines l JOIN journal_entries e ON e.id = l.entry_id
			WHERE `+opening, oargs...).Scan(&out.OpeningMinor).Error; err != nil {
			return out, notFoundOr("AccountLines opening", err)
		}
		where, args = where+" AND e.entry_date >= ?", append(args, *q.From)
	}
	if q.To != nil {
		where, args = where+" AND e.entry_date <= ?", append(args, *q.To)
	}
	var sums struct {
		N      int
		Debit  int64
		Credit int64
	}
	if err := tx.Raw(`SELECT count(*) AS n,
			COALESCE(SUM(l.amount_minor) FILTER (WHERE l.amount_minor > 0), 0) AS debit,
			COALESCE(-SUM(l.amount_minor) FILTER (WHERE l.amount_minor < 0), 0) AS credit
		FROM journal_lines l JOIN journal_entries e ON e.id = l.entry_id WHERE `+where, args...).Scan(&sums).Error; err != nil {
		return out, notFoundOr("AccountLines sums", err)
	}
	out.Total, out.DebitMinor, out.CreditMinor = sums.N, sums.Debit, sums.Credit
	out.ClosingMinor = out.OpeningMinor + sums.Debit - sums.Credit

	limit, offset := journalPage(q.Page, q.PerPage)
	var rows []accountLineRow
	if err := tx.Raw(`SELECT entry_id, kind, entry_date, entry_description, description, amount_minor, running FROM (
			SELECT l.entry_id, e.kind, e.entry_date, e.created_at, l.position, e.description AS entry_description, l.description, l.amount_minor,
				SUM(l.amount_minor) OVER (ORDER BY e.entry_date, e.created_at, l.entry_id, l.position) AS running
			FROM journal_lines l JOIN journal_entries e ON e.id = l.entry_id WHERE `+where+`
		) x ORDER BY entry_date, created_at, entry_id, position LIMIT ? OFFSET ?`, append(args, limit, offset)...).Scan(&rows).Error; err != nil {
		return out, notFoundOr("AccountLines", err)
	}
	out.Lines = make([]journal.LedgerLine, len(rows))
	for i, m := range rows {
		out.Lines[i] = journal.LedgerLine{EntryID: m.EntryID, EntryKind: journal.Kind(m.Kind), EntryDate: m.EntryDate.UTC(),
			EntryDescription: m.EntryDescription, Description: m.Description, AmountMinor: m.AmountMinor,
			BalanceMinor: out.OpeningMinor + m.Running}
	}
	return out, nil
}

type balanceRow struct {
	ID      string
	Code    string
	Name    string
	Type    string
	Opening int64
	Debit   int64
	Credit  int64
}

func (r *JournalRepo) TrialBalance(ctx context.Context, from, to, yearStart *time.Time) ([]journal.Balance, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	// before: lines making up the opening balance; during: the period's.
	// From yearStart on, a profit-and-loss account's opening balance
	// counts only that year's lines.
	before, during, where := "false", "true", "true"
	named := map[string]any{}
	if from != nil {
		before, during, named["from"] = "e.entry_date < @from", "e.entry_date >= @from", *from
		if yearStart != nil {
			before, named["ys"], named["pl"] = "e.entry_date < @from AND (a.type NOT IN @pl OR e.entry_date >= @ys)", *yearStart, plTypes()
		}
	}
	if to != nil {
		where, named["to"] = "e.entry_date <= @to", *to
	}
	var rows []balanceRow
	q := `SELECT a.id, a.code, a.name, a.type,
			COALESCE(SUM(l.amount_minor) FILTER (WHERE ` + before + `), 0) AS opening,
			COALESCE(SUM(l.amount_minor) FILTER (WHERE ` + during + ` AND l.amount_minor > 0), 0) AS debit,
			COALESCE(-SUM(l.amount_minor) FILTER (WHERE ` + during + ` AND l.amount_minor < 0), 0) AS credit
		FROM ledger_accounts a
		JOIN journal_lines l ON l.ledger_account_id = a.id
		JOIN journal_entries e ON e.id = l.entry_id
		WHERE ` + where + `
		GROUP BY a.id, a.code, a.name, a.type, a.position
		HAVING COALESCE(SUM(l.amount_minor) FILTER (WHERE ` + before + `), 0) <> 0
			OR COUNT(*) FILTER (WHERE ` + during + `) > 0
		ORDER BY a.position, a.code`
	var args []any
	if len(named) > 0 {
		args = []any{named}
	}
	if err := tx.Raw(q, args...).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("journalRepo.TrialBalance: %w", err)
	}
	out := make([]journal.Balance, len(rows))
	for i, m := range rows {
		out[i] = journal.Balance{AccountID: m.ID, Code: m.Code, Name: m.Name, Type: m.Type, OpeningMinor: m.Opening,
			DebitMinor: m.Debit, CreditMinor: m.Credit}
	}
	if from == nil || yearStart == nil {
		return out, nil
	}
	return r.carryResult(tx, out, *yearStart)
}

// carryResult adds what the profit-and-loss accounts held before
// yearStart -- the result of earlier years not closed yet -- to the
// result account's opening balance.
func (r *JournalRepo) carryResult(tx *gorm.DB, out []journal.Balance, yearStart time.Time) ([]journal.Balance, error) {
	var carried struct{ Sum int64 }
	if err := tx.Raw(`SELECT COALESCE(SUM(l.amount_minor), 0) AS sum
		FROM journal_lines l
		JOIN journal_entries e ON e.id = l.entry_id
		JOIN ledger_accounts a ON a.id = l.ledger_account_id
		WHERE a.type IN ? AND e.entry_date < ?`, plTypes(), yearStart).Scan(&carried).Error; err != nil {
		return nil, fmt.Errorf("journalRepo.TrialBalance carried: %w", err)
	}
	if carried.Sum == 0 {
		return out, nil
	}
	var res []balanceRow
	if err := tx.Raw(`SELECT id, code, name, type FROM ledger_accounts WHERE role = ? LIMIT 1`, string(ledger.RoleResult)).
		Scan(&res).Error; err != nil {
		return nil, fmt.Errorf("journalRepo.TrialBalance result account: %w", err)
	}
	if len(res) == 0 {
		return out, nil
	}
	for i := range out {
		if out[i].AccountID == res[0].ID {
			out[i].OpeningMinor += carried.Sum
			return out, nil
		}
	}
	return append(out, journal.Balance{AccountID: res[0].ID, Code: res[0].Code, Name: res[0].Name, Type: res[0].Type,
		OpeningMinor: carried.Sum}), nil
}

// Movements are each account's debits and credits from from through to,
// leaving out the closing of a financial year and its reversal: what the
// profit and loss account shows for the period.
func (r *JournalRepo) Movements(ctx context.Context, from, to time.Time) ([]journal.Balance, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []balanceRow
	if err := tx.Raw(`SELECT a.id, a.code, a.name, a.type,
			COALESCE(SUM(l.amount_minor) FILTER (WHERE l.amount_minor > 0), 0) AS debit,
			COALESCE(-SUM(l.amount_minor) FILTER (WHERE l.amount_minor < 0), 0) AS credit
		FROM ledger_accounts a
		JOIN journal_lines l ON l.ledger_account_id = a.id
		JOIN journal_entries e ON e.id = l.entry_id
		WHERE e.entry_date BETWEEN ? AND ?
			AND e.kind <> 'closing'
			AND NOT EXISTS (SELECT 1 FROM journal_entries c WHERE c.id = e.reverses_entry_id AND c.kind = 'closing')
		GROUP BY a.id, a.code, a.name, a.type, a.position
		ORDER BY a.position, a.code`, from, to).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("journalRepo.Movements: %w", err)
	}
	out := make([]journal.Balance, len(rows))
	for i, m := range rows {
		out[i] = journal.Balance{AccountID: m.ID, Code: m.Code, Name: m.Name, Type: m.Type, DebitMinor: m.Debit, CreditMinor: m.Credit}
	}
	return out, nil
}

// Between is every entry dated from through to with its lines, oldest
// first: a financial year for the audit file.
func (r *JournalRepo) Between(ctx context.Context, from, to time.Time) ([]journal.Entry, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []journalEntryRow
	if err := tx.Table("journal_entries").Select("journal_entries.*, "+reversedBySQL).
		Where("entry_date BETWEEN ? AND ?", from, to).Order("entry_date, created_at, id").Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("journalRepo.Between: %w", err)
	}
	return r.withLines(tx, rows)
}

// BalancesOn is each date's balance per account -- every line up to and
// including the date -- one column per date in the order given, read in
// one pass over the journal. A column lists the accounts with a balance
// on its date, in chart order, the balance on its side (debit or credit).
func (r *JournalRepo) BalancesOn(ctx context.Context, dates []time.Time) ([][]journal.Balance, error) {
	if len(dates) == 0 {
		return nil, nil
	}
	last := dates[0]
	sums := make([]string, len(dates))
	args := make([]any, 0, len(dates)+1)
	for i, d := range dates {
		if d.After(last) {
			last = d
		}
		sums[i] = fmt.Sprintf("COALESCE(SUM(l.amount_minor) FILTER (WHERE e.entry_date <= ?), 0) AS c%d", i)
		args = append(args, d)
	}
	args = append(args, last)
	q := `WITH s AS (
			SELECT l.ledger_account_id AS id, ` + strings.Join(sums, ", ") + `
			FROM journal_lines l
			JOIN journal_entries e ON e.id = l.entry_id
			WHERE e.entry_date <= ?
			GROUP BY l.ledger_account_id)
		SELECT a.id, a.code, a.name, a.type, s.*
		FROM s JOIN ledger_accounts a ON a.id = s.id
		ORDER BY a.position, a.code`
	return r.columns(ctx, "journalRepo.BalancesOn", q, args, len(dates))
}

// MovementsIn is each span's movements per account -- the debits less
// the credits dated within it, a financial year's closing entry left
// out -- one column per span in the order given, read in one pass over
// the journal. A column lists the accounts that moved, the net on its
// side (debit or credit).
func (r *JournalRepo) MovementsIn(ctx context.Context, spans []journal.Span) ([][]journal.Balance, error) {
	if len(spans) == 0 {
		return nil, nil
	}
	first, last := spans[0].From, spans[0].To
	sums := make([]string, len(spans))
	args := make([]any, 0, 2*len(spans)+2)
	for i, sp := range spans {
		if sp.From.Before(first) {
			first = sp.From
		}
		if sp.To.After(last) {
			last = sp.To
		}
		sums[i] = fmt.Sprintf("COALESCE(SUM(l.amount_minor) FILTER (WHERE e.entry_date BETWEEN ? AND ?), 0) AS c%d", i)
		args = append(args, sp.From, sp.To)
	}
	args = append(args, first, last)
	q := `WITH s AS (
			SELECT l.ledger_account_id AS id, ` + strings.Join(sums, ", ") + `
			FROM journal_lines l
			JOIN journal_entries e ON e.id = l.entry_id
			WHERE e.entry_date BETWEEN ? AND ?
				AND e.kind <> 'closing'
				AND NOT EXISTS (SELECT 1 FROM journal_entries c WHERE c.id = e.reverses_entry_id AND c.kind = 'closing')
			GROUP BY l.ledger_account_id)
		SELECT a.id, a.code, a.name, a.type, s.*
		FROM s JOIN ledger_accounts a ON a.id = s.id
		ORDER BY a.position, a.code`
	return r.columns(ctx, "journalRepo.MovementsIn", q, args, len(spans))
}

// ResultsByYear is what the profit-and-loss accounts add up to per
// financial year -- a calendar year where none is set up -- up to and
// including each date, one amount per date in the order given, debit
// positive, read in one pass. A closed year's closing entry is counted,
// so a closed year comes back as zero.
func (r *JournalRepo) ResultsByYear(ctx context.Context, dates []time.Time) ([]journal.YearResult, error) {
	if len(dates) == 0 {
		return nil, nil
	}
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	last := dates[0]
	sums := make([]string, len(dates))
	args := make([]any, 0, len(dates)+2)
	for i, d := range dates {
		if d.After(last) {
			last = d
		}
		sums[i] = fmt.Sprintf("COALESCE(SUM(l.amount_minor) FILTER (WHERE e.entry_date <= ?), 0) AS c%d", i)
		args = append(args, d)
	}
	args = append(args, plTypes(), last)
	q := `SELECT COALESCE(y.start_date, date_trunc('year', e.entry_date)::date) AS ys,
			COALESCE(y.end_date, (date_trunc('year', e.entry_date) + interval '1 year - 1 day')::date) AS ye,
			` + strings.Join(sums, ", ") + `
		FROM journal_lines l
		JOIN journal_entries e ON e.id = l.entry_id
		JOIN ledger_accounts a ON a.id = l.ledger_account_id
		LEFT JOIN financial_years y ON e.entry_date BETWEEN y.start_date AND y.end_date
		WHERE a.type IN ? AND e.entry_date <= ?
		GROUP BY 1, 2
		ORDER BY 1`
	rows, err := tx.Raw(q, args...).Rows()
	if err != nil {
		return nil, fmt.Errorf("journalRepo.ResultsByYear: %w", err)
	}
	defer rows.Close()
	var out []journal.YearResult
	for rows.Next() {
		y := journal.YearResult{Amounts: make([]int64, len(dates))}
		dest := []any{&y.Start, &y.End}
		for i := range y.Amounts {
			dest = append(dest, &y.Amounts[i])
		}
		if err := rows.Scan(dest...); err != nil {
			return nil, fmt.Errorf("journalRepo.ResultsByYear: %w", err)
		}
		y.Start, y.End = y.Start.UTC(), y.End.UTC()
		out = append(out, y)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("journalRepo.ResultsByYear: %w", err)
	}
	return out, nil
}

// columns runs a query whose rows are an account (id, code, name, type),
// its id again and n amounts, and turns them into n columns of balances.
func (r *JournalRepo) columns(ctx context.Context, op, q string, args []any, n int) ([][]journal.Balance, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Raw(q, args...).Rows()
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	defer rows.Close()
	out := make([][]journal.Balance, n)
	amounts := make([]int64, n)
	for rows.Next() {
		var id, code, name, typ, again string
		dest := []any{&id, &code, &name, &typ, &again}
		for i := range amounts {
			dest = append(dest, &amounts[i])
		}
		if err := rows.Scan(dest...); err != nil {
			return nil, fmt.Errorf("%s: %w", op, err)
		}
		for i, v := range amounts {
			if v == 0 {
				continue
			}
			b := journal.Balance{AccountID: id, Code: code, Name: name, Type: typ}
			if v > 0 {
				b.DebitMinor = v
			} else {
				b.CreditMinor = -v
			}
			out[i] = append(out[i], b)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	return out, nil
}
