package repositories

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	postingapp "github.com/adirkuhn/commerceos/application/posting"
	"github.com/adirkuhn/commerceos/domain/posting"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

// PostingRepo finds the documents that post to the journal and keeps the
// problems of those that could not; RLS scopes it to the tenant in ctx.
type PostingRepo struct{ db *gorm.DB }

func NewPostingRepo(db *gorm.DB) *PostingRepo { return &PostingRepo{db: db} }

func (r *PostingRepo) tx(ctx context.Context) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("postingRepo: operation called outside a transaction")
	}
	return tx.WithContext(ctx), nil
}

func (r *PostingRepo) Lock(ctx context.Context, t posting.SourceType, id string) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(?, 0))", "posting:"+string(t)+":"+id).Error; err != nil {
		return fmt.Errorf("postingRepo.Lock: %w", err)
	}
	return nil
}

// postable is, per kind, the documents that should be posted, oldest
// first: table alias d. date is the day a document counts from: one
// before the books start is not posted. touched is when the document, or what its entry
// is made from, last changed: a catch-up of changed documents looks at
// those touched after their last check.
var postable = map[posting.SourceType]struct{ from, where, date, order, touched string }{
	posting.SalesInvoice:     {"invoices d", "d.status = 'issued'", "d.issue_date", "d.issue_date, d.created_at, d.id", "d.updated_at"},
	posting.IncomingDocument: {"incoming_documents d", "d.status = 'booked' AND d.kind IN ('purchase_invoice', 'receipt', 'credit_note')", "d.document_date", "d.document_date, d.created_at, d.id", "d.updated_at"},
	// A payment clears what is left of its document at the document's
	// rate: the document's change, and its other payments, move it.
	posting.InvoicePayment: {"invoice_payments d", "d.bank_transaction_id IS NULL", "d.paid_on", "d.paid_on, d.created_at, d.id",
		`GREATEST(d.created_at, (SELECT i.updated_at FROM invoices i WHERE i.id = d.invoice_id),
			(SELECT max(o.created_at) FROM invoice_payments o WHERE o.invoice_id = d.invoice_id))`},
	posting.IncomingPayment: {"incoming_document_payments d", "d.bank_transaction_id IS NULL", "d.paid_on", "d.paid_on, d.created_at, d.id",
		`GREATEST(d.created_at, (SELECT i.updated_at FROM incoming_documents i WHERE i.id = d.document_id),
			(SELECT max(o.created_at) FROM incoming_document_payments o WHERE o.document_id = d.document_id))`},
	// A transaction is made from its matches and allocations, and the
	// documents those pay.
	posting.BankTransaction: {"bank_transactions d", "TRUE", "d.booking_date", "d.booking_date, d.created_at, d.id",
		`GREATEST(d.updated_at,
			(SELECT max(a.created_at) FROM bank_allocations a WHERE a.transaction_id = d.id),
			(SELECT max(GREATEST(p.created_at, i.updated_at)) FROM invoice_payments p JOIN invoices i ON i.id = p.invoice_id WHERE p.bank_transaction_id = d.id),
			(SELECT max(GREATEST(p.created_at, i.updated_at)) FROM incoming_document_payments p JOIN incoming_documents i ON i.id = p.document_id
				WHERE p.bank_transaction_id = d.id))`},
	// A purchase moves off its document's line, so it counts from that
	// document when it is the older one.
	posting.FixedAsset: {"fixed_assets d", "d.deleted_at IS NULL AND d.incoming_document_id IS NOT NULL",
		"LEAST(d.purchase_date, (SELECT i.document_date FROM incoming_documents i WHERE i.id = d.incoming_document_id))",
		"d.purchase_date, d.created_at, d.id", "d.updated_at"},
	posting.AssetDisposal: {"fixed_assets d", "d.deleted_at IS NULL AND d.disposed_on IS NOT NULL", "d.disposed_on", "d.disposed_on, d.created_at, d.id", "d.updated_at"},
	// The months recorded so far; the posting service records those that
	// came due (FixedAssetRepo.DueMonthIDs) and asks that instead.
	posting.AssetDepreciation: {"fixed_asset_months d JOIN fixed_assets a ON a.id = d.asset_id", "a.deleted_at IS NULL", "d.month", "d.month, d.id", "a.updated_at"},
}

