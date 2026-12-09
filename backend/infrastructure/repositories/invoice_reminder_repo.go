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

// InvoiceReminderRepo stores invoices.Reminder in invoice_reminders.
type InvoiceReminderRepo struct{ db *gorm.DB }

func NewInvoiceReminderRepo(db *gorm.DB) *InvoiceReminderRepo { return &InvoiceReminderRepo{db: db} }

var _ invoices.ReminderRepository = (*InvoiceReminderRepo)(nil)

type invoiceReminderModel struct {
	ID        string    `gorm:"column:id;primaryKey;type:uuid;default:gen_random_uuid()"`
	TenantID  string    `gorm:"column:tenant_id;type:uuid"`
	InvoiceID string    `gorm:"column:invoice_id;type:uuid"`
	Number    int       `gorm:"column:number"`
	SentAt    time.Time `gorm:"column:sent_at"`
	Manual    bool      `gorm:"column:manual"`
}

func (invoiceReminderModel) TableName() string { return "invoice_reminders" }

func (r *InvoiceReminderRepo) tx(ctx context.Context) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("invoiceReminderRepo: operation called outside a transaction")
	}
	return tx.WithContext(ctx), nil
}

func (r *InvoiceReminderRepo) List(ctx context.Context, invoiceID string) ([]invoices.Reminder, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []invoiceReminderModel
	if err := tx.Where("invoice_id = ?", invoiceID).Order("number").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("invoiceReminderRepo.List: %w", err)
	}
	out := make([]invoices.Reminder, len(rows))
	for i, m := range rows {
		out[i] = invoices.Reminder{ID: m.ID, TenantID: m.TenantID, InvoiceID: m.InvoiceID, Number: m.Number, SentAt: m.SentAt.UTC(), Manual: m.Manual}
	}
	return out, nil
}

func (r *InvoiceReminderRepo) Create(ctx context.Context, rem *invoices.Reminder) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	m := invoiceReminderModel{TenantID: rem.TenantID, InvoiceID: rem.InvoiceID, Number: rem.Number, SentAt: rem.SentAt, Manual: rem.Manual}
	if err := tx.Create(&m).Error; err != nil {
		return fmt.Errorf("invoiceReminderRepo.Create: %w", err)
	}
	rem.ID = m.ID
	return nil
}

// Candidates finds the invoices by their workflow: the invoice's own, else
// the shop's default. An invoice of a shop that stored no workflows
// follows the standard one, which sends no reminders by itself. Whether
// money is still owed is left to the caller (it needs the lines).
func (r *InvoiceReminderRepo) Candidates(ctx context.Context, today time.Time) ([]invoices.ReminderCandidate, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var out []invoices.ReminderCandidate
	err = tx.Raw(`
		SELECT i.tenant_id, i.id AS invoice_id
		FROM invoices i
		JOIN invoice_workflows w ON w.tenant_id = i.tenant_id
			AND (w.id = i.workflow_id OR (i.workflow_id IS NULL AND w.is_default))
		WHERE i.status = 'issued' AND NOT i.external AND i.credits_invoice_id IS NULL
			AND i.due_date < ?::date
			AND w.reminders_on
			AND (SELECT count(*) FROM invoice_reminders r WHERE r.invoice_id = i.id) < w.reminder_max
		ORDER BY i.tenant_id, i.due_date, i.id`, today.Format("2006-01-02")).Scan(&out).Error
	if err != nil {
		return nil, fmt.Errorf("invoiceReminderRepo.Candidates: %w", err)
	}
	return out, nil
}
