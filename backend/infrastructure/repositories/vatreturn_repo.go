package repositories

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/domain/vat"
	"github.com/adirkuhn/commerceos/domain/vatreturn"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

// VATReturnRepo reads the journal for the VAT, ICP and OSS returns and
// keeps their filings (vatreturn.Store, vatreturn.OSSStore); RLS scopes it
// to the tenant in ctx.
type VATReturnRepo struct{ db *gorm.DB }

func NewVATReturnRepo(db *gorm.DB) *VATReturnRepo { return &VATReturnRepo{db: db} }

func (r *VATReturnRepo) tx(ctx context.Context) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("vatReturnRepo: operation called outside a transaction")
	}
	return tx.WithContext(ctx), nil
}

func vatErr(op string, err error) error { return fmt.Errorf("vatReturnRepo.%s: %w", op, err) }

// sideSQL is where a VAT line sits, by its account's role.
const sideSQL = `CASE a.role WHEN 'vat_payable' THEN 'payable' WHEN 'input_vat' THEN 'input' ELSE 'base' END`

// vatLinesFrom joins a VAT code's journal lines to their entry, code and
// account; src is the entry's source, or for a reversal the source of the
// entry it reverses.
const vatLinesFrom = `FROM journal_lines l
	JOIN journal_entries e ON e.id = l.entry_id
	LEFT JOIN journal_entries rv ON rv.tenant_id = e.tenant_id AND rv.id = e.reverses_entry_id
	JOIN vat_codes c ON c.id = l.vat_code_id
	JOIN ledger_accounts a ON a.id = l.ledger_account_id`

// The reads below name the shop (@tenant) next to RLS: the tenant
// policy's OR keeps the planner off the tenant-led indexes otherwise (see
// ownTenant), and every lookup of an entry's document, reversal or
// correction goes by one of them.

// inPeriod: entries dated @from through @to, less those a filed
// correction took.
const inPeriod = `e.tenant_id = @tenant AND e.entry_date BETWEEN @from AND @to
	AND NOT EXISTS (SELECT 1 FROM vat_correction_entries x WHERE x.tenant_id = e.tenant_id AND x.journal_entry_id = e.id)`

// openChange: entry e is open (after the lock date @lock, read once
// before the query rather than per entry; a known date also lets the
// planner see how few entries are open) and no filed correction took it
// yet.
const openChange = `e.tenant_id = @tenant AND e.entry_date > @lock
	AND NOT EXISTS (SELECT 1 FROM vat_correction_entries x WHERE x.tenant_id = e.tenant_id AND x.journal_entry_id = e.id)`

// changeDates are the dates that open entry e changes: the filed period
// holding one of them is changed by e. A reversal changes the date of the
// entry it reverses, a later version of a document the dates of its
// earlier versions (journal_entries_source_lookup_idx), and a document
// dated in a locked period but booked after it its document_date. Each is
// looked up per open entry by index.
const changeDates = `SELECT COALESCE(rv.document_date, rv.entry_date) AS d FROM journal_entries rv WHERE rv.id = e.reverses_entry_id
	UNION ALL SELECT e.document_date WHERE e.document_date IS NOT NULL
	UNION ALL SELECT COALESCE(o.document_date, o.entry_date) FROM journal_entries o
		WHERE e.source_type IS NOT NULL AND o.tenant_id = e.tenant_id AND o.source_type IS NOT NULL
			AND o.source_type = e.source_type AND o.source_id = e.source_id AND o.source_version < e.source_version`

// changesPeriod: open entries that change the filed period @from..@to.
// Picked from the open entries first (journal_entries_tenant_date_idx),
// so a read of them never goes through the shop's whole ledger.
const changesPeriod = `e.id IN (SELECT e.id FROM journal_entries e
		WHERE ` + openChange + `
			AND EXISTS (SELECT 1 FROM (` + changeDates + `) ch WHERE ch.d BETWEEN @from AND @to))`

