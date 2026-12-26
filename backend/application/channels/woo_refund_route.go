package channels

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strconv"
	"time"

	"gorm.io/gorm"

	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// WooRefundRouteKey names the WooCommerce refund route on a refund.
const WooRefundRouteKey = string(integrationsDomain.ProviderWooCommerce)

// wooRefundOrigins finds where an order came from (COM-15).
type wooRefundOrigins interface {
	Of(ctx context.Context, salesOrderID string) (*integrationsDomain.SalesOrderOrigin, error)
}

// wooRefundMethodSettings reads the shop's setting for a payment method
// (omsDomain.WooRefundMethodRepository's read, ISP); nil when not saved.
type wooRefundMethodSettings interface {
	Get(ctx context.Context, paymentMethod string) (*omsDomain.WooRefundMethod, error)
}

// wooRefundLines finds the refunded order line (for Woo's line id).
type wooRefundLines interface {
	FindByID(ctx context.Context, id string) (*omsDomain.SalesOrderLineItem, error)
}

// WooRefundRoute pays an order's refunds back through WooCommerce's own
// refund API (#295, part 2). It refunds every paid order imported from a
// WooCommerce shop; how is the shop's setting for the order's payment
// method (omsDomain.WooRefundMethod, a RefundSendPolicy): through the
// gateway (api_refund: WooCommerce asks the gateway the customer paid with
// to pay the money back), recorded in WooCommerce only (staff pay the
// customer), or by hand -- the default for every method. Staff may send
// one refund waiting by hand themselves, choosing gateway or record
// (SalesOrderRefund.SendMode, SendModes): that choice is used for it
// instead of the setting.
//
// "Read before send" is the order's refunds in WooCommerce, each carrying
// the CommerceOS refund id we sent in meta commerceos_refund_id; one
// without it was made in WooCommerce's admin and counts against what is
// left to refund. WooCommerce takes no idempotency key: reading first is
// the protection. A refund never puts stock back in WooCommerce.
//
// A refund reference is the shop's refund id qualified by its connection
// ("<connection id>:<refund id>"): references are unique within a route,
// and two shops number their refunds alike.
//
//events:delegated RefundDispatcher -- the route only asks the shop; the dispatcher records oms.sales_order_refund.sent before every send and the refund's outcome after
type WooRefundRoute struct {
	db      *gorm.DB
	origins wooRefundOrigins
	clients wooClientResolver
	lines   wooRefundLines
	methods wooRefundMethodSettings
}

var (
	_ omsDomain.RefundRoute         = (*WooRefundRoute)(nil)
	_ omsDomain.RefundSendPolicy    = (*WooRefundRoute)(nil)
	_ omsDomain.RefundModeRoute     = (*WooRefundRoute)(nil)
	_ omsDomain.RefundRecheckPolicy = (*WooRefundRoute)(nil)
)

func NewWooRefundRoute(db *gorm.DB, origins wooRefundOrigins, clients wooClientResolver, lines wooRefundLines, methods wooRefundMethodSettings) *WooRefundRoute {
	return &WooRefundRoute{db: db, origins: origins, clients: clients, lines: lines, methods: methods}
}

func (r *WooRefundRoute) Key() string { return WooRefundRouteKey }

// SendModes: staff may send a refund waiting by hand to WooCommerce
// through the gateway, or to be recorded there only (over the payment
// method's setting, for that refund).
func (r *WooRefundRoute) SendModes() []omsDomain.RefundSendMode {
	return []omsDomain.RefundSendMode{omsDomain.RefundSendThroughGateway, omsDomain.RefundSendRecordOnly}
}

// wooOrderRef is a WooCommerce order: its shop connection and Woo's id.
type wooOrderRef struct{ connectionID, externalOrderID string }

// refOf is the order's WooCommerce reference; false for an order that
// did not come from a WooCommerce shop (or whose shop is not known).
func refOf(o *integrationsDomain.SalesOrderOrigin) (wooOrderRef, bool) {
	if o == nil || o.Origin != integrationsDomain.OriginWooCommerce || o.ConnectionID == nil || *o.ConnectionID == "" || o.ExternalOrderID == "" {
		return wooOrderRef{}, false
	}
	return wooOrderRef{connectionID: *o.ConnectionID, externalOrderID: o.ExternalOrderID}, true
}

