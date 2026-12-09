package repositories

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/adirkuhn/commerceos/domain/quotes"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

// QuoteOnlineRepo stores quotes.Online in quote_online_answers.
type QuoteOnlineRepo struct{ db *gorm.DB }

func NewQuoteOnlineRepo(db *gorm.DB) *QuoteOnlineRepo { return &QuoteOnlineRepo{db: db} }

var _ quotes.OnlineRepository = (*QuoteOnlineRepo)(nil)

type quoteOnlineModel struct {
	QuoteID        string     `gorm:"column:quote_id;primaryKey"`
	TenantID       string     `gorm:"column:tenant_id"`
	TokenHash      []byte     `gorm:"column:token_hash"`
	LinkExpiresAt  *time.Time `gorm:"column:link_expires_at"`
	ShopSignerName *string    `gorm:"column:shop_signer_name"`
	ShopSignature  []byte     `gorm:"column:shop_signature"`
	ShopSignedAt   *time.Time `gorm:"column:shop_signed_at"`
	ShopSignedBy   *string    `gorm:"column:shop_signed_by"`
	Answer         *string    `gorm:"column:answer"`
	AnsweredAt     *time.Time `gorm:"column:answered_at"`
	SignerName     *string    `gorm:"column:signer_name"`
	SignerEmail    *string    `gorm:"column:signer_email"`
	Signature      []byte     `gorm:"column:signature"`
	SignerIP       *string    `gorm:"column:signer_ip"`
	SignerAgent    *string    `gorm:"column:signer_agent"`
	RejectReason   *string    `gorm:"column:reject_reason"`
}

func (quoteOnlineModel) TableName() string { return "quote_online_answers" }

func (r *QuoteOnlineRepo) tx(ctx context.Context) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("quoteOnlineRepo: operation called outside a transaction")
	}
	return tx.WithContext(ctx), nil
}

func (r *QuoteOnlineRepo) Online(ctx context.Context, quoteID string) (*quotes.Online, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []quoteOnlineModel
	if err := tx.Where("quote_id = ?", quoteID).Limit(1).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("quoteOnlineRepo.Online: %w", err)
	}
	if len(rows) == 0 {
		return &quotes.Online{QuoteID: quoteID}, nil
	}
	return toQuoteOnline(rows[0]), nil
}

func (r *QuoteOnlineRepo) ByTokenHash(ctx context.Context, hash []byte) (*quotes.Online, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []quoteOnlineModel
	if err := tx.Where("token_hash = ?", hash).Limit(1).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("quoteOnlineRepo.ByTokenHash: %w", err)
	}
	if len(rows) == 0 {
		return nil, quotes.ErrLinkNotFound
	}
	return toQuoteOnline(rows[0]), nil
}

func (r *QuoteOnlineRepo) SaveOnline(ctx context.Context, o *quotes.Online) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	m := fromQuoteOnline(*o)
	if err := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "quote_id"}}, UpdateAll: true}).Create(&m).Error; err != nil {
		return fmt.Errorf("quoteOnlineRepo.SaveOnline: %w", err)
	}
	return nil
}

func strPtr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func fromQuoteOnline(o quotes.Online) quoteOnlineModel {
	m := quoteOnlineModel{QuoteID: o.QuoteID, TenantID: o.TenantID, TokenHash: o.TokenHash, LinkExpiresAt: o.LinkExpiresAt,
		Answer: strPtr(string(o.Answer)), AnsweredAt: o.AnsweredAt, RejectReason: strPtr(o.RejectReason)}
	if s := o.Shop; s != nil {
		at := s.SignedAt
		m.ShopSignerName, m.ShopSignature, m.ShopSignedAt, m.ShopSignedBy = &s.Name, s.Image, &at, &s.SignedBy
	}
	if c := o.Customer; c != nil {
		m.SignerName, m.SignerEmail, m.Signature = &c.Name, &c.Email, c.Image
		m.SignerIP, m.SignerAgent = strPtr(c.IP), strPtr(c.UserAgent)
	}
	return m
}

func toQuoteOnline(m quoteOnlineModel) *quotes.Online {
	o := &quotes.Online{QuoteID: m.QuoteID, TenantID: m.TenantID, TokenHash: m.TokenHash, LinkExpiresAt: utcPtr(m.LinkExpiresAt),
		Answer: quotes.Answer(emptyIfNil(m.Answer)), AnsweredAt: utcPtr(m.AnsweredAt), RejectReason: emptyIfNil(m.RejectReason)}
	if m.ShopSignerName != nil && m.ShopSignedAt != nil {
		o.Shop = &quotes.Signature{Name: *m.ShopSignerName, Image: m.ShopSignature, SignedAt: m.ShopSignedAt.UTC(), SignedBy: emptyIfNil(m.ShopSignedBy)}
	}
	if m.SignerName != nil && m.AnsweredAt != nil {
		o.Customer = &quotes.Signature{Name: *m.SignerName, Email: emptyIfNil(m.SignerEmail), Image: m.Signature,
			IP: emptyIfNil(m.SignerIP), UserAgent: emptyIfNil(m.SignerAgent), SignedAt: m.AnsweredAt.UTC()}
	}
	return o
}
