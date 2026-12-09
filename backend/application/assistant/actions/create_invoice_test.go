package actions_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appassistant "github.com/adirkuhn/commerceos/application/assistant"
	"github.com/adirkuhn/commerceos/application/assistant/actions"
	appinvoices "github.com/adirkuhn/commerceos/application/invoices"
	apppms "github.com/adirkuhn/commerceos/application/pms"
	"github.com/adirkuhn/commerceos/domain/assistant"
	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/vat"
)

type stubVATCodes struct {
	out []vat.Code
	err error
}

func (s *stubVATCodes) Execute(context.Context) ([]vat.Code, error) { return s.out, s.err }

func shopVATCodes() []vat.Code {
	return []vat.Code{
		{ID: "v-high", Kind: vat.Sales, RateBasisPoints: 2100, Active: true, IsDefault: true, Position: 0},
		{ID: "v-low", Kind: vat.Sales, RateBasisPoints: 900, Active: true, Position: 1},
		{ID: "v-low-old", Kind: vat.Sales, RateBasisPoints: 900, Active: false, Position: 2},
		{ID: "v-oss-de", Kind: vat.Sales, RateBasisPoints: 700, Active: true, Country: "DE", Position: 3},
		{ID: "v-purchase", Kind: vat.Purchase, RateBasisPoints: 900, Active: true, Position: 4},
	}
}

type stubDrafts struct {
	previewed *appinvoices.DraftInput
	created   *appinvoices.DraftInput
	previewErr, createErr error
}

func (s *stubDrafts) Preview(_ context.Context, in appinvoices.DraftInput) (*invoices.Invoice, error) {
	s.previewed = &in
	if s.previewErr != nil {
		return nil, s.previewErr
	}
	return &invoices.Invoice{Status: invoices.Draft}, nil
}

func (s *stubDrafts) CreateDraft(_ context.Context, in appinvoices.DraftInput) (*invoices.Invoice, error) {
	s.created = &in
	if s.createErr != nil {
		return nil, s.createErr
	}
	return &invoices.Invoice{ID: "inv-1", Status: invoices.Draft, Reference: in.Reference}, nil
}

func invoicePriceRows() *apppms.ListPriceListResult {
	return &apppms.ListPriceListResult{PricesIncludeTax: true, Rows: []apppms.PriceListRow{
		{ProductID: "p-1", ProductName: "Carne Seca", VariantName: "500g", SKUID: "s-1", SKUCode: "CS-500", CurrencyCode: "EUR",
			PriceMinorUnits: 1299, TaxRateBasisPoints: 900, TaxRateConfigured: true},
		{ProductID: "p-2", ProductName: "Doce de leite", SKUID: "s-2", SKUCode: "DDL", CurrencyCode: "EUR",
			PriceMinorUnits: 649, SalePriceMinorUnits: ptr(int64(599)), TaxRateBasisPoints: 2100, TaxRateConfigured: true},
		{ProductID: "p-3", ProductName: "Unset", SKUID: "s-3", CurrencyCode: "EUR", PriceMinorUnits: 100},
	}}
}

type invoiceFixture struct {
	prices *stubPrices
	vat    *stubVATCodes
	drafts *stubDrafts
	action *actions.CreateInvoiceAction
}

func newInvoiceFixture() *invoiceFixture {
	f := &invoiceFixture{prices: &stubPrices{out: invoicePriceRows()}, vat: &stubVATCodes{out: shopVATCodes()}, drafts: &stubDrafts{}}
	customers := &stubCustomers{byID: map[string]*customersDomain.Customer{
		"c-1": {ID: "c-1", Type: customersDomain.TypeCompany, CompanyName: "Example Bakery B.V.", Email: "info@example.com"},
	}}
	f.action = actions.NewCreateInvoiceAction(f.prices, customers, f.vat, f.drafts)
	return f
}

func TestCreateInvoiceAction_definition(t *testing.T) {
	a := newInvoiceFixture().action

	assert.Equal(t, assistant.KindCreateInvoice, a.Kind())
	d := a.Tool()
	assert.Equal(t, "propose_invoice", d.Name)
	assertStrictSchema(t, d, "customer_id", "lines")
	assert.Contains(t, d.Description, "draft")
}

