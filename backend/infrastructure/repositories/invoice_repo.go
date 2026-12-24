package repositories

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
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
	FXRateMicros     *int64 `gorm:"column:fx_rate_micros"`
	PricesIncludeTax bool
	Language         string
	IssueDate        *time.Time `gorm:"type:date"`
	DueDate          *time.Time `gorm:"type:date"`
	PaymentTermDays  int
	Notes            string
	CreditsInvoiceID *string `gorm:"type:uuid"`
	LayoutID         *string `gorm:"type:uuid"`
	RecurringID      *string `gorm:"column:recurring_invoice_id;type:uuid"`
	WorkflowID       *string `gorm:"column:workflow_id;type:uuid"`
	SenderIdentityID *string `gorm:"column:sender_identity_id;type:uuid"`
	PaymentText      *string
	External         bool
	LinesEdited      bool
	RefundReview     bool
	FileURL          *string
	FileName         *string
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

func (invoiceModel) TableName() string { return "invoices" }

type invoicePaymentModel struct {
	ID                string    `gorm:"primaryKey;type:uuid;default:gen_random_uuid()"`
	TenantID          string    `gorm:"type:uuid"`
	InvoiceID         string    `gorm:"type:uuid"`
	PaidOn            time.Time `gorm:"type:date"`
	AmountMinor       int64
	Note              string
	BankTransactionID *string `gorm:"type:uuid"`
	BankLink          string
	LedgerAccountID   *string `gorm:"type:uuid"`
	CreatedAt         time.Time
}

func (invoicePaymentModel) TableName() string { return "invoice_payments" }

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
	// NetMinor and VATMinor: the amounts a line copied from an order was
	// charged (invoices.Line.NetMinor); NULL on a line typed in.
	NetMinor *int64
	VATMinor *int64 `gorm:"column:vat_minor"`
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
		// A line saved again keeps its id (Update deleted the old rows
		// first), so an editor holding it still names the same line; a
		// new one gets one here (one batch insert names every id or none).
		id := l.ID
		if id == "" {
			id = uuid.NewString()
		}
		rows[i] = invoiceLineModel{
			ID: id, TenantID: inv.TenantID, InvoiceID: inv.ID, Position: i, Description: l.Description,
			QuantityMilli: l.QuantityMilli, UnitPriceMinor: l.UnitPriceMinor, VATCodeID: l.VATCodeID,
			VATRateBasisPoints: l.VATRateBasisPoints, ProductID: l.ProductID, SKUID: l.SKUID, LedgerAccountID: l.LedgerAccountID,
			NetMinor: l.NetMinor, VATMinor: l.VATMinor,
		}
	}
	if err := tx.Create(&rows).Error; err != nil {
		return fmt.Errorf("invoiceRepo lines: %w", lineCategoryError(err))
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

// GetForUpdate is Get after locking the invoice's row (SELECT … FOR
// UPDATE) for the rest of the transaction.
func (r *InvoiceRepo) GetForUpdate(ctx context.Context, id string) (*invoices.Invoice, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var ids []string
	if err := tx.Raw(`SELECT id FROM invoices WHERE id = ? FOR UPDATE`, id).Scan(&ids).Error; err != nil {
		return nil, fmt.Errorf("invoiceRepo.GetForUpdate: %w", err)
	}
	if len(ids) == 0 {
		return nil, invoices.ErrNotFound
	}
	return r.Get(ctx, id)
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

// invoicePageSize is the page an unpaged, limited list gets.
const invoicePageSize = 500

func (r *InvoiceRepo) List(ctx context.Context, f invoices.Filter) ([]invoices.Invoice, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	q := invoiceFilter(ownTenant(ctx, tx.Model(&invoiceModel{})), f).
		Order("issue_date DESC NULLS FIRST, number DESC NULLS FIRST, created_at DESC, id DESC")
	if !f.Unlimited {
		per := f.PerPage
		if per <= 0 {
			per = invoicePageSize
		}
		q = q.Limit(per).Offset(max(f.Page-1, 0) * per)
	}
	var rows []invoiceModel
	if err := q.Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("invoiceRepo.List: %w", err)
	}
	return r.withLines(tx, rows)
}

func (r *InvoiceRepo) Count(ctx context.Context, f invoices.Filter) (int, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return 0, err
	}
	var n int64
	if err := invoiceFilter(ownTenant(ctx, tx.Model(&invoiceModel{})), f).Count(&n).Error; err != nil {
		return 0, fmt.Errorf("invoiceRepo.Count: %w", err)
	}
	return int(n), nil
}

