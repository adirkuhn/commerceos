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
	SentAt       *time.Time `gorm:"column:sent_at"`
	CancelledAt  *time.Time `gorm:"column:cancelled_at"`
	CreatedBy    string     `gorm:"column:created_by"`
	CreatedAt    time.Time  `gorm:"column:created_at"`
}

func (invoiceSendModel) TableName() string { return "invoice_sends" }

func (r *InvoiceSendRepo) tx(ctx context.Context) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("invoiceSendRepo: operation called outside a transaction")
	}
	return tx.WithContext(ctx), nil
}

// toModel writes a send; an email is kept only while it waits.
func toSendModel(s invoices.Send) invoiceSendModel {
	m := invoiceSendModel{ID: s.ID, TenantID: s.TenantID, InvoiceID: s.InvoiceID, Method: string(s.Method), AttachUBL: s.AttachUBL,
		ScheduledFor: s.ScheduledFor, SentAt: s.SentAt, CancelledAt: s.CancelledAt, CreatedBy: s.CreatedBy, CreatedAt: s.CreatedAt}
	if s.Waiting() {
		subject, body := s.Subject, s.Body
		m.Recipients, m.Subject, m.Body = textArray(s.Recipients), &subject, &body
	}
	return m
}

func fromSendModel(m invoiceSendModel) invoices.Send {
	s := invoices.Send{ID: m.ID, TenantID: m.TenantID, InvoiceID: m.InvoiceID, Method: invoices.SendMethod(m.Method), AttachUBL: m.AttachUBL,
		Recipients: []string(m.Recipients), ScheduledFor: utcPtr(m.ScheduledFor), SentAt: utcPtr(m.SentAt), CancelledAt: utcPtr(m.CancelledAt),
		CreatedBy: m.CreatedBy, CreatedAt: m.CreatedAt.UTC()}
	if m.Subject != nil {
		s.Subject = *m.Subject
	}
	if m.Body != nil {
		s.Body = *m.Body
	}
	return s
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

func (r *InvoiceSendRepo) Create(ctx context.Context, s *invoices.Send) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	m := toSendModel(*s)
	m.ID = ""
	if err := tx.Omit("ID").Create(&m).Error; err != nil {
		return fmt.Errorf("invoiceSendRepo.Create: %w", err)
	}
	s.ID = m.ID
	return nil
}

func (r *InvoiceSendRepo) Update(ctx context.Context, s *invoices.Send) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	m := toSendModel(*s)
	res := tx.Model(&invoiceSendModel{}).Where("id = ? AND invoice_id = ?", s.ID, s.InvoiceID).Updates(map[string]any{
		"recipients": m.Recipients, "subject": m.Subject, "body": m.Body, "sent_at": m.SentAt, "cancelled_at": m.CancelledAt})
	if res.Error != nil {
		return fmt.Errorf("invoiceSendRepo.Update: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return invoices.ErrSendNotFound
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
		WHERE sent_at IS NULL AND cancelled_at IS NULL AND scheduled_for <= ?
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
