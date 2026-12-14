package invoices_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	appinvoices "github.com/adirkuhn/commerceos/application/invoices"
	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/domain/workflows"
)

func str(s string) *string { return &s }
func days(n int) *int      { return &n }

var today = time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC)

type deps struct {
	repo      *memInvoices
	customers stubCustomers
	orders    stubOrders
	outbox    *eventrecordtest.Outbox
}

func newDeps() deps {
	return deps{
		repo: newMemInvoices(),
		customers: stubCustomers{"cust-1": {
			ID: "cust-1", Type: customersDomain.TypeCompany, CompanyName: "Example Shop B.V.", VATNumber: "NL123456782B01",
			Billing:   customersDomain.Address{Address1: "Hoofdstraat 1", Postcode: "1234 AB", City: "Utrecht", Country: "NL", Email: "billing@example.com"},
			Invoicing: customersDomain.Invoicing{Attention: "Accounts", PaymentTermDays: days(30), Language: "en"},
		}},
		outbox: &eventrecordtest.Outbox{},
	}
}

func (d deps) service(t *testing.T) *appinvoices.Service {
	return appinvoices.NewService(newMockGormDB(t), d.repo, d.customers, d.orders, dutchCodes(), dutchShop(), d.outbox).
		WithClock(func() time.Time { return today })
}

func coffee() appinvoices.LineInput {
	return appinvoices.LineInput{Description: "Coffee beans", QuantityMilli: 2000, UnitPriceMinor: 1250, VATCodeID: str("sales_low")}
}

func TestCreateDraft_ForACustomer(t *testing.T) {
	d := newDeps()

	inv, err := d.service(t).CreateDraft(shopCtx(), appinvoices.DraftInput{CustomerID: str("cust-1"), Lines: []appinvoices.LineInput{coffee()}})

	require.NoError(t, err)
	assert.Equal(t, invoices.Draft, inv.Status)
	assert.Equal(t, invoices.BillTo{
		Name: "Example Shop B.V.", Attention: "Accounts", Address1: "Hoofdstraat 1", Postcode: "1234 AB", City: "Utrecht",
		Country: "NL", Email: "billing@example.com", VATNumber: "NL123456782B01",
	}, inv.BillTo)
	assert.Equal(t, 30, inv.PaymentTermDays, "the customer's term")
	assert.Equal(t, "en", inv.Language, "the customer's language")
	assert.Equal(t, "EUR", inv.Currency, "the shop's currency")
	require.Len(t, inv.Lines, 1)
	assert.Equal(t, 900, inv.Lines[0].VATRateBasisPoints, "the VAT code's rate is kept")
	e, err := d.outbox.Only()
	require.NoError(t, err)
	assert.Equal(t, "invoices.invoice.created", e.Subject)
	assert.Equal(t, inv.ID, e.Payload["entity_id"])
}

func TestCreateDraft_WithoutACustomerUsesTheShopDefaults(t *testing.T) {
	d := newDeps()

	inv, err := d.service(t).CreateDraft(shopCtx(), appinvoices.DraftInput{BillTo: &invoices.BillTo{Name: "Walk-in"}})

	require.NoError(t, err)
	assert.Equal(t, "Walk-in", inv.BillTo.Name)
	assert.Equal(t, workflows.StandardPaymentTermDays, inv.PaymentTermDays, "the standard workflow's")
	assert.Equal(t, "nl", inv.Language, "the shop's language")
	assert.Empty(t, inv.Lines, "a draft may start empty")
}

func TestCreateDraft_ChosenValuesWin(t *testing.T) {
	d := newDeps()
	issue := time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)

	inv, err := d.service(t).CreateDraft(shopCtx(), appinvoices.DraftInput{
		CustomerID: str("cust-1"), PaymentTermDays: days(7), Language: "pt-BR", Reference: "PO-7", Notes: "Thanks!", IssueDate: &issue,
		PricesIncludeTax: true,
	})

	require.NoError(t, err)
	assert.Equal(t, 7, inv.PaymentTermDays)
	assert.Equal(t, "pt-BR", inv.Language)
	assert.Equal(t, "PO-7", inv.Reference)
	assert.Equal(t, "Thanks!", inv.Notes)
	assert.Equal(t, issue, *inv.IssueDate)
	assert.True(t, inv.PricesIncludeTax)
}