// tenantArgs are a read's named arguments: @tenant, the shop in ctx.
func tenantArgs(ctx context.Context) (map[string]any, error) {
	id := tenant.IDFromContext(ctx)
	if id == "" {
		return nil, errors.New("vatReturnRepo: no tenant in context")
	}
	return map[string]any{"tenant": id}, nil
}

// vatArgs are tenantArgs and the dates @from, @to.
func vatArgs(ctx context.Context, from, to time.Time) (map[string]any, error) {
	args, err := tenantArgs(ctx)
	if err != nil {
		return nil, err
	}
	args["from"], args["to"] = from, to
	return args, nil
}

// addLock adds @lock, the shop's lock date (0001-01-01 while nothing is
// locked), to a read of changes: one query for it, not one per entry.
func addLock(tx *gorm.DB, args map[string]any) error {
	var lock time.Time
	if err := tx.Raw(`SELECT COALESCE(journal_lock_date(?, false), DATE '0001-01-01')`, args["tenant"]).Scan(&lock).Error; err != nil {
		return err
	}
	args["lock"] = lock
	return nil
}

type vatRowModel struct {
	Boxes  jsonbValue[[]string]
	Kind   string
	Side   string
	Amount int64
}

func toRows(ms []vatRowModel) []vatreturn.Row {
	out := make([]vatreturn.Row, len(ms))
	for i, m := range ms {
		out[i] = vatreturn.Row{Boxes: m.Boxes.V, Kind: vat.Kind(m.Kind), Side: vatreturn.Side(m.Side), AmountMinor: m.Amount}
	}
	return out
}

const rowsSelect = `SELECT c.boxes, c.kind, ` + sideSQL + ` AS side, SUM(l.amount_minor) AS amount ` + vatLinesFrom + `
	WHERE c.country IS NULL AND `

const rowsGroup = ` GROUP BY c.id, c.boxes, c.kind, side`

func (r *VATReturnRepo) Rows(ctx context.Context, from, to time.Time) ([]vatreturn.Row, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	args, err := vatArgs(ctx, from, to)
	if err != nil {
		return nil, vatErr("Rows", err)
	}
	var ms []vatRowModel
	if err := tx.Raw(rowsSelect+inPeriod+rowsGroup, args).Scan(&ms).Error; err != nil {
		return nil, vatErr("Rows", err)
	}
	return toRows(ms), nil
}

func (r *VATReturnRepo) CorrectionRows(ctx context.Context, p vatreturn.Period) ([]vatreturn.Row, []string, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, nil, err
	}
	args, err := vatArgs(ctx, p.Start, p.End)
	if err == nil {
		err = addLock(tx, args)
	}
	if err != nil {
		return nil, nil, vatErr("CorrectionRows", err)
	}
	var ms []vatRowModel
	if err := tx.Raw(rowsSelect+changesPeriod+rowsGroup, args).Scan(&ms).Error; err != nil {
		return nil, nil, vatErr("CorrectionRows", err)
	}
	var ids []string
	if err := tx.Raw(`SELECT DISTINCT e.id `+vatLinesFrom+` WHERE c.country IS NULL AND `+changesPeriod, args).
		Scan(&ids).Error; err != nil {
		return nil, nil, vatErr("CorrectionRows", err)
	}
	return toRows(ms), ids, nil
}

// changedSinceFiled asks which of the filed periods @ids an open entry
// with home VAT lines changes (as changesPeriod): every open entry's
// change dates are read once, then matched to the periods. The VAT lines
// are looked up per open entry, by journal_lines (entry_id): OFFSET 0
// keeps the planner from turning the EXISTS into a join that hashes every
// VAT line the shop ever booked.
const changedSinceFiled = `WITH changed AS MATERIALIZED (
		SELECT DISTINCT ch.d FROM journal_entries e
		CROSS JOIN LATERAL (` + changeDates + `) ch
		WHERE ` + openChange + `
			AND EXISTS (SELECT 1 FROM journal_lines l JOIN vat_codes c ON c.id = l.vat_code_id
				WHERE l.entry_id = e.id AND c.country IS NULL OFFSET 0)
	)
	SELECT p.id FROM vat_periods p
	WHERE p.tenant_id = @tenant AND p.id IN @ids AND p.filed_at IS NOT NULL
		AND EXISTS (SELECT 1 FROM changed WHERE changed.d BETWEEN p.start_date AND p.end_date)`

