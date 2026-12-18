package repositories

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
	"github.com/adirkuhn/commerceos/domain/messaging"
	"github.com/adirkuhn/commerceos/domain/sendstate"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

type sentEmailModel struct {
	ID             string    `gorm:"column:id;primaryKey;default:gen_random_uuid()"`
	TenantID       string    `gorm:"column:tenant_id"`
	Source         string    `gorm:"column:source"`
	Recipient      string    `gorm:"column:recipient"`
	Subject        string    `gorm:"column:subject"`
	HTMLBody       string    `gorm:"column:html_body"`
	Status         string    `gorm:"column:status"`
	Reason         string    `gorm:"column:reason"`
	RuleID         *string   `gorm:"column:rule_id"`
	TemplateID     *string   `gorm:"column:template_id"`
	TriggerSubject string    `gorm:"column:trigger_subject"`
	CreatedAt      time.Time `gorm:"column:created_at"`
}

func (sentEmailModel) TableName() string { return "sent_emails" }

// SentEmailRepo implements mcDomain.SentEmailRepository.
type SentEmailRepo struct {
	db *gorm.DB
}

func NewSentEmailRepo(db *gorm.DB) *SentEmailRepo { return &SentEmailRepo{db: db} }

var _ mcDomain.SentEmailRepository = (*SentEmailRepo)(nil)

func (r *SentEmailRepo) tx(ctx context.Context) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("sentEmailRepo: operation called outside a transaction")
	}
	return tx.WithContext(ctx), nil
}

func (r *SentEmailRepo) Create(ctx context.Context, e *mcDomain.SentEmail) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	m := sentEmailModel{
		TenantID: e.TenantID, Source: string(e.Source), Recipient: e.Recipient, Subject: e.Subject, HTMLBody: e.HTMLBody,
		Status: string(e.Status), Reason: e.Reason, RuleID: optionalID(e.RuleID), TemplateID: optionalID(e.TemplateID),
		TriggerSubject: e.TriggerSubject, CreatedAt: e.CreatedAt,
	}
	if err := tx.Create(&m).Error; err != nil {
		return fmt.Errorf("sentEmailRepo.Create: %w", err)
	}
	e.ID = m.ID
	return nil
}

// sentEmailRow is an entry of either source as the Sent list reads it.
type sentEmailRow struct {
	ID             string    `gorm:"column:id"`
	TenantID       string    `gorm:"column:tenant_id"`
	Source         string    `gorm:"column:source"`
	Recipient      string    `gorm:"column:recipient"`
	Subject        string    `gorm:"column:subject"`
	HTMLBody       string    `gorm:"column:html_body"`
	Status         string    `gorm:"column:status"`
	Reason         string    `gorm:"column:reason"`
	RuleID         *string   `gorm:"column:rule_id"`
	TemplateID     *string   `gorm:"column:template_id"`
	TriggerSubject string    `gorm:"column:trigger_subject"`
	InvoiceID      *string   `gorm:"column:invoice_id"`
	InvoiceNumber  string    `gorm:"column:invoice_number"`
	CreditNote     bool      `gorm:"column:credit_note"`
	CreatedAt      time.Time `gorm:"column:created_at"`
}

// sentEmailsSQL is the history and the shop's invoice emails as one list
// (RLS keeps both to the tenant). An invoice email is read from its send,
// not copied: listed when it went or failed, else when it started going
// or is planned for; a cancelled one never went and a send marked by
// hand was no email. body is the history's HTML, an invoice email's text;
// reason a failed invoice email's error.
var sentEmailsSQL = fmt.Sprintf(`
SELECT id, tenant_id, source, recipient, subject, %%[1]s AS html_body, status, reason, rule_id, template_id, trigger_subject,
       NULL::uuid AS invoice_id, '' AS invoice_number, FALSE AS credit_note, created_at
FROM sent_emails
WHERE tenant_id = NULLIF(?, '')::uuid
UNION ALL
SELECT s.id, s.tenant_id, 'invoice', COALESCE(array_to_string(s.recipients, ', '), ''), COALESCE(s.subject, ''), %%[2]s,
       CASE WHEN s.sent_at IS NOT NULL THEN 'sent'
            WHEN s.failed_at IS NOT NULL THEN 'failed'
            WHEN s.claimed_at IS NULL THEN 'scheduled'
            WHEN s.claimed_at < now() - interval '%d seconds' THEN 'unknown'
            ELSE 'sending' END,
       COALESCE(s.error, ''), NULL::uuid, NULL::uuid, '',
       s.invoice_id, i.number, i.credits_invoice_id IS NOT NULL, COALESCE(s.sent_at, s.failed_at, s.claimed_at, s.scheduled_for)
FROM invoice_sends s JOIN invoices i ON i.tenant_id = s.tenant_id AND i.id = s.invoice_id
WHERE s.tenant_id = NULLIF(?, '')::uuid AND s.method = 'email' AND s.cancelled_at IS NULL`, int(sendstate.StuckAfter.Seconds()))

