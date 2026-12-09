package repositories

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

// RecurringInvoiceRepo stores invoices.Recurring in recurring_invoices and
// recurring_invoice_lines.
type RecurringInvoiceRepo struct{ db *gorm.DB }

func NewRecurringInvoiceRepo(db *gorm.DB) *RecurringInvoiceRepo { return &RecurringInvoiceRepo{db: db} }

var _ invoices.RecurringRepository = (*RecurringInvoiceRepo)(nil)

type recurringModel struct {
	ID               string     `gorm:"column:id;primaryKey;type:uuid;default:gen_random_uuid()"`
	TenantID         string     `gorm:"column:tenant_id"`
	CustomerID       string     `gorm:"column:customer_id"`
	Reference        string     `gorm:"column:reference"`
	Currency         string     `gorm:"column:currency"`
	PricesIncludeTax bool       `gorm:"column:prices_include_tax"`
	Language         string     `gorm:"column:language"`
	PaymentTermDays  *int       `gorm:"column:payment_term_days"`
	WorkflowID       *string    `gorm:"column:workflow_id;type:uuid"`
	Notes            string     `gorm:"column:notes"`
	LayoutID         *string    `gorm:"column:layout_id"`
	Every            int        `gorm:"column:every"`
	Unit             string     `gorm:"column:unit"`
	StartDate        time.Time  `gorm:"column:start_date;type:date"`
	NextDate         time.Time  `gorm:"column:next_date;type:date"`
	EndDate          *time.Time `gorm:"column:end_date;type:date"`
	AutoSend         bool       `gorm:"column:auto_send"`
	Active           bool       `gorm:"column:active"`
	CreatedAt        time.Time  `gorm:"column:created_at;autoCreateTime:false"`
	UpdatedAt        time.Time  `gorm:"column:updated_at;autoUpdateTime:false"`
}

func (recurringModel) TableName() string { return "recurring_invoices" }

type recurringLineModel struct {
	RecurringID     string  `gorm:"column:recurring_invoice_id;primaryKey"`
	TenantID        string  `gorm:"column:tenant_id"`
	Position        int     `gorm:"column:position;primaryKey"`
	Description     string  `gorm:"column:description"`
	QuantityMilli   int64   `gorm:"column:quantity_milli"`
	UnitPriceMinor  int64   `gorm:"column:unit_price_minor"`
	VATCodeID       *string `gorm:"column:vat_code_id"`
	LedgerAccountID *string `gorm:"column:ledger_account_id"`
}

func (recurringLineModel) TableName() string { return "recurring_invoice_lines" }

func (r *RecurringInvoiceRepo) tx(ctx context.Context) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("recurringInvoiceRepo: operation called outside a transaction")
	}
	return tx.WithContext(ctx), nil
}

func (r *RecurringInvoiceRepo) Create(ctx context.Context, rec *invoices.Recurring) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	m := toRecurringModel(rec)
	if err := tx.Create(&m).Error; err != nil {
		return recurringError("Create", err)
	}
	rec.ID = m.ID
	return r.insertLines(tx, rec)
}

func (r *RecurringInvoiceRepo) Get(ctx context.Context, id string) (*invoices.Recurring, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var m recurringModel
	if err := tx.Where("id = ?", id).First(&m).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, invoices.ErrRecurringNotFound
		}
		return nil, fmt.Errorf("recurringInvoiceRepo.Get: %w", err)
	}
	out, err := r.withLines(tx, []recurringModel{m})
	if err != nil {
		return nil, err
	}
	return &out[0], nil
}

func (r *RecurringInvoiceRepo) List(ctx context.Context) ([]invoices.Recurring, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []recurringModel
	if err := tx.Order("created_at DESC, id").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("recurringInvoiceRepo.List: %w", err)
	}
	return r.withLines(tx, rows)
}

func (r *RecurringInvoiceRepo) ListDue(ctx context.Context, today time.Time) ([]invoices.Recurring, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []recurringModel
	if err := tx.Where("active AND next_date <= ? AND (end_date IS NULL OR next_date <= end_date)", today.Format("2006-01-02")).
		Order("next_date, id").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("recurringInvoiceRepo.ListDue: %w", err)
	}
	return r.withLines(tx, rows)
}

func (r *RecurringInvoiceRepo) Update(ctx context.Context, rec *invoices.Recurring) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	m := toRecurringModel(rec)
	res := tx.Model(&recurringModel{}).Where("id = ?", rec.ID).Select("*").Omit("id", "tenant_id", "created_at").Updates(&m)
	if res.Error != nil {
		return recurringError("Update", res.Error)
	}
	if res.RowsAffected == 0 {
		return invoices.ErrRecurringNotFound
	}
	if err := tx.Where("recurring_invoice_id = ?", rec.ID).Delete(&recurringLineModel{}).Error; err != nil {
		return fmt.Errorf("recurringInvoiceRepo.Update lines: %w", err)
	}
	return r.insertLines(tx, rec)
}

