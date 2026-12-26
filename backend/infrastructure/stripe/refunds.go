package stripe

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/stripe/stripe-go/v82"

	"github.com/adirkuhn/commerceos/domain/integrations"
)

// ourRefundMetadataKey is the refund metadata that carries the
// CommerceOS refund id, so a later read finds the refund it made.
const ourRefundMetadataKey = "commerceos_refund_id"

var _ integrations.PaymentRefunder = (*Client)(nil)

// paymentIntentOf is the PaymentIntent of a payment: externalPaymentID is
// a PaymentIntent id (a storefront card payment) or a Checkout Session id
// (a payment link), whose PaymentIntent is read.
func (c *Client) paymentIntentOf(ctx context.Context, externalPaymentID string) (string, error) {
	if strings.HasPrefix(externalPaymentID, "pi_") {
		return externalPaymentID, nil
	}
	session, err := c.sc.V1CheckoutSessions.Retrieve(ctx, externalPaymentID, nil)
	if err != nil {
		return "", classify("retrieve checkout session", err)
	}
	if session.PaymentIntent == nil || session.PaymentIntent.ID == "" {
		return "", &integrations.PaymentRefundRefusedError{Reason: "stripe: checkout session " + externalPaymentID + " has no payment to refund"}
	}
	return session.PaymentIntent.ID, nil
}

// ListRefunds is the payment's refunds (GET /v1/refunds?payment_intent=),
// also those made in Stripe's dashboard, and what was received for it.
func (c *Client) ListRefunds(ctx context.Context, externalPaymentID string) (integrations.PaymentRefunds, error) {
	intentID, err := c.paymentIntentOf(ctx, externalPaymentID)
	if err != nil {
		return integrations.PaymentRefunds{}, err
	}
	intent, err := c.sc.V1PaymentIntents.Retrieve(ctx, intentID, nil)
	if err != nil {
		return integrations.PaymentRefunds{}, classify("retrieve payment intent", err)
	}
	received := intent.AmountReceived
	out := integrations.PaymentRefunds{PaidMinorUnits: &received, CurrencyCode: strings.ToUpper(string(intent.Currency))}
	params := &stripe.RefundListParams{PaymentIntent: stripe.String(intentID)}
	params.Limit = stripe.Int64(100)
	for refund, err := range c.sc.V1Refunds.List(ctx, params) {
		if err != nil {
			return integrations.PaymentRefunds{}, classify("list refunds", err)
		}
		out.Refunds = append(out.Refunds, toPaymentRefund(refund))
	}
	return out, nil
}

// CreateRefund refunds part of the payment, with our refund id in its
// metadata and req.IdempotencyKey as Stripe's idempotency key.
func (c *Client) CreateRefund(ctx context.Context, req integrations.PaymentRefundRequest) (integrations.PaymentRefund, error) {
	intentID, err := c.paymentIntentOf(ctx, req.ExternalPaymentID)
	if err != nil {
		return integrations.PaymentRefund{}, err
	}
	params := &stripe.RefundCreateParams{
		PaymentIntent: stripe.String(intentID),
		Amount:        stripe.Int64(req.AmountMinorUnits),
		Metadata:      map[string]string{ourRefundMetadataKey: req.OurReference},
	}
	if req.Reason != "" {
		params.Metadata["reason"] = req.Reason
	}
	if req.IdempotencyKey != "" {
		params.SetIdempotencyKey(req.IdempotencyKey)
	}
	refund, err := c.sc.V1Refunds.Create(ctx, params)
	if err != nil {
		return integrations.PaymentRefund{}, classify("create refund", err)
	}
	return toPaymentRefund(refund), nil
}

func toPaymentRefund(r *stripe.Refund) integrations.PaymentRefund {
	status := integrations.PaymentRefundPending
	switch r.Status {
	case stripe.RefundStatusSucceeded:
		status = integrations.PaymentRefundSucceeded
	case stripe.RefundStatusFailed, stripe.RefundStatusCanceled:
		status = integrations.PaymentRefundFailed
	}
	return integrations.PaymentRefund{
		ID: r.ID, OurReference: r.Metadata[ourRefundMetadataKey], AmountMinorUnits: r.Amount,
		CurrencyCode: strings.ToUpper(string(r.Currency)), Status: status,
	}
}

// classify makes Stripe's clear refusals (a 4xx request or card error:
// the amount is too high, the charge is refunded already, the key has no
// access) a PaymentRefundRefusedError. Rate limits (429), idempotency
// conflicts, 5xx and network errors stay unclear: the refund may exist.
func classify(step string, err error) error {
	var se *stripe.Error
	if errors.As(err, &se) && se.HTTPStatusCode >= 400 && se.HTTPStatusCode < 500 &&
		se.HTTPStatusCode != http.StatusTooManyRequests && se.HTTPStatusCode != http.StatusConflict && se.Type != stripe.ErrorTypeIdempotency {
		reason := se.Msg
		if se.Code != "" {
			reason = string(se.Code) + ": " + reason
		}
		return fmt.Errorf("stripe: %s: %w", step, &integrations.PaymentRefundRefusedError{Reason: "stripe: " + reason})
	}
	return fmt.Errorf("stripe: %s: %w", step, err)
}

// NewRefunder implements integrations.PaymentRefunderFactory.
func (ClientFactory) NewRefunder(apiKey string) (integrations.PaymentRefunder, error) {
	return NewClient(Config{APIKey: apiKey}), nil
}
