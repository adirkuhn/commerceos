package repositories

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

type invoiceModel struct {
	ID               string `gorm:"primaryKey;type:uuid;default:gen_random_uuid()"`
	TenantID         string `gorm:"type:uuid"`
	Number           string
	Status           string
	CustomerID       *string `gorm:"type:uuid"`
	SalesOrderID     *string `gorm:"type:uuid"`
	BillToName       string
	BillToAttention  string
	BillToAddress1   string `gorm:"column:bill_to_address_1"`
	BillToAddress2   string `gorm:"column:bill_to_address_2"`
	BillToPostcode   string
	BillToCity       string
	BillToCountry    string
	BillToEmail      string
	BillToVATNumber  string `gorm:"column:bill_to_vat_number"`
	Reference        string
	Currency         string
	PricesIncludeTax bool
	Language         string
	IssueDate        *time.Time `gorm:"type:date"`
	DueDate          *time.Time `gorm:"type:date"`
	PaymentTermDays  int
	Notes            string
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

func (invoiceModel) TableName() string { return "invoices" }

type invoiceLineModel struct {
	ID                 string `gorm:"primaryKey;type:uuid;default:gen_random_uuid()"`
	TenantID           string `gorm:"type:uuid"`
	InvoiceID          string `gorm:"type:uuid"`
	Position           int
	Description        string
	QuantityMilli      int64
	UnitPriceMinor     int64
	VATCodeID          *string `gorm:"column:vat_code_id;type:uuid"`
	VATRateBasisPoints int     `gorm:"column:vat_rate_basis_points"`
	ProductID          *string `gorm:"type:uuid"`
	SKUID              *string `gorm:"column:sku_id;type:uuid"`
	LedgerAccountID    *string `gorm:"type:uuid"`
}

func (invoiceLineModel) TableName() string { return "invoice_lines" }

// InvoiceRepo stores invoices.Invoice; RLS scopes it to the tenant in ctx.
type InvoiceRepo struct{ db *gorm.DB }

func NewInvoiceRepo(db *gorm.DB) *InvoiceRepo { return &InvoiceRepo{db: db} }

func (r *InvoiceRepo) tx(ctx context.Context) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("invoiceRepo: operation called outside a transaction")
	}
	return tx.WithContext(ctx), nil
}

func (r *InvoiceRepo) Create(ctx context.Context, inv *invoices.Invoice) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	m := invoiceToModel(inv)
	if err := tx.Create(&m).Error; err != nil {
		return invoiceConstraintError("create", err)
	}
	inv.ID = m.ID
	return r.saveLines(tx, inv)
}

func (r *InvoiceRepo) Update(ctx context.Context, inv *invoices.Invoice) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	m := invoiceToModel(inv)
	res := tx.Model(&invoiceModel{}).Where("id = ?", inv.ID).Select("*").Omit("id", "tenant_id", "created_at").Updates(&m)
	if res.Error != nil {
		return invoiceConstraintError("update", res.Error)
	}
	if res.RowsAffected == 0 {
		return invoices.ErrNotFound
	}
	if err := tx.Where("invoice_id = ?", inv.ID).Delete(&invoiceLineModel{}).Error; err != nil {
		return fmt.Errorf("invoiceRepo.Update lines: %w", err)
	}
	return r.saveLines(tx, inv)
}

func (r *InvoiceRepo) saveLines(tx *gorm.DB, inv *invoices.Invoice) error {
	if len(inv.Lines) == 0 {
		return nil
	}
	rows := make([]invoiceLineModel, len(inv.Lines))
	for i, l := range inv.Lines {
		rows[i] = invoiceLineModel{
			TenantID: inv.TenantID, InvoiceID: inv.ID, Position: i, Description: l.Description,
			QuantityMilli: l.QuantityMilli, UnitPriceMinor: l.UnitPriceMinor, VATCodeID: l.VATCodeID,
			VATRateBasisPoints: l.VATRateBasisPoints, ProductID: l.ProductID, SKUID: l.SKUID, LedgerAccountID: l.LedgerAccountID,
		}
	}
	if err := tx.Create(&rows).Error; err != nil {
		return fmt.Errorf("invoiceRepo lines: %w", err)
	}
	for i := range inv.Lines {
		inv.Lines[i].ID, inv.Lines[i].Position = rows[i].ID, i
	}
	return nil
}

func (r *InvoiceRepo) Get(ctx context.Context, id string) (*invoices.Invoice, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []invoiceModel
	if err := tx.Where("id = ?", id).Limit(1).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("invoiceRepo.Get: %w", err)
	}
	if len(rows) == 0 {
		return nil, invoices.ErrNotFound
	}
	out, err := r.withLines(tx, rows)
	if err != nil {
		return nil, err
	}
	return &out[0], nil
}

func (r *InvoiceRepo) FindBySalesOrder(ctx context.Context, salesOrderID string) (*invoices.Invoice, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []invoiceModel
	if err := tx.Where("sales_order_id = ?", salesOrderID).Limit(1).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("invoiceRepo.FindBySalesOrder: %w", err)
	}
	if len(rows) == 0 {
		return nil, invoices.ErrNotFound
	}
	out, err := r.withLines(tx, rows)
	if err != nil {
		return nil, err
	}
	return &out[0], nil
}

