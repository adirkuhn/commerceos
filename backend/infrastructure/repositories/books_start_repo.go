package repositories

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/domain/periods"
	"github.com/adirkuhn/commerceos/domain/posting"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// BooksStartRepo moves the day a shop's books start
// (application/periods.BooksStart). RLS scopes it to the tenant in ctx;
// every call runs in the caller's transaction.
type BooksStartRepo struct{ PeriodsRepo }

func NewBooksStartRepo(db *gorm.DB) *BooksStartRepo { return &BooksStartRepo{PeriodsRepo{db: db}} }

// LockPosting keeps every posting out until the transaction ends: the journal's
// insert trigger (907) takes the same lock, shared.
func (r *BooksStartRepo) LockPosting(ctx context.Context) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended('books-start:' || ?, 0))", tenant.IDFromContext(ctx)).Error; err != nil {
		return fmt.Errorf("booksStartRepo.LockPosting: %w", err)
	}
	return nil
}

func (r *BooksStartRepo) SetBooksFrom(ctx context.Context, from *time.Time) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	var v any
	if from != nil {
		v = from.Format(time.DateOnly)
	}
	if err := tx.Exec(`INSERT INTO bookkeeping_settings (tenant_id, books_from) VALUES (?, ?::date)
		ON CONFLICT (tenant_id) DO UPDATE SET books_from = EXCLUDED.books_from`, tenant.IDFromContext(ctx), v).Error; err != nil {
		return fmt.Errorf("booksStartRepo.SetBooksFrom: %w", err)
	}
	return nil
}

// goneSQL are the entries starting the books on @from removes: those
// posted from a document dated before it -- also when its period was
// locked and it was booked later (document_date) -- and their reversals,
// whenever those were booked.
const goneSQL = `gone AS MATERIALIZED (
	SELECT e.id, e.entry_date FROM journal_entries e
		WHERE e.tenant_id = @tenant AND e.kind = 'auto' AND (e.entry_date < @from OR e.document_date < @from)
	UNION ALL
	SELECT r.id, r.entry_date FROM journal_entries r JOIN journal_entries e ON e.id = r.reverses_entry_id
		WHERE r.tenant_id = @tenant AND e.tenant_id = @tenant AND r.reverses_entry_id IS NOT NULL
			AND e.kind = 'auto' AND (e.entry_date < @from OR e.document_date < @from))`

func (r *BooksStartRepo) args(ctx context.Context, from time.Time) map[string]any {
	return map[string]any{"tenant": tenant.IDFromContext(ctx), "from": from.Format(time.DateOnly)}
}

