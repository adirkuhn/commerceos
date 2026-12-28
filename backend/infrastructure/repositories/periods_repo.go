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

	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/domain/periods"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

type financialYearModel struct {
	ID        string    `gorm:"primaryKey;type:uuid;default:gen_random_uuid()"`
	TenantID  string    `gorm:"type:uuid"`
	StartDate time.Time `gorm:"type:date"`
	EndDate   time.Time `gorm:"type:date"`
	ClosedAt  *time.Time
	ClosedBy  *string `gorm:"type:uuid"`
}

func (financialYearModel) TableName() string { return "financial_years" }

type vatPeriodModel struct {
	ID        string    `gorm:"primaryKey;type:uuid;default:gen_random_uuid()"`
	TenantID  string    `gorm:"type:uuid"`
	StartDate time.Time `gorm:"type:date"`
	EndDate   time.Time `gorm:"type:date"`
	Frequency string
	FiledAt   *time.Time
}

func (vatPeriodModel) TableName() string { return "vat_periods" }

// PeriodsRepo stores a shop's financial years, VAT periods and VAT
// frequency (periods.Store). RLS scopes everything to the tenant in ctx;
// every query also names that tenant, so one run with the row security
// bypassed (a super admin) still reads and changes one shop only (#14).
type PeriodsRepo struct{ db *gorm.DB }

func NewPeriodsRepo(db *gorm.DB) *PeriodsRepo { return &PeriodsRepo{db: db} }

func (r *PeriodsRepo) tx(ctx context.Context) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("periodsRepo: operation called outside a transaction")
	}
	return tx.WithContext(ctx), nil
}

func periodsErr(op string, err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && strings.HasPrefix(pgErr.Message, "PERIOD_LOCKED") {
		return periods.ErrLocked
	}
	return fmt.Errorf("periodsRepo.%s: %w", op, err)
}

func calendarDay(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

func (r *PeriodsRepo) Years(ctx context.Context) ([]periods.Year, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []financialYearModel
	if err := tx.Where("tenant_id = ?", tenant.IDFromContext(ctx)).Order("start_date").Find(&rows).Error; err != nil {
		return nil, periodsErr("Years", err)
	}
	out := make([]periods.Year, len(rows))
	for i, m := range rows {
		out[i] = periods.Year{ID: m.ID, Start: calendarDay(m.StartDate), End: calendarDay(m.EndDate), ClosedAt: m.ClosedAt}
		if m.ClosedBy != nil {
			out[i].ClosedBy = *m.ClosedBy
		}
	}
	return out, nil
}

func (r *PeriodsRepo) VATPeriods(ctx context.Context) ([]periods.VATPeriod, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []vatPeriodModel
	if err := tx.Where("tenant_id = ?", tenant.IDFromContext(ctx)).Order("start_date").Find(&rows).Error; err != nil {
		return nil, periodsErr("VATPeriods", err)
	}
	out := make([]periods.VATPeriod, len(rows))
	for i, m := range rows {
		out[i] = periods.VATPeriod{ID: m.ID, Start: calendarDay(m.StartDate), End: calendarDay(m.EndDate), Frequency: periods.Frequency(m.Frequency),
			FiledAt: m.FiledAt}
	}
	return out, nil
}

func (r *PeriodsRepo) AddYears(ctx context.Context, ys []periods.Year) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	rows := make([]financialYearModel, len(ys))
	for i, y := range ys {
		rows[i] = financialYearModel{TenantID: tenant.IDFromContext(ctx), StartDate: y.Start, EndDate: y.End}
	}
	if err := tx.Create(&rows).Error; err != nil {
		return periodsErr("AddYears", err)
	}
	return nil
}

func (r *PeriodsRepo) DropYears(ctx context.Context, ids []string) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	if err := tx.Where("tenant_id = ? AND id IN ? AND closed_at IS NULL", tenant.IDFromContext(ctx), ids).Delete(&financialYearModel{}).Error; err != nil {
		return periodsErr("DropYears", err)
	}
	return nil
}

