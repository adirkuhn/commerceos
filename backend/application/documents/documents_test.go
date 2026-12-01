package documents_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	appdocuments "github.com/adirkuhn/commerceos/application/documents"
	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	appoms "github.com/adirkuhn/commerceos/application/oms"
	apppms "github.com/adirkuhn/commerceos/application/pms"
	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	"github.com/adirkuhn/commerceos/domain/documents"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/layouts"
	"github.com/adirkuhn/commerceos/domain/locale"
	"github.com/adirkuhn/commerceos/domain/messaging"
	"github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/domain/quotes"
	"github.com/adirkuhn/commerceos/domain/settings"
	"github.com/adirkuhn/commerceos/domain/vat"
)

func mockDB(t *testing.T) *gorm.DB {
	t.Helper()
	conn, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { conn.Close() })
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: conn}), &gorm.Config{})
	require.NoError(t, err)
	mock.MatchExpectationsInOrder(false)
	mock.ExpectBegin()
	mock.ExpectExec(`SELECT set_config`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectCommit()
	return db
}

type stubInvoices map[string]*invoices.Invoice

func (s stubInvoices) Get(_ context.Context, id string) (*invoices.Invoice, error) {
	if inv, ok := s[id]; ok {
		return inv, nil
	}
	return nil, invoices.ErrNotFound
}

type stubQuotes map[string]*quotes.Quote

func (s stubQuotes) Execute(_ context.Context, id string) (*quotes.Quote, error) {
	if q, ok := s[id]; ok {
		return q, nil
	}
	return nil, quotes.ErrQuoteNotFound
}

type stubOrders map[string]*appoms.GetSalesOrderResult

func (s stubOrders) Execute(_ context.Context, id string) (*appoms.GetSalesOrderResult, error) {
	if o, ok := s[id]; ok {
		return o, nil
	}
	return nil, oms.ErrSalesOrderNotFound
}

type stubCatalog []apppms.PriceListRow

func (s stubCatalog) Execute(context.Context, apppms.ListPriceListInput) (*apppms.ListPriceListResult, error) {
	return &apppms.ListPriceListResult{Rows: s}, nil
}

type stubCodes []vat.Code

func (s stubCodes) Execute(context.Context) ([]vat.Code, error) { return s, nil }

type stubCustomers map[string]*customersDomain.Customer

func (s stubCustomers) Execute(_ context.Context, id string) (*customersDomain.Customer, error) {
	return s[id], nil
}

type stubCompany struct{}

func (stubCompany) Execute(context.Context) (*settings.CompanyProfile, error) {
	return &settings.CompanyProfile{LegalName: "Example Shop B.V.", IBAN: "NL91ABNA0417164300"}, nil
}

type stubShop struct{}

func (stubShop) Execute(context.Context) (*settings.TenantSettings, error) {
	return &settings.TenantSettings{Language: locale.Locale("nl"), DefaultCurrency: "EUR"}, nil
}

type stubLayouts []layouts.Layout

func (s stubLayouts) List(context.Context) ([]layouts.Layout, error) { return s, nil }

// renderer records what it was asked to draw.
type renderer struct {
	doc    documents.Document
	layout layouts.Layout
}

func (r *renderer) Render(d documents.Document, l layouts.Layout) ([]byte, error) {
	r.doc, r.layout = d, l
	return []byte("%PDF-test"), nil
}
func (r *renderer) Filename(d documents.Document) string { return string(d.Kind) + "-" + d.Number + ".pdf" }
func (r *renderer) RenderPNG(d documents.Document, l layouts.Layout) ([]byte, error) {
	r.doc, r.layout = d, l
	return []byte("\x89PNG-test"), nil
}

type mailer struct {
	sent []messaging.Message
	err  error
}

func (m *mailer) Send(_ context.Context, msg messaging.Message) error {
	m.sent = append(m.sent, msg)
	return m.err
}

type fixture struct {
	svc    *appdocuments.Service
	r      *renderer
	mail   *mailer
	outbox *eventrecordtest.Outbox
}