// stockDays are the days with stock movements since the shop keeps stock
// in the books, as posting.DayID; changed narrows to days never posted or
// moved since their latest entry.
const stockDays = `SELECT to_char(m.day, 'YYYYMMDD') || '-0000-0000-0000-000000000000' FROM (
	SELECT (m.occurred_at AT TIME ZONE 'UTC')::date AS day, max(m.created_at) AS moved
	FROM stock_movements m JOIN bookkeeping_settings s ON s.tenant_id = m.tenant_id
	WHERE s.stock_from IS NOT NULL AND m.occurred_at >= GREATEST(s.stock_from, s.books_from) AND m.type NOT IN ('transfer_in', 'transfer_out')
	GROUP BY 1) m`

func (r *PostingRepo) stockDayIDs(ctx context.Context, changed bool) ([]string, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	q := stockDays
	if changed {
		q += ` WHERE NOT EXISTS (SELECT 1 FROM journal_entries j WHERE j.source_type = 'stock_day'
			AND j.source_id = (to_char(m.day, 'YYYYMMDD') || '-0000-0000-0000-000000000000')::uuid AND j.created_at >= m.moved)
			OR EXISTS (SELECT 1 FROM posting_problems p WHERE p.source_type = 'stock_day'
			AND p.source_id = (to_char(m.day, 'YYYYMMDD') || '-0000-0000-0000-000000000000')::uuid)`
	}
	var ids []string
	if err := tx.Raw(q + " ORDER BY m.day").Scan(&ids).Error; err != nil {
		return nil, fmt.Errorf("postingRepo.stockDayIDs: %w", err)
	}
	return ids, nil
}

// changedSQL: never checked, touched since the check, or with a posting
// problem. Takes the source type twice.
const changedSQL = ` AND (NOT EXISTS (SELECT 1 FROM posting_checks c WHERE c.tenant_id = d.tenant_id AND c.source_type = ? AND c.source_id = d.id
		AND c.checked_at >= %s)
	OR EXISTS (SELECT 1 FROM posting_problems p WHERE p.tenant_id = d.tenant_id AND p.source_type = ? AND p.source_id = d.id))`

func (r *PostingRepo) IDs(ctx context.Context, t posting.SourceType, changed bool) ([]string, error) {
	if t == posting.StockDay {
		return r.stockDayIDs(ctx, changed)
	}
	q, ok := postable[t]
	if !ok {
		return nil, posting.ErrUnknownSource
	}
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	where := q.where + " AND NOT " + fmt.Sprintf(beforeBooks, q.date)
	args := []any{}
	if changed {
		where += fmt.Sprintf(changedSQL, q.touched)
		args = append(args, string(t), string(t))
	}
	var ids []string
	if err := tx.Raw("SELECT d.id FROM "+q.from+" WHERE "+where+" ORDER BY "+q.order, args...).Scan(&ids).Error; err != nil {
		return nil, fmt.Errorf("postingRepo.IDs: %w", err)
	}
	return ids, nil
}

// beforeBooks: the day of document d (a date expression) is before the
// shop's books start; false without a day, or a start.
const beforeBooks = "COALESCE(%s < (SELECT s.books_from FROM bookkeeping_settings s WHERE s.tenant_id = d.tenant_id), FALSE)"

func (r *PostingRepo) BeforeBooks(ctx context.Context, t posting.SourceType, id string) (bool, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return false, err
	}
	var before []bool
	if t == posting.StockDay {
		day, err := posting.DayFromID(id)
		if err != nil {
			return false, nil // not a day: planning it says so
		}
		err = tx.Raw("SELECT COALESCE(?::date < s.books_from, FALSE) FROM bookkeeping_settings s WHERE s.tenant_id = ?",
			day.Format(time.DateOnly), tenant.IDFromContext(ctx)).Scan(&before).Error
		if err != nil {
			return false, fmt.Errorf("postingRepo.BeforeBooks: %w", err)
		}
		return len(before) > 0 && before[0], nil
	}
	q, ok := postable[t]
	if !ok {
		return false, posting.ErrUnknownSource
	}
	if err := tx.Raw("SELECT "+fmt.Sprintf(beforeBooks, q.date)+" FROM "+q.from+" WHERE d.id = ?", id).Scan(&before).Error; err != nil {
		return false, fmt.Errorf("postingRepo.BeforeBooks: %w", err)
	}
	return len(before) > 0 && before[0], nil
}

