package revolutbusiness

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/adirkuhn/commerceos/domain/bank"
	"github.com/adirkuhn/commerceos/domain/bankfeed"
)

// A payment draft waits in Revolut Business until someone with the right
// sends it there; nothing is paid before. The key needs Payment drafts
// (read and write) and Counterparties (read and write).

type counterpartyAccount struct {
	ID       string `json:"id"`
	IBAN     string `json:"iban"`
	Currency string `json:"currency"`
}

type counterpartyAnswer struct {
	ID       string                `json:"id"`
	State    string                `json:"state"`
	Accounts []counterpartyAccount `json:"accounts"`
}

// accountFor is the counterparty's account with the IBAN in the currency.
func (c counterpartyAnswer) accountFor(iban, currency string) (string, bool) {
	for _, a := range c.Accounts {
		if bank.NormalizeIBAN(a.IBAN) == iban && strings.EqualFold(a.Currency, currency) {
			return a.ID, true
		}
	}
	return "", false
}

// receiver is who a draft payment goes to at Revolut.
type receiver struct {
	CounterpartyID string `json:"counterparty_id"`
	AccountID      string `json:"account_id"`
}

// draftByTitle finds a draft still waiting with the title.
func (c *Client) draftByTitle(ctx context.Context, title string) (string, bool, error) {
	var list struct {
		PaymentOrders []struct {
			ID    string `json:"id"`
			Title string `json:"title"`
		} `json:"payment_orders"`
	}
	if err := c.get(ctx, "/payment-drafts", &list); err != nil {
		return "", false, err
	}
	for _, d := range list.PaymentOrders {
		if d.Title == title {
			return d.ID, true, nil
		}
	}
	return "", false, nil
}

// receiverFor finds a counterparty with the IBAN in the currency, or
// makes one for the company.
func (c *Client) receiverFor(ctx context.Context, p bankfeed.DraftPayment) (receiver, error) {
	iban := bank.NormalizeIBAN(p.IBAN)
	var found []counterpartyAnswer
	if err := c.get(ctx, "/counterparties?"+url.Values{"iban": {iban}}.Encode(), &found); err != nil {
		return receiver{}, err
	}
	for _, cp := range found {
		if cp.State == "deleted" {
			continue
		}
		if acc, ok := cp.accountFor(iban, p.Currency); ok {
			return receiver{CounterpartyID: cp.ID, AccountID: acc}, nil
		}
	}
	body := map[string]string{"company_name": strings.TrimSpace(p.Name), "bank_country": iban[:2], "currency": p.Currency, "iban": iban}
	if bic := bank.NormalizeBIC(p.BIC); bic != "" {
		body["bic"] = bic
	}
	var made counterpartyAnswer
	if err := c.do(ctx, "POST", "/counterparty", body, &made); err != nil {
		return receiver{}, err
	}
	acc, ok := made.accountFor(iban, p.Currency)
	if made.ID == "" || !ok {
		return receiver{}, fmt.Errorf("%w: the counterparty made has no %s account with the IBAN", ErrRefused, p.Currency)
	}
	return receiver{CounterpartyID: made.ID, AccountID: acc}, nil
}

// decimal writes minor units as Revolut's amount.
func decimal(minor int64) json.Number {
	return json.Number(fmt.Sprintf("%d.%02d", minor/100, minor%100))
}

// CreateDraft puts a payment draft in Revolut. A draft still waiting with
// the same title is taken instead, so asking twice makes one; payees are
// found by IBAN before one is made.
func (l Link) CreateDraft(ctx context.Context, access bankfeed.KeyAccess, d bankfeed.Draft) (string, error) {
	c, err := l.client(access)
	if err != nil {
		return "", err
	}
	if id, found, err := c.draftByTitle(ctx, d.Title); err != nil || found {
		return id, feedError(err)
	}
	type payment struct {
		AccountID string      `json:"account_id"`
		Receiver  receiver    `json:"receiver"`
		Amount    json.Number `json:"amount"`
		Currency  string      `json:"currency"`
		Reference string      `json:"reference"`
	}
	known := map[string]receiver{}
	payments := make([]payment, len(d.Payments))
	for i, p := range d.Payments {
		k := bank.NormalizeIBAN(p.IBAN) + "|" + p.Currency
		r, ok := known[k]
		if !ok {
			if len(bank.NormalizeIBAN(p.IBAN)) < 2 {
				return "", &bankfeed.PayeeError{Index: i, Err: bankfeed.ErrPayeeRefused}
			}
			if r, err = c.receiverFor(ctx, p); err != nil {
				if errors.Is(err, ErrRefused) {
					return "", &bankfeed.PayeeError{Index: i, Err: fmt.Errorf("%w (%v)", bankfeed.ErrPayeeRefused, err)}
				}
				return "", feedError(err)
			}
			known[k] = r
		}
		payments[i] = payment{AccountID: d.AccountID, Receiver: r, Amount: decimal(p.AmountMinor), Currency: p.Currency, Reference: p.Reference}
	}
	body := struct {
		Title       string    `json:"title"`
		ScheduleFor string    `json:"schedule_for,omitempty"`
		Payments    []payment `json:"payments"`
	}{Title: d.Title, Payments: payments}
	if !d.Date.IsZero() {
		body.ScheduleFor = d.Date.Format(time.DateOnly)
	}
	var made struct {
		ID string `json:"id"`
	}
	if err := c.do(ctx, "POST", "/payment-drafts", body, &made); err != nil {
		if errors.Is(err, ErrRefused) {
			return "", fmt.Errorf("%w (%v)", bankfeed.ErrDraftRefused, err)
		}
		return "", feedError(err)
	}
	if made.ID == "" {
		return "", fmt.Errorf("%w: Revolut answered without the draft's id", bankfeed.ErrFailed)
	}
	return made.ID, nil
}