// setup is the service on sample data; change adjusts its dependencies.
func setup(t *testing.T, change ...func(*appdocuments.Deps)) fixture {
	day := time.Date(2026, 11, 27, 0, 0, 0, 0, time.UTC)
	f := fixture{r: &renderer{}, mail: &mailer{}, outbox: &eventrecordtest.Outbox{}}
	deps := appdocuments.Deps{
		DB: mockDB(t),
		Invoices: stubInvoices{
			"inv-1":   {ID: "inv-1", Number: "2026-0001", Status: invoices.Issued, Language: "nl", IssueDate: &day, Currency: "EUR", BillTo: invoices.BillTo{Name: "Jan Voorbeeld", Email: "billing@example.com"}},
			"ext-1":   {ID: "ext-1", External: true, Number: "2026-0001", Status: invoices.Issued, Language: "nl", IssueDate: &day, Currency: "EUR", BillTo: invoices.BillTo{Name: "Jan Voorbeeld", Email: "billing@example.com"}},
			"inv-dft": {ID: "inv-dft", Status: invoices.Draft},
		},
		Quotes: stubQuotes{
			"q-7": {ID: "q-7", Number: 7, QuoteDate: day, Customer: &quotes.CustomerRef{ID: "c-1"}, CurrencyCode: "EUR", Lines: []quotes.Line{
				{ProductID: "p-1", SKUID: "s-1", Quantity: 2, UnitPriceMinorUnits: 1210},
				{Description: "Installation", VATCodeID: ptr("v9"), Quantity: 1, UnitPriceMinorUnits: 5000},
			}},
			"q-draft": {ID: "q-draft", QuoteDate: day},
		},
		Orders: stubOrders{"so-1": {SalesOrder: oms.SalesOrder{ID: "so-1", Number: "CO-1001", CustomerID: ptr("c-1"), OccurredAt: day, CurrencyCode: "EUR",
			TotalMinorUnits: 1210, TaxTotalMinorUnits: 210},
			LineItems: []oms.SalesOrderLineItem{{Name: "Coffee beans", Quantity: 1, PriceMinorUnits: 1210, TotalMinorUnits: 1210, TotalTaxMinorUnits: 210, TotalIncludesTax: true}}}},
		Catalog:  stubCatalog{{ProductID: "p-1", SKUID: "s-1", ProductName: "Feijão", VariantName: "1 kg", TaxRateBasisPoints: 900}},
		VATCodes: stubCodes{{ID: "v9", RateBasisPoints: 900}, {ID: "v21", RateBasisPoints: 2100}},
		Customers: stubCustomers{"c-1": {ID: "c-1", FirstName: "Jan", LastName: "Voorbeeld",
			Billing:   customersDomain.Address{Company: "Beispiel GmbH", FirstName: "Jan", LastName: "Voorbeeld", Address1: "Marktplatz 2", Postcode: "10115", City: "Berlin"},
			Invoicing: customersDomain.Invoicing{Language: "pt-BR"}}},
		Company: stubCompany{}, Shop: stubShop{},
		Layouts: stubLayouts{{ID: "l-order", Kind: layouts.KindOrder, IsDefault: true}, {ID: "l-invoice", Kind: layouts.KindInvoice, IsDefault: true},
			{ID: "l-invoice-2", Kind: layouts.KindInvoice}},
		Renderer: f.r, Mailer: f.mail, Outbox: f.outbox,
	}
	for _, c := range change {
		c(&deps)
	}
	f.svc = appdocuments.NewService(deps)
	return f
}

func ptr(s string) *string { return &s }

func TestInvoicePDF_inTheInvoicesLayout(t *testing.T) {
	f := setup(t)

	file, err := f.svc.InvoicePDF(context.Background(), "inv-1")

	require.NoError(t, err)
	assert.Equal(t, "invoice-2026-0001.pdf", file.Name)
	assert.Equal(t, []byte("%PDF-test"), file.Data)
	assert.Equal(t, "l-invoice", f.r.layout.ID, "none picked: the invoices' default")
	assert.Equal(t, "Example Shop B.V.", f.r.doc.Sender.Name)
	assert.Equal(t, "nl", f.r.doc.Language)
}

func TestInvoicePDF_inTheLayoutPickedForIt(t *testing.T) {
	f := setup(t, func(d *appdocuments.Deps) {
		inv := *d.Invoices.(stubInvoices)["inv-1"]
		inv.LayoutID = ptr("l-invoice-2")
		d.Invoices.(stubInvoices)["inv-1"] = &inv
	})

	_, err := f.svc.InvoicePDF(context.Background(), "inv-1")

	require.NoError(t, err)
	assert.Equal(t, "l-invoice-2", f.r.layout.ID)
}

