package actions_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appassistant "github.com/adirkuhn/commerceos/application/assistant"
	"github.com/adirkuhn/commerceos/application/assistant/actions"
	appinvoices "github.com/adirkuhn/commerceos/application/invoices"
	"github.com/adirkuhn/commerceos/domain/assistant"
	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/quotes"
)

type stubUpdateQuote struct {
	gotID string
	got   *quotes.Input
}

func (s *stubUpdateQuote) Execute(_ context.Context, id string, in quotes.Input) (*quotes.Quote, error) {
	s.gotID, s.got = id, &in
	return &quotes.Quote{ID: id, ReferenceText: in.ReferenceText}, nil
}

type stubInvoiceDrafts struct {
	byID  map[string]*invoices.Invoice
	gotID string
	got   *appinvoices.DraftInput
}

func (s *stubInvoiceDrafts) Get(_ context.Context, id string) (*invoices.Invoice, error) {
	inv, ok := s.byID[id]
	if !ok {
		return nil, invoices.ErrNotFound
	}
	cp := *inv
	return &cp, nil
}

func (s *stubInvoiceDrafts) Preview(_ context.Context, _ appinvoices.DraftInput) (*invoices.Invoice, error) {
	return &invoices.Invoice{Status: invoices.Draft}, nil
}

func (s *stubInvoiceDrafts) UpdateDraft(_ context.Context, id string, in appinvoices.DraftInput) (*invoices.Invoice, error) {
	s.gotID, s.got = id, &in
	return &invoices.Invoice{ID: id, Status: invoices.Draft, Reference: in.Reference}, nil
}

var edited = time.Date(2026, 11, 22, 9, 0, 0, 0, time.UTC)

type draftFixture struct {
	quotes      *stubGetQuote
	updateQuote *stubUpdateQuote
	invoices    *stubInvoiceDrafts
	action      *actions.UpdateDraftAction
}

func newDraftFixture() *draftFixture {
	f := &draftFixture{
		quotes: &stubGetQuote{byID: map[string]*quotes.Quote{
			"q-draft": {ID: "q-draft", ReferenceText: "Neighbour order", QuoteDate: edited, PricesIncludeTax: true, CurrencyCode: "EUR",
				LayoutID: ptr("lay-1"), ValidUntil: ptr(edited.AddDate(0, 0, 30)), UpdatedAt: edited,
				Lines: []quotes.Line{
					{ProductID: "p-1", SKUID: "s-1", Quantity: 2, UnitPriceMinorUnits: 1299},
					{Description: "Delivery", Quantity: 1, UnitPriceMinorUnits: 500, VATCodeID: ptr("v-high")},
				}},
			"q-final": {ID: "q-final", Number: 3, ReferenceText: "Done", CurrencyCode: "EUR"},
		}},
		updateQuote: &stubUpdateQuote{},
		invoices: &stubInvoiceDrafts{byID: map[string]*invoices.Invoice{
			"inv-draft": {ID: "inv-draft", Status: invoices.Draft, Reference: "Phone order", Currency: "EUR", PricesIncludeTax: true,
				Language: "nl", PaymentTermDays: 14, Notes: "Thanks", WorkflowID: ptr("wf-1"), UpdatedAt: edited,
				BillTo: invoices.BillTo{Name: "Walk-in"},
				Lines: []invoices.Line{{Description: "Carne Seca — 500g", QuantityMilli: 2000, UnitPriceMinor: 1299, VATCodeID: ptr("v-low"),
					ProductID: ptr("p-1"), SKUID: ptr("s-1"), LedgerAccountID: ptr("acc-1")}}},
			"inv-issued": {ID: "inv-issued", Status: invoices.Issued, Number: "2026-0001", Currency: "EUR"},
		}},
	}
	customers := &stubCustomers{byID: map[string]*customersDomain.Customer{
		"c-1": {ID: "c-1", Type: customersDomain.TypeCompany, CompanyName: "Example Bakery B.V.", Email: "info@example.com"},
	}}
	f.action = actions.NewUpdateDraftAction(&stubPrices{out: invoicePriceRows()}, customers, &stubVATCodes{out: shopVATCodes()},
		f.quotes, f.updateQuote, f.invoices)
	return f
}

func TestUpdateDraftAction_definition(t *testing.T) {
	a := newDraftFixture().action

	assert.Equal(t, assistant.KindUpdateDraft, a.Kind())
	d := a.Tool()
	assert.Equal(t, "propose_draft_update", d.Name)
	assertStrictSchema(t, d, "document", "id")
	assert.Contains(t, d.Description, "draft")
}