// ForgetSalesInvoicesAt drops the checks of the invoices with lines at a
// VAT code, so the next catch-up of changed documents posts them again.
func (r *PostingRepo) ForgetSalesInvoicesAt(ctx context.Context, vatCodeID string) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	if err := tx.Exec(`DELETE FROM posting_checks c
		WHERE c.source_type = 'sales_invoice'
		  AND c.source_id IN (SELECT l.invoice_id FROM invoice_lines l WHERE l.vat_code_id = ?)`, vatCodeID).Error; err != nil {
		return fmt.Errorf("postingRepo.ForgetSalesInvoicesAt: %w", err)
	}
	return nil
}

// ForgetAutoPostedOn drops the checks of the documents posted on an
// account, so the next catch-up of changed documents books them again
// (on the account a use moved to: posting reverses the old entry).
func (r *PostingRepo) ForgetAutoPostedOn(ctx context.Context, accountID string) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	if err := tx.Exec(`DELETE FROM posting_checks c
		WHERE (c.source_type, c.source_id) IN (
			SELECT e.source_type, e.source_id FROM journal_lines l JOIN journal_entries e ON e.id = l.entry_id
			WHERE l.tenant_id = ? AND l.ledger_account_id = ? AND e.kind = 'auto')`,
		tenant.IDFromContext(ctx), accountID).Error; err != nil {
		return fmt.Errorf("postingRepo.ForgetAutoPostedOn: %w", err)
	}
	return nil
}

// MarkChecked notes the document as checked now (the transaction's
// start, so a change made while it ran is still seen as later).
func (r *PostingRepo) MarkChecked(ctx context.Context, t posting.SourceType, id string) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	if err := tx.Exec(`INSERT INTO posting_checks (tenant_id, source_type, source_id, checked_at)
		VALUES (?, ?, ?, NOW())
		ON CONFLICT (tenant_id, source_type, source_id) DO UPDATE SET checked_at = EXCLUDED.checked_at`,
		tenant.IDFromContext(ctx), string(t), id).Error; err != nil {
		return fmt.Errorf("postingRepo.MarkChecked: %w", err)
	}
	return nil
}

func (r *PostingRepo) Posted(ctx context.Context, t posting.SourceType) ([]string, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var ids []string
	if err := tx.Raw(`SELECT e.source_id FROM journal_entries e
		WHERE e.source_type = ?
		  AND e.source_version = (SELECT max(x.source_version) FROM journal_entries x
		      WHERE x.tenant_id = e.tenant_id AND x.source_type = e.source_type AND x.source_id = e.source_id)
		  AND NOT EXISTS (SELECT 1 FROM journal_entries r WHERE r.reverses_entry_id = e.id)
		ORDER BY e.entry_date, e.created_at`, string(t)).Scan(&ids).Error; err != nil {
		return nil, fmt.Errorf("postingRepo.Posted: %w", err)
	}
	return ids, nil
}

func (r *PostingRepo) PaymentOwner(ctx context.Context, t posting.SourceType, paymentID string) (string, error) {
	if _, err := uuid.Parse(paymentID); err != nil {
		return "", nil
	}
	tx, err := r.tx(ctx)
	if err != nil {
		return "", err
	}
	var q string
	switch t {
	case posting.InvoicePayment:
		q = "SELECT invoice_id FROM invoice_payments WHERE id = ?"
	case posting.IncomingPayment:
		q = "SELECT document_id FROM incoming_document_payments WHERE id = ?"
	default:
		return "", posting.ErrUnknownSource
	}
	var ids []string
	if err := tx.Raw(q, paymentID).Scan(&ids).Error; err != nil {
		return "", fmt.Errorf("postingRepo.PaymentOwner: %w", err)
	}
	if len(ids) == 0 {
		return "", nil
	}
	return ids[0], nil
}

type postingProblemRow struct {
	ID          string
	SourceType  string
	SourceID    string
	ParentID    string
	Label       string
	Code        string
	Attempts    int
	FirstSeenAt time.Time
	LastSeenAt  time.Time
}

func (p postingProblemRow) problem() postingapp.Problem {
	return postingapp.Problem{ID: p.ID, SourceType: posting.SourceType(p.SourceType), SourceID: p.SourceID, ParentID: p.ParentID, Label: p.Label,
		Code: p.Code, Attempts: p.Attempts, FirstSeenAt: p.FirstSeenAt.UTC(), LastSeenAt: p.LastSeenAt.UTC()}
}