// rulePaymentFailed matches, on invoices, those an order rule issued but
// could not record their order's payment on (the rule's failure at its
// payment step), still without a payment and not credited.
const rulePaymentFailed = `invoices.status = 'issued' AND invoices.sales_order_id IS NOT NULL
	AND EXISTS (SELECT 1 FROM sales_order_activities a
		WHERE a.tenant_id = invoices.tenant_id AND a.sales_order_id = invoices.sales_order_id
		AND a.activity_type = 'invoice_rule_failed' AND a.metadata->>'step' = 'payment')
	AND NOT EXISTS (SELECT 1 FROM invoice_payments p WHERE p.invoice_id = invoices.id)
	AND NOT EXISTS (SELECT 1 FROM invoices c WHERE c.credits_invoice_id = invoices.id AND c.status = 'issued')`

// invoiceFilter narrows q to the invoices f matches.
func invoiceFilter(q *gorm.DB, f invoices.Filter) *gorm.DB {
	if f.Status != "" {
		q = q.Where("status = ?", string(f.Status))
	}
	if f.RecurringID != "" {
		q = q.Where("recurring_invoice_id = ?", f.RecurringID)
	}
	if f.CustomerID != "" {
		q = q.Where("customer_id = ?", f.CustomerID)
	}
	if f.External != nil {
		q = q.Where("external = ?", *f.External)
	}
	if f.WithoutCreditNotes {
		q = q.Where("credits_invoice_id IS NULL")
	}
	if f.RulePaymentFailed {
		q = q.Where(rulePaymentFailed)
	}
	if s := strings.TrimSpace(f.Query); s != "" {
		like := "%" + strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(s) + "%"
		q = q.Where("number ILIKE ? OR bill_to_name ILIKE ? OR reference ILIKE ?", like, like, like)
	}
	return q
}

func (r *InvoiceRepo) Delete(ctx context.Context, id string) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	res := tx.Where("id = ?", id).Delete(&invoiceModel{})
	if res.Error != nil {
		if strings.Contains(res.Error.Error(), "invoices_credits_invoice_id_fkey") {
			// Only an external invoice is deleted once issued; a credit
			// note, even a draft one, holds on to it.
			return fmt.Errorf("invoiceRepo.Delete: %w", invoices.ErrExternalCredited)
		}
		return fmt.Errorf("invoiceRepo.Delete: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return invoices.ErrNotFound
	}
	return nil
}

func (r *InvoiceRepo) NextNumber(ctx context.Context, format string, year int) (int, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return 0, err
	}
	var next int
	err = tx.Raw(`INSERT INTO invoice_number_counters (tenant_id, series, year, last) VALUES (?, ?, ?, 1)
		ON CONFLICT (tenant_id, series, year) DO UPDATE SET last = invoice_number_counters.last + 1
		RETURNING last`, tenant.IDFromContext(ctx), format, year).Scan(&next).Error
	if err != nil {
		return 0, fmt.Errorf("invoiceRepo.NextNumber: %w", err)
	}
	return next, nil
}

func (r *InvoiceRepo) PeekNumber(ctx context.Context, format string, year int) (int, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return 0, err
	}
	var last int
	err = tx.Raw(`SELECT COALESCE(MAX(last), 0) FROM invoice_number_counters WHERE tenant_id = ? AND series = ? AND year = ?`, tenant.IDFromContext(ctx), format, year).Scan(&last).Error
	if err != nil {
		return 0, fmt.Errorf("invoiceRepo.PeekNumber: %w", err)
	}
	return last + 1, nil
}

func (r *InvoiceRepo) AddPayment(ctx context.Context, p *invoices.Payment) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	m := invoicePaymentModel{
		TenantID: tenant.IDFromContext(ctx), InvoiceID: p.InvoiceID, PaidOn: p.PaidOn, AmountMinor: p.AmountMinor,
		Note: p.Note, BankTransactionID: p.BankTransactionID, BankLink: p.BankLink, LedgerAccountID: p.LedgerAccountID, CreatedAt: p.CreatedAt,
	}
	if m.CreatedAt.IsZero() {
		m.CreatedAt = time.Now().UTC()
	}
	if err := tx.Create(&m).Error; err != nil {
		return fmt.Errorf("invoiceRepo.AddPayment: %w", err)
	}
	p.ID, p.CreatedAt = m.ID, m.CreatedAt
	return nil
}

