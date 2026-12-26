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
	ClaimedAt    *time.Time `gorm:"column:claimed_at"`
	SentAt       *time.Time `gorm:"column:sent_at"`
	FailedAt     *time.Time `gorm:"column:failed_at"`
	CancelledAt  *time.Time `gorm:"column:cancelled_at"`
	Error        string     `gorm:"column:error"`
	Key          *string    `gorm:"column:idempotency_key"`
	CreatedBy    string     `gorm:"column:created_by"`
	CreatedAt    time.Time  `gorm:"column:created_at"`
	Online       bool       `gorm:"column:online"`
	MessageIDs   textArray  `gorm:"column:message_ids;type:text[]"`
}

func (r *DocumentSendRepo) tx(ctx context.Context) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("documentSendRepo: operation called outside a transaction")
	}
	return tx.WithContext(ctx), nil
}

// columns is what a send is read as, from its table.
func (r *DocumentSendRepo) columns() string {
	online := "FALSE AS online"
	if r.online {
		online = "online"
	}
	return `id, tenant_id, ` + r.column + ` AS document_id, method, recipients, subject, body,
		scheduled_for, claimed_at, sent_at, failed_at, cancelled_at, error, idempotency_key, created_by, created_at, message_ids, ` + online
}

func (r *DocumentSendRepo) selectRows(tx *gorm.DB) *gorm.DB {
	return tx.Table(r.table).Select(r.columns())
}

func fromDocumentSendRow(m documentSendRow) docsend.Send {
	s := docsend.Send{ID: m.ID, TenantID: m.TenantID, DocumentID: m.DocumentID, Method: docsend.Method(m.Method),
		Recipients: []string(m.Recipients), ScheduledFor: utcPtr(m.ScheduledFor), ClaimedAt: utcPtr(m.ClaimedAt), SentAt: utcPtr(m.SentAt),
		FailedAt: utcPtr(m.FailedAt), CancelledAt: utcPtr(m.CancelledAt), Error: m.Error, CreatedBy: m.CreatedBy, CreatedAt: m.CreatedAt.UTC(),
		Online: m.Online, MessageIDs: []string(m.MessageIDs)}
	if m.Key != nil {
		s.IdempotencyKey = *m.Key
	}
	if m.Subject != nil {
		s.Subject = *m.Subject
	}
	if m.Body != nil {
		s.Body = *m.Body
	}
	return s
}

// kept is the email a send keeps: an email's, unless it was cancelled
// (it never went). Older sends that went before emails were kept have
// none.
func kept(s docsend.Send) (textArray, *string, *string) {
	if s.Method != docsend.Email || s.CancelledAt != nil || (s.Recipients == nil && s.Subject == "" && s.Body == "") {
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

func (r *DocumentSendRepo) Create(ctx context.Context, s *docsend.Send) (*docsend.Send, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	if s.Online && !r.online {
		return nil, fmt.Errorf("documentSendRepo.Create: %s keeps no online sends", r.table)
	}
	recipients, subject, body := kept(*s)
	cols, args := "", []any{s.TenantID, s.DocumentID, string(s.Method), recipients, subject, body, s.ScheduledFor,
		s.ClaimedAt, s.SentAt, s.FailedAt, s.CancelledAt, optional(s.IdempotencyKey), s.CreatedBy, s.CreatedAt}
	marks := "?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?"
	if r.online {
		cols, marks, args = ", online", marks+", ?", append(args, s.Online)
	}
	var ids []string
	err = tx.Raw(`INSERT INTO `+r.table+` (tenant_id, `+r.column+`, method, recipients, subject, body, scheduled_for,
			claimed_at, sent_at, failed_at, cancelled_at, idempotency_key, created_by, created_at`+cols+`)
		VALUES (`+marks+`)
		ON CONFLICT (tenant_id, idempotency_key) WHERE idempotency_key IS NOT NULL DO NOTHING
		RETURNING id`, args...).
		Scan(&ids).Error
	if err != nil {
		return nil, fmt.Errorf("documentSendRepo.Create: %w", err)
	}
	if len(ids) == 1 {
		s.ID = ids[0]
		return nil, nil
	}
	// The key was used before: that send stands.
	var rows []documentSendRow
	if err := r.selectRows(tx).Where("idempotency_key = ?", s.IdempotencyKey).Limit(1).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("documentSendRepo.Create: %w", err)
	}
	if len(rows) == 0 {
		return nil, fmt.Errorf("documentSendRepo.Create: key %q used but its send not found", s.IdempotencyKey)
	}
	prev := fromDocumentSendRow(rows[0])
	return &prev, nil
}

func (r *DocumentSendRepo) Claim(ctx context.Context, documentID, id string, now time.Time) (*docsend.Send, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := uuid.Parse(id); err != nil {
		return nil, docsend.ErrNotFound
	}
	var rows []documentSendRow
	err = tx.Raw(`UPDATE `+r.table+` SET claimed_at = ?
		WHERE id = ? AND `+r.column+` = ? AND scheduled_for <= ? AND claimed_at IS NULL AND `+sendOpen+`
		RETURNING `+r.columns(), now, id, documentID, now).Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("documentSendRepo.Claim: %w", err)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	out := fromDocumentSendRow(rows[0])
	return &out, nil
}

func (r *DocumentSendRepo) Update(ctx context.Context, s *docsend.Send) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	recipients, subject, body := kept(*s)
	q := tx.Table(r.table).Where("id = ? AND "+r.column+" = ? AND "+sendOpen, s.ID, s.DocumentID)
	if s.CancelledAt != nil {
		q = q.Where("claimed_at IS NULL") // a claimed email is going: too late to cancel
	}
	ids := messageIDs(s.MessageIDs)
	if recipients == nil {
		ids = nil
	}
	res := q.Updates(map[string]any{"recipients": recipients, "subject": subject, "body": body,
		"sent_at": s.SentAt, "failed_at": s.FailedAt, "cancelled_at": s.CancelledAt, "error": s.Error, "message_ids": ids})
	if res.Error != nil {
		return fmt.Errorf("documentSendRepo.Update: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return docsend.ErrNotWaiting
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
		WHERE claimed_at IS NULL AND `+sendOpen+` AND scheduled_for <= ?
		ORDER BY scheduled_for, id`, now).Scan(&out).Error
	if err != nil {
		return nil, fmt.Errorf("documentSendRepo.Due: %w", err)
	}
	return out, nil
}