func TestCreateInvoiceAction_preparePricesAndPicksTheVATCode(t *testing.T) {
	f := newInvoiceFixture()

	payload, preview, err := f.action.Prepare(userCtx(), json.RawMessage(`{
		"customer_id":"c-1","reference":"Order by phone","discount_percent":10,
		"lines":[
			{"product_id":"p-1","sku_id":"s-1","quantity":2},
			{"product_id":"p-2","sku_id":"s-2","quantity":30,"unit_price_minor_units":499}
		]}`))
	require.NoError(t, err)

	assert.JSONEq(t, `{"customer_id":"c-1","reference":"Order by phone","currency":"EUR","prices_include_tax":true,"discount_basis_points":1000,
		"lines":[
			{"product_id":"p-1","sku_id":"s-1","description":"Carne Seca — 500g","quantity":2,"unit_price_minor_units":1169,"vat_code_id":"v-low"},
			{"product_id":"p-2","sku_id":"s-2","description":"Doce de leite","quantity":30,"unit_price_minor_units":499,"vat_code_id":"v-high"}
		]}`, string(payload))

	v := decodeJSON(t, preview)
	assert.Equal(t, "Order by phone", v["reference"])
	assert.Equal(t, map[string]any{"id": "c-1", "name": "Example Bakery B.V.", "email": "info@example.com"}, v["customer"])
	assert.EqualValues(t, 2*1169+30*499, v["total_minor_units"])
	assert.Len(t, v["lines"], 2)

	require.NotNil(t, f.drafts.previewed, "the invoice rules are dry-run")
	assert.Nil(t, f.drafts.created, "nothing is saved before confirm")
	assert.Equal(t, int64(2000), f.drafts.previewed.Lines[0].QuantityMilli)
}

func TestCreateInvoiceAction_prepareRefuses(t *testing.T) {
	cases := map[string]string{
		"no customer":      `{"customer_id":"","lines":[{"product_id":"p-1","sku_id":"s-1","quantity":1}]}`,
		"unknown customer": `{"customer_id":"c-9","lines":[{"product_id":"p-1","sku_id":"s-1","quantity":1}]}`,
		"no lines":         `{"customer_id":"c-1","lines":[]}`,
		"wrong sku":        `{"customer_id":"c-1","lines":[{"product_id":"p-1","sku_id":"s-2","quantity":1}]}`,
		"no vat rate":      `{"customer_id":"c-1","lines":[{"product_id":"p-3","sku_id":"s-3","quantity":1}]}`,
		"unknown field":    `{"customer_id":"c-1","issue":true,"lines":[{"product_id":"p-1","sku_id":"s-1","quantity":1}]}`,
	}
	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			_, _, err := newInvoiceFixture().action.Prepare(userCtx(), json.RawMessage(args))
			assert.Error(t, err)
		})
	}
}

func TestCreateInvoiceAction_prepareRefusesWhatTheInvoiceRulesRefuse(t *testing.T) {
	f := newInvoiceFixture()
	f.drafts.previewErr = invoices.ErrUnknownVATCode

	_, _, err := f.action.Prepare(userCtx(), json.RawMessage(`{"customer_id":"c-1","lines":[{"product_id":"p-1","sku_id":"s-1","quantity":1}]}`))
	assert.ErrorIs(t, err, invoices.ErrUnknownVATCode)
}

func TestCreateInvoiceAction_executeMakesADraftOnly(t *testing.T) {
	f := newInvoiceFixture()
	payload, _, err := f.action.Prepare(userCtx(), json.RawMessage(`{"customer_id":"c-1","reference":"Order by phone","lines":[{"product_id":"p-1","sku_id":"s-1","quantity":3}]}`))
	require.NoError(t, err)

	res, err := f.action.Execute(userCtx(), payload, appassistant.ConfirmChoices{})
	require.NoError(t, err)

	assert.Equal(t, appassistant.ActionResult{ID: "inv-1"}, res, "a draft has no number; the reference stays out of events")
	got := f.drafts.created
	require.NotNil(t, got)
	assert.Equal(t, "c-1", *got.CustomerID)
	assert.Equal(t, "EUR", got.Currency)
	assert.True(t, got.PricesIncludeTax)
	assert.Nil(t, got.IssueDate, "a draft has no issue date")
	require.Len(t, got.Lines, 1)
	assert.Equal(t, appinvoices.LineInput{Description: "Carne Seca — 500g", QuantityMilli: 3000, UnitPriceMinor: 1299,
		VATCodeID: ptr("v-low"), ProductID: ptr("p-1"), SKUID: ptr("s-1")}, got.Lines[0])
}

func TestCreateInvoiceAction_executePassesTheError(t *testing.T) {
	f := newInvoiceFixture()
	payload, _, err := f.action.Prepare(userCtx(), json.RawMessage(`{"customer_id":"c-1","lines":[{"product_id":"p-1","sku_id":"s-1","quantity":3}]}`))
	require.NoError(t, err)
	f.drafts.createErr = errors.New("boom")

	_, err = f.action.Execute(userCtx(), payload, appassistant.ConfirmChoices{})
	assert.Error(t, err)
}
