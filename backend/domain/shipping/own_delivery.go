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
}

// OwnDeliveryLabelRenderer draws an own-delivery label as a PDF.
type OwnDeliveryLabelRenderer interface {
	RenderOwnDeliveryLabel(l OwnDeliveryLabel) ([]byte, error)
}

// ErrNotOwnDelivery: an own-delivery label was asked for an order a
// carrier delivers.
var ErrNotOwnDelivery = errs.New("SHIPPING_NOT_OWN_DELIVERY", "this order is not delivered by the shop itself")