func (r *RecurringInvoiceRepo) Delete(ctx context.Context, id string) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	res := tx.Where("id = ?", id).Delete(&recurringModel{})
	if res.Error != nil {
		return fmt.Errorf("recurringInvoiceRepo.Delete: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return invoices.ErrRecurringNotFound
	}
	return nil
}

func (r *RecurringInvoiceRepo) insertLines(tx *gorm.DB, rec *invoices.Recurring) error {
	if len(rec.Lines) == 0 {
		return nil
	}
	lines := make([]recurringLineModel, len(rec.Lines))
	for i, l := range rec.Lines {
		lines[i] = recurringLineModel{RecurringID: rec.ID, TenantID: rec.TenantID, Position: i, Description: l.Description,
			QuantityMilli: l.QuantityMilli, UnitPriceMinor: l.UnitPriceMinor, VATCodeID: l.VATCodeID, LedgerAccountID: l.LedgerAccountID}
	}
	if err := tx.Create(&lines).Error; err != nil {
		return fmt.Errorf("recurringInvoiceRepo: lines: %w", lineCategoryError(err))
	}
	return nil
}

func (r *RecurringInvoiceRepo) withLines(tx *gorm.DB, rows []recurringModel) ([]invoices.Recurring, error) {
	out := make([]invoices.Recurring, len(rows))
	if len(rows) == 0 {
		return out, nil
	}
	ids := make([]string, len(rows))
	for i, m := range rows {
		ids[i] = m.ID
	}
	var lines []recurringLineModel
	if err := tx.Where("recurring_invoice_id IN ?", ids).Order("position").Find(&lines).Error; err != nil {
		return nil, fmt.Errorf("recurringInvoiceRepo: lines: %w", err)
	}
	names := map[string]string{}
	customerIDs := make([]string, len(rows))
	for i, m := range rows {
		customerIDs[i] = m.CustomerID
	}
	var named []struct {
		ID             string `gorm:"column:id"`
		FirstName      string `gorm:"column:first_name"`
		LastName       string `gorm:"column:last_name"`
		BillingCompany string `gorm:"column:billing_company"`
		Email          string `gorm:"column:email"`
	}
	if err := tx.Raw(`SELECT id, first_name, last_name, billing_company, email FROM customers WHERE id IN ?`, customerIDs).Scan(&named).Error; err != nil {
		return nil, fmt.Errorf("recurringInvoiceRepo: customers: %w", err)
	}
	for _, n := range named {
		names[n.ID] = customerNameRow{FirstName: n.FirstName, LastName: n.LastName, BillingCompany: n.BillingCompany, Email: n.Email}.displayName()
	}
	byID := map[string][]invoices.RecurringLine{}
	for _, l := range lines {
		byID[l.RecurringID] = append(byID[l.RecurringID], invoices.RecurringLine{Description: l.Description, QuantityMilli: l.QuantityMilli,
			UnitPriceMinor: l.UnitPriceMinor, VATCodeID: l.VATCodeID, LedgerAccountID: l.LedgerAccountID})
	}
	for i, m := range rows {
		out[i] = invoices.Recurring{ID: m.ID, TenantID: m.TenantID, CustomerID: m.CustomerID, CustomerName: names[m.CustomerID], Reference: m.Reference, Currency: m.Currency,
			PricesIncludeTax: m.PricesIncludeTax, Language: m.Language, PaymentTermDays: m.PaymentTermDays, WorkflowID: m.WorkflowID, Notes: m.Notes, LayoutID: m.LayoutID,
			Lines: byID[m.ID], Every: m.Every, Unit: invoices.Unit(m.Unit), StartDate: *utcDate(&m.StartDate), NextDate: *utcDate(&m.NextDate),
			EndDate: utcDate(m.EndDate), AutoSend: m.AutoSend, Active: m.Active, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt}
	}
	return out, nil
}

func toRecurringModel(r *invoices.Recurring) recurringModel {
	return recurringModel{ID: r.ID, TenantID: r.TenantID, CustomerID: r.CustomerID, Reference: r.Reference, Currency: r.Currency,
		PricesIncludeTax: r.PricesIncludeTax, Language: r.Language, PaymentTermDays: r.PaymentTermDays, WorkflowID: r.WorkflowID, Notes: r.Notes, LayoutID: r.LayoutID,
		Every: r.Every, Unit: string(r.Unit), StartDate: r.StartDate, NextDate: r.NextDate, EndDate: r.EndDate, AutoSend: r.AutoSend,
		Active: r.Active, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
}

// recurringError reads a refused layout pick.
func recurringError(op string, err error) error {
	if e := layoutPickError("recurring_invoices", err); e != nil {
		return e
	}
	return fmt.Errorf("recurringInvoiceRepo.%s: %w", op, err)
}