// sentEmails is that list, with or without bodies. The tenant is named
// as well as kept by RLS, so each side reads its tenant index -- and a
// super admin, whom RLS lets through, sees the shop of their token only.
// Without a tenant there is no shop: the list is empty (NULL matches no
// row), not an error from an empty id read as a uuid, nor every
// shop's emails.
func sentEmails(ctx context.Context, tx *gorm.DB, bodies bool) *gorm.DB {
	q := fmt.Sprintf(sentEmailsSQL, "''", "''")
	if bodies {
		q = fmt.Sprintf(sentEmailsSQL, "html_body", "COALESCE(s.body, '')")
	}
	id := tenant.IDFromContext(ctx)
	return tx.Table("("+q+") AS e", id, id)
}

func (r *SentEmailRepo) List(ctx context.Context, f mcDomain.SentEmailFilter) ([]mcDomain.SentEmail, int, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, 0, err
	}
	f = f.Normalized()
	q := sentEmails(ctx, tx, false)
	if f.Status != "" {
		q = q.Where("status = ?", string(f.Status))
	}
	if f.Source != "" {
		q = q.Where("source = ?", string(f.Source))
	}
	if s := strings.TrimSpace(f.Query); s != "" {
		like := "%" + escapeLike(s) + "%"
		q = q.Where("(recipient ILIKE ? OR subject ILIKE ? OR invoice_number ILIKE ?)", like, like, like)
	}
	if f.From != nil {
		q = q.Where("created_at >= ?", *f.From)
	}
	if f.To != nil {
		q = q.Where("created_at < ?", *f.To)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("sentEmailRepo.List: %w", err)
	}
	var rows []sentEmailRow
	err = q.Order("created_at DESC, id DESC").Limit(f.PerPage).Offset((f.Page - 1) * f.PerPage).Find(&rows).Error
	if err != nil {
		return nil, 0, fmt.Errorf("sentEmailRepo.List: %w", err)
	}
	out := make([]mcDomain.SentEmail, len(rows))
	for i, m := range rows {
		out[i] = m.toDomain()
	}
	return out, int(total), nil
}

func (r *SentEmailRepo) FindByID(ctx context.Context, id string) (*mcDomain.SentEmail, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := uuid.Parse(id); err != nil {
		return nil, mcDomain.ErrSentEmailNotFound
	}
	var m sentEmailRow
	if err := sentEmails(ctx, tx, true).Where("id = ?", id).Take(&m).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, mcDomain.ErrSentEmailNotFound
		}
		return nil, fmt.Errorf("sentEmailRepo.FindByID: %w", err)
	}
	e := m.toDomain()
	if e.Source == mcDomain.SentEmailSourceInvoice {
		e.HTMLBody = messaging.TextHTML(e.HTMLBody)
	}
	return &e, nil
}

func (m sentEmailRow) toDomain() mcDomain.SentEmail {
	return mcDomain.SentEmail{
		ID: m.ID, TenantID: m.TenantID, Source: mcDomain.SentEmailSource(m.Source), Recipient: m.Recipient, Subject: m.Subject,
		HTMLBody: m.HTMLBody, Status: mcDomain.SentEmailStatus(m.Status), Reason: m.Reason,
		RuleID: derefID(m.RuleID), TemplateID: derefID(m.TemplateID), TriggerSubject: m.TriggerSubject,
		InvoiceID: derefID(m.InvoiceID), InvoiceNumber: m.InvoiceNumber, CreditNote: m.CreditNote, CreatedAt: m.CreatedAt,
	}
}

func (r *SentEmailRepo) Delete(ctx context.Context, ids []string) ([]string, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var deleted []sentEmailModel
	if err := tx.Raw(`DELETE FROM sent_emails WHERE id IN ? RETURNING id`, ids).Scan(&deleted).Error; err != nil {
		return nil, fmt.Errorf("sentEmailRepo.Delete: %w", err)
	}
	out := make([]string, len(deleted))
	for i, m := range deleted {
		out[i] = m.ID
	}
	return out, nil
}

func optionalID(id string) *string {
	if id == "" {
		return nil
	}
	return &id
}

func derefID(id *string) string {
	if id == nil {
		return ""
	}
	return *id
}

// escapeLike makes a search term match literally inside ILIKE '%...%'
// (backslash is Postgres' default LIKE escape).
func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}