func (r *WooRefundRoute) origin(ctx context.Context, salesOrderID string) (*integrationsDomain.SalesOrderOrigin, error) {
	o, err := r.origins.Of(ctx, salesOrderID)
	if errors.Is(err, integrationsDomain.ErrSalesOrderOriginNotFound) {
		return nil, nil
	}
	return o, err
}

// CanRefund: the order was paid and is linked to its WooCommerce shop.
// Whether a refund is sent is the payment method's setting (SendDecision).
func (r *WooRefundRoute) CanRefund(ctx context.Context, order omsDomain.SalesOrder) (bool, error) {
	if order.DatePaid == nil {
		return false, nil
	}
	var o *integrationsDomain.SalesOrderOrigin
	err := tenant.WithTenant(ctx, r.db, func(ctx context.Context) error {
		var err error
		o, err = r.origin(ctx, order.ID)
		return err
	})
	if err != nil {
		return false, fmt.Errorf("wooRefundRoute.CanRefund: %w", err)
	}
	_, ok := refOf(o)
	return ok, nil
}

// SendDecision is the setting of the order's payment method (by hand when
// the shop never set it) for this order: sent through the gateway,
// recorded only, or by hand -- also when the order was paid longer ago
// than the method's age limit. Runs in the caller's transaction.
func (r *WooRefundRoute) SendDecision(ctx context.Context, order omsDomain.SalesOrder, now time.Time) (omsDomain.RefundSendDecision, error) {
	m, err := r.method(ctx, order.PaymentMethod)
	if err != nil {
		return omsDomain.RefundSendDecision{}, err
	}
	return m.Decide(order.DatePaid, now), nil
}

// RecheckAfter is the order's payment method's "check again after": a
// refund paid through the gateway is read again that long after, since
// a gateway may refuse it later and its plugin then deletes the
// WooCommerce refund (Revolut). Whatever the method's mode: staff may
// send one by hand through the gateway. Runs in the caller's transaction.
func (r *WooRefundRoute) RecheckAfter(ctx context.Context, order omsDomain.SalesOrder) (time.Duration, error) {
	m, err := r.method(ctx, order.PaymentMethod)
	if err != nil {
		return 0, err
	}
	return m.RecheckAfter(), nil
}

// method is the shop's setting for paymentMethod, the default when unset.
func (r *WooRefundRoute) method(ctx context.Context, paymentMethod string) (omsDomain.WooRefundMethod, error) {
	saved, err := r.methods.Get(ctx, paymentMethod)
	if err != nil {
		return omsDomain.WooRefundMethod{}, fmt.Errorf("wooRefundRoute: payment method setting: %w", err)
	}
	if saved == nil {
		return omsDomain.DefaultWooRefundMethod(paymentMethod), nil
	}
	return *saved, nil
}

// connect is the order's shop and a client for it. An order that is no
// WooCommerce order any more, or whose connection is gone, is a clear
// refusal: nothing can be sent.
func (r *WooRefundRoute) connect(ctx context.Context, order omsDomain.SalesOrder, lineItemID *string) (integrationsDomain.WooClient, wooOrderRef, *omsDomain.SalesOrderLineItem, error) {
	client, ref, line, _, err := r.connectFor(ctx, order, lineItemID, false)
	return client, ref, line, err
}

