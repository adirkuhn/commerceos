package deliveries

import (
	"context"
	"strings"
	"time"

	"github.com/adirkuhn/commerceos/domain/errs"
)

var (
	ErrCourierNotFound        = errs.New("COURIER_NOT_FOUND", "courier not found")
	ErrCourierForbidden       = errs.New("COURIER_FORBIDDEN", "only an owner or admin can manage couriers and their payouts")
	ErrCourierNameRequired    = errs.New("COURIER_NAME_REQUIRED", "a courier needs a name")
	ErrCourierInvalidKind     = errs.New("COURIER_INVALID_KIND", "a courier is a person or a company")
	ErrCourierInvalidVAT      = errs.New("COURIER_INVALID_VAT", "the VAT rate must be between 0% and 100%")
	ErrCourierInvalidCurrency = errs.New("COURIER_INVALID_CURRENCY", "the currency must be a three-letter code")
	ErrCourierInvalidRate     = errs.New("COURIER_INVALID_RATE", "a rate needs a shipping method and amounts of zero or more")
	ErrCourierInUse           = errs.New("COURIER_IN_USE", "the courier has deliveries; archive it instead")
)

// CourierKind: who drives -- a person paid directly or a company that
// invoices.
type CourierKind string

const (
	CourierPerson  CourierKind = "person"
	CourierCompany CourierKind = "company"
)

func (k CourierKind) valid() bool { return k == CourierPerson || k == CourierCompany }

// Rate is what a courier earns for one delivery: a fixed amount, an amount
// per km, or both. Amounts are minor units excluding VAT.
type Rate struct {
	FixedMinor int64
	PerKmMinor int64
}

func (r Rate) valid() bool { return r.FixedMinor >= 0 && r.PerKmMinor >= 0 }

// Amount is the delivery's pay for a distance in meters (nil when not
// known). needsKm is true when the rate pays per km and no distance is
// known: the amount then holds only the fixed part.
func (r Rate) Amount(meters *int) (amount int64, needsKm bool) {
	amount = r.FixedMinor
	if r.PerKmMinor == 0 {
		return amount, false
	}
	if meters == nil {
		return amount, true
	}
	return amount + roundDiv(r.PerKmMinor*int64(*meters), 1000), false
}

// Courier is a person or company the shop pays to deliver its orders.
type Courier struct {
	ID                 string
	TenantID           string
	Name               string
	Kind               CourierKind
	Email              string
	Phone              string
	CurrencyCode       string
	VATRateBasisPoints int
	// DefaultRate pays every delivery whose shipping method has no rate
	// of its own in MethodRates.
	DefaultRate Rate
	MethodRates map[string]Rate
	// Active couriers can be given orders; an archived one keeps its history.
	Active    bool
	CreatedAt time.Time
	UpdatedAt time.Time
}

// CourierInput is what the shop sets on a courier.
type CourierInput struct {
	Name               string
	Kind               CourierKind
	Email              string
	Phone              string
	CurrencyCode       string
	VATRateBasisPoints int
	DefaultRate        Rate
	MethodRates        map[string]Rate
	Active             *bool
}

// NewCourier validates and normalizes a new courier (active unless the
// input says otherwise).
func NewCourier(tenantID string, in CourierInput) (*Courier, error) {
	c := &Courier{TenantID: tenantID, Active: true}
	if err := c.Apply(in); err != nil {
		return nil, err
	}
	return c, nil
}

// Apply replaces the courier's settings with in, validated.
func (c *Courier) Apply(in CourierInput) error {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return ErrCourierNameRequired
	}
	if !in.Kind.valid() {
		return ErrCourierInvalidKind
	}
	if in.VATRateBasisPoints < 0 || in.VATRateBasisPoints > 10_000 {
		return ErrCourierInvalidVAT
	}
	currency := strings.ToUpper(strings.TrimSpace(in.CurrencyCode))
	if len(currency) != 3 {
		return ErrCourierInvalidCurrency
	}
	if !in.DefaultRate.valid() {
		return ErrCourierInvalidRate
	}
	rates := make(map[string]Rate, len(in.MethodRates))
	for method, r := range in.MethodRates {
		method = strings.TrimSpace(method)
		if method == "" || !r.valid() {
			return ErrCourierInvalidRate
		}
		rates[method] = r
	}
	c.Name, c.Kind, c.CurrencyCode = name, in.Kind, currency
	c.Email, c.Phone = strings.TrimSpace(in.Email), strings.TrimSpace(in.Phone)
	c.VATRateBasisPoints, c.DefaultRate, c.MethodRates = in.VATRateBasisPoints, in.DefaultRate, rates
	if in.Active != nil {
		c.Active = *in.Active
	}
	return nil
}

// RateFor is the rate for a delivery by shippingMethod.
func (c *Courier) RateFor(shippingMethod string) Rate {
	if r, ok := c.MethodRates[shippingMethod]; ok {
		return r
	}
	return c.DefaultRate
}

// roundDiv is a/b rounded half up, for non-negative a and positive b.
func roundDiv(a, b int64) int64 {
	return (a*2 + b) / (b * 2)
}

// CourierRepository persists couriers.
type CourierRepository interface {
	List(ctx context.Context) ([]Courier, error)
	Get(ctx context.Context, id string) (*Courier, error)
	Create(ctx context.Context, c *Courier) error
	Update(ctx context.Context, c *Courier) error
	Delete(ctx context.Context, id string) error
}