func (r *PeriodsRepo) AddVATPeriods(ctx context.Context, ps []periods.VATPeriod) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	rows := make([]vatPeriodModel, len(ps))
	for i, p := range ps {
		rows[i] = vatPeriodModel{TenantID: tenant.IDFromContext(ctx), StartDate: p.Start, EndDate: p.End, Frequency: string(p.Frequency)}
	}
	if err := tx.Create(&rows).Error; err != nil {
		return periodsErr("AddVATPeriods", err)
	}
	return nil
}

func (r *PeriodsRepo) DropVATPeriods(ctx context.Context, ids []string) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	if err := tx.Where("tenant_id = ? AND id IN ? AND filed_at IS NULL", tenant.IDFromContext(ctx), ids).Delete(&vatPeriodModel{}).Error; err != nil {
		return periodsErr("DropVATPeriods", err)
	}
	return nil
}

func (r *PeriodsRepo) SetClosed(ctx context.Context, id string, at *time.Time, by string) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	var closedBy *string
	if _, err := uuid.Parse(by); err == nil && at != nil {
		closedBy = &by
	}
	res := tx.Model(&financialYearModel{}).Where("tenant_id = ? AND id = ?", tenant.IDFromContext(ctx), id).Updates(map[string]any{"closed_at": at, "closed_by": closedBy})
	if res.Error != nil {
		return periodsErr("SetClosed", res.Error)
	}
	if res.RowsAffected == 0 {
		return periods.ErrYearNotFound
	}
	return nil
}

func (r *PeriodsRepo) Frequency(ctx context.Context) (periods.Frequency, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return "", err
	}
	var f []string
	if err := tx.Raw("SELECT vat_frequency FROM bookkeeping_settings WHERE tenant_id = ?", tenant.IDFromContext(ctx)).Scan(&f).Error; err != nil {
		return "", periodsErr("Frequency", err)
	}
	if len(f) == 0 {
		return periods.DefaultFrequency, nil
	}
	return periods.Frequency(f[0]), nil
}

func (r *PeriodsRepo) SetFrequency(ctx context.Context, f periods.Frequency) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	if err := tx.Exec(`INSERT INTO bookkeeping_settings (tenant_id, vat_frequency) VALUES (?, ?)
		ON CONFLICT (tenant_id) DO UPDATE SET vat_frequency = EXCLUDED.vat_frequency`, tenant.IDFromContext(ctx), string(f)).Error; err != nil {
		return periodsErr("SetFrequency", err)
	}
	return nil
}

func (r *PeriodsRepo) StartMonth(ctx context.Context) (int, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return 0, err
	}
	var m []int
	if err := tx.Raw("SELECT fiscal_year_start_month FROM bookkeeping_settings WHERE tenant_id = ?", tenant.IDFromContext(ctx)).Scan(&m).Error; err != nil {
		return 0, periodsErr("StartMonth", err)
	}
	if len(m) == 0 {
		return periods.DefaultStartMonth, nil
	}
	return m[0], nil
}

func (r *PeriodsRepo) SetStartMonth(ctx context.Context, month int) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	if err := tx.Exec(`INSERT INTO bookkeeping_settings (tenant_id, fiscal_year_start_month) VALUES (?, ?)
		ON CONFLICT (tenant_id) DO UPDATE SET fiscal_year_start_month = EXCLUDED.fiscal_year_start_month`, tenant.IDFromContext(ctx), month).Error; err != nil {
		return periodsErr("SetStartMonth", err)
	}
	return nil
}

type dayRow struct{ D *time.Time }

// oneDay reads one day; q takes the tenant as its only argument (@tenant).
func (r *PeriodsRepo) oneDay(ctx context.Context, op, q string) (*time.Time, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var row dayRow
	if err := tx.Raw(q, map[string]any{"tenant": tenant.IDFromContext(ctx)}).Scan(&row).Error; err != nil {
		return nil, periodsErr(op, err)
	}
	if row.D == nil {
		return nil, nil
	}
	d := calendarDay(*row.D)
	return &d, nil
}