// DeletePayment removes the payment and the ids its sources gave it
// (external_refs): every source -- the order rule, a bank match, the
// bookkeeping import -- may record it again afterwards. This holds for
// every path that deletes one: the invoice page, an order's payment
// removal and banking's unlink (DeletePaymentInTx).
func (r *InvoiceRepo) DeletePayment(ctx context.Context, invoiceID, paymentID string) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	res := tx.Where("id = ? AND invoice_id = ?", paymentID, invoiceID).Delete(&invoicePaymentModel{})
	if res.Error != nil {
		return fmt.Errorf("invoiceRepo.DeletePayment: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return invoices.ErrPaymentNotFound
	}
	// Every id a source gave the payment goes with it (external_refs has
	// no foreign key), so each source can record it again: the order rule
	// once the order is paid again, a bank match after an unlink, the
	// bookkeeping import on its next run.
	if err := tx.Exec("DELETE FROM external_refs WHERE entity = 'invoice_payment' AND entity_id = ?", paymentID).Error; err != nil {
		return fmt.Errorf("invoiceRepo.DeletePayment: %w", err)
	}
	return nil
}

// BookPayment saves how a payment is booked: its bank transaction (and
// how it was matched) or the account it was paid from.
func (r *InvoiceRepo) BookPayment(ctx context.Context, p invoices.Payment) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	res := tx.Model(&invoicePaymentModel{}).Where("id = ? AND invoice_id = ?", p.ID, p.InvoiceID).
		Updates(map[string]any{"bank_transaction_id": p.BankTransactionID, "bank_link": p.BankLink, "ledger_account_id": p.LedgerAccountID})
	if res.Error != nil {
		return fmt.Errorf("invoiceRepo.BookPayment: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return invoices.ErrPaymentNotFound
	}
	return nil
}

// withLines reads the invoices' lines, payments, issued credit notes and,
// for credit notes, the number of the invoice they credit.
func (r *InvoiceRepo) withLines(tx *gorm.DB, rows []invoiceModel) ([]invoices.Invoice, error) {
	if len(rows) == 0 {
		return []invoices.Invoice{}, nil
	}
	ids := make([]string, len(rows))
	var credited, creditNotes []string
	for i, m := range rows {
		ids[i] = m.ID
		if m.CreditsInvoiceID != nil {
			credited, creditNotes = append(credited, *m.CreditsInvoiceID), append(creditNotes, m.ID)
		}
	}
	byInvoice, err := r.linesOf(tx, ids)
	if err != nil {
		return nil, err
	}
	payments, err := r.paymentsOf(tx, ids)
	if err != nil {
		return nil, err
	}
	notes, err := r.creditNotesOf(tx, ids)
	if err != nil {
		return nil, err
	}
	numbers, err := r.numbersOf(tx, credited)
	if err != nil {
		return nil, err
	}
	refunds, err := r.creditedRefundsOf(tx, creditNotes)
	if err != nil {
		return nil, err
	}
	reminders, err := r.remindersOf(tx, ids)
	if err != nil {
		return nil, err
	}
	sent, err := r.sentOf(tx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]invoices.Invoice, len(rows))
	for i, m := range rows {
		inv := invoiceFromModel(m, byInvoice[m.ID])
		inv.Payments, inv.CreditNotes, inv.RemindersSent = payments[m.ID], notes[m.ID], reminders[m.ID]
		if at, ok := sent[m.ID]; ok {
			at := at.UTC()
			inv.SentAt = &at
		}
		if m.CreditsInvoiceID != nil {
			inv.CreditsNumber, inv.CreditedRefunds = numbers[*m.CreditsInvoiceID], refunds[m.ID]
		}
		out[i] = inv
	}
	return out, nil
}

// remindersOf counts the payment reminders sent for each invoice.
func (r *InvoiceRepo) remindersOf(tx *gorm.DB, ids []string) (map[string]int, error) {
	var rows []struct {
		InvoiceID string
		Sent      int
	}
	if err := tx.Table("invoice_reminders").Select("invoice_id, count(*) AS sent").Where("invoice_id IN ?", ids).
		Group("invoice_id").Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("invoiceRepo reminders: %w", err)
	}
	out := make(map[string]int, len(rows))
	for _, row := range rows {
		out[row.InvoiceID] = row.Sent
	}
	return out, nil
}

// sentOf is when each invoice last went to its customer.
func (r *InvoiceRepo) sentOf(tx *gorm.DB, ids []string) (map[string]time.Time, error) {
	var rows []struct {
		InvoiceID string
		Sent      time.Time
	}
	if err := tx.Table("invoice_sends").Select("invoice_id, max(sent_at) AS sent").Where("invoice_id IN ? AND sent_at IS NOT NULL", ids).
		Group("invoice_id").Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("invoiceRepo sent: %w", err)
	}
	out := make(map[string]time.Time, len(rows))
	for _, row := range rows {
		out[row.InvoiceID] = row.Sent
	}
	return out, nil
}