func TestCreateDraft_Rejects(t *testing.T) {
	cases := map[string]struct {
		in   appinvoices.DraftInput
		want error
	}{
		"unknown VAT code":  {appinvoices.DraftInput{Lines: []appinvoices.LineInput{{Description: "x", QuantityMilli: 1000, VATCodeID: str("nope")}}}, invoices.ErrUnknownVATCode},
		"purchase VAT code": {appinvoices.DraftInput{Lines: []appinvoices.LineInput{{Description: "x", QuantityMilli: 1000, VATCodeID: str("purchase_high")}}}, invoices.ErrUnknownVATCode},
		"unknown customer":  {appinvoices.DraftInput{CustomerID: str("nope")}, customersDomain.ErrCustomerNotFound},
		"bad language":      {appinvoices.DraftInput{Language: "fr"}, invoices.ErrInvalidLanguage},
		"zero quantity":     {appinvoices.DraftInput{Lines: []appinvoices.LineInput{{Description: "x"}}}, invoices.ErrLineQuantityZero},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			d := newDeps()
			_, err := d.service(t).CreateDraft(shopCtx(), tc.in)
			assert.ErrorIs(t, err, tc.want)
			assert.Empty(t, d.repo.byID)
		})
	}
}

func draftFor(t *testing.T, d deps) invoices.Invoice {
	t.Helper()
	inv, err := d.service(t).CreateDraft(shopCtx(), appinvoices.DraftInput{CustomerID: str("cust-1"), Lines: []appinvoices.LineInput{coffee()}})
	require.NoError(t, err)
	return *inv
}

func TestUpdateDraft_ReplacesFieldsAndLines(t *testing.T) {
	d := newDeps()
	inv := draftFor(t, d)

	got, err := d.service(t).UpdateDraft(shopCtx(), inv.ID, appinvoices.DraftInput{
		CustomerID: str("cust-1"), Reference: "PO-9",
		Lines: []appinvoices.LineInput{coffee(), {Description: "Grinder", QuantityMilli: 1000, UnitPriceMinor: 8900, VATCodeID: str("sales_high")}},
	})

	require.NoError(t, err)
	assert.Equal(t, "PO-9", got.Reference)
	require.Len(t, got.Lines, 2)
	assert.Equal(t, 2100, got.Lines[1].VATRateBasisPoints)
	assert.Equal(t, []string{"invoices.invoice.created", "invoices.invoice.updated"}, d.outbox.Subjects())
}

func TestUpdateDraft_ABillToSentWinsOverTheCustomer(t *testing.T) {
	d := newDeps()
	inv := draftFor(t, d)

	got, err := d.service(t).UpdateDraft(shopCtx(), inv.ID, appinvoices.DraftInput{CustomerID: str("cust-1"), BillTo: &invoices.BillTo{Name: "Example Shop B.V.", City: "Delft"}})

	require.NoError(t, err)
	assert.Equal(t, "Delft", got.BillTo.City)
}

func TestIssue_NumbersByTheYearItIsIssued(t *testing.T) {
	d := newDeps()
	inv := draftFor(t, d)

	got, err := d.service(t).Issue(shopCtx(), inv.ID)

	require.NoError(t, err)
	assert.Equal(t, "2026-0001", got.Number)
	assert.Equal(t, invoices.Issued, got.Status)
	assert.Equal(t, time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC), *got.DueDate, "30 days, the customer's term")
	assert.Equal(t, []string{"invoices.invoice.created", "invoices.invoice.issued"}, d.outbox.Subjects())
	e := d.outbox.Events[1]
	assert.Equal(t, map[string]any{"number": "2026-0001", "gross_minor_units": float64(2725), "currency": "EUR"}, e.Data())
}

