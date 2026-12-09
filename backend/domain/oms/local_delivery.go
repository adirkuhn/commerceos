package oms

import (
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/adirkuhn/commerceos/domain/errs"
)

var (
	// ErrInvalidDeliveryDate: a booked delivery date is not Y-m-d.
	ErrInvalidDeliveryDate = errs.New("LOCAL_DELIVERY_INVALID_DATE", "the booked delivery date is not a valid date")
	// ErrInvalidDeliverySlot: a booked time range is not "HH:MM-HH:MM"
	// with the start before the end.
	ErrInvalidDeliverySlot = errs.New("LOCAL_DELIVERY_INVALID_SLOT", "the booked delivery time range is not valid")
	// ErrInvalidDeliveryPresence: the presence confirmation is not an
	// ISO 8601 time.
	ErrInvalidDeliveryPresence = errs.New("LOCAL_DELIVERY_INVALID_PRESENCE", "the presence confirmation is not a valid time")
)

const (
	deliveryDateLayout = "2006-01-02"
	clockLayout        = "15:04"
	slotSeparator      = "-"
)

// LocalDelivery is a delivery the shop makes itself, on a day and time
// range the customer booked (e.g. frozen products brought by the shop's
// own driver). An order without one ships by carrier as usual.
type LocalDelivery struct {
	// Date is the booked day: UTC midnight, only Y/M/D matter (the shop's
	// local calendar day).
	Date time.Time
	// Slot is the booked time range; zero when the source gave none.
	Slot DeliverySlot
	// PresenceConfirmedAt is when the customer confirmed someone will be
	// home; nil when not (yet) confirmed.
	PresenceConfirmedAt *time.Time
}

// DeliverySlot is a time range on the delivery day, "HH:MM" each end.
type DeliverySlot struct {
	Start string
	End   string
}

// IsZero reports whether no time range was booked.
func (s DeliverySlot) IsZero() bool { return s.Start == "" && s.End == "" }

// String is the range as "HH:MM-HH:MM", or "" when none.
func (s DeliverySlot) String() string {
	if s.IsZero() {
		return ""
	}
	return s.Start + slotSeparator + s.End
}

// ParseLocalDelivery builds a LocalDelivery from a source's raw values:
// date "Y-m-d", slot "HH:MM-HH:MM", presence ISO 8601. An empty date means
// no booked delivery (nil, nil). Each value is parsed on its own: an
// invalid date drops the whole delivery, an invalid slot or presence drops
// only that part. Every invalid part is reported in the returned error
// (errors.Join), so the caller can log it while still keeping the parts
// that were valid.
func ParseLocalDelivery(date, slot, presenceConfirmedAt string) (*LocalDelivery, error) {
	date = strings.TrimSpace(date)
	if date == "" {
		return nil, nil
	}
	day, err := time.Parse(deliveryDateLayout, date)
	if err != nil {
		return nil, ErrInvalidDeliveryDate
	}
	d := &LocalDelivery{Date: day}

	var problems []error
	if s, err := parseDeliverySlot(slot); err != nil {
		problems = append(problems, err)
	} else {
		d.Slot = s
	}
	if at, err := parsePresence(presenceConfirmedAt); err != nil {
		problems = append(problems, err)
	} else {
		d.PresenceConfirmedAt = at
	}
	return d, errors.Join(problems...)
}

func parseDeliverySlot(raw string) (DeliverySlot, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return DeliverySlot{}, nil
	}
	start, end, ok := strings.Cut(raw, slotSeparator)
	if !ok {
		return DeliverySlot{}, ErrInvalidDeliverySlot
	}
	from, errFrom := time.Parse(clockLayout, strings.TrimSpace(start))
	to, errTo := time.Parse(clockLayout, strings.TrimSpace(end))
	if errFrom != nil || errTo != nil || !from.Before(to) {
		return DeliverySlot{}, ErrInvalidDeliverySlot
	}
	return DeliverySlot{Start: from.Format(clockLayout), End: to.Format(clockLayout)}, nil
}

func parsePresence(raw string) (*time.Time, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	at, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return nil, ErrInvalidDeliveryPresence
	}
	at = at.UTC()
	return &at, nil
}

// ErrOwnDeliveryNoCarrierLabel: the shop delivers this order itself, so a
// carrier label must not be bought for it.
var ErrOwnDeliveryNoCarrierLabel = errs.New("OWN_DELIVERY_NO_CARRIER_LABEL", "this order is delivered by the shop itself; it cannot get a carrier label")

// OwnDeliveryMethods is the shop's list of shipping method ids (e.g. a
// Woo shipping_lines method_id) it delivers itself. Configured per tenant;
// nothing is assumed by default.
type OwnDeliveryMethods []string

// NewOwnDeliveryMethods trims, drops blanks and duplicates, and sorts.
func NewOwnDeliveryMethods(raw []string) OwnDeliveryMethods {
	out := make(OwnDeliveryMethods, 0, len(raw))
	for _, m := range raw {
		m = strings.TrimSpace(m)
		if m != "" && !slices.Contains(out, m) {
			out = append(out, m)
		}
	}
	slices.Sort(out)
	return out
}

// Includes reports whether method is one the shop delivers itself.
func (m OwnDeliveryMethods) Includes(method string) bool {
	return method != "" && slices.Contains(m, method)
}

// BookLocalDelivery sets (or, with nil, clears) the booked delivery and
// keeps ShipByDate on its day, so every "due today" view lists it. Clearing
// only resets a ShipByDate the delivery itself set.
func (o *SalesOrder) BookLocalDelivery(d *LocalDelivery) {
	if d == nil {
		if o.LocalDelivery != nil {
			o.ShipByDate = nil
		}
		o.LocalDelivery = nil
		return
	}
	day := d.Date
	o.LocalDelivery = d
	o.ShipByDate = &day
}

// IsOwnDelivery reports whether the shop delivers this order itself:
// it has a booked delivery, or its shipping method is one of the shop's
// own-delivery methods.
func (o SalesOrder) IsOwnDelivery(methods OwnDeliveryMethods) bool {
	return o.LocalDelivery != nil || methods.Includes(o.ShippingMethod)
}

// CanCreateCarrierLabel guards buying a carrier label: an own-delivery
// order never gets one.
func (o SalesOrder) CanCreateCarrierLabel(methods OwnDeliveryMethods) error {
	if o.IsOwnDelivery(methods) {
		return ErrOwnDeliveryNoCarrierLabel
	}
	return nil
}
