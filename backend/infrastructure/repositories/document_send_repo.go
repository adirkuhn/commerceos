package repositories

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/domain/docsend"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

// DocumentSendRepo stores docsend.Send for one kind of document: quotes in
// quote_sends, order confirmations in sales_order_sends. The tables share
// one shape; only the document's column is named after it. Only quotes
// keep whether an email carried a link to answer online (online).
type DocumentSendRepo struct {
	db     *gorm.DB
	table  string
	column string
	online bool
}

// NewQuoteSendRepo keeps how quotes were sent.
func NewQuoteSendRepo(db *gorm.DB) *DocumentSendRepo {
	return &DocumentSendRepo{db: db, table: "quote_sends", column: "quote_id", online: true}
}

// NewSalesOrderSendRepo keeps how order confirmations were sent.
func NewSalesOrderSendRepo(db *gorm.DB) *DocumentSendRepo {
	return &DocumentSendRepo{db: db, table: "sales_order_sends", column: "sales_order_id"}
}

var _ docsend.Repository = (*DocumentSendRepo)(nil)

type documentSendRow struct {
	ID           string     `gorm:"column:id"`
	TenantID     string     `gorm:"column:tenant_id"`
	DocumentID   string     `gorm:"column:document_id"`
	Method       string     `gorm:"column:method"`
	Recipients   textArray  `gorm:"column:recipients;type:text[]"`
	Subject      *string    `gorm:"column:subject"`
	Body         *string    `gorm:"column:body"`
	ScheduledFor *time.Time `gorm:"column:scheduled_for"`
	SentAt       *time.Time `gorm:"column:sent_at"`
	CancelledAt  *time.Time `gorm:"column:cancelled_at"`
	CreatedBy    string     `gorm:"column:created_by"`
	CreatedAt    time.Time  `gorm:"column:created_at"`
	Online       bool       `gorm:"column:online"`
}

func (r *DocumentSendRepo) tx(ctx context.Context) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("documentSendRepo: operation called outside a transaction")
	}
	return tx.WithContext(ctx), nil
}

func (r *DocumentSendRepo) selectRows(tx *gorm.DB) *gorm.DB {
	online := "FALSE AS online"
	if r.online {
		online = "online"
	}
	return tx.Table(r.table).Select(`id, tenant_id, ` + r.column + ` AS document_id, method, recipients, subject, body,
		scheduled_for, sent_at, cancelled_at, created_by, created_at, ` + online)
}

func fromDocumentSendRow(m documentSendRow) docsend.Send {
	s := docsend.Send{ID: m.ID, TenantID: m.TenantID, DocumentID: m.DocumentID, Method: docsend.Method(m.Method),
		Recipients: []string(m.Recipients), ScheduledFor: utcPtr(m.ScheduledFor), SentAt: utcPtr(m.SentAt), CancelledAt: utcPtr(m.CancelledAt),
		CreatedBy: m.CreatedBy, CreatedAt: m.CreatedAt.UTC(), Online: m.Online}
	if m.Subject != nil {
		s.Subject = *m.Subject
	}
	if m.Body != nil {
		s.Body = *m.Body
	}
	return s
}

// kept is the email a send keeps: only while it waits.
func kept(s docsend.Send) (textArray, *string, *string) {
	if !s.Waiting() {
		return nil, nil, nil
	}
	subject, body := s.Subject, s.Body
	return textArray(s.Recipients), &subject, &body
}

func (r *DocumentSendRepo) List(ctx context.Context, documentID string) ([]docsend.Send, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []documentSendRow
	if err := r.selectRows(tx).Where(r.column+" = ?", documentID).Order("created_at, id").Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("documentSendRepo.List: %w", err)
	}
	out := make([]docsend.Send, len(rows))
	for i, m := range rows {
		out[i] = fromDocumentSendRow(m)
	}
	return out, nil
}

func (r *DocumentSendRepo) Get(ctx context.Context, documentID, id string) (*docsend.Send, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := uuid.Parse(id); err != nil {
		return nil, docsend.ErrNotFound
	}
	var rows []documentSendRow
	if err := r.selectRows(tx).Where("id = ? AND "+r.column+" = ?", id, documentID).Limit(1).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("documentSendRepo.Get: %w", err)
	}
	if len(rows) == 0 {
		return nil, docsend.ErrNotFound
	}
	s := fromDocumentSendRow(rows[0])
	return &s, nil
}

func (r *DocumentSendRepo) Create(ctx context.Context, s *docsend.Send) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	if s.Online && !r.online {
		return fmt.Errorf("documentSendRepo.Create: %s keeps no online sends", r.table)
	}
	recipients, subject, body := kept(*s)
	cols, args := "", []any{s.TenantID, s.DocumentID, string(s.Method), recipients, subject, body, s.ScheduledFor, s.SentAt, s.CancelledAt, s.CreatedBy, s.CreatedAt}
	marks := "?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?"
	if r.online {
		cols, marks, args = ", online", marks+", ?", append(args, s.Online)
	}
	var id string
	err = tx.Raw(`INSERT INTO `+r.table+` (tenant_id, `+r.column+`, method, recipients, subject, body, scheduled_for, sent_at, cancelled_at, created_by, created_at`+cols+`)
		VALUES (`+marks+`) RETURNING id`, args...).
		Scan(&id).Error
	if err != nil {
		return fmt.Errorf("documentSendRepo.Create: %w", err)
	}
	s.ID = id
	return nil
}

func (r *DocumentSendRepo) Update(ctx context.Context, s *docsend.Send) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	recipients, subject, body := kept(*s)
	res := tx.Table(r.table).Where("id = ? AND "+r.column+" = ?", s.ID, s.DocumentID).Updates(map[string]any{
		"recipients": recipients, "subject": subject, "body": body, "sent_at": s.SentAt, "cancelled_at": s.CancelledAt})
	if res.Error != nil {
		return fmt.Errorf("documentSendRepo.Update: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return docsend.ErrNotFound
	}
	return nil
}

func (r *DocumentSendRepo) Due(ctx context.Context, now time.Time) ([]docsend.Due, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var out []docsend.Due
	err = tx.Raw(`SELECT tenant_id, `+r.column+` AS document_id, id AS send_id FROM `+r.table+`
		WHERE sent_at IS NULL AND cancelled_at IS NULL AND scheduled_for <= ?
		ORDER BY scheduled_for, id`, now).Scan(&out).Error
	if err != nil {
		return nil, fmt.Errorf("documentSendRepo.Due: %w", err)
	}
	return out, nil
}