func (r *VATReturnRepo) changedQuery(ctx context.Context, tx *gorm.DB, ps []vatreturn.Period) (string, map[string]any, error) {
	args, err := tenantArgs(ctx)
	if err == nil {
		err = addLock(tx, args)
	}
	if err != nil {
		return "", nil, err
	}
	ids := make([]string, len(ps))
	for i, p := range ps {
		ids[i] = p.ID
	}
	args["ids"] = ids
	return changedSinceFiled, args, nil
}

func (r *VATReturnRepo) ChangedSinceFiled(ctx context.Context, ps []vatreturn.Period) (map[string]bool, error) {
	out := map[string]bool{}
	if len(ps) == 0 {
		return out, nil
	}
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	q, args, err := r.changedQuery(ctx, tx, ps)
	if err != nil {
		return nil, vatErr("ChangedSinceFiled", err)
	}
	var ids []string
	if err := tx.Raw(q, args).Scan(&ids).Error; err != nil {
		return nil, vatErr("ChangedSinceFiled", err)
	}
	for _, id := range ids {
		out[id] = true
	}
	return out, nil
}

type vatLineModel struct {
	EntryID     string
	EntryDate   time.Time
	Description string
	SourceType  *string
	SourceID    *string
	AccountCode string
	AccountName string
	CodeName    string
	Side        string
	Amount      int64
}

// boxLinesSQL are the lines of a box as "marked", from the entries the
// condition put in its place picks. A line is cancelled when its entry
// and that entry's reversal are both listed: a reversal negates every
// line of its entry, so the two add up to nothing. A reversal whose entry
// is in another period is not.
const boxLinesSQL = `WITH listed AS MATERIALIZED (
		SELECT e.id AS entry_id, e.reverses_entry_id, e.entry_date, e.created_at, l.position, e.description,
			COALESCE(e.source_type, rv.source_type) AS source_type, COALESCE(e.source_id, rv.source_id)::text AS source_id,
			a.code AS account_code, a.name AS account_name, c.name AS code_name, ` + sideSQL + ` AS side, l.amount_minor AS amount
		` + vatLinesFrom + `
		WHERE c.country IS NULL AND c.boxes @> jsonb_build_array(CAST(@box AS text)) AND ` + sideSQL + ` IN @sides AND %s
	), marked AS (
		SELECT listed.*, entry_id IN (SELECT reverses_entry_id FROM listed WHERE reverses_entry_id IS NOT NULL)
			OR COALESCE(reverses_entry_id IN (SELECT entry_id FROM listed), false) AS cancelled
		FROM listed
	) `

