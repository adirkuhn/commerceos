package shipping

import (
	"fmt"
	"strings"
	"time"

	"github.com/adirkuhn/commerceos/domain/errs"
)

// CarrierOwnDelivery is the shop delivering an order itself (frozen
// deliveries on an appointment). Carrier values are MyParcel carrier ids;
// this one sits in a reserved range MyParcel never uses.
const CarrierOwnDelivery Carrier = 9001

// OwnDeliveryConnectionID is the connection every own-delivery shipment
// goes through: the built-in internal provider, which has no stored
// connection row (see the internal connection in infrastructure).
const OwnDeliveryConnectionID = "00000000-0000-4000-8000-000000000901"

// OwnDeliveryBarcode is the code printed (as Code128) on an own-delivery
// label: OWN + the order number, then -n for the n-th label of the order
// (a new one after a cancelled one). Upper case, no spaces.
func OwnDeliveryBarcode(orderNumber string, seq int) string {
	code := "OWN" + strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(orderNumber), " ", "-"))
	if seq > 1 {
		code = fmt.Sprintf("%s-%d", code, seq)
	}
	return code
}

// IsOwnDelivery reports whether the shop delivers this shipment itself.
func (s Shipment) IsOwnDelivery() bool { return s.Carrier == CarrierOwnDelivery }

// OwnDeliveryLabel is what an own-delivery label (A6) shows.
type OwnDeliveryLabel struct {
	// Language picks the printed words ("en", "nl", "pt-BR"; else en).
	Language    string
	OrderNumber string
	Barcode     string
	// Recipient lines, printed as given: name, address lines, postcode +
	// city, country; Phone on its own line.
	RecipientName  string
	RecipientLines []string
	RecipientPhone string
	// Delivery appointment; zero DeliveryDate: not booked yet.
	DeliveryDate time.Time
	SlotStart    string
	SlotEnd      string
	// SenderLines: the company name and address (company profile).
	SenderLines []string
	// Packages is how many packages go to the recipient: one label each,
	// numbered 1/n … n/n when more than one.
	Packages int
}

// MaxOwnLabelPackages is the most packages one own-delivery label run may
// number.
const MaxOwnLabelPackages = 20

// OwnDeliveryLabelRenderer draws an own-delivery label as a PDF.
type OwnDeliveryLabelRenderer interface {
	RenderOwnDeliveryLabel(l OwnDeliveryLabel) ([]byte, error)
}

// ErrOwnDeliveryOff: an own-delivery label was asked for a carrier order
// while the shop has its internal provider turned off.
// ErrOwnLabelPackages: an own-delivery label was asked for fewer than one
// or more than MaxOwnLabelPackages packages.
var ErrOwnLabelPackages = errs.New("SHIPPING_OWN_LABEL_PACKAGES", "the number of packages must be between 1 and 20")

var ErrOwnDeliveryOff = errs.New("SHIPPING_OWN_DELIVERY_OFF", "own delivery is turned off in the shipping setup")
