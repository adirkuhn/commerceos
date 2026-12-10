package shipping

import (
	"context"
	"strings"
	"time"

	"github.com/adirkuhn/commerceos/domain/errs"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
)

// CarrierKey names a carrier in a shipping-method mapping: one of the
// built-in keys below, or a custom carrier's id.
type CarrierKey string

// The carriers every shop knows without adding them.
const (
	CarrierKeyPostNL CarrierKey = "postnl"
	CarrierKeyDPD    CarrierKey = "dpd"
	CarrierKeyDHL    CarrierKey = "dhl"
	CarrierKeyGLS    CarrierKey = "gls"
	CarrierKeyUPS    CarrierKey = "ups"
	CarrierKeyBpost  CarrierKey = "bpost"
	// CarrierKeyOwn is the shop delivering the order itself.
	CarrierKeyOwn CarrierKey = "own"
)

// CarrierInfo is one carrier a mapping can point at.
type CarrierInfo struct {
	Key     CarrierKey
	Name    string
	BuiltIn bool
}

var builtInCarriers = []CarrierInfo{
	{Key: CarrierKeyPostNL, Name: "PostNL", BuiltIn: true},
	{Key: CarrierKeyDPD, Name: "DPD", BuiltIn: true},
	{Key: CarrierKeyDHL, Name: "DHL", BuiltIn: true},
	{Key: CarrierKeyGLS, Name: "GLS", BuiltIn: true},
	{Key: CarrierKeyUPS, Name: "UPS", BuiltIn: true},
	{Key: CarrierKeyBpost, Name: "bpost", BuiltIn: true},
	{Key: CarrierKeyOwn, Name: "Own delivery", BuiltIn: true},
}

// BuiltInCarriers lists the carriers every shop has, in display order.
func BuiltInCarriers() []CarrierInfo { return append([]CarrierInfo(nil), builtInCarriers...) }

// IsBuiltInCarrier reports whether key is one of BuiltInCarriers.
func IsBuiltInCarrier(key CarrierKey) bool {
	for _, c := range builtInCarriers {
		if c.Key == key {
			return true
		}
	}
	return false
}

// CustomCarrier is a carrier the shop added itself (a local courier
// company, a regional carrier no provider knows). Its key is its id.
type CustomCarrier struct {
	ID        string
	TenantID  string
	Name      string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Info is the custom carrier as a mapping sees it.
func (c CustomCarrier) Info() CarrierInfo {
	return CarrierInfo{Key: CarrierKey(c.ID), Name: c.Name}
}

var (
	ErrCarrierNotFound     = errs.New("CARRIER_NOT_FOUND", "carrier not found")
	ErrCarrierNameRequired = errs.New("CARRIER_NAME_REQUIRED", "a carrier needs a name")
	ErrCarrierNameTaken    = errs.New("CARRIER_NAME_TAKEN", "a carrier with this name already exists")
	ErrCarrierInUse        = errs.New("CARRIER_IN_USE", "a shipping method mapping uses this carrier; change the mapping first")
	// ErrShippingConfigForbidden: only an owner or admin may change carriers,
	// providers and mappings.
	ErrShippingConfigForbidden = errs.New("SHIPPING_CONFIG_FORBIDDEN", "only an owner or admin can change the shipping setup")
)

// NormalizeCarrierName trims name and checks it is not empty and not the
// name of a carrier already in taken (built-in names included), compared
// without case.
func NormalizeCarrierName(name string, taken []CarrierInfo) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", ErrCarrierNameRequired
	}
	for _, c := range append(BuiltInCarriers(), taken...) {
		if strings.EqualFold(c.Name, name) {
			return "", ErrCarrierNameTaken
		}
	}
	return name, nil
}

// CustomCarrierRepository persists the shop's own carriers.
type CustomCarrierRepository interface {
	List(ctx context.Context) ([]CustomCarrier, error)
	Get(ctx context.Context, id string) (*CustomCarrier, error)
	Create(ctx context.Context, c *CustomCarrier) error
	Update(ctx context.Context, c *CustomCarrier) error
	Delete(ctx context.Context, id string) error
}

// ProviderInternal is the built-in provider for orders the shop delivers
// itself: no connection, no carrier API, a label printed in-house.
const ProviderInternal integrationsDomain.Provider = "internal"

// providerCarriers is which built-in carriers each provider type can ship
// with. Custom carriers have no API, so only the internal provider ships
// them.
var providerCarriers = map[integrationsDomain.Provider][]CarrierKey{
	integrationsDomain.ProviderMyParcel: {CarrierKeyPostNL, CarrierKeyDPD, CarrierKeyDHL, CarrierKeyUPS, CarrierKeyBpost},
	integrationsDomain.ProviderPostNL:   {CarrierKeyPostNL},
	ProviderInternal:                    {CarrierKeyOwn},
}

// ProviderShipsCarrier reports whether a provider of type provider can
// ship key. The internal provider also ships every custom carrier.
func ProviderShipsCarrier(provider integrationsDomain.Provider, key CarrierKey) bool {
	if provider == ProviderInternal && !IsBuiltInCarrier(key) {
		return true
	}
	for _, k := range providerCarriers[provider] {
		if k == key {
			return true
		}
	}
	return false
}

// myParcelCarriers is the MyParcel carrier id a built-in carrier is sent
// as. DHL goes as "DHL For You", MyParcel's general DHL product.
var myParcelCarriers = map[CarrierKey]Carrier{
	CarrierKeyPostNL: CarrierPostNL,
	CarrierKeyDPD:    CarrierDPD,
	CarrierKeyDHL:    CarrierDHLForYou,
	CarrierKeyUPS:    CarrierUPSStandard,
	CarrierKeyBpost:  CarrierBpost,
}

// CarrierIDFor is the carrier id a label for key is created with; false
// when key has no such id (own delivery, a custom carrier).
func CarrierIDFor(key CarrierKey) (Carrier, bool) {
	c, ok := myParcelCarriers[key]
	return c, ok
}
