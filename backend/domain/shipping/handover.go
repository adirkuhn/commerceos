package shipping

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/adirkuhn/commerceos/domain/errs"
)

// A handover is packed orders given to whoever takes them out of the
// warehouse: one of the shop's own couriers (own-delivery labels) or a
// carrier's driver (PostNL, DPD … labels). Each package can be handed
// over once.

// HandoverHandler is who a handover goes to: a courier of the shop's own
// (CourierID) or a carrier (Carrier), never both.
type HandoverHandler struct {
	CourierID string
	Carrier   CarrierKey
}

const (
	handoverCourierPrefix = "courier:"
	handoverCarrierPrefix = "carrier:"
)

// ParseHandoverHandler reads "courier:<id>" or "carrier:<key>". A carrier
// must be one labels are made for (not own delivery, which goes to a
// courier, nor a carrier no provider makes labels for).
func ParseHandoverHandler(s string) (HandoverHandler, error) {
	switch {
	case strings.HasPrefix(s, handoverCourierPrefix):
		id := strings.TrimPrefix(s, handoverCourierPrefix)
		if _, err := uuid.Parse(id); err != nil {
			return HandoverHandler{}, ErrHandoverHandlerInvalid
		}
		return HandoverHandler{CourierID: id}, nil
	case strings.HasPrefix(s, handoverCarrierPrefix):
		key := CarrierKey(strings.TrimPrefix(s, handoverCarrierPrefix))
		if len(labelCarriers[key]) == 0 {
			return HandoverHandler{}, ErrHandoverHandlerInvalid
		}
		return HandoverHandler{Carrier: key}, nil
	}
	return HandoverHandler{}, ErrHandoverHandlerInvalid
}

// IsCourier tells whether the handover goes to one of the shop's couriers.
func (h HandoverHandler) IsCourier() bool { return h.CourierID != "" }

func (h HandoverHandler) String() string {
	if h.IsCourier() {
		return handoverCourierPrefix + h.CourierID
	}
	return handoverCarrierPrefix + string(h.Carrier)
}

// LabelCarriers are the label carriers whose packages h takes: own
// delivery for a courier, every product of the carrier otherwise.
func (h HandoverHandler) LabelCarriers() []Carrier {
	if h.IsCourier() {
		return []Carrier{CarrierOwnDelivery}
	}
	return append([]Carrier(nil), labelCarriers[h.Carrier]...)
}

// Takes tells whether a label of carrier c goes to h.
func (h HandoverHandler) Takes(c Carrier) bool {
	for _, x := range h.LabelCarriers() {
		if x == c {
			return true
		}
	}
	return false
}

// labelCarriers is which label carrier ids each carrier's labels are made
// with: DHL and UPS have several products.
var labelCarriers = map[CarrierKey][]Carrier{
	CarrierKeyPostNL: {CarrierPostNL},
	CarrierKeyDPD:    {CarrierDPD},
	CarrierKeyDHL:    {CarrierDHLForYou, CarrierDHLParcelConnect, CarrierDHLEuroplus},
	CarrierKeyUPS:    {CarrierUPSStandard, CarrierUPSExpressSaver},
	CarrierKeyBpost:  {CarrierBpost},
}

// CarrierKeyOf is the carrier a label carrier id belongs to.
func CarrierKeyOf(c Carrier) (CarrierKey, bool) {
	if c == CarrierOwnDelivery {
		return CarrierKeyOwn, true
	}
	for key, ids := range labelCarriers {
		for _, id := range ids {
			if id == c {
				return key, true
			}
		}
	}
	return "", false
}

// HandoverPackage is one packed order as the handover sees it: its active
// label (shipment) and who may take it.
type HandoverPackage struct {
	ShipmentID    string
	SalesOrderID  string
	OrderNumber   string
	Barcode       string
	Carrier       Carrier
	RecipientName string
	PostalCode    string
	City          string
	PackedAt      time.Time
	// Packed: the order's packing is finished.
	Packed bool
	// HandedOver: the package is already in a handover.
	HandedOver bool
	// OrderCancelled: the order was cancelled, refunded or failed.
	OrderCancelled bool
	// CourierID is the courier an own-delivery order is assigned to; empty
	// for none.
	CourierID string
}

// CheckFor tells whether the package may go to h: packed, not handed over
// yet, a label of h's carrier, and for a courier not another courier's.
func (p HandoverPackage) CheckFor(h HandoverHandler) error {
	switch {
	case p.HandedOver:
		return ErrHandoverAlreadyHandedOver
	case p.OrderCancelled:
		return ErrHandoverOrderCancelled
	case !p.Packed:
		return ErrHandoverNotPacked
	case !h.Takes(p.Carrier):
		return ErrHandoverWrongCarrier
	case h.IsCourier() && p.CourierID != "" && p.CourierID != h.CourierID:
		return ErrHandoverOtherCourier
	}
	return nil
}