func TestIssue_AnIncompleteDraftTakesNoNumber(t *testing.T) {
	d := newDeps()
	inv, err := d.service(t).CreateDraft(shopCtx(), appinvoices.DraftInput{CustomerID: str("cust-1")})
	require.NoError(t, err)

	_, err = d.service(t).Issue(shopCtx(), inv.ID)

	assert.ErrorIs(t, err, invoices.ErrNoLines)
	assert.Zero(t, d.repo.counter[standard(2026)], "the number series has no gap")
}

func TestIssuedInvoicesCannotChangeOrGo(t *testing.T) {
	d := newDeps()
	inv := draftFor(t, d)
	_, err := d.service(t).Issue(shopCtx(), inv.ID)
	require.NoError(t, err)

	_, err = d.service(t).UpdateDraft(shopCtx(), inv.ID, appinvoices.DraftInput{})
	assert.ErrorIs(t, err, invoices.ErrNotDraft)
	err = d.service(t).DeleteDraft(shopCtx(), inv.ID)
	assert.ErrorIs(t, err, invoices.ErrNotDraft)
}

func TestDeleteDraft(t *testing.T) {
	d := newDeps()
	inv := draftFor(t, d)

	require.NoError(t, d.service(t).DeleteDraft(shopCtx(), inv.ID))

	assert.Empty(t, d.repo.byID)
	assert.Equal(t, "invoices.invoice.deleted", d.outbox.Events[len(d.outbox.Events)-1].Subject)
}

func orderDeps() deps {
	d := newDeps()
	d.orders = stubOrders{
		order: oms.SalesOrder{
			ID: "order-1", Number: "CO-1042", CustomerID: str("cust-1"), CurrencyCode: "EUR",
			ShippingTotalMinorUnits: 495, TaxTotalMinorUnits: 225 + 210 + 104,
		},
		lines: []oms.SalesOrderLineItem{
			{Name: "Coffee beans", Quantity: 2, TotalMinorUnits: 2500, TotalTaxMinorUnits: 225},
			{Name: "Mug", Quantity: 3, TotalMinorUnits: 1000, TotalTaxMinorUnits: 210},
			{Kind: oms.LineKindShipping, Quantity: 1, TotalMinorUnits: 495, TotalTaxMinorUnits: 104, VATCodeID: str("sales_high")},
		},
	}
	return d
}

func TestFromOrder_CopiesTheLinesAndLinksTheOrder(t *testing.T) {
	d := orderDeps()

	inv, err := d.service(t).FromOrder(shopCtx(), "order-1")

	require.NoError(t, err)
	assert.Equal(t, "order-1", *inv.SalesOrderID)
	assert.Equal(t, "cust-1", *inv.CustomerID)
	assert.Equal(t, "CO-1042", inv.Reference)
	assert.False(t, inv.PricesIncludeTax)
	require.Len(t, inv.Lines, 3)
	assert.Equal(t, lineOf("Coffee beans", 2000, 1250, "sales_low", 900), lineView(inv.Lines[0]))
	// 10.00 for 3 does not divide: one line for the lot.
	assert.Equal(t, lineOf("3 × Mug", 1000, 1000, "sales_high", 2100), lineView(inv.Lines[1]))
	assert.Equal(t, "Shipping", inv.Lines[2].Description)
	assert.Equal(t, int64(495), inv.Lines[2].UnitPriceMinor)
	assert.Equal(t, "sales_high", *inv.Lines[2].VATCodeID, "shipping's own code")
	assert.Equal(t, int64(2500+1000+495), inv.Totals().Net)
}

func TestFromOrder_Once(t *testing.T) {
	d := orderDeps()
	_, err := d.service(t).FromOrder(shopCtx(), "order-1")
	require.NoError(t, err)

	_, err = d.service(t).FromOrder(shopCtx(), "order-1")

	assert.ErrorIs(t, err, invoices.ErrOrderAlreadyInvoiced)
}

func TestFromOrder_UnknownOrder(t *testing.T) {
	_, err := orderDeps().service(t).FromOrder(shopCtx(), "nope")
	assert.ErrorIs(t, err, oms.ErrSalesOrderNotFound)
}