func (r *VATReturnRepo) Lines(ctx context.Context, p vatreturn.Period, q vatreturn.LineQuery) (vatreturn.LinePage, error) {
	none := vatreturn.LinePage{}
	tx, err := r.tx(ctx)
	if err != nil {
		return none, err
	}
	args, err := vatArgs(ctx, p.Start, p.End)
	picked := inPeriod
	if err == nil && q.Correction {
		picked = changesPeriod
		err = addLock(tx, args)
	}
	if err != nil {
		return none, vatErr("Lines", err)
	}
	args["box"], args["sides"] = string(q.Box), q.Box.Sides()
	with := fmt.Sprintf(boxLinesSQL, picked)

	var n struct{ Live, Cancelled int }
	if err := tx.Raw(with+`SELECT count(*) FILTER (WHERE NOT cancelled) AS live, count(*) FILTER (WHERE cancelled) AS cancelled FROM marked`, args).
		Scan(&n).Error; err != nil {
		return none, vatErr("Lines", err)
	}
	out := vatreturn.LinePage{Lines: []vatreturn.Line{}, Total: n.Live, Cancelled: n.Cancelled}
	if q.IncludeCancelled {
		out.Total += n.Cancelled
	}

	args["all"], args["limit"], args["offset"] = q.IncludeCancelled, q.PerPage, (q.Page-1)*q.PerPage
	var ms []vatLineModel
	if err := tx.Raw(with+`SELECT * FROM marked WHERE @all OR NOT cancelled
		ORDER BY entry_date, created_at, entry_id, position LIMIT @limit OFFSET @offset`, args).Scan(&ms).Error; err != nil {
		return none, vatErr("Lines", err)
	}
	for _, m := range ms {
		out.Lines = append(out.Lines, vatreturn.Line{EntryID: m.EntryID, EntryDate: calendarDay(m.EntryDate), Description: m.Description,
			SourceType: derefString(m.SourceType), SourceID: derefString(m.SourceID), AccountCode: m.AccountCode, AccountName: m.AccountName,
			VATCodeName: m.CodeName, Side: vatreturn.Side(m.Side), AmountMinor: m.Amount})
	}
	return out, nil
}

type icpRowModel struct {
	Country     string
	VATNumber   string
	Services    bool
	Amount      int64
	EntryID     string
	Description string
}

func (r *VATReturnRepo) ICPRows(ctx context.Context, from, to time.Time) ([]vatreturn.ICPRow, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	args, err := vatArgs(ctx, from, to)
	if err != nil {
		return nil, vatErr("ICPRows", err)
	}
	var ms []icpRowModel
	q := `SELECT COALESCE(i.bill_to_country, '') AS country, COALESCE(i.bill_to_vat_number, '') AS vat_number,
		c.key = 'sales_eu_services' AS services, -SUM(l.amount_minor) AS amount, e.id AS entry_id, e.description
		` + vatLinesFrom + `
		LEFT JOIN invoices i ON i.id = COALESCE(e.source_id, rv.source_id) AND COALESCE(e.source_type, rv.source_type) = 'sales_invoice'
		WHERE c.country IS NULL AND c.boxes @> '["3b"]'::jsonb AND a.role IS DISTINCT FROM 'vat_payable'
			AND a.role IS DISTINCT FROM 'input_vat' AND ` + inPeriod + `
		GROUP BY e.id, e.description, i.bill_to_country, i.bill_to_vat_number, c.key
		ORDER BY e.entry_date, e.created_at`
	if err := tx.Raw(q, args).Scan(&ms).Error; err != nil {
		return nil, vatErr("ICPRows", err)
	}
	out := make([]vatreturn.ICPRow, len(ms))
	for i, m := range ms {
		out[i] = vatreturn.ICPRow{Country: m.Country, VATNumber: m.VATNumber, Services: m.Services, AmountMinor: m.Amount,
			EntryID: m.EntryID, Description: m.Description}
	}
	return out, nil
}

type vatPeriodFilingModel struct {
	ID             string
	StartDate      time.Time
	EndDate        time.Time
	FiledAt        *time.Time
	FiledBy        *string
	FiledBoxes     jsonbValue[vatreturn.Whole]
	FiledElsewhere bool
}

type vatCorrectionModel struct {
	ID          string
	VATPeriodID string `gorm:"column:vat_period_id"`
	FiledAt     time.Time
	FiledBy     *string
	Boxes       jsonbValue[vatreturn.Whole]
}

