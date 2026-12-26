package revolut

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/adirkuhn/commerceos/domain/integrations"
)

// Refund reads and creates for refund routes (#295). Same caveat as the
// rest of this package: built from Revolut's published Merchant API docs,
// not confirmed against a real account. Specifically unverified:
//   - GET /orders/{id} listing the order's refunds under "related" (each
//     with id, type "refund", state, amount and merchant_order_ext_ref).
//     Whatever "refunded_amount" says beyond the refunds listed is added
//     as one refund without our reference, so it still counts against
//     what is left and makes a refund of that amount checked by hand.
//   - Amounts given either as a number of minor units or as
//     {"value": minor units, "currency": "EUR"}; both are read.
//   - The Idempotency-Key header on POST /orders/{id}/refund.

var _ integrations.PaymentRefunder = (*Client)(nil)

// amount reads an amount written as minor units or as {value, currency}.
type amount struct {
	Value    int64
	Currency string
}

func (a *amount) UnmarshalJSON(b []byte) error {
	if n, err := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64); err == nil {
		a.Value = n
		return nil
	}
	var obj struct {
		Value    int64  `json:"value"`
		Currency string `json:"currency"`
	}
	if err := json.Unmarshal(b, &obj); err != nil {
		return fmt.Errorf("revolut: amount %s: %w", string(b), err)
	}
	a.Value, a.Currency = obj.Value, obj.Currency
	return nil
}

type revolutRefund struct {
	ID                  string  `json:"id"`
	Type                string  `json:"type"`
	State               string  `json:"state"`
	Amount              *amount `json:"amount"`
	OrderAmount         *amount `json:"order_amount"`
	Currency            string  `json:"currency"`
	MerchantOrderExtRef string  `json:"merchant_order_ext_ref"`
}

func (r revolutRefund) value() amount {
	switch {
	case r.Amount != nil:
		return *r.Amount
	case r.OrderAmount != nil:
		return *r.OrderAmount
	}
	return amount{}
}

type revolutOrder struct {
	ID             string          `json:"id"`
	Amount         *amount         `json:"amount"`
	OrderAmount    *amount         `json:"order_amount"`
	Currency       string          `json:"currency"`
	RefundedAmount *amount         `json:"refunded_amount"`
	Related        []revolutRefund `json:"related"`
}

func (c *Client) do(ctx context.Context, method, path string, body any, idempotencyKey string) ([]byte, error) {
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("revolut: encode request: %w", err)
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.cfg.BaseURL+path, reader)
	if err != nil {
		return nil, fmt.Errorf("revolut: build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.cfg.APIKey)
	if idempotencyKey != "" {
		req.Header.Set("Idempotency-Key", idempotencyKey)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("revolut: %s %s: %w", method, path, err)
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("revolut: read response: %w", err)
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return respBody, nil
	}
	msg := fmt.Sprintf("revolut: %s %s: status %d: %s", method, path, resp.StatusCode, strings.TrimSpace(string(respBody)))
	switch resp.StatusCode {
	case http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusUnprocessableEntity:
		return nil, &integrations.PaymentRefundRefusedError{Reason: msg}
	}
	return nil, fmt.Errorf("%s", msg)
}

// ListRefunds is the order's refunds and what was paid for it.
func (c *Client) ListRefunds(ctx context.Context, externalPaymentID string) (integrations.PaymentRefunds, error) {
	body, err := c.do(ctx, http.MethodGet, "/orders/"+externalPaymentID, nil, "")
	if err != nil {
		return integrations.PaymentRefunds{}, err
	}
	var order revolutOrder
	if err := json.Unmarshal(body, &order); err != nil {
		return integrations.PaymentRefunds{}, fmt.Errorf("revolut: decode order: %w", err)
	}
	out := integrations.PaymentRefunds{CurrencyCode: strings.ToUpper(order.Currency)}
	if paid := firstAmount(order.OrderAmount, order.Amount); paid != nil {
		v := paid.Value
		out.PaidMinorUnits = &v
		if out.CurrencyCode == "" {
			out.CurrencyCode = strings.ToUpper(paid.Currency)
		}
	}
	var listed int64
	for _, rel := range order.Related {
		if !strings.EqualFold(rel.Type, "refund") {
			continue
		}
		r := toPaymentRefund(rel, out.CurrencyCode)
		if r.Status != integrations.PaymentRefundFailed {
			listed += r.AmountMinorUnits
		}
		out.Refunds = append(out.Refunds, r)
	}
	if order.RefundedAmount != nil && order.RefundedAmount.Value > listed {
		out.Refunds = append(out.Refunds, integrations.PaymentRefund{
			ID:               "unlisted:" + order.ID + ":" + strconv.FormatInt(order.RefundedAmount.Value-listed, 10),
			AmountMinorUnits: order.RefundedAmount.Value - listed, CurrencyCode: out.CurrencyCode, Status: integrations.PaymentRefundSucceeded,
		})
	}
	return out, nil
}

func firstAmount(as ...*amount) *amount {
	for _, a := range as {
		if a != nil {
			return a
		}
	}
	return nil
}

// CreateRefund refunds part of the order, carrying our refund id as
// merchant_order_ext_ref.
func (c *Client) CreateRefund(ctx context.Context, req integrations.PaymentRefundRequest) (integrations.PaymentRefund, error) {
	body, err := c.do(ctx, http.MethodPost, "/orders/"+req.ExternalPaymentID+"/refund", map[string]any{
		"amount": req.AmountMinorUnits, "currency": req.CurrencyCode, "description": req.Reason, "merchant_order_ext_ref": req.OurReference,
	}, req.IdempotencyKey)
	if err != nil {
		return integrations.PaymentRefund{}, err
	}
	var refund revolutRefund
	if err := json.Unmarshal(body, &refund); err != nil {
		return integrations.PaymentRefund{}, fmt.Errorf("revolut: decode refund: %w", err)
	}
	out := toPaymentRefund(refund, strings.ToUpper(req.CurrencyCode))
	if out.AmountMinorUnits == 0 {
		out.AmountMinorUnits = req.AmountMinorUnits
	}
	if out.OurReference == "" {
		out.OurReference = req.OurReference
	}
	return out, nil
}

func toPaymentRefund(r revolutRefund, currency string) integrations.PaymentRefund {
	v := r.value()
	status := integrations.PaymentRefundPending
	switch strings.ToUpper(r.State) {
	case "COMPLETED":
		status = integrations.PaymentRefundSucceeded
	case "FAILED", "CANCELLED":
		status = integrations.PaymentRefundFailed
	}
	cur := strings.ToUpper(firstNonEmpty(v.Currency, r.Currency, currency))
	return integrations.PaymentRefund{ID: r.ID, OurReference: r.MerchantOrderExtRef, AmountMinorUnits: v.Value, CurrencyCode: cur, Status: status}
}

func firstNonEmpty(vs ...string) string {
	for _, v := range vs {
		if v != "" {
			return v
		}
	}
	return ""
}

// NewRefunder implements integrations.PaymentRefunderFactory.
func (ClientFactory) NewRefunder(apiKey string) (integrations.PaymentRefunder, error) {
	return NewClient(Config{APIKey: apiKey}), nil
}