// HandoverItem is a package in a handover, with what the list prints.
type HandoverItem struct {
	ShipmentID    string
	SalesOrderID  string
	OrderNumber   string
	Barcode       string
	RecipientName string
	PostalCode    string
	City          string
}

// Handover is packages given to one handler at one moment.
type Handover struct {
	ID        string
	TenantID  string
	Handler   HandoverHandler
	CreatedBy string
	CreatedAt time.Time
	Items     []HandoverItem
}

// NewHandover hands packages to h. Each package must pass CheckFor; one
// scanned twice goes in once.
func NewHandover(h HandoverHandler, packages []HandoverPackage, createdBy string) (*Handover, error) {
	out := &Handover{Handler: h, CreatedBy: createdBy}
	seen := map[string]bool{}
	for _, p := range packages {
		if seen[p.ShipmentID] {
			continue
		}
		if err := p.CheckFor(h); err != nil {
			return nil, err
		}
		seen[p.ShipmentID] = true
		out.Items = append(out.Items, HandoverItem{
			ShipmentID: p.ShipmentID, SalesOrderID: p.SalesOrderID, OrderNumber: p.OrderNumber, Barcode: p.Barcode,
			RecipientName: p.RecipientName, PostalCode: p.PostalCode, City: p.City,
		})
	}
	if len(out.Items) == 0 {
		return nil, ErrHandoverEmpty
	}
	return out, nil
}

// SalesOrderIDs are the orders handed over, in order.
func (h Handover) SalesOrderIDs() []string {
	out := make([]string, len(h.Items))
	for i, it := range h.Items {
		out[i] = it.SalesOrderID
	}
	return out
}

// HandoverReadyFilter picks the packages ready for a handler: packed, not
// handed over, the order still open (not shipped, completed, cancelled …),
// with an active label of the handler's carrier, and for a courier not
// assigned to another courier. Search matches the order
// number, recipient name or postcode.
type HandoverReadyFilter struct {
	Handler HandoverHandler
	Search  string
}

// HandoverPackageReader reads packages for the handover (a read model over
// shipments, packing and courier assignments).
type HandoverPackageReader interface {
	// ListReady lists the packages ready for f.Handler, most recently
	// packed first.
	ListReady(ctx context.Context, f HandoverReadyFilter, limit, offset int) ([]HandoverPackage, int64, error)
	// FindByCode finds the packages a scanned or typed code names: an
	// active label's barcode, or an order number. Any carrier, packed or
	// not, handed over or not.
	FindByCode(ctx context.Context, code string) ([]HandoverPackage, error)
	// FindByShipmentIDs reads the packages of these active labels.
	FindByShipmentIDs(ctx context.Context, shipmentIDs []string) ([]HandoverPackage, error)
}

// HandoverRepository stores handovers.
type HandoverRepository interface {
	// Create stores h with its items and sets its ID and CreatedAt. A
	// package already handed over is ErrHandoverAlreadyHandedOver.
	Create(ctx context.Context, h *Handover) error
	Get(ctx context.Context, id string) (*Handover, error)
	// ListSince lists the handovers made since since, newest first; a
	// zero handler lists every handler's.
	ListSince(ctx context.Context, since time.Time, handler *HandoverHandler) ([]Handover, error)
}

var (
	ErrHandoverHandlerInvalid    = errs.New("HANDOVER_HANDLER_INVALID", "a handover goes to a courier or a carrier labels are made for")
	ErrHandoverEmpty             = errs.New("HANDOVER_EMPTY", "a handover needs at least one package")
	ErrHandoverPackageNotFound   = errs.New("HANDOVER_PACKAGE_NOT_FOUND", "no package with an active label matches this code")
	ErrHandoverWrongCarrier      = errs.New("HANDOVER_WRONG_CARRIER", "this package's label is for another carrier")
	ErrHandoverOtherCourier      = errs.New("HANDOVER_OTHER_COURIER", "this package is assigned to another courier")
	ErrHandoverNotPacked         = errs.New("HANDOVER_NOT_PACKED", "this order's packing is not finished")
	ErrHandoverAlreadyHandedOver = errs.New("HANDOVER_ALREADY_HANDED_OVER", "this package was already handed over")
	ErrHandoverOrderCancelled    = errs.New("HANDOVER_ORDER_CANCELLED", "this order was cancelled or refunded")
	ErrHandoverNotFound          = errs.New("HANDOVER_NOT_FOUND", "handover not found")
	ErrHandoverAmbiguousCode     = errs.New("HANDOVER_AMBIGUOUS_CODE", "more than one package matches this code; scan the label")
)