func TestQuotePDF_namesItsLinesAndAddressesTheCustomer(t *testing.T) {
	f := setup(t)

	_, err := f.svc.QuotePDF(context.Background(), "q-7")

	require.NoError(t, err)
	d := f.r.doc
	assert.Equal(t, "Q-0007", d.Number)
	assert.Equal(t, "pt-BR", d.Language, "the customer's document language")
	assert.Empty(t, f.r.layout.ID, "quotes have no layout of their own: the standard one")
	assert.Equal(t, layouts.Standard(layouts.KindQuote), f.r.layout)
	assert.Equal(t, documents.Party{Name: "Beispiel GmbH", Lines: []string{"Jan Voorbeeld", "Marktplatz 2", "10115 Berlin"}}, d.Recipient)
	require.Len(t, d.Lines, 2)
	assert.Equal(t, documents.Line{Description: "Feijão — 1 kg", QuantityMilli: 2000, UnitPriceMinor: 1210, VATRateBasisPoints: 900, AmountMinor: 2420}, d.Lines[0])
	assert.Equal(t, "Installation", d.Lines[1].Description)
	assert.Equal(t, 900, d.Lines[1].VATRateBasisPoints)
}

func TestSendInvoice_emailsThePDF(t *testing.T) {
	f := setup(t)

	err := f.svc.SendInvoice(context.Background(), "inv-1", appdocuments.SendInput{To: "jan@example.com", Subject: " Factuur 2026-0001 ",
		Message: "Beste Jan,\n\nHierbij de factuur.\nGroet <shop>"})

	require.NoError(t, err)
	require.Len(t, f.mail.sent, 1)
	m := f.mail.sent[0]
	assert.Equal(t, messaging.ChannelEmail, m.Channel)
	assert.Equal(t, "jan@example.com", m.To)
	assert.Equal(t, "Factuur 2026-0001", m.Subject)
	assert.Equal(t, "<p>Beste Jan,</p><p>Hierbij de factuur.<br>Groet &lt;shop&gt;</p>", m.HTMLBody)
	assert.Equal(t, []messaging.Attachment{{Filename: "invoice-2026-0001.pdf", ContentType: "application/pdf", Data: []byte("%PDF-test")}}, m.Attachments)
	e, err := f.outbox.Only()
	require.NoError(t, err)
	assert.Equal(t, "invoices.invoice.sent", e.Subject)
	assert.Equal(t, map[string]any{"number": "2026-0001"}, e.Data(), "who it went to is not recorded")
}

func TestSend_refused(t *testing.T) {
	cases := map[string]struct {
		send func(f fixture) error
		want error
	}{
		"bad address": {func(f fixture) error {
			return f.svc.SendInvoice(context.Background(), "inv-1", appdocuments.SendInput{To: "jan@", Subject: "x"})
		}, appdocuments.ErrInvalidRecipient},
		"two addresses": {func(f fixture) error {
			return f.svc.SendInvoice(context.Background(), "inv-1", appdocuments.SendInput{To: "a@example.com, b@example.com", Subject: "x"})
		}, appdocuments.ErrInvalidRecipient},
		"no subject": {func(f fixture) error {
			return f.svc.SendInvoice(context.Background(), "inv-1", appdocuments.SendInput{To: "jan@example.com", Subject: " "})
		}, appdocuments.ErrSubjectRequired},
		"draft invoice": {func(f fixture) error {
			return f.svc.SendInvoice(context.Background(), "inv-dft", appdocuments.SendInput{To: "jan@example.com", Subject: "x"})
		}, invoices.ErrNotIssued},
		"draft quote": {func(f fixture) error {
			return f.svc.SendQuote(context.Background(), "q-draft", appdocuments.SendInput{To: "jan@example.com", Subject: "x"})
		}, quotes.ErrQuoteIsDraft},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			f := setup(t)
			assert.ErrorIs(t, tc.send(f), tc.want)
			assert.Empty(t, f.mail.sent)
			assert.Empty(t, f.outbox.Events)
		})
	}
}

func TestSend_aFailedEmailIsNotRecorded(t *testing.T) {
	f := setup(t)
	f.mail.err = errors.New("smtp down")

	err := f.svc.SendQuote(context.Background(), "q-7", appdocuments.SendInput{To: "jan@example.com", Subject: "Offerte Q-0007"})

	assert.ErrorContains(t, err, "smtp down")
	assert.Empty(t, f.outbox.Events)
}

