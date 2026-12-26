package integrations

import "context"

// Refunds through a payment provider CommerceOS itself took the payment
// with (Stripe, Revolut): the provider side of a refund route (#295, see
// application/oms.ProviderRefundRoute). Read the payment's refunds before
// every refund is created, so money never leaves twice.

// PaymentRefundStatus is how far the provider got with a refund.
type PaymentRefundStatus string

const (
	PaymentRefundSucceeded PaymentRefundStatus = "succeeded"
	// PaymentRefundPending: accepted, not paid out yet.
	PaymentRefundPending PaymentRefundStatus = "pending"
	// PaymentRefundFailed: failed or cancelled; no money moved.
	PaymentRefundFailed PaymentRefundStatus = "failed"
)

// PaymentRefund is one refund of a payment at the provider. OurReference
// is the CommerceOS refund id sent along with it ("" for one made in the
// provider's dashboard).
type PaymentRefund struct {
	ID               string
	OurReference     string
	AmountMinorUnits int64
	CurrencyCode     string
	Status           PaymentRefundStatus
}

// PaymentRefunds is a payment's refunds, and what the provider says was
// paid (nil when it does not say).
type PaymentRefunds struct {
	PaidMinorUnits *int64
	CurrencyCode   string
	Refunds        []PaymentRefund
}

// PaymentRefundRequest asks the provider to refund part of a payment.
// ExternalPaymentID is SalesOrder.PaymentExternalID; OurReference is
// stored with the refund at the provider so a later read finds it;
// IdempotencyKey is sent where the provider takes one.
type PaymentRefundRequest struct {
	ExternalPaymentID string
	AmountMinorUnits  int64
	CurrencyCode      string
	Reason            string
	OurReference      string
	IdempotencyKey    string
}

// PaymentRefundRefusedError is the provider's clear "no" (the amount is
// too high, the payment can't be refunded, the key has no access): never
// retried by itself. Any other error is unclear: the refund may exist.
type PaymentRefundRefusedError struct{ Reason string }

func (e *PaymentRefundRefusedError) Error() string { return "refund refused: " + e.Reason }

// PaymentRefunder reads and creates refunds of a provider's payments.
type PaymentRefunder interface {
	ListRefunds(ctx context.Context, externalPaymentID string) (PaymentRefunds, error)
	CreateRefund(ctx context.Context, req PaymentRefundRequest) (PaymentRefund, error)
}

// PaymentRefunderFactory builds a PaymentRefunder for one connection's key.
type PaymentRefunderFactory interface {
	NewRefunder(apiKey string) (PaymentRefunder, error)
}