func (r *InvoiceRepo) List(ctx context.Context, f invoices.Filter) ([]invoices.Invoice, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	q := tx.Model(&invoiceModel{})
	if f.Status != "" {
		q = q.Where("status = ?", string(f.Status))
	}
	if f.CustomerID != "" {
		q = q.Where("customer_id = ?", f.CustomerID)
	}
	if s := strings.TrimSpace(f.Query); s != "" {
		like := "%" + strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(s) + "%"
		q = q.Where("number ILIKE ? OR bill_to_name ILIKE ? OR reference ILIKE ?", like, like, like)
	}
	var rows []invoiceModel
	if err := q.Order("created_at DESC").Limit(500).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("invoiceRepo.List: %w", err)
	}
	return r.withLines(tx, rows)
}

func (r *InvoiceRepo) Delete(ctx context.Context, id string) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	res := tx.Where("id = ?", id).Delete(&invoiceModel{})
	if res.Error != nil {
		return fmt.Errorf("invoiceRepo.Delete: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return invoices.ErrNotFound
	}
	return nil
}

func (r *InvoiceRepo) NextNumber(ctx context.Context, year int) (int, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return 0, err
	}
	var next int
	err = tx.Raw(`INSERT INTO invoice_number_counters (tenant_id, year, last) VALUES (?, ?, 1)
		ON CONFLICT (tenant_id, year) DO UPDATE SET last = invoice_number_counters.last + 1
		RETURNING last`, tenant.IDFromContext(ctx), year).Scan(&next).Error
	if err != nil {
		return 0, fmt.Errorf("invoiceRepo.NextNumber: %w", err)
	}
	return next, nil
}

func (r *InvoiceRepo) withLines(tx *gorm.DB, rows []invoiceModel) ([]invoices.Invoice, error) {
	if len(rows) == 0 {
		return []invoices.Invoice{}, nil
	}
	ids := make([]string, len(rows))
	for i, m := range rows {
		ids[i] = m.ID
	}
	var lines []invoiceLineModel
	if err := tx.Where("invoice_id IN ?", ids).Order("invoice_id, position").Find(&lines).Error; err != nil {
		return nil, fmt.Errorf("invoiceRepo lines: %w", err)
	}
	byInvoice := map[string][]invoices.Line{}
	for _, l := range lines {
		byInvoice[l.InvoiceID] = append(byInvoice[l.InvoiceID], invoices.Line{
			ID: l.ID, Position: l.Position, Description: l.Description, QuantityMilli: l.QuantityMilli,
			UnitPriceMinor: l.UnitPriceMinor, VATCodeID: l.VATCodeID, VATRateBasisPoints: l.VATRateBasisPoints,
			ProductID: l.ProductID, SKUID: l.SKUID, LedgerAccountID: l.LedgerAccountID,
		})
	}
	out := make([]invoices.Invoice, len(rows))
	for i, m := range rows {
		out[i] = invoiceFromModel(m, byInvoice[m.ID])
	}
	return out, nil
}

func invoiceToModel(inv *invoices.Invoice) invoiceModel {
	b := inv.BillTo
	return invoiceModel{
		ID: inv.ID, TenantID: inv.TenantID, Number: inv.Number, Status: string(inv.Status),
		CustomerID: inv.CustomerID, SalesOrderID: inv.SalesOrderID,
		BillToName: b.Name, BillToAttention: b.Attention, BillToAddress1: b.Address1, BillToAddress2: b.Address2,
		BillToPostcode: b.Postcode, BillToCity: b.City, BillToCountry: b.Country, BillToEmail: b.Email, BillToVATNumber: b.VATNumber,
		Reference: inv.Reference, Currency: inv.Currency, PricesIncludeTax: inv.PricesIncludeTax, Language: inv.Language,
		IssueDate: inv.IssueDate, DueDate: inv.DueDate, PaymentTermDays: inv.PaymentTermDays, Notes: inv.Notes,
		CreatedAt: inv.CreatedAt, UpdatedAt: inv.UpdatedAt,
	}
}

func invoiceFromModel(m invoiceModel, lines []invoices.Line) invoices.Invoice {
	if lines == nil {
		lines = []invoices.Line{}
	}
	return invoices.Invoice{
		ID: m.ID, TenantID: m.TenantID, Number: m.Number, Status: invoices.Status(m.Status),
		CustomerID: m.CustomerID, SalesOrderID: m.SalesOrderID,
		BillTo: invoices.BillTo{
			Name: m.BillToName, Attention: m.BillToAttention, Address1: m.BillToAddress1, Address2: m.BillToAddress2,
			Postcode: m.BillToPostcode, City: m.BillToCity, Country: m.BillToCountry, Email: m.BillToEmail, VATNumber: m.BillToVATNumber,
		},
		Reference: m.Reference, Currency: m.Currency, PricesIncludeTax: m.PricesIncludeTax, Language: m.Language,
		IssueDate: utcDate(m.IssueDate), DueDate: utcDate(m.DueDate), PaymentTermDays: m.PaymentTermDays, Notes: m.Notes,
		Lines: lines, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
	}
}

func utcDate(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	y, mo, d := t.Date()
	out := time.Date(y, mo, d, 0, 0, 0, 0, time.UTC)
	return &out
}

func invoiceConstraintError(op string, err error) error {
	if strings.Contains(err.Error(), "invoices_tenant_sales_order_idx") {
		return invoices.ErrOrderAlreadyInvoiced
	}
	return fmt.Errorf("invoiceRepo.%s: %w", op, err)
}