func lineOf(desc string, qty, price int64, vatID string, rate int) invoices.Line {
	return invoices.Line{Description: desc, QuantityMilli: qty, UnitPriceMinor: price, VATCodeID: &vatID, VATRateBasisPoints: rate}
}

func lineView(l invoices.Line) invoices.Line {
	l.ID, l.Position = "", 0
	return l
}

func TestFromOrder_ShippingIsWordedInTheInvoiceLanguage(t *testing.T) {
	d := orderDeps()
	c := d.customers["cust-1"]
	c.Invoicing.Language = "nl"
	d.customers["cust-1"] = c
	d.orders.lines = append(d.orders.lines, oms.SalesOrderLineItem{Kind: oms.LineKindFee, Quantity: 1, TotalMinorUnits: 100, TotalTaxMinorUnits: 21})

	inv, err := d.service(t).FromOrder(shopCtx(), "order-1")

	require.NoError(t, err)
	assert.Equal(t, "Verzending", inv.Lines[2].Description)
	assert.Equal(t, "Toeslag", inv.Lines[3].Description, "a fee without its own label")
}

func TestFromOrder_KeepsEachLinesVATCodeAndCategory(t *testing.T) {
	d := orderDeps()
	d.orders.lines = []oms.SalesOrderLineItem{
		{Name: "Consulting", Quantity: 1, TotalMinorUnits: 5000, VATCodeID: str("sales_reverse"), LedgerAccountID: str("acc-services")},
	}

	inv, err := d.service(t).FromOrder(shopCtx(), "order-1")

	require.NoError(t, err)
	require.Len(t, inv.Lines, 1)
	assert.Equal(t, "sales_reverse", *inv.Lines[0].VATCodeID, "the order line's own code, not the nearest 0% one")
	assert.Equal(t, "acc-services", *inv.Lines[0].LedgerAccountID)
}

func TestFromOrder_ALineTaxedAtAnotherRateThanItsCodeFallsBackToTheAmounts(t *testing.T) {
	d := orderDeps()
	d.orders.lines = []oms.SalesOrderLineItem{{Name: "Coffee beans", Quantity: 2, TotalMinorUnits: 2500, TotalTaxMinorUnits: 225, VATCodeID: str("sales_high")}}

	inv, err := d.service(t).FromOrder(shopCtx(), "order-1")

	require.NoError(t, err)
	assert.Equal(t, "sales_low", *inv.Lines[0].VATCodeID, "the amounts say 9%")
}

// Shipping and fees are copied like goods, each under its own code: a
// shipping price including VAT is invoiced without it, and a Woo discount
// fee stays -- none of it is guessed from the order's VAT left over.
func TestFromOrder_ChargesAreCopiedUnderTheirOwnCodes(t *testing.T) {
	d := orderDeps()
	d.orders.lines = []oms.SalesOrderLineItem{
		{Name: "Coffee beans", Quantity: 1, TotalMinorUnits: 2000, TotalTaxMinorUnits: 180, VATCodeID: str("sales_low")},
		{Kind: oms.LineKindShipping, Name: "PostNL", Quantity: 1, TotalMinorUnits: 545, TotalTaxMinorUnits: 45, TotalIncludesTax: true, VATCodeID: str("sales_low")},
		{Kind: oms.LineKindFee, Name: "Loyalty discount", Quantity: 1, TotalMinorUnits: -200, TotalTaxMinorUnits: -42, VATCodeID: str("sales_high")},
	}

	inv, err := d.service(t).FromOrder(shopCtx(), "order-1")

	require.NoError(t, err)
	require.Len(t, inv.Lines, 3)
	assert.Equal(t, lineOf("PostNL", 1000, 500, "sales_low", 900), lineView(inv.Lines[1]), "without the VAT it included")
	assert.Equal(t, lineOf("Loyalty discount", 1000, -200, "sales_high", 2100), lineView(inv.Lines[2]))
	assert.Equal(t, int64(2000+500-200), inv.Totals().Net)
	assert.Equal(t, int64(180+45-42), inv.Totals().VAT)
}

