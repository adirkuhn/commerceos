package woocommerce

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"

	wc "github.com/adirkuhn/go-woocommerce-api"

	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
)

// Order refunds (#295, part 2). Creating one moves real money, so it is
// sent by hand here and not through the SDK: the SDK sends a request again
// after a 5xx or a broken connection, and WooCommerce may have paid the
// first one already. Reading is safe to retry and goes through the SDK.

// refundRequestTimeout is how long a refund request may take: WooCommerce
// calls the payment gateway before it answers, which can take longer than
// an ordinary store request.
const refundRequestTimeout = 60 * time.Second

// refundsPerPage is Woo's per_page ceiling; maxRefundPages caps a runaway
// pagination loop (no order has 2,000 refunds).
const (
	refundsPerPage = 100
	maxRefundPages = 20
)

// wooRefundRequest is the body of POST orders/{id}/refunds. api_refund
// and api_restock are always sent: WooCommerce defaults both to true.
// api_refund false is WooCommerce's manual refund: recorded, no money moved.
type wooRefundRequest struct {
	Amount     string              `json:"amount"`
	Reason     string              `json:"reason,omitempty"`
	APIRefund  bool                `json:"api_refund"`
	APIRestock bool                `json:"api_restock"`
	MetaData   []wooRefundMeta     `json:"meta_data"`
	LineItems  []wc.RefundLineItem `json:"line_items,omitempty"`
}

type wooRefundMeta struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// wooRefundCannotCreate is WooCommerce's answer when creating the refund
// failed and it removed the refund again (wc_create_refund: the amount is
// not valid, or the gateway refused): nothing was paid.
const wooRefundCannotCreate = "woocommerce_rest_cannot_create_order_refund"

func (c *wooClient) CreateOrderRefund(ctx context.Context, externalOrderID string, in integrationsDomain.WooRefundInput) (integrationsDomain.WooRefund, error) {
	body, err := refundRequestBody(in)
	if err != nil {
		return integrationsDomain.WooRefund{}, err
	}
	endpoint := c.storeURL + "/wp-json/wc/v3/orders/" + url.PathEscape(externalOrderID) + "/refunds"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return integrationsDomain.WooRefund{}, err
	}
	req.Header.Set("Authorization", c.basicAuthHeader())
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: refundRequestTimeout, Transport: c.httpClient.Transport}
	resp, err := client.Do(req)
	if err != nil {
		return integrationsDomain.WooRefund{}, refusedByStore(err)
	}
	defer resp.Body.Close()
	raw, readErr := io.ReadAll(io.LimitReader(resp.Body, maxRefusalBody))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return integrationsDomain.WooRefund{}, classifyRefundAnswer(resp.StatusCode, raw)
	}
	if readErr != nil {
		return integrationsDomain.WooRefund{}, fmt.Errorf("create refund: status %d, answer not read: %w", resp.StatusCode, readErr)
	}
	var created wc.Refund
	if err := json.Unmarshal(raw, &created); err != nil || created.ID == 0 {
		return integrationsDomain.WooRefund{}, fmt.Errorf("create refund: status %d, no refund in the answer: %s", resp.StatusCode, snippet(raw))
	}
	return toWooRefund(created), nil
}

func refundRequestBody(in integrationsDomain.WooRefundInput) ([]byte, error) {
	req := wooRefundRequest{
		Amount: in.Amount, Reason: in.Reason, APIRefund: in.PayThroughGateway, APIRestock: false,
		MetaData: []wooRefundMeta{{Key: integrationsDomain.WooRefundMetaKey, Value: in.OurRefundID}},
	}
	for _, l := range in.LineItems {
		total, err := strconv.ParseFloat(l.RefundTotal, 64)
		if err != nil {
			return nil, fmt.Errorf("create refund: line %d: refund total %q: %w", l.LineID, l.RefundTotal, err)
		}
		line := wc.RefundLineItem{ID: l.LineID, Quantity: int(l.Quantity), RefundTotal: total}
		for _, tax := range l.RefundTax {
			amount, err := strconv.ParseFloat(tax.Amount, 64)
			if err != nil {
				return nil, fmt.Errorf("create refund: line %d: tax %q: %w", l.LineID, tax.Amount, err)
			}
			line.RefundTax = append(line.RefundTax, wc.RefundTax{ID: tax.TaxRateID, RefundTotal: amount})
		}
		req.LineItems = append(req.LineItems, line)
	}
	return json.Marshal(req)
}

// refusedByStore keeps the store's refusal of the API key a clear one: the
// key was refused before anything ran. A firewall page or a broken
// connection says nothing about whether the refund was made.
func refusedByStore(err error) error {
	if errors.Is(err, integrationsDomain.ErrWooAuthRejected) || errors.Is(err, integrationsDomain.ErrWooPermissionDenied) {
		return &integrationsDomain.PaymentRefundRefusedError{Reason: err.Error()}
	}
	return err
}

// classifyRefundAnswer tells a clear "no" from an unclear answer. Clear:
// WooCommerce's own error (a JSON body with a code) with a 4xx status --
// but not 408 or 429, which say the request was not handled yet -- or
// its "could not create the refund" answer, which it gives with status
// 500 after it removed the refund again. Anything else (other 5xx, an
// error page, a body that is not WooCommerce's) may have paid.
func classifyRefundAnswer(status int, raw []byte) error {
	var wp wordPressError
	isWP := json.Unmarshal(raw, &wp) == nil && wp.Code != ""
	reason := wp.Message
	if reason == "" {
		reason = wp.Code
	}
	switch {
	case isWP && status >= 400 && status < 500 && status != http.StatusRequestTimeout && status != http.StatusTooManyRequests:
		return &integrationsDomain.PaymentRefundRefusedError{Reason: fmt.Sprintf("WooCommerce refused the refund (%d %s): %s", status, wp.Code, reason)}
	case isWP && wp.Code == wooRefundCannotCreate:
		return &integrationsDomain.PaymentRefundRefusedError{Reason: "WooCommerce could not make the refund: " + reason}
	case isWP:
		return fmt.Errorf("create refund: status %d %s: %s", status, wp.Code, reason)
	}
	return fmt.Errorf("create refund: status %d: %s", status, snippet(raw))
}

func (c *wooClient) ListOrderRefunds(ctx context.Context, externalOrderID string) ([]integrationsDomain.WooRefund, error) {
	var out []integrationsDomain.WooRefund
	for page := 1; page <= maxRefundPages; page++ {
		refunds, _, err := c.client.Refunds.List(ctx, externalOrderID, &wc.ListRefundParams{Page: page, PerPage: refundsPerPage})
		if err != nil {
			return nil, err
		}
		for _, r := range refunds {
			out = append(out, toWooRefund(r))
		}
		if len(refunds) < refundsPerPage {
			return out, nil
		}
	}
	return nil, fmt.Errorf("list refunds of order %s: more than %d pages", externalOrderID, maxRefundPages)
}

func toWooRefund(r wc.Refund) integrationsDomain.WooRefund {
	out := integrationsDomain.WooRefund{ID: strconv.Itoa(r.ID), Amount: r.Amount, Reason: r.Reason, RefundedPayment: r.RefundedPayment}
	for _, m := range r.MetaData {
		if v, ok := m.Value.(string); ok && m.Key == integrationsDomain.WooRefundMetaKey {
			out.OurRefundID = v
		}
	}
	return out
}
