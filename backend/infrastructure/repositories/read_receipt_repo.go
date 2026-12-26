package repositories

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"

	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

// ReadReceiptRepo implements mcDomain.ReadReceiptRepository: the emails
// a shop sent are found by Message-ID in its saved messages and its
// documents' sends; reads are kept in sent_message_reads.
type ReadReceiptRepo struct{ db *gorm.DB }

func NewReadReceiptRepo(db *gorm.DB) *ReadReceiptRepo { return &ReadReceiptRepo{db: db} }

var _ mcDomain.ReadReceiptRepository = (*ReadReceiptRepo)(nil)

func (r *ReadReceiptRepo) tx(ctx context.Context) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("readReceiptRepo: operation called outside a transaction")
	}
	return tx.WithContext(ctx), nil
}

// findSentSQL is the email sent with a Message-ID, of any kind: a saved
// message keeps one, a document's send one per address (message_ids, in
// the order of recipients). The tenant is named as well as kept by RLS,
// so a super admin finds only the shop of their token.
const findSentSQL = `
SELECT id, source, recipient FROM (
    SELECT id, source, recipient FROM sent_emails
    WHERE tenant_id = NULLIF(@tenant, '')::uuid AND message_id = @id
    UNION ALL
    SELECT id, 'invoice', COALESCE(recipients[array_position(message_ids, @id)], '') FROM invoice_sends
    WHERE tenant_id = NULLIF(@tenant, '')::uuid AND @id = ANY(message_ids)
    UNION ALL
    SELECT id, 'quote', COALESCE(recipients[array_position(message_ids, @id)], '') FROM quote_sends
    WHERE tenant_id = NULLIF(@tenant, '')::uuid AND @id = ANY(message_ids)
    UNION ALL
    SELECT id, 'order', COALESCE(recipients[array_position(message_ids, @id)], '') FROM sales_order_sends
    WHERE tenant_id = NULLIF(@tenant, '')::uuid AND @id = ANY(message_ids)
) m LIMIT 1`

type sentRefRow struct {
	ID        string `gorm:"column:id"`
	Source    string `gorm:"column:source"`
	Recipient string `gorm:"column:recipient"`
}

func (r *ReadReceiptRepo) FindSent(ctx context.Context, messageID string) (*mcDomain.SentMessageRef, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []sentRefRow
	err = tx.Raw(findSentSQL, map[string]any{"tenant": tenant.IDFromContext(ctx), "id": messageID}).Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("readReceiptRepo.FindSent: %w", err)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return &mcDomain.SentMessageRef{ID: rows[0].ID, Source: mcDomain.SentEmailSource(rows[0].Source), Recipient: rows[0].Recipient}, nil
}

func (r *ReadReceiptRepo) MarkRead(ctx context.Context, m mcDomain.MessageRead) (bool, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return false, err
	}
	var ids []string
	err = tx.Raw(`INSERT INTO sent_message_reads (tenant_id, message_id, sent_id, source, recipient, read_at)
		VALUES (NULLIF(?, '')::uuid, ?, ?, ?, ?, ?)
		ON CONFLICT (tenant_id, message_id) DO NOTHING
		RETURNING message_id`, tenant.IDFromContext(ctx), m.MessageID, m.Sent.ID, string(m.Sent.Source), m.Sent.Recipient, m.At).
		Scan(&ids).Error
	if err != nil {
		return false, fmt.Errorf("readReceiptRepo.MarkRead: %w", err)
	}
	return len(ids) == 1, nil
}

// ReadReceiptSettingsRepo implements mcDomain.ReadReceiptSettingsRepository
// over read_receipt_settings: one row per shop that chose; none asks, to
// the sender's address.
type ReadReceiptSettingsRepo struct{ db *gorm.DB }

func NewReadReceiptSettingsRepo(db *gorm.DB) *ReadReceiptSettingsRepo { return &ReadReceiptSettingsRepo{db: db} }

var _ mcDomain.ReadReceiptSettingsRepository = (*ReadReceiptSettingsRepo)(nil)

type readReceiptSettingsRow struct {
	TenantID string  `gorm:"column:tenant_id"`
	Ask      bool    `gorm:"column:ask"`
	Address  *string `gorm:"column:address"`
}

func (r *ReadReceiptSettingsRepo) tx(ctx context.Context) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("readReceiptSettingsRepo: operation called outside a transaction")
	}
	return tx.WithContext(ctx), nil
}

func (r *ReadReceiptSettingsRepo) Get(ctx context.Context) (mcDomain.ReadReceiptSettings, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return mcDomain.ReadReceiptSettings{}, err
	}
	id := tenant.IDFromContext(ctx)
	var rows []readReceiptSettingsRow
	err = tx.Raw(`SELECT tenant_id, ask, address FROM read_receipt_settings WHERE tenant_id = NULLIF(?, '')::uuid`, id).Scan(&rows).Error
	if err != nil {
		return mcDomain.ReadReceiptSettings{}, fmt.Errorf("readReceiptSettingsRepo.Get: %w", err)
	}
	if len(rows) == 0 {
		s := mcDomain.DefaultReadReceiptSettings()
		s.TenantID = id
		return s, nil
	}
	s := mcDomain.ReadReceiptSettings{TenantID: rows[0].TenantID, Ask: rows[0].Ask}
	if rows[0].Address != nil {
		s.Address = *rows[0].Address
	}
	return s, nil
}

func (r *ReadReceiptSettingsRepo) Save(ctx context.Context, s mcDomain.ReadReceiptSettings) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	err = tx.Exec(`INSERT INTO read_receipt_settings (tenant_id, ask, address, updated_at) VALUES (?, ?, ?, ?)
		ON CONFLICT (tenant_id) DO UPDATE SET ask = EXCLUDED.ask, address = EXCLUDED.address, updated_at = EXCLUDED.updated_at`,
		s.TenantID, s.Ask, optional(s.Address), time.Now().UTC()).Error
	if err != nil {
		return fmt.Errorf("readReceiptSettingsRepo.Save: %w", err)
	}
	return nil
}
