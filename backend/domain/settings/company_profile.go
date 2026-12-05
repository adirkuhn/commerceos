package settings

import (
	"context"
	"net/mail"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/adirkuhn/commerceos/domain/bank"
	"github.com/adirkuhn/commerceos/domain/errs"
)

var (
	ErrLegalNameRequired          = errs.New("COMPANY_LEGAL_NAME_REQUIRED", "company legal name is required")
	ErrInvalidCompanyEmail        = errs.New("COMPANY_INVALID_EMAIL", "company email is not a valid address")
	ErrInvalidVATNumber           = errs.New("COMPANY_INVALID_VAT_NUMBER", "VAT number must be a 2-letter country prefix followed by 2-13 letters or digits")
	ErrInvalidIBAN                = errs.New("COMPANY_INVALID_IBAN", "IBAN is not valid")
	ErrInvalidCountryCode         = errs.New("COMPANY_INVALID_COUNTRY", "country must be a 2-letter ISO 3166 code")
	ErrInvalidBIC                 = errs.New("COMPANY_INVALID_BIC", "BIC must be 8 or 11 letters and digits")
	ErrInvalidWebsite             = errs.New("COMPANY_INVALID_WEBSITE", "website must be a web address")
	ErrInvalidEstablishmentNumber = errs.New("COMPANY_INVALID_ESTABLISHMENT_NUMBER", "an establishment number (vestigingsnummer) has 12 digits")
)

// CompanyAddress is the seller's registered address, as printed on invoices.
type CompanyAddress struct {
	Street      string
	HouseNumber string
	PostalCode  string
	City        string
	Country     string // ISO 3166-1 alpha-2
}

// CompanyProfile is the tenant's own business identity -- the seller block
// on invoices and the sender on customer communication. Separate from
// TenantSettings (localization/behaviour defaults): different data, a
// different reason to change.
type CompanyProfile struct {
	TenantID          string
	LegalName         string
	TradingName       string
	VATNumber         string
	ChamberOfCommerce string
	Email             string
	Phone             string
	Address           CompanyAddress
	IBAN              string
	// BankAccountName is the holder name of the IBAN, when it differs
	// from the legal name.
	BankAccountName string
	BIC             string
	Website         string
	// LegalForm is how the business is registered (B.V., eenmanszaak, ...).
	LegalForm string
	// EstablishmentNumber is the KVK establishment number
	// (vestigingsnummer): 12 digits, or empty.
	EstablishmentNumber string
	// SmallBusinessScheme: registered for the Dutch small business scheme
	// (KOR), so invoices carry no VAT.
	SmallBusinessScheme bool
	UpdatedAt           time.Time
}

// CompanyProfileInput is what a caller may set; NewCompanyProfile
// normalizes and validates it.
type CompanyProfileInput struct {
	LegalName         string
	TradingName       string
	VATNumber         string
	ChamberOfCommerce string
	Email             string
	Phone             string
	Address           CompanyAddress
	IBAN              string
	// BankAccountName is the holder name of the IBAN, when it differs
	// from the legal name.
	BankAccountName string
	BIC             string
	Website         string
	// LegalForm is how the business is registered (B.V., eenmanszaak, ...).
	LegalForm string
	// EstablishmentNumber is the KVK establishment number; spaces allowed.
	EstablishmentNumber string
	// SmallBusinessScheme: registered for the Dutch small business scheme
	// (KOR), so invoices carry no VAT.
	SmallBusinessScheme bool
}

type CompanyProfileRepository interface {
	// Get returns the tenant's profile, or an empty one (zero TenantID) if
	// none has been saved yet.
	Get(ctx context.Context) (*CompanyProfile, error)
	Upsert(ctx context.Context, p *CompanyProfile) error
}

var (
	vatPattern     = regexp.MustCompile(`^[A-Z]{2}[A-Z0-9]{2,13}$`)
	countryPattern = regexp.MustCompile(`^[A-Z]{2}$`)
	// establishmentPattern is a KVK establishment number.
	establishmentPattern = regexp.MustCompile(`^[0-9]{12}$`)
	// VAT numbers are commonly written with spaces, dots or dashes.
	separators = strings.NewReplacer(" ", "", ".", "", "-", "")
)