func (r *VATReturnRepo) Periods(ctx context.Context) ([]vatreturn.Period, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var ps []vatPeriodFilingModel
	if err := tx.Raw(`SELECT id, start_date, end_date, filed_at, filed_by, filed_boxes, filed_elsewhere FROM vat_periods ORDER BY start_date`).
		Scan(&ps).Error; err != nil {
		return nil, vatErr("Periods", err)
	}
	var cs []vatCorrectionModel
	if err := tx.Raw(`SELECT id, vat_period_id, filed_at, filed_by, boxes FROM vat_corrections ORDER BY filed_at`).Scan(&cs).Error; err != nil {
		return nil, vatErr("Periods", err)
	}
	out := make([]vatreturn.Period, len(ps))
	at := map[string]int{}
	for i, m := range ps {
		out[i] = vatreturn.Period{ID: m.ID, Start: calendarDay(m.StartDate), End: calendarDay(m.EndDate)}
		if m.FiledAt != nil {
			out[i].Filed = &vatreturn.Filing{FiledAt: *m.FiledAt, FiledBy: derefString(m.FiledBy), Boxes: wholeOf(m.FiledBoxes.V),
				Elsewhere: m.FiledElsewhere}
		}
		at[m.ID] = i
	}
	for _, c := range cs {
		if i, ok := at[c.VATPeriodID]; ok {
			out[i].Corrects = append(out[i].Corrects, vatreturn.Filing{ID: c.ID, FiledAt: c.FiledAt, FiledBy: derefString(c.FiledBy),
				Boxes: wholeOf(c.Boxes.V)})
		}
	}
	return out, nil
}

func wholeOf(w vatreturn.Whole) vatreturn.Whole {
	if w == nil {
		return vatreturn.Whole{}
	}
	return w
}

func byOf(id string) *string {
	if id == "" {
		return nil
	}
	return &id
}

func (r *VATReturnRepo) File(ctx context.Context, id string, f vatreturn.Filing) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	res := tx.Exec(`UPDATE vat_periods SET filed_at = ?, filed_by = ?, filed_boxes = ?, filed_elsewhere = ? WHERE id = ? AND filed_at IS NULL`,
		f.FiledAt, byOf(f.FiledBy), jsonbValue[vatreturn.Whole]{V: f.Boxes}, f.Elsewhere, id)
	if res.Error != nil {
		return vatErr("File", res.Error)
	}
	if res.RowsAffected == 0 {
		return vatreturn.ErrAlreadyFiled
	}
	return nil
}

// FileAll marks the periods filed in one UPDATE over a VALUES list.
func (r *VATReturnRepo) FileAll(ctx context.Context, filings map[string]vatreturn.Filing) error {
	if len(filings) == 0 {
		return nil
	}
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	rows := make([]string, 0, len(filings))
	args := make([]any, 0, 5*len(filings))
	for id, f := range filings {
		rows = append(rows, `(?::uuid, ?::timestamptz, ?::uuid, ?::jsonb, ?::boolean)`)
		args = append(args, id, f.FiledAt, byOf(f.FiledBy), jsonbValue[vatreturn.Whole]{V: f.Boxes}, f.Elsewhere)
	}
	res := tx.Exec(`UPDATE vat_periods p SET filed_at = v.filed_at, filed_by = v.filed_by, filed_boxes = v.boxes, filed_elsewhere = v.elsewhere
		FROM (VALUES `+strings.Join(rows, ", ")+`) AS v (id, filed_at, filed_by, boxes, elsewhere)
		WHERE p.id = v.id AND p.filed_at IS NULL`, args...)
	if res.Error != nil {
		return vatErr("FileAll", res.Error)
	}
	if res.RowsAffected != int64(len(filings)) {
		return vatreturn.ErrAlreadyFiled
	}
	return nil
}

type vatPeriodRowModel struct {
	PeriodID string `gorm:"column:period_id"`
	Boxes    jsonbValue[[]string]
	Kind     string
	Side     string
	Amount   int64
}

