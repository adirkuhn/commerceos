// Package senders is a shop's sender identities: other trading names the
// same business sends its documents as, each with its own address, email,
// bank account and logo. The company profile stays the shop's own
// identity; a document or workflow without a sender identity uses it.
package senders

import (
	"bytes"
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/adirkuhn/commerceos/domain/bank"
	"github.com/adirkuhn/commerceos/domain/errs"
	"github.com/adirkuhn/commerceos/domain/settings"
)

const (
	// MaxLogoBytes is the largest logo kept, as for a layout's.
	MaxLogoBytes = 512 << 10
	maxName      = 120
	maxField     = 200
)

var (
	ErrNotFound               = errs.New("SENDER_IDENTITY_NOT_FOUND", "sender identity not found")
	ErrNameRequired           = errs.New("SENDER_IDENTITY_NAME_REQUIRED", "a sender identity needs a trading name")
	ErrNameTooLong            = errs.New("SENDER_IDENTITY_NAME_TOO_LONG", "a trading name can be at most 120 characters")
	ErrNameTaken              = errs.New("SENDER_IDENTITY_NAME_TAKEN", "another sender identity already has this trading name")
	ErrFieldTooLong           = errs.New("SENDER_IDENTITY_FIELD_TOO_LONG", "each detail can be at most 200 characters")
	ErrInvalidEmail           = errs.New("SENDER_IDENTITY_INVALID_EMAIL", "an email address is a bare address, such as name@example.com")
	ErrInvalidIBAN            = errs.New("SENDER_IDENTITY_INVALID_IBAN", "IBAN is not valid")
	ErrInvalidBIC             = errs.New("SENDER_IDENTITY_INVALID_BIC", "BIC must be 8 or 11 letters and digits")
	ErrBankDetailsWithoutIBAN = errs.New("SENDER_IDENTITY_BANK_WITHOUT_IBAN", "a BIC or account holder goes with an IBAN")
	ErrInvalidVATNumber       = errs.New("SENDER_IDENTITY_INVALID_VAT_NUMBER", "VAT number must be a 2-letter country prefix followed by 2-13 letters or digits")
	ErrInvalidCountry         = errs.New("SENDER_IDENTITY_INVALID_COUNTRY", "country must be a 2-letter ISO 3166 code")
	ErrInvalidWebsite         = errs.New("SENDER_IDENTITY_INVALID_WEBSITE", "website must be a web address")
	ErrInvalidLogo            = errs.New("SENDER_IDENTITY_INVALID_LOGO", "a logo is a PNG or JPEG image")
	ErrLogoTooLarge           = errs.New("SENDER_IDENTITY_LOGO_TOO_LARGE", "a logo can be at most 512 KB")
	// ErrArchived: an archived identity is not picked for anything new.
	ErrArchived = errs.New("SENDER_IDENTITY_ARCHIVED", "this sender identity is archived; restore it first")
	// ErrFixed: an issued invoice or final quote keeps the identity it
	// went out with.
	ErrFixed = errs.New("SENDER_IDENTITY_FIXED", "the sender of an issued or final document cannot change")
)

// Address is where an identity is based, as printed. All empty prints
// the company's address.
type Address struct {
	Street      string
	HouseNumber string
	PostalCode  string
	City        string
	Country     string // ISO 3166-1 alpha-2
}

func (a Address) empty() bool { return a == Address{} }

// Logo is a PNG or JPEG printed at the top of the identity's documents,
// in place of its layout's.
type Logo struct {
	ContentType string
	Data        []byte
}

// Input is an identity as typed. Every detail but the trading name may
// be left empty: the company profile's is printed then (the bank account
// as a whole, the address as a whole).
type Input struct {
	TradingName string
	// LegalName, VATNumber and ChamberOfCommerce are the company's unless
	// the identity is registered apart.
	LegalName         string
	VATNumber         string
	ChamberOfCommerce string
	Address           Address
	Email             string
	// ReplyTo is where answers to its emails go, when not to Email.
	ReplyTo         string
	Phone           string
	Website         string
	IBAN            string
	BIC             string
	BankAccountName string
	// Logo nil prints the layout's logo.
	Logo *Logo
}