func TestUpdateDraftAction_setsTheCustomerOnADraftQuoteKeepingTheRest(t *testing.T) {
	f := newDraftFixture()

	payload, preview, err := f.action.Prepare(userCtx(), json.RawMessage(`{"document":"quote","id":"q-draft","customer_id":"c-1"}`))
	require.NoError(t, err)

	v := decodeJSON(t, preview)
	assert.Equal(t, "quote", v["document"])
	before, after := v["before"].(map[string]any), v["after"].(map[string]any)
	assert.Nil(t, before["customer"])
	assert.Equal(t, "Example Bakery B.V.", after["customer"].(map[string]any)["name"])
	assert.Equal(t, before["lines"], after["lines"], "the lines stay")
	assert.EqualValues(t, 2*1299+500, after["total_minor_units"])

	res, err := f.action.Execute(userCtx(), payload, appassistant.ConfirmChoices{})
	require.NoError(t, err)
	assert.Equal(t, "q-draft", res.ID)
	got := f.updateQuote.got
	require.NotNil(t, got)
	assert.Equal(t, "c-1", *got.CustomerID)
	assert.Equal(t, "Neighbour order", got.ReferenceText)
	assert.Equal(t, ptr("lay-1"), got.LayoutID, "the whole record is sent")
	assert.Equal(t, edited.AddDate(0, 0, 30), *got.ValidUntil)
	assert.Equal(t, edited, *got.QuoteDate)
	assert.Len(t, got.Lines, 2)
	assert.Equal(t, quotes.Line{Description: "Delivery", Quantity: 1, UnitPriceMinorUnits: 500, VATCodeID: ptr("v-high")}, got.Lines[1])
}

func TestUpdateDraftAction_newLinesAreRepricedLikeAQuote(t *testing.T) {
	f := newDraftFixture()

	payload, preview, err := f.action.Prepare(userCtx(), json.RawMessage(`{"document":"quote","id":"q-draft","discount_percent":10,
		"lines":[{"product_id":"p-2","sku_id":"s-2","quantity":30}]}`))
	require.NoError(t, err)
	after := decodeJSON(t, preview)["after"].(map[string]any)
	assert.EqualValues(t, 1000, after["discount_basis_points"])
	assert.EqualValues(t, 30*539, after["total_minor_units"], "sale price 599 less 10%")

	_, err = f.action.Execute(userCtx(), payload, appassistant.ConfirmChoices{})
	require.NoError(t, err)
	assert.Equal(t, []quotes.Line{{ProductID: "p-2", SKUID: "s-2", Quantity: 30, UnitPriceMinorUnits: 539}}, f.updateQuote.got.Lines)
	assert.Equal(t, 1000, f.updateQuote.got.DiscountBasisPoints)
}

func TestUpdateDraftAction_changesADraftInvoiceSendingTheWholeRecord(t *testing.T) {
	f := newDraftFixture()

	payload, preview, err := f.action.Prepare(userCtx(), json.RawMessage(`{"document":"invoice","id":"inv-draft","customer_id":"c-1"}`))
	require.NoError(t, err)
	v := decodeJSON(t, preview)
	assert.Equal(t, "Walk-in", v["before"].(map[string]any)["customer"].(map[string]any)["name"])
	assert.EqualValues(t, 2*1299, v["after"].(map[string]any)["total_minor_units"])

	_, err = f.action.Execute(userCtx(), payload, appassistant.ConfirmChoices{})
	require.NoError(t, err)
	got := f.invoices.got
	require.NotNil(t, got)
	assert.Equal(t, "inv-draft", f.invoices.gotID)
	assert.Equal(t, "c-1", *got.CustomerID)
	assert.Nil(t, got.BillTo, "a new customer brings their own address")
	assert.Equal(t, "Phone order", got.Reference)
	assert.Equal(t, "Thanks", got.Notes)
	assert.Equal(t, "EUR", got.Currency)
	require.Len(t, got.Lines, 1)
	assert.Equal(t, ptr("acc-1"), got.Lines[0].LedgerAccountID, "line categories stay")
	assert.Equal(t, int64(2000), got.Lines[0].QuantityMilli)
}

