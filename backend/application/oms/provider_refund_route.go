package oms

import (
	"context"
	"errors"

	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

// paymentRefunderResolver is *PaymentRefundClientResolver (ISP).
type paymentRefunderResolver interface {
	ResolveRefunder(ctx context.Context, provider string) (integrationsDomain.PaymentRefunder, bool, error)
}

// ProviderRefundRoute pays refunds back through the payment provider
// CommerceOS itself took the order's payment with (its own Stripe or
// Revolut connection): it refunds orders whose PaymentProvider is its
// provider and that carry the provider's payment id. "Read before send"
// is the provider's list of the payment's refunds (Stripe: GET
// /v1/refunds?payment_intent=; Revolut: the order's refunds), each with
// the CommerceOS refund id we sent in its metadata.
type ProviderRefundRoute struct {
	provider  integrationsDomain.Provider
	refunders paymentRefunderResolver
}

var _ omsDomain.RefundRoute = ProviderRefundRoute{}

func NewProviderRefundRoute(provider integrationsDomain.Provider, refunders paymentRefunderResolver) ProviderRefundRoute {
	return ProviderRefundRoute{provider: provider, refunders: refunders}
}

// PaymentProviderRefundRoutes are the provider routes: Stripe, Revolut.
func PaymentProviderRefundRoutes(refunders paymentRefunderResolver) omsDomain.RefundRoutes {
	return omsDomain.RefundRoutes{
		NewProviderRefundRoute(integrationsDomain.ProviderStripe, refunders),
		NewProviderRefundRoute(integrationsDomain.ProviderRevolut, refunders),
	}
}

func (r ProviderRefundRoute) Key() string { return string(r.provider) }

func (r ProviderRefundRoute) CanRefund(_ context.Context, order omsDomain.SalesOrder) (bool, error) {
	return order.PaymentProvider == string(r.provider) && order.PaymentExternalID != "", nil
}

func (r ProviderRefundRoute) refunder(ctx context.Context) (integrationsDomain.PaymentRefunder, error) {
	refunder, ok, err := r.refunders.ResolveRefunder(ctx, string(r.provider))
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, &omsDomain.RefundRefusedError{Reason: "the shop has no " + string(r.provider) + " connection any more"}
	}
	return refunder, nil
}

func (r ProviderRefundRoute) ReadRefunds(ctx context.Context, order omsDomain.SalesOrder) (omsDomain.ChannelRefunds, error) {
	refunder, err := r.refunder(ctx)
	if err != nil {
		return omsDomain.ChannelRefunds{}, err
	}
	list, err := refunder.ListRefunds(ctx, order.PaymentExternalID)
	if err != nil {
		return omsDomain.ChannelRefunds{}, refusedOrNot(err)
	}
	out := omsDomain.ChannelRefunds{PaidMinorUnits: list.PaidMinorUnits, CurrencyCode: list.CurrencyCode}
	for _, p := range list.Refunds {
		out.Refunds = append(out.Refunds, toChannelRefund(p))
	}
	return out, nil
}

func (r ProviderRefundRoute) Refund(ctx context.Context, order omsDomain.SalesOrder, refund omsDomain.SalesOrderRefund) (omsDomain.ChannelRefund, error) {
	refunder, err := r.refunder(ctx)
	if err != nil {
		return omsDomain.ChannelRefund{}, err
	}
	got, err := refunder.CreateRefund(ctx, integrationsDomain.PaymentRefundRequest{
		ExternalPaymentID: order.PaymentExternalID, AmountMinorUnits: refund.AmountMinorUnits, CurrencyCode: refund.CurrencyCode,
		Reason: refund.Reason, OurReference: refund.ID, IdempotencyKey: refund.IdempotencyKey(),
	})
	if err != nil {
		return omsDomain.ChannelRefund{}, refusedOrNot(err)
	}
	return toChannelRefund(got), nil
}

func toChannelRefund(p integrationsDomain.PaymentRefund) omsDomain.ChannelRefund {
	status := omsDomain.ChannelRefundPending
	switch p.Status {
	case integrationsDomain.PaymentRefundSucceeded:
		status = omsDomain.ChannelRefundPaid
	case integrationsDomain.PaymentRefundFailed:
		status = omsDomain.ChannelRefundFailed
	}
	return omsDomain.ChannelRefund{Reference: p.ID, OurRefundID: p.OurReference, AmountMinorUnits: p.AmountMinorUnits, CurrencyCode: p.CurrencyCode, Status: status}
}

// refusedOrNot keeps a provider's clear refusal a clear refusal.
func refusedOrNot(err error) error {
	var refused *integrationsDomain.PaymentRefundRefusedError
	if errors.As(err, &refused) {
		return &omsDomain.RefundRefusedError{Reason: refused.Reason}
	}
	return err
}