func TestCreateDraft_KeepsALinesCategory(t *testing.T) {
	d := newDeps()
	line := coffee()
	line.LedgerAccountID = str("acc-food")

	inv, err := d.service(t).CreateDraft(shopCtx(), appinvoices.DraftInput{CustomerID: str("cust-1"), Lines: []appinvoices.LineInput{line}})

	require.NoError(t, err)
	assert.Equal(t, "acc-food", *inv.Lines[0].LedgerAccountID)
}

// A till sale stores its lines with VAT included: the invoice is made with
// prices including VAT from each line's total, so it adds up to what was
// charged, cent for cent (issue #35: rebuilt from net amounts it came to
// 7.97 for a 7.98 sale).
func TestFromOrder_AVATInclusiveOrderKeepsTheTillsAmounts(t *testing.T) {
	d := orderDeps()
	d.orders.order.CustomerID = nil
	d.orders.lines = []oms.SalesOrderLineItem{
		{Name: "Croissant", Quantity: 1, TotalMinorUnits: 449, TotalTaxMinorUnits: 38, TotalIncludesTax: true, VATCodeID: str("sales_low")},
		{Name: "Coffee", Quantity: 1, TotalMinorUnits: 249, TotalTaxMinorUnits: 21, TotalIncludesTax: true, VATCodeID: str("sales_low")},
		{Name: "Open item", Quantity: 1, TotalMinorUnits: 100, TotalTaxMinorUnits: 0, TotalIncludesTax: true, VATCodeID: str("sales_zero")},
	}

	inv, err := d.service(t).FromOrder(shopCtx(), "order-1")

	require.NoError(t, err)
	assert.True(t, inv.PricesIncludeTax)
	require.Len(t, inv.Lines, 3)
	assert.Equal(t, lineOf("Croissant", 1000, 449, "sales_low", 900), lineView(inv.Lines[0]))
	assert.Equal(t, lineOf("Coffee", 1000, 249, "sales_low", 900), lineView(inv.Lines[1]))
	assert.Equal(t, lineOf("Open item", 1000, 100, "sales_zero", 0), lineView(inv.Lines[2]))
	totals := inv.Totals()
	assert.Equal(t, int64(798), totals.Gross, "the till's total")
	require.Len(t, totals.ByRate, 2)
	assert.Equal(t, invoices.RateTotal{RateBasisPoints: 900, Net: 698 - 58, VAT: 58}, totals.ByRate[0], "9% of 6.98 included")
	assert.Equal(t, invoices.RateTotal{RateBasisPoints: 0, Net: 100}, totals.ByRate[1])
}

func TestFromOrder_AVATInclusiveLineThatDoesNotSplitIsOneLot(t *testing.T) {
	d := orderDeps()
	d.orders.lines = []oms.SalesOrderLineItem{
		{Name: "Tea", Quantity: 3, TotalMinorUnits: 1000, TotalTaxMinorUnits: 83, TotalIncludesTax: true, VATCodeID: str("sales_low")},
		{Name: "Cake", Quantity: 2, TotalMinorUnits: 600, TotalTaxMinorUnits: 50, TotalIncludesTax: true, VATCodeID: str("sales_low")},
		// A charge stored without VAT on an order whose goods include it:
		// its VAT is added back.
		{Kind: oms.LineKindShipping, Quantity: 1, TotalMinorUnits: 500, TotalTaxMinorUnits: 45, VATCodeID: str("sales_low")},
	}

	inv, err := d.service(t).FromOrder(shopCtx(), "order-1")

	require.NoError(t, err)
	assert.True(t, inv.PricesIncludeTax)
	assert.Equal(t, lineOf("3 × Tea", 1000, 1000, "sales_low", 900), lineView(inv.Lines[0]))
	assert.Equal(t, lineOf("Cake", 2000, 300, "sales_low", 900), lineView(inv.Lines[1]))
	assert.Equal(t, int64(545), inv.Lines[2].UnitPriceMinor)
	assert.Equal(t, int64(1000+600+545), inv.Totals().Gross)
}