// connectFor is connect, with the payment method's setting when withMethod.
func (r *WooRefundRoute) connectFor(ctx context.Context, order omsDomain.SalesOrder, lineItemID *string, withMethod bool) (integrationsDomain.WooClient, wooOrderRef, *omsDomain.SalesOrderLineItem, omsDomain.WooRefundMethod, error) {
	var o *integrationsDomain.SalesOrderOrigin
	var line *omsDomain.SalesOrderLineItem
	var method omsDomain.WooRefundMethod
	err := tenant.WithTenant(ctx, r.db, func(ctx context.Context) error {
		var err error
		if withMethod {
			if method, err = r.method(ctx, order.PaymentMethod); err != nil {
				return err
			}
		}
		if o, err = r.origin(ctx, order.ID); err != nil || lineItemID == nil {
			return err
		}
		if line, err = r.lines.FindByID(ctx, *lineItemID); err != nil {
			// Only for naming the line: without it the refund is by amount.
			log.Printf("wooRefundRoute: order %s line %s not read, refund by amount only: %v", order.ID, *lineItemID, err)
			line = nil
		}
		return nil
	})
	if err != nil {
		return nil, wooOrderRef{}, nil, omsDomain.WooRefundMethod{}, fmt.Errorf("wooRefundRoute: %w", err)
	}
	ref, ok := refOf(o)
	if !ok {
		return nil, wooOrderRef{}, nil, omsDomain.WooRefundMethod{}, &omsDomain.RefundRefusedError{Reason: "the order is not linked to a WooCommerce shop any more"}
	}
	client, err := r.clients.ClientFor(ctx, ref.connectionID)
	if errors.Is(err, integrationsDomain.ErrConnectionNotFound) || errors.Is(err, integrationsDomain.ErrProviderNotSupported) {
		return nil, wooOrderRef{}, nil, omsDomain.WooRefundMethod{}, &omsDomain.RefundRefusedError{Reason: "the shop has no WooCommerce connection any more"}
	}
	if err != nil {
		return nil, wooOrderRef{}, nil, omsDomain.WooRefundMethod{}, wooRefundErr(err)
	}
	return client, ref, line, method, nil
}

func (r *WooRefundRoute) ReadRefunds(ctx context.Context, order omsDomain.SalesOrder) (omsDomain.ChannelRefunds, error) {
	client, ref, _, err := r.connect(ctx, order, nil)
	if err != nil {
		return omsDomain.ChannelRefunds{}, err
	}
	wo, err := client.GetOrder(ctx, ref.externalOrderID)
	if err != nil {
		return omsDomain.ChannelRefunds{}, wooRefundErr(err)
	}
	out := omsDomain.ChannelRefunds{CurrencyCode: wo.Currency}
	if wo.DatePaid != "" {
		paid, err := ParseWooPriceToMinorUnits(wo.Total)
		if err != nil {
			return omsDomain.ChannelRefunds{}, fmt.Errorf("wooRefundRoute: order %s total: %w", ref.externalOrderID, err)
		}
		out.PaidMinorUnits = &paid
	}
	refunds, err := client.ListOrderRefunds(ctx, ref.externalOrderID)
	if err != nil {
		return omsDomain.ChannelRefunds{}, wooRefundErr(err)
	}
	for _, wr := range refunds {
		c, err := toWooChannelRefund(ref, wr, wo.Currency)
		if err != nil {
			return omsDomain.ChannelRefunds{}, err
		}
		out.Refunds = append(out.Refunds, c)
	}
	return out, nil
}

func (r *WooRefundRoute) Refund(ctx context.Context, order omsDomain.SalesOrder, refund omsDomain.SalesOrderRefund) (omsDomain.ChannelRefund, error) {
	staffChose := refund.SendMode.Valid()
	client, ref, line, method, err := r.connectFor(ctx, order, refund.LineItemID, !staffChose)
	if err != nil {
		return omsDomain.ChannelRefund{}, err
	}
	gateway := refund.SendMode == omsDomain.RefundSendThroughGateway
	if !staffChose {
		if !method.Mode.Sends() {
			// Set to by hand after the dispatcher read it: nothing is sent.
			return omsDomain.ChannelRefund{}, &omsDomain.RefundRefusedError{Reason: "WooCommerce refunds of this payment method were set to by hand meanwhile"}
		}
		gateway = method.Mode == omsDomain.WooRefundThroughGateway
	}
	in := integrationsDomain.WooRefundInput{
		Amount: FormatMinorUnitsAsWooPrice(refund.AmountMinorUnits), Reason: refund.Reason, OurRefundID: refund.ID,
		LineItems:         r.refundLines(ctx, client, ref, line, refund),
		PayThroughGateway: gateway,
	}
	got, err := client.CreateOrderRefund(ctx, ref.externalOrderID, in)
	if err != nil {
		return omsDomain.ChannelRefund{}, wooRefundErr(err)
	}
	c, err := toWooChannelRefund(ref, got, refund.CurrencyCode)
	if err != nil {
		// Created, but its amount can't be read: the reference is enough
		// to follow it, the amount is checked when it is read again.
		return omsDomain.ChannelRefund{}, fmt.Errorf("wooRefundRoute: refund created, answer not understood: %w", err)
	}
	return c, nil
}

