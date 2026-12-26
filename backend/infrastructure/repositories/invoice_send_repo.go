package repositories

import (
	"context"
	"database/sql/driver"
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

// InvoiceSendRepo stores invoices.Send in invoice_sends.
type InvoiceSendRepo struct{ db *gorm.DB }

func NewInvoiceSendRepo(db *gorm.DB) *InvoiceSendRepo { return &InvoiceSendRepo{db: db} }

var _ invoices.SendRepository = (*InvoiceSendRepo)(nil)

type invoiceSendModel struct {
	ID           string     `gorm:"column:id;primaryKey;type:uuid;default:gen_random_uuid()"`
	TenantID     string     `gorm:"column:tenant_id;type:uuid"`
	InvoiceID    string     `gorm:"column:invoice_id;type:uuid"`
	Method       string     `gorm:"column:method"`
	AttachUBL    bool       `gorm:"column:attach_ubl"`
	Recipients   textArray  `gorm:"column:recipients;type:text[]"`
	Subject      *string    `gorm:"column:subject"`
	Body         *string    `gorm:"column:body"`
	ScheduledFor *time.Time `gorm:"column:scheduled_for"`
	ClaimedAt    *time.Time `gorm:"column:claimed_at"`
	SentAt       *time.Time `gorm:"column:sent_at"`
	FailedAt     *time.Time `gorm:"column:failed_at"`
	Error        *string    `gorm:"column:error"`
	CancelledAt  *time.Time `gorm:"column:cancelled_at"`
	Key          *string    `gorm:"column:idempotency_key"`
	CreatedBy    string     `gorm:"column:created_by"`
	CreatedAt    time.Time  `gorm:"column:created_at"`
	MessageIDs   textArray  `gorm:"column:message_ids;type:text[]"`
}

func (invoiceSendModel) TableName() string { return "invoice_sends" }

// sendOpen is a send that has not ended: it can still be sent, fail or
// be cancelled.
const sendOpen = "sent_at IS NULL AND cancelled_at IS NULL AND failed_at IS NULL"

func (r *InvoiceSendRepo) tx(ctx context.Context) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("invoiceSendRepo: operation called outside a transaction")
	}
	return tx.WithContext(ctx), nil
}

// toSendModel writes a send; an email is kept unless it was cancelled.
func toSendModel(s invoices.Send) invoiceSendModel {
	m := invoiceSendModel{ID: s.ID, TenantID: s.TenantID, InvoiceID: s.InvoiceID, Method: string(s.Method), AttachUBL: s.AttachUBL,
		ScheduledFor: s.ScheduledFor, ClaimedAt: s.ClaimedAt, SentAt: s.SentAt, FailedAt: s.FailedAt, CancelledAt: s.CancelledAt,
		Error: optional(s.Error), Key: optional(s.IdempotencyKey), CreatedBy: s.CreatedBy, CreatedAt: s.CreatedAt}
	if s.Method == invoices.SendEmail && s.CancelledAt == nil {
		subject, body := s.Subject, s.Body
		m.Recipients, m.Subject, m.Body = textArray(s.Recipients), &subject, &body
		m.MessageIDs = messageIDs(s.MessageIDs)
	}
	return m
}

func fromSendModel(m invoiceSendModel) invoices.Send {
	s := invoices.Send{ID: m.ID, TenantID: m.TenantID, InvoiceID: m.InvoiceID, Method: invoices.SendMethod(m.Method), AttachUBL: m.AttachUBL,
		Recipients: []string(m.Recipients), ScheduledFor: utcPtr(m.ScheduledFor), ClaimedAt: utcPtr(m.ClaimedAt), SentAt: utcPtr(m.SentAt),
		FailedAt: utcPtr(m.FailedAt), CancelledAt: utcPtr(m.CancelledAt), CreatedBy: m.CreatedBy, CreatedAt: m.CreatedAt.UTC(),
		MessageIDs: []string(m.MessageIDs)}
	if m.Key != nil {
		s.IdempotencyKey = *m.Key
	}
	if m.Error != nil {
		s.Error = *m.Error
	}
	if m.Subject != nil {
		s.Subject = *m.Subject
	}
	if m.Body != nil {
		s.Body = *m.Body
	}
	return s
}

// keepsEmail: a planned email keeps whom it goes to and its text until it
// ends (sent, failed or cancelled), claimed or not.
func keepsEmail(scheduled, sent, cancelled, failed *time.Time) bool {
	return scheduled != nil && sent == nil && cancelled == nil && failed == nil
}

// messageIDs is the Message-IDs a send keeps: NULL for none.
func messageIDs(ids []string) textArray {
	if len(ids) == 0 {
		return nil
	}
	return textArray(ids)
}

func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func utcPtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}

func (r *InvoiceSendRepo) List(ctx context.Context, invoiceID string) ([]invoices.Send, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []invoiceSendModel
	if err := tx.Where("invoice_id = ?", invoiceID).Order("created_at, id").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("invoiceSendRepo.List: %w", err)
	}
	out := make([]invoices.Send, len(rows))
	for i, m := range rows {
		out[i] = fromSendModel(m)
	}
	return out, nil
}

func (r *InvoiceSendRepo) Get(ctx context.Context, invoiceID, id string) (*invoices.Send, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := uuid.Parse(id); err != nil {
		return nil, invoices.ErrSendNotFound
	}
	var m invoiceSendModel
	err = tx.Where("id = ? AND invoice_id = ?", id, invoiceID).Take(&m).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, invoices.ErrSendNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("invoiceSendRepo.Get: %w", err)
	}
	s := fromSendModel(m)
	return &s, nil
}