func NewCompanyProfile(tenantID string, in CompanyProfileInput, now time.Time) (*CompanyProfile, error) {
	p := &CompanyProfile{
		TenantID:          tenantID,
		LegalName:         strings.TrimSpace(in.LegalName),
		TradingName:       strings.TrimSpace(in.TradingName),
		VATNumber:         strings.ToUpper(separators.Replace(in.VATNumber)),
		ChamberOfCommerce: strings.TrimSpace(in.ChamberOfCommerce),
		Email:             strings.TrimSpace(in.Email),
		Phone:             strings.TrimSpace(in.Phone),
		Address: CompanyAddress{
			Street:      strings.TrimSpace(in.Address.Street),
			HouseNumber: strings.TrimSpace(in.Address.HouseNumber),
			PostalCode:  strings.TrimSpace(in.Address.PostalCode),
			City:        strings.TrimSpace(in.Address.City),
			Country:     strings.ToUpper(strings.TrimSpace(in.Address.Country)),
		},
		IBAN:                bank.NormalizeIBAN(in.IBAN),
		BankAccountName:     strings.TrimSpace(in.BankAccountName),
		BIC:                 bank.NormalizeBIC(in.BIC),
		Website:             withScheme(strings.TrimSpace(in.Website)),
		LegalForm:           strings.TrimSpace(in.LegalForm),
		EstablishmentNumber: strings.ReplaceAll(strings.TrimSpace(in.EstablishmentNumber), " ", ""),
		SmallBusinessScheme: in.SmallBusinessScheme,
		UpdatedAt:           now,
	}
	if err := p.validate(); err != nil {
		return nil, err
	}
	return p, nil
}

func (p *CompanyProfile) validate() error {
	if p.LegalName == "" {
		return ErrLegalNameRequired
	}
	if p.Email != "" && !isPlainEmail(p.Email) {
		return ErrInvalidCompanyEmail
	}
	if p.VATNumber != "" && !vatPattern.MatchString(p.VATNumber) {
		return ErrInvalidVATNumber
	}
	if p.IBAN != "" && !bank.ValidIBAN(p.IBAN) {
		return ErrInvalidIBAN
	}
	if p.Address.Country != "" && !countryPattern.MatchString(p.Address.Country) {
		return ErrInvalidCountryCode
	}
	if p.BIC != "" && !bank.ValidBIC(p.BIC) {
		return ErrInvalidBIC
	}
	if p.Website != "" && !isWebAddress(p.Website) {
		return ErrInvalidWebsite
	}
	if p.EstablishmentNumber != "" && !establishmentPattern.MatchString(p.EstablishmentNumber) {
		return ErrInvalidEstablishmentNumber
	}
	return nil
}

// NormalizeVATNumber writes a VAT number as stored: upper case, without
// spaces, dots or dashes.
func NormalizeVATNumber(s string) string { return strings.ToUpper(separators.Replace(s)) }

// ValidVATNumber: a 2-letter country prefix and 2-13 letters or digits
// (a normalized number).
func ValidVATNumber(s string) bool { return vatPattern.MatchString(s) }

// ValidCountry: a 2-letter ISO 3166 code in upper case.
func ValidCountry(s string) bool { return countryPattern.MatchString(s) }

// ValidEmail: a bare address ("a@b.c").
func ValidEmail(s string) bool { return isPlainEmail(s) }

// WebAddress is s with https:// in front when typed without a scheme,
// and whether that is a web address.
func WebAddress(s string) (string, bool) {
	s = withScheme(strings.TrimSpace(s))
	return s, s == "" || isWebAddress(s)
}

// withScheme puts https:// in front of an address typed without one
// ("example.com").
func withScheme(s string) string {
	if s == "" || strings.Contains(s, "://") {
		return s
	}
	return "https://" + s
}

func isWebAddress(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") &&
		strings.Contains(u.Host, ".") && !strings.ContainsAny(s, " \t")
}

// isPlainEmail accepts a bare address only ("a@b.c"), not "Name <a@b.c>".
func isPlainEmail(s string) bool {
	addr, err := mail.ParseAddress(s)
	return err == nil && addr.Address == s && strings.Contains(s[strings.LastIndex(s, "@"):], ".")
}