func TestPreview_aSampleInvoiceInTheShopsLanguage(t *testing.T) {
	f := setup(t)

	file, err := f.svc.Preview(context.Background(), layouts.KindInvoice, layouts.Presets()[1])

	require.NoError(t, err)
	assert.NotEmpty(t, file.Data)
	assert.Equal(t, documents.KindInvoice, f.r.doc.Kind)
	assert.True(t, f.r.doc.Payable)
	assert.Equal(t, "nl", f.r.doc.Language)
	assert.Equal(t, "Voorbeeldproduct", f.r.doc.Lines[0].Description)
	assert.Equal(t, layouts.StyleModern, f.r.layout.Style)

	_, err = f.svc.Preview(context.Background(), layouts.KindInvoice, layouts.Input{})
	assert.ErrorIs(t, err, layouts.ErrInvalidStyle)
	_, err = f.svc.Preview(context.Background(), "receipt", layouts.Presets()[0])
	assert.ErrorIs(t, err, layouts.ErrInvalidKind)
}

func TestPreview_aSampleOfTheLayoutsKind(t *testing.T) {
	f := setup(t)

	_, err := f.svc.Preview(context.Background(), layouts.KindQuote, layouts.Presets()[0])
	require.NoError(t, err)
	assert.Equal(t, documents.KindQuote, f.r.doc.Kind)
	assert.NotNil(t, f.r.doc.ValidUntil)
	assert.Nil(t, f.r.doc.DueDate)
	assert.False(t, f.r.doc.Payable)
	assert.Equal(t, layouts.KindQuote, f.r.layout.Kind)

	_, err = f.svc.Preview(context.Background(), layouts.KindOrder, layouts.Presets()[0])
	require.NoError(t, err)
	assert.Equal(t, documents.KindOrder, f.r.doc.Kind)
	assert.False(t, f.r.doc.Payable)
}

func TestOrderPDF_theConfirmationInTheCustomersLanguage(t *testing.T) {
	f := setup(t)

	file, err := f.svc.OrderPDF(context.Background(), "so-1")

	require.NoError(t, err)
	assert.Equal(t, "order-CO-1001.pdf", file.Name)
	assert.Equal(t, documents.KindOrder, f.r.doc.Kind)
	assert.Equal(t, "pt-BR", f.r.doc.Language)
	assert.Equal(t, 2100, f.r.doc.Lines[0].VATRateBasisPoints)
	assert.Equal(t, "l-order", f.r.layout.ID, "the orders' layout, not the invoices'")
}

func TestSendOrder(t *testing.T) {
	f := setup(t)

	require.NoError(t, f.svc.SendOrder(context.Background(), "so-1", appdocuments.SendInput{To: "jan@example.com", Subject: "Orderbevestiging CO-1001"}))

	require.Len(t, f.mail.sent, 1)
	assert.Equal(t, "order-CO-1001.pdf", f.mail.sent[0].Attachments[0].Filename)
	e, err := f.outbox.Only()
	require.NoError(t, err)
	assert.Equal(t, "oms.sales_order.sent", e.Subject)
	assert.ErrorIs(t, f.svc.SendOrder(context.Background(), "nope", appdocuments.SendInput{To: "jan@example.com", Subject: "x"}), oms.ErrSalesOrderNotFound)
}

func TestExternalInvoices_areNotPrintedOrSentHere(t *testing.T) {
	f := setup(t)

	_, err := f.svc.InvoicePDF(context.Background(), "ext-1")
	assert.ErrorIs(t, err, invoices.ErrExternalNotHere)
	err = f.svc.SendInvoice(context.Background(), "ext-1", appdocuments.SendInput{To: "jan@example.com", Subject: "x"})
	assert.ErrorIs(t, err, invoices.ErrExternalNotHere)
	assert.ErrorIs(t, f.svc.SendInvoiceByItself(context.Background(), "ext-1"), invoices.ErrExternalNotHere)
}

func TestPreviewImage_theSampleAsAPicture(t *testing.T) {
	f := setup(t)
	in := layouts.Presets()[1]
	in.HidePaymentText = true

	file, err := f.svc.PreviewImage(context.Background(), layouts.KindInvoice, in)

	require.NoError(t, err)
	assert.Equal(t, []byte("\x89PNG-test"), file.Data)
	assert.Equal(t, "preview.png", file.Name)
	assert.True(t, f.r.layout.HidePaymentText)
	assert.Equal(t, "Voorbeeldproduct", f.r.doc.Lines[0].Description)

	_, err = f.svc.PreviewImage(context.Background(), layouts.KindInvoice, layouts.Input{})
	assert.ErrorIs(t, err, layouts.ErrInvalidStyle)
}
