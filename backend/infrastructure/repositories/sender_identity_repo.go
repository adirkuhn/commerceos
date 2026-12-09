package repositories

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/domain/senders"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

// SenderIdentityRepo stores senders.Identity in sender_identities, the
// logo with it. An optional detail left empty is stored as NULL.
type SenderIdentityRepo struct{ db *gorm.DB }

func NewSenderIdentityRepo(db *gorm.DB) *SenderIdentityRepo { return &SenderIdentityRepo{db: db} }

var _ senders.Repository = (*SenderIdentityRepo)(nil)

type senderIdentityModel struct {
	ID                string     `gorm:"column:id;primaryKey;type:uuid;default:gen_random_uuid()"`
	TenantID          string     `gorm:"column:tenant_id"`
	TradingName       string     `gorm:"column:trading_name"`
	LegalName         *string    `gorm:"column:legal_name"`
	VATNumber         *string    `gorm:"column:vat_number"`
	ChamberOfCommerce *string    `gorm:"column:chamber_of_commerce"`
	Street            *string    `gorm:"column:street"`
	HouseNumber       *string    `gorm:"column:house_number"`
	PostalCode        *string    `gorm:"column:postal_code"`
	City              *string    `gorm:"column:city"`
	Country           *string    `gorm:"column:country"`
	Email             *string    `gorm:"column:email"`
	ReplyTo           *string    `gorm:"column:reply_to"`
	Phone             *string    `gorm:"column:phone"`
	Website           *string    `gorm:"column:website"`
	IBAN              *string    `gorm:"column:iban"`
	BIC               *string    `gorm:"column:bic"`
	BankAccountName   *string    `gorm:"column:bank_account_name"`
	LogoType          *string    `gorm:"column:logo_type"`
	LogoData          []byte     `gorm:"column:logo_data"`
	ArchivedAt        *time.Time `gorm:"column:archived_at"`
	CreatedAt         time.Time  `gorm:"column:created_at;autoCreateTime:false"`
	UpdatedAt         time.Time  `gorm:"column:updated_at;autoUpdateTime:false"`
}

func (senderIdentityModel) TableName() string { return "sender_identities" }

func (r *SenderIdentityRepo) tx(ctx context.Context) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("senderIdentityRepo: operation called outside a transaction")
	}
	return tx.WithContext(ctx), nil
}

func (r *SenderIdentityRepo) List(ctx context.Context) ([]senders.Identity, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []senderIdentityModel
	if err := tx.Order("lower(trading_name), created_at").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("senderIdentityRepo.List: %w", err)
	}
	out := make([]senders.Identity, len(rows))
	for i, m := range rows {
		out[i] = toSenderIdentity(m)
	}
	return out, nil
}

func (r *SenderIdentityRepo) Get(ctx context.Context, id string) (*senders.Identity, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var m senderIdentityModel
	if err := tx.Where("id = ?", id).First(&m).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, senders.ErrNotFound
		}
		return nil, fmt.Errorf("senderIdentityRepo.Get: %w", err)
	}
	i := toSenderIdentity(m)
	return &i, nil
}

func (r *SenderIdentityRepo) Create(ctx context.Context, i *senders.Identity) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	m := fromSenderIdentity(i)
	if err := tx.Create(&m).Error; err != nil {
		return senderIdentityConstraintError("Create", err)
	}
	i.ID = m.ID
	return nil
}

func (r *SenderIdentityRepo) Update(ctx context.Context, i *senders.Identity) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	m := fromSenderIdentity(i)
	res := tx.Model(&senderIdentityModel{}).Where("id = ?", i.ID).Select("*").Omit("id", "tenant_id", "created_at").Updates(&m)
	if res.Error != nil {
		return senderIdentityConstraintError("Update", res.Error)
	}
	if res.RowsAffected == 0 {
		return senders.ErrNotFound
	}
	return nil
}

func senderIdentityConstraintError(op string, err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "sender_identities_active_name" {
		return senders.ErrNameTaken
	}
	return fmt.Errorf("senderIdentityRepo.%s: %w", op, err)
}

// senderPickError reads a document's or workflow's refused identity pick:
// one of another shop, or none (the composite foreign key, named
// <table>_sender_identity_fkey); or a change to an issued invoice's
// (migration 304's trigger). nil when err is about something else.
func senderPickError(table string, err error) error {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		return nil
	}
	switch {
	case pgErr.Code == "23503" && pgErr.ConstraintName == table+"_sender_identity_fkey":
		return senders.ErrNotFound
	case pgErr.Code == "23514" && pgErr.ConstraintName == "invoices_sender_identity_fixed":
		return senders.ErrFixed
	}
	return nil
}

func nullable(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func fromSenderIdentity(i *senders.Identity) senderIdentityModel {
	a := i.Address
	m := senderIdentityModel{
		ID: i.ID, TenantID: i.TenantID, TradingName: i.TradingName, LegalName: nullable(i.LegalName), VATNumber: nullable(i.VATNumber),
		ChamberOfCommerce: nullable(i.ChamberOfCommerce), Street: nullable(a.Street), HouseNumber: nullable(a.HouseNumber),
		PostalCode: nullable(a.PostalCode), City: nullable(a.City), Country: nullable(a.Country), Email: nullable(i.Email),
		ReplyTo: nullable(i.ReplyTo), Phone: nullable(i.Phone), Website: nullable(i.Website), IBAN: nullable(i.IBAN), BIC: nullable(i.BIC),
		BankAccountName: nullable(i.BankAccountName), ArchivedAt: i.ArchivedAt, CreatedAt: i.CreatedAt, UpdatedAt: i.UpdatedAt,
	}
	if i.Logo != nil {
		m.LogoType, m.LogoData = &i.Logo.ContentType, i.Logo.Data
	}
	return m
}

func toSenderIdentity(m senderIdentityModel) senders.Identity {
	i := senders.Identity{ID: m.ID, TenantID: m.TenantID, ArchivedAt: m.ArchivedAt, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt}
	i.Input = senders.Input{
		TradingName: m.TradingName, LegalName: deref(m.LegalName), VATNumber: deref(m.VATNumber), ChamberOfCommerce: deref(m.ChamberOfCommerce),
		Address: senders.Address{Street: deref(m.Street), HouseNumber: deref(m.HouseNumber), PostalCode: deref(m.PostalCode), City: deref(m.City),
			Country: deref(m.Country)},
		Email: deref(m.Email), ReplyTo: deref(m.ReplyTo), Phone: deref(m.Phone), Website: deref(m.Website), IBAN: deref(m.IBAN), BIC: deref(m.BIC),
		BankAccountName: deref(m.BankAccountName),
	}
	if m.LogoType != nil {
		i.Logo = &senders.Logo{ContentType: *m.LogoType, Data: m.LogoData}
	}
	return i
}