// refundLines names the Woo order line the refund comes off, so the shop's
// own tax reports stay right -- only when the line is known for certain:
// the refund is of one line that kept Woo's line id, that line is still on
// the Woo order, taxed at one rate at most, and covers the amount. Else
// (or when the Woo order can't be read) the refund is by amount only,
// which pays the customer the same.
func (r *WooRefundRoute) refundLines(ctx context.Context, client integrationsDomain.WooClient, ref wooOrderRef, line *omsDomain.SalesOrderLineItem, refund omsDomain.SalesOrderRefund) []integrationsDomain.WooRefundLine {
	if line == nil || line.ChannelLineID == "" || refund.Quantity <= 0 {
		return nil
	}
	lineID, err := strconv.Atoi(line.ChannelLineID)
	if err != nil {
		return nil
	}
	wo, err := client.GetOrder(ctx, ref.externalOrderID)
	if err != nil {
		log.Printf("wooRefundRoute: refund %s by amount only: order %s not read: %v", refund.ID, ref.externalOrderID, err)
		return nil
	}
	for _, wl := range wo.LineItems {
		if wl.ID != lineID {
			continue
		}
		return wooRefundLine(wl, refund)
	}
	return nil
}

// wooRefundLine splits the refund into the line's amount without tax and
// its tax, in the line's own proportion, to the cent: the two always add
// up to the refund.
func wooRefundLine(wl integrationsDomain.WooOrderLineItem, refund omsDomain.SalesOrderRefund) []integrationsDomain.WooRefundLine {
	total, err1 := ParseWooPriceToMinorUnits(wl.Total)
	tax, err2 := ParseWooPriceToMinorUnits(wl.TotalTax)
	gross := total + tax
	if err1 != nil || err2 != nil || total < 0 || tax < 0 || gross <= 0 || refund.AmountMinorUnits > gross ||
		len(wl.TaxRateIDs) > 1 || (tax > 0 && len(wl.TaxRateIDs) != 1) {
		return nil
	}
	refundTax := (refund.AmountMinorUnits*tax*2 + gross) / (gross * 2) // rounded half up
	out := integrationsDomain.WooRefundLine{
		LineID: wl.ID, Quantity: refund.Quantity, RefundTotal: FormatMinorUnitsAsWooPrice(refund.AmountMinorUnits - refundTax),
	}
	if refundTax > 0 {
		out.RefundTax = []integrationsDomain.WooRefundTax{{TaxRateID: wl.TaxRateIDs[0], Amount: FormatMinorUnitsAsWooPrice(refundTax)}}
	}
	return []integrationsDomain.WooRefundLine{out}
}

func toWooChannelRefund(ref wooOrderRef, wr integrationsDomain.WooRefund, currency string) (omsDomain.ChannelRefund, error) {
	amount, err := ParseWooPriceToMinorUnits(wr.Amount)
	if err != nil {
		return omsDomain.ChannelRefund{}, fmt.Errorf("wooRefundRoute: refund %s amount: %w", wr.ID, err)
	}
	if amount < 0 {
		amount = -amount
	}
	status := omsDomain.ChannelRefundRecordedOnly
	if wr.RefundedPayment {
		status = omsDomain.ChannelRefundPaid
	}
	return omsDomain.ChannelRefund{
		Reference: ref.connectionID + ":" + wr.ID, OurRefundID: wr.OurRefundID, AmountMinorUnits: amount, CurrencyCode: currency, Status: status,
	}, nil
}

// wooRefundErr keeps a clear "no" clear: WooCommerce or the gateway
// refused, or the shop refused the API key. Anything else is unclear.
func wooRefundErr(err error) error {
	var refused *integrationsDomain.PaymentRefundRefusedError
	if errors.As(err, &refused) {
		return &omsDomain.RefundRefusedError{Reason: refused.Reason}
	}
	if errors.Is(err, integrationsDomain.ErrWooAuthRejected) || errors.Is(err, integrationsDomain.ErrWooPermissionDenied) {
		return &omsDomain.RefundRefusedError{Reason: err.Error()}
	}
	return err
}