// RowsPerPeriod sums the VAT lines of every period in ps in one query:
// each entry joins the period its date falls in, less what a filed
// correction took (as Rows).
func (r *VATReturnRepo) RowsPerPeriod(ctx context.Context, ps []vatreturn.Period) (map[string][]vatreturn.Row, error) {
	out := map[string][]vatreturn.Row{}
	if len(ps) == 0 {
		return out, nil
	}
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(ps))
	from, to := ps[0].Start, ps[0].End
	for i, p := range ps {
		ids[i] = p.ID
		if p.Start.Before(from) {
			from = p.Start
		}
		if p.End.After(to) {
			to = p.End
		}
	}
	args, err := vatArgs(ctx, from, to)
	if err != nil {
		return nil, vatErr("RowsPerPeriod", err)
	}
	args["ids"] = ids
	var ms []vatPeriodRowModel
	if err := tx.Raw(`SELECT p.id AS period_id, c.boxes, c.kind, `+sideSQL+` AS side, SUM(l.amount_minor) AS amount `+vatLinesFrom+`
		JOIN vat_periods p ON p.tenant_id = e.tenant_id AND e.entry_date BETWEEN p.start_date AND p.end_date
		WHERE p.id IN @ids AND c.country IS NULL AND `+inPeriod+`
		GROUP BY p.id, c.id, c.boxes, c.kind, side`, args).Scan(&ms).Error; err != nil {
		return nil, vatErr("RowsPerPeriod", err)
	}
	for _, m := range ms {
		out[m.PeriodID] = append(out[m.PeriodID], vatreturn.Row{Boxes: m.Boxes.V, Kind: vat.Kind(m.Kind), Side: vatreturn.Side(m.Side),
			AmountMinor: m.Amount})
	}
	return out, nil
}

func (r *VATReturnRepo) AddCorrection(ctx context.Context, id string, f vatreturn.Filing, entryIDs []string) (string, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return "", err
	}
	var out string
	if err := tx.Raw(`INSERT INTO vat_corrections (tenant_id, vat_period_id, filed_at, filed_by, boxes) VALUES (?, ?, ?, ?, ?) RETURNING id`,
		tenant.IDFromContext(ctx), id, f.FiledAt, byOf(f.FiledBy), jsonbValue[vatreturn.Whole]{V: f.Boxes}).Scan(&out).Error; err != nil {
		return "", vatErr("AddCorrection", err)
	}
	for _, e := range entryIDs {
		if err := tx.Exec(`INSERT INTO vat_correction_entries (tenant_id, vat_correction_id, journal_entry_id) VALUES (?, ?, ?)`,
			tenant.IDFromContext(ctx), out, e).Error; err != nil {
			return "", vatErr("AddCorrection", err)
		}
	}
	return out, nil
}

type ossRowModel struct {
	Country string
	Rate    int
	Side    string
	Amount  int64
}

func (r *VATReturnRepo) OSSRows(ctx context.Context, from, to time.Time) ([]vatreturn.OSSRow, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var ms []ossRowModel
	if err := tx.Raw(`SELECT c.country, c.rate_basis_points AS rate, `+sideSQL+` AS side, SUM(l.amount_minor) AS amount `+vatLinesFrom+`
		WHERE c.country IS NOT NULL AND e.entry_date BETWEEN ? AND ?
		GROUP BY c.id, c.country, c.rate_basis_points, side`, from, to).Scan(&ms).Error; err != nil {
		return nil, vatErr("OSSRows", err)
	}
	out := make([]vatreturn.OSSRow, len(ms))
	for i, m := range ms {
		out[i] = vatreturn.OSSRow{Country: m.Country, RateBasisPoints: m.Rate, Side: vatreturn.Side(m.Side), AmountMinor: m.Amount}
	}
	return out, nil
}