func (r *PeriodsRepo) FirstDay(ctx context.Context) (*time.Time, error) {
	return r.oneDay(ctx, "FirstDay", `SELECT COALESCE((SELECT b.books_from FROM bookkeeping_settings b WHERE b.tenant_id = s.tenant_id),
			LEAST((SELECT min(entry_date) FROM journal_entries e WHERE e.tenant_id = s.tenant_id), s.set_up_at::date)) AS d
		FROM chart_setups s WHERE s.tenant_id = @tenant`)
}

func (r *PeriodsRepo) BooksFrom(ctx context.Context) (*time.Time, error) {
	return r.oneDay(ctx, "BooksFrom", `SELECT books_from AS d FROM bookkeeping_settings WHERE tenant_id = @tenant`)
}

func (r *PeriodsRepo) LastEntryDay(ctx context.Context) (*time.Time, error) {
	return r.oneDay(ctx, "LastEntryDay", `SELECT max(entry_date) AS d FROM journal_entries WHERE tenant_id = @tenant`)
}

func (r *PeriodsRepo) Lock(ctx context.Context) (periods.Lock, error) {
	years, err := r.oneDay(ctx, "Lock", `SELECT max(end_date) AS d FROM financial_years WHERE tenant_id = @tenant AND closed_at IS NOT NULL`)
	if err != nil {
		return periods.Lock{}, err
	}
	vat, err := r.oneDay(ctx, "Lock", `SELECT max(end_date) AS d FROM vat_periods WHERE tenant_id = @tenant AND filed_at IS NOT NULL`)
	if err != nil {
		return periods.Lock{}, err
	}
	from, err := r.BooksFrom(ctx)
	if err != nil {
		return periods.Lock{}, err
	}
	return periods.Lock{YearsTo: years, VATTo: vat, BooksFrom: from}, nil
}

func (r *PeriodsRepo) LockYears(ctx context.Context) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(?, 0))", "periods:"+tenant.IDFromContext(ctx)).Error; err != nil {
		return fmt.Errorf("periodsRepo.LockYears: %w", err)
	}
	return nil
}

type plRow struct {
	ID      string
	Code    string
	Name    string
	Balance int64
}

// ProfitAndLoss is each P&L account's balance from from through to. A
// closing entry (or its reversal on a reopen) is left out: it moves
// the result, it does not earn or spend, so a closed year reads as it was
// closed.
func (r *PeriodsRepo) ProfitAndLoss(ctx context.Context, from, to time.Time) ([]periods.AccountBalance, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []plRow
	if err := tx.Raw(`SELECT a.id, a.code, a.name, SUM(l.amount_minor) AS balance
		FROM ledger_accounts a
		JOIN journal_lines l ON l.ledger_account_id = a.id
		JOIN journal_entries e ON e.id = l.entry_id
		WHERE a.tenant_id = ? AND a.type IN ? AND e.entry_date BETWEEN ? AND ?
			AND e.kind <> 'closing'
			AND NOT EXISTS (SELECT 1 FROM journal_entries c WHERE c.id = e.reverses_entry_id AND c.kind = 'closing')
		GROUP BY a.id, a.code, a.name, a.position
		HAVING SUM(l.amount_minor) <> 0
		ORDER BY a.position, a.code`, tenant.IDFromContext(ctx), plTypes(), from, to).Scan(&rows).Error; err != nil {
		return nil, periodsErr("ProfitAndLoss", err)
	}
	out := make([]periods.AccountBalance, len(rows))
	for i, m := range rows {
		out[i] = periods.AccountBalance{AccountID: m.ID, Code: m.Code, Name: m.Name, BalanceMinor: m.Balance}
	}
	return out, nil
}

func plTypes() []string {
	out := make([]string, len(ledger.ProfitAndLossTypes))
	for i, t := range ledger.ProfitAndLossTypes {
		out[i] = string(t)
	}
	return out
}