func (r *InvoiceRepo) paymentsOf(tx *gorm.DB, ids []string) (map[string][]invoices.Payment, error) {
	var rows []invoicePaymentModel
	if err := tx.Where("invoice_id IN ?", ids).Order("paid_on, created_at").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("invoiceRepo payments: %w", err)
	}
	refunds, err := r.paymentRefundsOf(tx, rows)
	if err != nil {
		return nil, err
	}
	out := map[string][]invoices.Payment{}
	for _, p := range rows {
		out[p.InvoiceID] = append(out[p.InvoiceID], invoices.Payment{
			ID: p.ID, InvoiceID: p.InvoiceID, PaidOn: *utcDate(&p.PaidOn), AmountMinor: p.AmountMinor, Note: p.Note,
			BankTransactionID: p.BankTransactionID, BankLink: p.BankLink, LedgerAccountID: p.LedgerAccountID, CreatedAt: p.CreatedAt,
			Refund: refunds[p.ID],
		})
	}
	return out, nil
}

// paymentRefundsOf reads the order refunds the negative payments among
// rows record paid back (#295), by payment id.
func (r *InvoiceRepo) paymentRefundsOf(tx *gorm.DB, rows []invoicePaymentModel) (map[string]*invoices.PaymentRefund, error) {
	var negative []string
	for _, p := range rows {
		if p.AmountMinor < 0 {
			negative = append(negative, p.ID)
		}
	}
	out := map[string]*invoices.PaymentRefund{}
	if len(negative) == 0 {
		return out, nil
	}
	var refunds []struct {
		ID, InvoicePaymentID, SalesOrderID, OrderNumber, ItemName string
		Quantity                                                  int64
	}
	if err := tx.Raw(`SELECT sr.id, sr.invoice_payment_id, sr.sales_order_id, o.number AS order_number, sr.item_name, sr.quantity
		FROM sales_order_refunds sr JOIN sales_orders o ON o.id = sr.sales_order_id AND o.tenant_id = sr.tenant_id
		WHERE sr.invoice_payment_id IN ?`, negative).Scan(&refunds).Error; err != nil {
		return nil, fmt.Errorf("invoiceRepo payment refunds: %w", err)
	}
	for _, x := range refunds {
		out[x.InvoicePaymentID] = &invoices.PaymentRefund{ID: x.ID, SalesOrderID: x.SalesOrderID, OrderNumber: x.OrderNumber,
			ItemName: x.ItemName, Quantity: x.Quantity}
	}
	return out, nil
}

// creditNotesOf reads the issued credit notes of the invoices, with their
// totals worked out from their lines.
func (r *InvoiceRepo) creditNotesOf(tx *gorm.DB, ids []string) (map[string][]invoices.CreditNoteRef, error) {
	var rows []invoiceModel
	if err := tx.Where("credits_invoice_id IN ? AND status = ?", ids, string(invoices.Issued)).
		Order("issue_date, number").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("invoiceRepo credit notes: %w", err)
	}
	if len(rows) == 0 {
		return map[string][]invoices.CreditNoteRef{}, nil
	}
	noteIDs := make([]string, len(rows))
	for i, m := range rows {
		noteIDs[i] = m.ID
	}
	lines, err := r.linesOf(tx, noteIDs)
	if err != nil {
		return nil, err
	}
	out := map[string][]invoices.CreditNoteRef{}
	for _, m := range rows {
		note := invoiceFromModel(m, lines[m.ID])
		out[*m.CreditsInvoiceID] = append(out[*m.CreditsInvoiceID], invoices.CreditNoteRef{
			ID: m.ID, Number: m.Number, IssueDate: *note.IssueDate, GrossMinor: note.Totals().Gross,
		})
	}
	return out, nil
}

func (r *InvoiceRepo) numbersOf(tx *gorm.DB, ids []string) (map[string]string, error) {
	out := map[string]string{}
	if len(ids) == 0 {
		return out, nil
	}
	var rows []invoiceModel
	if err := tx.Select("id", "number").Where("id IN ?", ids).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("invoiceRepo credited numbers: %w", err)
	}
	for _, m := range rows {
		out[m.ID] = m.Number
	}
	return out, nil
}

func (r *InvoiceRepo) linesOf(tx *gorm.DB, ids []string) (map[string][]invoices.Line, error) {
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
			NetMinor: l.NetMinor, VATMinor: l.VATMinor,
		})
	}
	return byInvoice, nil
}