func (r *PostingRepo) RecordProblem(ctx context.Context, t posting.SourceType, id, code string, at time.Time) (*postingapp.Problem, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []postingProblemRow
	if err := tx.Raw(`INSERT INTO posting_problems (tenant_id, source_type, source_id, code, first_seen_at, last_seen_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (tenant_id, source_type, source_id) DO UPDATE
		  SET code = EXCLUDED.code, attempts = posting_problems.attempts + 1, last_seen_at = EXCLUDED.last_seen_at
		RETURNING id, source_type, source_id, code, attempts, first_seen_at, last_seen_at`,
		tenant.IDFromContext(ctx), string(t), id, code, at, at).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("postingRepo.RecordProblem: %w", err)
	}
	if len(rows) == 0 {
		return nil, errors.New("postingRepo.RecordProblem: nothing returned")
	}
	p := rows[0].problem()
	return &p, nil
}

func (r *PostingRepo) ClearProblem(ctx context.Context, t posting.SourceType, id string) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	if err := tx.Exec("DELETE FROM posting_problems WHERE source_type = ? AND source_id = ?", string(t), id).Error; err != nil {
		return fmt.Errorf("postingRepo.ClearProblem: %w", err)
	}
	return nil
}

const problemSelect = `SELECT p.id, p.source_type, p.source_id, p.code, p.attempts, p.first_seen_at, p.last_seen_at,
	COALESCE(CASE p.source_type
		WHEN 'sales_invoice' THEN (SELECT i.number FROM invoices i WHERE i.id = p.source_id)
		WHEN 'incoming_document' THEN (SELECT d.reference FROM incoming_documents d WHERE d.id = p.source_id)
		WHEN 'invoice_payment' THEN (SELECT i.number FROM invoice_payments ip JOIN invoices i ON i.id = ip.invoice_id WHERE ip.id = p.source_id)
		WHEN 'incoming_payment' THEN (SELECT d.reference FROM incoming_document_payments dp JOIN incoming_documents d ON d.id = dp.document_id WHERE dp.id = p.source_id)
		WHEN 'bank_transaction' THEN (SELECT t.counterparty_name FROM bank_transactions t WHERE t.id = p.source_id)
		WHEN 'stock_day' THEN to_char(to_date(left(p.source_id::text, 8), 'YYYYMMDD'), 'DD-MM-YYYY')
		WHEN 'fixed_asset' THEN (SELECT a.name FROM fixed_assets a WHERE a.id = p.source_id)
		WHEN 'asset_disposal' THEN (SELECT a.name FROM fixed_assets a WHERE a.id = p.source_id)
		WHEN 'asset_depreciation' THEN (SELECT a.name || ' ' || to_char(m.month, 'MM-YYYY') FROM fixed_asset_months m
			JOIN fixed_assets a ON a.id = m.asset_id WHERE m.id = p.source_id)
		WHEN 'sales_order' THEN (SELECT o.number FROM sales_orders o WHERE o.id = p.source_id)
	END, '') AS label,
	COALESCE(CASE p.source_type
		WHEN 'invoice_payment' THEN (SELECT ip.invoice_id::text FROM invoice_payments ip WHERE ip.id = p.source_id)
		WHEN 'incoming_payment' THEN (SELECT dp.document_id::text FROM incoming_document_payments dp WHERE dp.id = p.source_id)
		WHEN 'bank_transaction' THEN (SELECT t.account_id::text FROM bank_transactions t WHERE t.id = p.source_id)
		WHEN 'asset_depreciation' THEN (SELECT m.asset_id::text FROM fixed_asset_months m WHERE m.id = p.source_id)
	END, '') AS parent_id
	FROM posting_problems p`

func (r *PostingRepo) ListProblems(ctx context.Context) ([]postingapp.Problem, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []postingProblemRow
	if err := tx.Raw(problemSelect + " ORDER BY p.first_seen_at, p.id").Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("postingRepo.ListProblems: %w", err)
	}
	out := make([]postingapp.Problem, len(rows))
	for i, row := range rows {
		out[i] = row.problem()
	}
	return out, nil
}

func (r *PostingRepo) GetProblem(ctx context.Context, id string) (*postingapp.Problem, error) {
	if _, err := uuid.Parse(id); err != nil {
		return nil, nil
	}
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []postingProblemRow
	if err := tx.Raw(problemSelect+" WHERE p.id = ?", id).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("postingRepo.GetProblem: %w", err)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	p := rows[0].problem()
	return &p, nil
}

func (r *PostingRepo) Tenants(ctx context.Context) ([]string, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var ids []string
	if err := tx.Raw("SELECT tenant_id FROM chart_setups WHERE confirmed_at IS NOT NULL ORDER BY tenant_id").Scan(&ids).Error; err != nil {
		return nil, fmt.Errorf("postingRepo.Tenants: %w", err)
	}
	return ids, nil
}