func (r *InvoiceSendRepo) Create(ctx context.Context, s *invoices.Send) (*invoices.Send, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	m := toSendModel(*s)
	var ids []string
	err = tx.Raw(`INSERT INTO invoice_sends (tenant_id, invoice_id, method, attach_ubl, recipients, subject, body, scheduled_for,
			claimed_at, sent_at, failed_at, cancelled_at, idempotency_key, created_by, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (tenant_id, idempotency_key) WHERE idempotency_key IS NOT NULL DO NOTHING
		RETURNING id`,
		m.TenantID, m.InvoiceID, m.Method, m.AttachUBL, m.Recipients, m.Subject, m.Body, m.ScheduledFor,
		m.ClaimedAt, m.SentAt, m.FailedAt, m.CancelledAt, m.Key, m.CreatedBy, m.CreatedAt).Scan(&ids).Error
	if err != nil {
		return nil, fmt.Errorf("invoiceSendRepo.Create: %w", err)
	}
	if len(ids) == 1 {
		s.ID = ids[0]
		return nil, nil
	}
	// The key was used before: that send stands.
	var prev invoiceSendModel
	if err := tx.Where("idempotency_key = ?", s.IdempotencyKey).Take(&prev).Error; err != nil {
		return nil, fmt.Errorf("invoiceSendRepo.Create: %w", err)
	}
	out := fromSendModel(prev)
	return &out, nil
}

func (r *InvoiceSendRepo) Claim(ctx context.Context, invoiceID, id string, now time.Time) (*invoices.Send, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := uuid.Parse(id); err != nil {
		return nil, invoices.ErrSendNotFound
	}
	var rows []invoiceSendModel
	err = tx.Raw(`UPDATE invoice_sends SET claimed_at = ?
		WHERE id = ? AND invoice_id = ? AND scheduled_for <= ? AND claimed_at IS NULL AND `+sendOpen+`
		RETURNING *`, now, id, invoiceID, now).Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("invoiceSendRepo.Claim: %w", err)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	out := fromSendModel(rows[0])
	return &out, nil
}

func (r *InvoiceSendRepo) Update(ctx context.Context, s *invoices.Send) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	m := toSendModel(*s)
	q := tx.Model(&invoiceSendModel{}).Where("id = ? AND invoice_id = ? AND "+sendOpen, s.ID, s.InvoiceID)
	if s.CancelledAt != nil {
		q = q.Where("claimed_at IS NULL") // a claimed email is going: too late to cancel
	}
	res := q.Updates(map[string]any{"recipients": m.Recipients, "subject": m.Subject, "body": m.Body,
		"sent_at": m.SentAt, "failed_at": m.FailedAt, "error": m.Error, "cancelled_at": m.CancelledAt, "message_ids": m.MessageIDs})
	if res.Error != nil {
		return fmt.Errorf("invoiceSendRepo.Update: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return invoices.ErrSendNotWaiting
	}
	return nil
}

func (r *InvoiceSendRepo) RetextWaiting(ctx context.Context, invoiceID string, from, to invoices.EmailText) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	// The explicit tenant filter lets the invoice index serve the query
	// (RLS alone is an OR the planner cannot index).
	err = tx.Model(&invoiceSendModel{}).
		Where("tenant_id = ? AND invoice_id = ? AND method = ? AND claimed_at IS NULL AND "+sendOpen, tenant.IDFromContext(ctx), invoiceID, string(invoices.SendEmail)).
		Where("subject = ? AND body = ?", from.Subject, from.Body).
		Updates(map[string]any{"subject": to.Subject, "body": to.Body}).Error
	if err != nil {
		return fmt.Errorf("invoiceSendRepo.RetextWaiting: %w", err)
	}
	return nil
}

func (r *InvoiceSendRepo) Due(ctx context.Context, now time.Time) ([]invoices.SendDue, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var out []invoices.SendDue
	err = tx.Raw(`SELECT tenant_id, invoice_id, id AS send_id FROM invoice_sends
		WHERE claimed_at IS NULL AND `+sendOpen+` AND scheduled_for <= ?
		ORDER BY scheduled_for, id`, now).Scan(&out).Error
	if err != nil {
		return nil, fmt.Errorf("invoiceSendRepo.Due: %w", err)
	}
	return out, nil
}

// textArray is a Postgres text[] of any strings (quoted on the way in and
// out), such as email addresses.
type textArray []string

func (a textArray) Value() (driver.Value, error) {
	if a == nil {
		return nil, nil
	}
	quoted := make([]string, len(a))
	for i, v := range a {
		quoted[i] = `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(v) + `"`
	}
	return "{" + strings.Join(quoted, ",") + "}", nil
}

func (a *textArray) Scan(src any) error {
	var s string
	switch v := src.(type) {
	case string:
		s = v
	case []byte:
		s = string(v)
	case nil:
		*a = nil
		return nil
	default:
		return fmt.Errorf("textArray: cannot scan %T", src)
	}
	s = strings.TrimSuffix(strings.TrimPrefix(s, "{"), "}")
	out := textArray{}
	var cur strings.Builder
	quoted, escaped, has := false, false, false
	for _, r := range s {
		switch {
		case escaped:
			cur.WriteRune(r)
			escaped = false
		case r == '\\':
			escaped = true
		case r == '"':
			quoted, has = !quoted, true
		case r == ',' && !quoted:
			out = append(out, cur.String())
			cur.Reset()
			has = false
		default:
			cur.WriteRune(r)
			has = true
		}
	}
	if has || cur.Len() > 0 {
		out = append(out, cur.String())
	}
	*a = out
	return nil
}