func (r *VATReturnRepo) DistanceSales(ctx context.Context, home string, eu []string, from, to time.Time) (int64, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return 0, err
	}
	var out int64
	// From the matching invoices to their bookings and those bookings'
	// reversals, each step by index; joining on COALESCE(source,
	// reversed source) can't use one and grows with invoices x entries.
	if err := tx.Raw(`WITH booked AS (
			SELECT e.id, e.entry_date FROM invoices i
			JOIN journal_entries e ON e.tenant_id = i.tenant_id AND e.source_type = 'sales_invoice' AND e.source_id = i.id
			WHERE upper(i.bill_to_country) IN ? AND upper(i.bill_to_country) <> ? AND btrim(i.bill_to_vat_number) = ''
		), entries AS (
			SELECT id, entry_date FROM booked
			UNION ALL
			SELECT r.id, r.entry_date FROM booked b JOIN journal_entries r ON r.reverses_entry_id = b.id
		)
		SELECT COALESCE(-SUM(l.amount_minor), 0) FROM entries e
		JOIN journal_lines l ON l.entry_id = e.id
		JOIN vat_codes c ON c.id = l.vat_code_id
		JOIN ledger_accounts a ON a.id = l.ledger_account_id
		WHERE c.kind = 'sales' AND a.role IS DISTINCT FROM 'vat_payable' AND e.entry_date BETWEEN ? AND ?`,
		eu, strings.ToUpper(home), from, to).Scan(&out).Error; err != nil {
		return 0, vatErr("DistanceSales", err)
	}
	return out, nil
}

type ossFilingModel struct {
	StartDate time.Time
	FiledAt   time.Time
	FiledBy   *string
	Lines     jsonbValue[[]vatreturn.OSSLine]
}

func (r *VATReturnRepo) OSSFilings(ctx context.Context) ([]vatreturn.OSSFiling, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var ms []ossFilingModel
	if err := tx.Raw(`SELECT start_date, filed_at, filed_by, lines FROM oss_returns ORDER BY start_date`).Scan(&ms).Error; err != nil {
		return nil, vatErr("OSSFilings", err)
	}
	out := make([]vatreturn.OSSFiling, len(ms))
	for i, m := range ms {
		s, e := vatreturn.Quarter(calendarDay(m.StartDate))
		out[i] = vatreturn.OSSFiling{Start: s, End: e, FiledAt: m.FiledAt, FiledBy: derefString(m.FiledBy), Lines: m.Lines.V}
		if out[i].Lines == nil {
			out[i].Lines = []vatreturn.OSSLine{}
		}
	}
	return out, nil
}

func (r *VATReturnRepo) FileOSS(ctx context.Context, f vatreturn.OSSFiling) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	lines := f.Lines
	if lines == nil {
		lines = []vatreturn.OSSLine{}
	}
	res := tx.Exec(`INSERT INTO oss_returns (tenant_id, start_date, filed_at, filed_by, lines) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (tenant_id, start_date) DO NOTHING`,
		tenant.IDFromContext(ctx), f.Start, f.FiledAt, byOf(f.FiledBy), jsonbValue[[]vatreturn.OSSLine]{V: lines})
	if res.Error != nil {
		return vatErr("FileOSS", res.Error)
	}
	if res.RowsAffected == 0 {
		return vatreturn.ErrOSSFiled
	}
	return nil
}

func (r *VATReturnRepo) OSSRegistered(ctx context.Context) (bool, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return false, err
	}
	var out []bool
	if err := tx.Raw(`SELECT oss_registered FROM bookkeeping_settings`).Scan(&out).Error; err != nil {
		return false, vatErr("OSSRegistered", err)
	}
	return len(out) > 0 && out[0], nil
}

func (r *VATReturnRepo) SetOSSRegistered(ctx context.Context, on bool) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	if err := tx.Exec(`INSERT INTO bookkeeping_settings (tenant_id, oss_registered) VALUES (?, ?)
		ON CONFLICT (tenant_id) DO UPDATE SET oss_registered = EXCLUDED.oss_registered`, tenant.IDFromContext(ctx), on).Error; err != nil {
		return vatErr("SetOSSRegistered", err)
	}
	return nil
}