func invoiceToModel(inv *invoices.Invoice) invoiceModel {
	b := inv.BillTo
	var fileURL, fileName *string
	if inv.File != nil {
		fileURL, fileName = &inv.File.URL, &inv.File.Name
	}
	var paymentText *string
	if inv.PaymentText != "" {
		paymentText = &inv.PaymentText
	}
	return invoiceModel{
		External: inv.External, FileURL: fileURL, FileName: fileName, PaymentText: paymentText,
		LinesEdited: inv.LinesEdited, RefundReview: inv.RefundReview,
		ID: inv.ID, TenantID: inv.TenantID, Number: inv.Number, Status: string(inv.Status),
		CustomerID: inv.CustomerID, SalesOrderID: inv.SalesOrderID,
		BillToName: b.Name, BillToAttention: b.Attention, BillToAddress1: b.Address1, BillToAddress2: b.Address2,
		BillToPostcode: b.Postcode, BillToCity: b.City, BillToCountry: b.Country, BillToEmail: b.Email, BillToVATNumber: b.VATNumber,
		Reference: inv.Reference, Currency: inv.Currency, FXRateMicros: inv.FXRateMicros, PricesIncludeTax: inv.PricesIncludeTax, Language: inv.Language,
		IssueDate: inv.IssueDate, DueDate: inv.DueDate, PaymentTermDays: inv.PaymentTermDays, Notes: inv.Notes,
		CreditsInvoiceID: inv.CreditsInvoiceID, LayoutID: inv.LayoutID, RecurringID: inv.RecurringID, WorkflowID: inv.WorkflowID, SenderIdentityID: inv.SenderIdentityID,
		CreatedAt: inv.CreatedAt, UpdatedAt: inv.UpdatedAt,
	}
}

func invoiceFromModel(m invoiceModel, lines []invoices.Line) invoices.Invoice {
	if lines == nil {
		lines = []invoices.Line{}
	}
	var file *invoices.ExternalFile
	if m.FileURL != nil {
		file = &invoices.ExternalFile{URL: *m.FileURL}
		if m.FileName != nil {
			file.Name = *m.FileName
		}
	}
	var paymentText string
	if m.PaymentText != nil {
		paymentText = *m.PaymentText
	}
	return invoices.Invoice{
		External: m.External, File: file, PaymentText: paymentText,
		LinesEdited: m.LinesEdited, RefundReview: m.RefundReview,
		ID: m.ID, TenantID: m.TenantID, Number: m.Number, Status: invoices.Status(m.Status),
		CustomerID: m.CustomerID, SalesOrderID: m.SalesOrderID,
		BillTo: invoices.BillTo{
			Name: m.BillToName, Attention: m.BillToAttention, Address1: m.BillToAddress1, Address2: m.BillToAddress2,
			Postcode: m.BillToPostcode, City: m.BillToCity, Country: m.BillToCountry, Email: m.BillToEmail, VATNumber: m.BillToVATNumber,
		},
		Reference: m.Reference, Currency: m.Currency, FXRateMicros: m.FXRateMicros, PricesIncludeTax: m.PricesIncludeTax, Language: m.Language,
		IssueDate: utcDate(m.IssueDate), DueDate: utcDate(m.DueDate), PaymentTermDays: m.PaymentTermDays, Notes: m.Notes,
		Lines: lines, CreditsInvoiceID: m.CreditsInvoiceID, LayoutID: m.LayoutID, RecurringID: m.RecurringID, WorkflowID: m.WorkflowID,
		SenderIdentityID: m.SenderIdentityID, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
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
	if strings.Contains(err.Error(), "invoices_tenant_external_number_idx") {
		return invoices.ErrExternalNumberTaken
	}
	if strings.Contains(err.Error(), "invoices_tenant_number_idx") {
		return invoices.ErrNumberTaken
	}
	if e := layoutPickError("invoices", err); e != nil {
		return e
	}
	if e := senderPickError("invoices", err); e != nil {
		return e
	}
	return fmt.Errorf("invoiceRepo.%s: %w", op, err)
}

// SetExternalFile stores an external invoice's original and nothing else.
func (r *InvoiceRepo) SetExternalFile(ctx context.Context, id string, file *invoices.ExternalFile) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	var url, name *string
	if file != nil {
		url, name = &file.URL, &file.Name
	}
	res := tx.Model(&invoiceModel{}).Where("id = ? AND external", id).Updates(map[string]any{"file_url": url, "file_name": name})
	if res.Error != nil {
		return invoiceConstraintError("set file", res.Error)
	}
	if res.RowsAffected == 0 {
		return invoices.ErrNotFound
	}
	return nil
}