func (r *BooksStartRepo) State(ctx context.Context, from, to *time.Time) (periods.BooksStartState, error) {
	var out periods.BooksStartState
	tx, err := r.tx(ctx)
	if err != nil {
		return out, err
	}
	if periods.BooksStartMovesEarlier(from, to) {
		var row struct{ LaterLocked, Opening bool }
		if err := tx.Raw(`SELECT
			(EXISTS (SELECT 1 FROM financial_years WHERE tenant_id = @tenant AND closed_at IS NOT NULL)
				OR EXISTS (SELECT 1 FROM vat_periods WHERE tenant_id = @tenant AND filed_at IS NOT NULL)) AS later_locked,
			EXISTS (SELECT 1 FROM journal_entries e WHERE e.tenant_id = @tenant AND e.kind = 'opening'
				AND NOT EXISTS (SELECT 1 FROM journal_entries r WHERE r.tenant_id = @tenant AND r.reverses_entry_id = e.id)) AS opening`,
			map[string]any{"tenant": tenant.IDFromContext(ctx)}).Scan(&row).Error; err != nil {
			return out, fmt.Errorf("booksStartRepo.State: %w", err)
		}
		out.LaterLocked, out.Opening = row.LaterLocked, row.Opening
		return out, nil
	}
	if to == nil {
		return out, nil
	}
	var row struct {
		Entries, VatElsewhere, OwnEntries int
		YearClosed, VatFiled, VatSplit    bool
	}
	if err := tx.Raw(`WITH `+goneSQL+`
		SELECT
			(SELECT COUNT(*) FROM gone) AS entries,
			(SELECT COUNT(*) FROM vat_periods WHERE tenant_id = @tenant AND filed_elsewhere AND end_date < @from) AS vat_elsewhere,
			(SELECT COUNT(*) FROM journal_entries e WHERE e.tenant_id = @tenant AND e.kind NOT IN ('auto', 'reversal') AND e.entry_date < @from)
				+ (SELECT COUNT(*) FROM journal_entries r JOIN journal_entries e ON e.id = r.reverses_entry_id
					WHERE r.tenant_id = @tenant AND r.reverses_entry_id IS NOT NULL AND e.kind <> 'auto' AND r.entry_date < @from) AS own_entries,
			EXISTS (SELECT 1 FROM financial_years y WHERE y.tenant_id = @tenant AND y.closed_at IS NOT NULL
				AND (y.start_date < @from OR EXISTS (SELECT 1 FROM gone g WHERE g.entry_date BETWEEN y.start_date AND y.end_date))) AS year_closed,
			(EXISTS (SELECT 1 FROM vat_periods p WHERE p.tenant_id = @tenant AND p.filed_at IS NOT NULL AND NOT p.filed_elsewhere
				AND (p.start_date < @from OR EXISTS (SELECT 1 FROM gone g WHERE g.entry_date BETWEEN p.start_date AND p.end_date)))
				OR EXISTS (SELECT 1 FROM vat_corrections c JOIN vat_periods p ON p.id = c.vat_period_id WHERE c.tenant_id = @tenant AND p.start_date < @from)
				OR EXISTS (SELECT 1 FROM vat_correction_entries x JOIN gone g ON g.id = x.journal_entry_id WHERE x.tenant_id = @tenant)
				OR EXISTS (SELECT 1 FROM oss_returns o WHERE o.tenant_id = @tenant AND (o.start_date < @from
					OR EXISTS (SELECT 1 FROM gone g WHERE g.entry_date >= o.start_date AND g.entry_date < o.start_date + INTERVAL '3 months')))) AS vat_filed,
			EXISTS (SELECT 1 FROM vat_periods WHERE tenant_id = @tenant AND filed_elsewhere AND start_date < @from AND end_date >= @from) AS vat_split`,
		r.args(ctx, *to)).Scan(&row).Error; err != nil {
		return out, fmt.Errorf("booksStartRepo.State: %w", err)
	}
	return periods.BooksStartState{Entries: row.Entries, VATElsewhere: row.VatElsewhere, OwnEntries: row.OwnEntries,
		YearClosed: row.YearClosed, VATFiled: row.VatFiled, VATSplit: row.VatSplit}, nil
}

// forgetSQL drops a table's rows (posting_checks, posting_problems) of
// the documents dated before @from, one statement per kind.
func forgetSQL(table string, t posting.SourceType) string {
	if t == posting.StockDay {
		return `DELETE FROM ` + table + ` WHERE tenant_id = @tenant AND source_type = 'stock_day'
			AND left(source_id::text, 8) < to_char(CAST(@from AS date), 'YYYYMMDD')`
	}
	q := postable[t]
	return `DELETE FROM ` + table + ` c WHERE c.tenant_id = @tenant AND c.source_type = '` + string(t) + `'
		AND c.source_id IN (SELECT d.id FROM ` + q.from + ` WHERE ` + q.date + ` < @from)`
}

// RemoveBefore removes what goneSQL names, the checks and problems of the
// documents before from, and the years and VAT periods that ended before
// it. The append-only guards let the deletes through for this shop only,
// in this transaction only (app.journal_reset, migrations 331 and 907).
// Callers check State first.
func (r *BooksStartRepo) RemoveBefore(ctx context.Context, from time.Time) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	steps := []string{
		`SELECT set_config('app.journal_reset', @tenant, true)`,
		`WITH ` + goneSQL + ` DELETE FROM journal_lines l USING gone WHERE l.entry_id = gone.id`,
		// Reversals first: they point at what they reverse.
		`WITH ` + goneSQL + ` DELETE FROM journal_entries e USING gone WHERE e.id = gone.id AND e.kind = 'reversal'`,
		`WITH ` + goneSQL + ` DELETE FROM journal_entries e USING gone WHERE e.id = gone.id`,
		`DELETE FROM vat_periods WHERE tenant_id = @tenant AND end_date < @from`,
		`DELETE FROM financial_years WHERE tenant_id = @tenant AND end_date < @from`,
		`SELECT set_config('app.journal_reset', '', true) WHERE @tenant <> ''`,
	}
	for _, t := range posting.SourceTypes() {
		if _, ok := postable[t]; !ok && t != posting.StockDay {
			continue
		}
		steps = append(steps, forgetSQL("posting_checks", t), forgetSQL("posting_problems", t))
	}
	for _, q := range steps {
		if err := tx.Exec(q, r.args(ctx, from)).Error; err != nil {
			return fmt.Errorf("booksStartRepo.RemoveBefore: %w", err)
		}
	}
	return nil
}