// Identity is a trading name the shop sends documents as.
type Identity struct {
	ID       string
	TenantID string
	Input
	// ArchivedAt is when it was put away: its documents keep printing as
	// it, but it is not picked for anything new.
	ArchivedAt *time.Time
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// Repository keeps a shop's identities; it runs in the caller's
// transaction.
type Repository interface {
	// List is every identity, archived ones too, by trading name.
	List(ctx context.Context) ([]Identity, error)
	Get(ctx context.Context, id string) (*Identity, error)
	Create(ctx context.Context, i *Identity) error
	Update(ctx context.Context, i *Identity) error
}

func New(tenantID string, in Input, now time.Time) (*Identity, error) {
	clean, err := check(in)
	if err != nil {
		return nil, err
	}
	return &Identity{TenantID: tenantID, Input: clean, CreatedAt: now, UpdatedAt: now}, nil
}

// Revise replaces the identity's details; on an invalid input it is left
// as it was.
func (i *Identity) Revise(in Input, now time.Time) error {
	clean, err := check(in)
	if err != nil {
		return err
	}
	i.Input, i.UpdatedAt = clean, now
	return nil
}

// Archive puts the identity away; archiving again keeps the first time.
func (i *Identity) Archive(now time.Time) {
	if i.ArchivedAt == nil {
		i.ArchivedAt, i.UpdatedAt = &now, now
	}
}

// Restore brings an archived identity back.
func (i *Identity) Restore(now time.Time) {
	if i.ArchivedAt != nil {
		i.ArchivedAt, i.UpdatedAt = nil, now
	}
}

// Usable says whether the identity may be picked for a document or
// workflow.
func (i Identity) Usable() error {
	if i.ArchivedAt != nil {
		return ErrArchived
	}
	return nil
}

// Over is the company profile p as this identity: its own details where
// it has them, the company's elsewhere. It is the same business, so the
// legal form and VAT scheme stay the company's.
func (i Identity) Over(p settings.CompanyProfile) settings.CompanyProfile {
	p.TradingName = i.TradingName
	set := func(dst *string, v string) {
		if v != "" {
			*dst = v
		}
	}
	set(&p.LegalName, i.LegalName)
	set(&p.VATNumber, i.VATNumber)
	set(&p.ChamberOfCommerce, i.ChamberOfCommerce)
	set(&p.Email, i.Email)
	set(&p.Phone, i.Phone)
	set(&p.Website, i.Website)
	if !i.Address.empty() {
		a := i.Address
		p.Address = settings.CompanyAddress{Street: a.Street, HouseNumber: a.HouseNumber, PostalCode: a.PostalCode, City: a.City, Country: a.Country}
	}
	if i.IBAN != "" {
		p.IBAN, p.BIC, p.BankAccountName = i.IBAN, i.BIC, i.BankAccountName
	}
	return p
}

// Resolve is the identity a document prints as: its own choice, else --
// while it may still change -- its workflow's. A fixed document (an
// issued invoice, a final quote) without one is the company's: it took
// its workflow's when it was fixed.
func Resolve(chosen *string, fixed bool, workflowDefault *string) *string {
	if chosen != nil && *chosen != "" {
		return chosen
	}
	if fixed {
		return nil
	}
	return workflowDefault
}

func check(in Input) (Input, error) {
	trim := strings.TrimSpace
	out := Input{
		TradingName: trim(in.TradingName), LegalName: trim(in.LegalName),
		VATNumber: settings.NormalizeVATNumber(in.VATNumber), ChamberOfCommerce: trim(in.ChamberOfCommerce),
		Address: Address{Street: trim(in.Address.Street), HouseNumber: trim(in.Address.HouseNumber), PostalCode: trim(in.Address.PostalCode),
			City: trim(in.Address.City), Country: strings.ToUpper(trim(in.Address.Country))},
		Email: trim(in.Email), ReplyTo: trim(in.ReplyTo), Phone: trim(in.Phone),
		IBAN: bank.NormalizeIBAN(in.IBAN), BIC: bank.NormalizeBIC(in.BIC), BankAccountName: trim(in.BankAccountName),
	}
	website, ok := settings.WebAddress(in.Website)
	out.Website = website
	switch {
	case out.TradingName == "":
		return Input{}, ErrNameRequired
	case utf8.RuneCountInString(out.TradingName) > maxName:
		return Input{}, ErrNameTooLong
	case tooLong(out.LegalName, out.VATNumber, out.ChamberOfCommerce, out.Address.Street, out.Address.HouseNumber, out.Address.PostalCode,
		out.Address.City, out.Email, out.ReplyTo, out.Phone, out.Website, out.BankAccountName):
		return Input{}, ErrFieldTooLong
	case out.Email != "" && !settings.ValidEmail(out.Email), out.ReplyTo != "" && !settings.ValidEmail(out.ReplyTo):
		return Input{}, ErrInvalidEmail
	case out.IBAN != "" && !bank.ValidIBAN(out.IBAN):
		return Input{}, ErrInvalidIBAN
	case out.BIC != "" && !bank.ValidBIC(out.BIC):
		return Input{}, ErrInvalidBIC
	case out.IBAN == "" && (out.BIC != "" || out.BankAccountName != ""):
		return Input{}, ErrBankDetailsWithoutIBAN
	case out.VATNumber != "" && !settings.ValidVATNumber(out.VATNumber):
		return Input{}, ErrInvalidVATNumber
	case out.Address.Country != "" && !settings.ValidCountry(out.Address.Country):
		return Input{}, ErrInvalidCountry
	case !ok:
		return Input{}, ErrInvalidWebsite
	}
	if in.Logo != nil {
		logo, err := checkLogo(*in.Logo)
		if err != nil {
			return Input{}, err
		}
		out.Logo = &logo
	}
	return out, nil
}

// checkLogo reads the logo's type from its first bytes; what was claimed
// is not trusted.
func checkLogo(l Logo) (Logo, error) {
	var kind string
	switch {
	case bytes.HasPrefix(l.Data, []byte("\x89PNG\r\n\x1a\n")):
		kind = "image/png"
	case bytes.HasPrefix(l.Data, []byte("\xff\xd8\xff")):
		kind = "image/jpeg"
	default:
		return Logo{}, ErrInvalidLogo
	}
	if len(l.Data) > MaxLogoBytes {
		return Logo{}, ErrLogoTooLarge
	}
	return Logo{ContentType: kind, Data: l.Data}, nil
}

func tooLong(values ...string) bool {
	for _, v := range values {
		if utf8.RuneCountInString(v) > maxField {
			return true
		}
	}
	return false
}