func TestUpdateDraftAction_sameCustomerKeepsTheInvoiceSettings(t *testing.T) {
	f := newDraftFixture()
	f.invoices.byID["inv-draft"].CustomerID = ptr("c-1")

	payload, _, err := f.action.Prepare(userCtx(), json.RawMessage(`{"document":"invoice","id":"inv-draft","lines":[{"product_id":"p-1","sku_id":"s-1","quantity":5}]}`))
	require.NoError(t, err)
	_, err = f.action.Execute(userCtx(), payload, appassistant.ConfirmChoices{})
	require.NoError(t, err)

	got := f.invoices.got
	assert.Equal(t, "nl", got.Language)
	assert.Equal(t, 14, *got.PaymentTermDays)
	assert.Equal(t, ptr("wf-1"), got.WorkflowID)
	require.NotNil(t, got.BillTo)
	assert.Equal(t, "Walk-in", got.BillTo.Name)
	assert.Equal(t, int64(5000), got.Lines[0].QuantityMilli)
	assert.Equal(t, ptr("v-low"), got.Lines[0].VATCodeID)
}

func TestUpdateDraftAction_refusesWhatIsNotADraft(t *testing.T) {
	f := newDraftFixture()

	_, _, err := f.action.Prepare(userCtx(), json.RawMessage(`{"document":"quote","id":"q-final","customer_id":"c-1"}`))
	assert.ErrorIs(t, err, actions.ErrNotADraft)

	_, _, err = f.action.Prepare(userCtx(), json.RawMessage(`{"document":"invoice","id":"inv-issued","customer_id":"c-1"}`))
	assert.ErrorIs(t, err, actions.ErrNotADraft)
}

func TestUpdateDraftAction_refusesNothingToChangeAndBadInput(t *testing.T) {
	f := newDraftFixture()
	for name, args := range map[string]string{
		"nothing":          `{"document":"quote","id":"q-draft"}`,
		"unknown document": `{"document":"order","id":"q-draft","customer_id":"c-1"}`,
		"unknown customer": `{"document":"quote","id":"q-draft","customer_id":"c-9"}`,
		"missing":          `{"document":"invoice","id":"nope","customer_id":"c-1"}`,
	} {
		t.Run(name, func(t *testing.T) {
			_, _, err := f.action.Prepare(userCtx(), json.RawMessage(args))
			assert.Error(t, err)
		})
	}
}

func TestUpdateDraftAction_refusesWhenTheDraftChangedSince(t *testing.T) {
	f := newDraftFixture()
	payload, _, err := f.action.Prepare(userCtx(), json.RawMessage(`{"document":"invoice","id":"inv-draft","customer_id":"c-1"}`))
	require.NoError(t, err)
	f.invoices.byID["inv-draft"].UpdatedAt = edited.Add(time.Minute)

	_, err = f.action.Execute(userCtx(), payload, appassistant.ConfirmChoices{})
	assert.ErrorIs(t, err, actions.ErrDraftChanged)
	assert.Nil(t, f.invoices.got)
}

func TestUpdateDraftAction_refusesWhenTheQuoteWasFinalisedSince(t *testing.T) {
	f := newDraftFixture()
	payload, _, err := f.action.Prepare(userCtx(), json.RawMessage(`{"document":"quote","id":"q-draft","customer_id":"c-1"}`))
	require.NoError(t, err)
	f.quotes.byID["q-draft"].Number = 4

	_, err = f.action.Execute(userCtx(), payload, appassistant.ConfirmChoices{})
	assert.ErrorIs(t, err, actions.ErrNotADraft)
	assert.Nil(t, f.updateQuote.got)
}

func TestUpdateDraftAction_discountOnlyRepricesProductLinesAndKeepsFreeOnes(t *testing.T) {
	f := newDraftFixture()

	payload, preview, err := f.action.Prepare(userCtx(), json.RawMessage(`{"document":"quote","id":"q-draft","discount_percent":10}`))
	require.NoError(t, err)
	after := decodeJSON(t, preview)["after"].(map[string]any)
	assert.EqualValues(t, 2*1169+500, after["total_minor_units"], "1299 less 10%, delivery unchanged")

	_, err = f.action.Execute(userCtx(), payload, appassistant.ConfirmChoices{})
	require.NoError(t, err)
	assert.Equal(t, []quotes.Line{
		{ProductID: "p-1", SKUID: "s-1", Quantity: 2, UnitPriceMinorUnits: 1169},
		{Description: "Delivery", Quantity: 1, UnitPriceMinorUnits: 500, VATCodeID: ptr("v-high")},
	}, f.updateQuote.got.Lines)
}
