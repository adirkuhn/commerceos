package documents_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appdocuments "github.com/adirkuhn/commerceos/application/documents"
	"github.com/adirkuhn/commerceos/application/oms"
	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/layouts"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/domain/quotes"
	"github.com/adirkuhn/commerceos/domain/senders"
	"github.com/adirkuhn/commerceos/domain/settings"
	"github.com/adirkuhn/commerceos/domain/vat"
)

type stubSenders map[string]*senders.Identity

func (s stubSenders) Get(_ context.Context, id string) (*senders.Identity, error) {
	if i, ok := s[id]; ok {
		return i, nil
	}
	return nil, senders.ErrNotFound
}

var (
	logoPNG    = []byte("\x89PNG\r\n\x1a\nlogo")
	archived   = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	identities = stubSenders{
		"s-outlet": {ID: "s-outlet", Input: senders.Input{TradingName: "Example Outlet", Email: "outlet@example.com", ReplyTo: "help@example.com",
			IBAN: "NL02ABNA0123456789", Address: senders.Address{Street: "Voorbeeldstraat", HouseNumber: "2", PostalCode: "4321 BA", City: "Rotterdam"},
			Logo: &senders.Logo{ContentType: "image/png", Data: logoPNG}}},
		"s-market": {ID: "s-market", ArchivedAt: &archived, Input: senders.Input{TradingName: "Example Market"}},
	}
	// The default workflow sends as Example Market; Trade as the company.
	sendingWorkflows = stubWorkflows{
		{ID: "wf-std", Name: "Standard", IsDefault: true, SenderIdentityID: ptr("s-market")},
		{ID: "wf-trade", Name: "Trade"},
	}
)

// senderFixture has the invoices given, the sending workflows and the
// identities.
func senderFixture(t *testing.T, invs stubInvoices, change ...func(*appdocuments.Deps)) fixture {
	return setup(t, append([]func(*appdocuments.Deps){func(d *appdocuments.Deps) {
		d.Senders, d.Workflows, d.Numbers = identities, sendingWorkflows, stubNumbers{}
		if invs != nil {
			d.Invoices = invs
		}
	}}, change...)...)
}

func issuedAs(id *string, workflowID *string) *invoices.Invoice {
	day := time.Date(2026, 11, 27, 0, 0, 0, 0, time.UTC)
	return &invoices.Invoice{ID: "inv-s", Number: "2026-0011", Status: invoices.Issued, Language: "en", IssueDate: &day, DueDate: &day,
		Currency: "EUR", WorkflowID: workflowID, SenderIdentityID: id, BillTo: invoices.BillTo{Name: "Jan Voorbeeld", Email: "billing@example.com"},
		Lines: []invoices.Line{{Description: "Coffee", QuantityMilli: 1000, UnitPriceMinor: 1000, VATRateBasisPoints: 2100}}}
}

func TestInvoicePDF_printsAsItsSenderIdentity(t *testing.T) {
	f := senderFixture(t, stubInvoices{"inv-s": issuedAs(ptr("s-outlet"), nil)})

	_, err := f.svc.InvoicePDF(context.Background(), "inv-s")

	require.NoError(t, err)
	s := f.r.doc.Sender
	assert.Equal(t, "Example Outlet", s.Name)
	assert.Equal(t, "Example Shop B.V.", s.LegalName, "the same business")
	assert.Equal(t, []string{"Voorbeeldstraat 2", "4321 BA Rotterdam"}, s.Lines)
	assert.Equal(t, "NL02ABNA0123456789", s.IBAN)
	assert.Equal(t, ptr("s-outlet"), f.r.doc.SenderIdentityID)
	require.NotNil(t, f.r.layout.Logo)
	assert.Equal(t, &layouts.Logo{ContentType: "image/png", Data: logoPNG}, f.r.layout.Logo, "its logo in the layout's place")
	assert.Equal(t, "l-invoice", f.r.layout.ID, "still its own layout")
}

func TestInvoicePDF_anIssuedInvoiceWithoutOneIsTheCompanys(t *testing.T) {
	f := senderFixture(t, stubInvoices{"inv-s": issuedAs(nil, nil)})

	_, err := f.svc.InvoicePDF(context.Background(), "inv-s")

	require.NoError(t, err)
	assert.Equal(t, "Example Shop B.V.", f.r.doc.Sender.Name, "its workflow's identity was fixed when issued; none means the company")
	assert.Nil(t, f.r.doc.SenderIdentityID)
	assert.Nil(t, f.r.layout.Logo)
}

func TestInvoicePDF_aDraftFollowsItsWorkflow(t *testing.T) {
	draft := issuedAs(nil, nil)
	draft.Status, draft.Number = invoices.Draft, ""
	f := senderFixture(t, stubInvoices{"inv-s": draft})
	_, err := f.svc.InvoicePDF(context.Background(), "inv-s")
	require.NoError(t, err)
	assert.Equal(t, "Example Market", f.r.doc.Sender.Name, "the default workflow's, archived or not")

	trade := issuedAs(nil, ptr("wf-trade"))
	trade.Status, trade.Number = invoices.Draft, ""
	f = senderFixture(t, stubInvoices{"inv-s": trade})
	_, err = f.svc.InvoicePDF(context.Background(), "inv-s")
	require.NoError(t, err)
	assert.Equal(t, "Example Shop B.V.", f.r.doc.Sender.Name)
}

func TestInvoicePayment_namesTheIdentitysAccount(t *testing.T) {
	draft := issuedAs(ptr("s-outlet"), nil)
	draft.Status, draft.Number = invoices.Draft, ""
	f := senderFixture(t, stubInvoices{"inv-s": draft})

	got, err := f.svc.InvoicePayment(context.Background(), "inv-s")

	require.NoError(t, err)
	assert.Contains(t, got.Text, "NL02ABNA0123456789")
	assert.NotContains(t, got.Text, "NL91ABNA0417164300")
}

func TestSendInvoiceByItself_goesOutAsItsSender(t *testing.T) {
	f := senderFixture(t, stubInvoices{"inv-s": issuedAs(ptr("s-outlet"), nil)})

	require.NoError(t, f.svc.SendInvoiceByItself(context.Background(), "inv-s"))

	require.Len(t, f.mail.sent, 1)
	msg := f.mail.sent[0]
	assert.Equal(t, "Example Outlet", msg.FromName)
	assert.Equal(t, "outlet@example.com", msg.FromAddress)
	assert.Equal(t, "help@example.com", msg.ReplyTo)
}

func TestSendInvoiceByItself_theCompanyWithoutOne(t *testing.T) {
	f := senderFixture(t, stubInvoices{"inv-s": issuedAs(nil, nil)})

	require.NoError(t, f.svc.SendInvoiceByItself(context.Background(), "inv-s"))

	msg := f.mail.sent[0]
	assert.Equal(t, "Example Shop B.V.", msg.FromName)
	assert.Empty(t, msg.FromAddress, "the company has no email of its own here: the connection's")
	assert.Empty(t, msg.ReplyTo)
}

// sellerBook records the seller an e-invoice names.
type sellerBook struct{ seller *settings.CompanyProfile }

func (b *sellerBook) Write(inv invoices.Invoice, seller settings.CompanyProfile, _ []vat.Code, pdf *appdocuments.File) (*appdocuments.File, error) {
	b.seller = &seller
	return &appdocuments.File{Name: "invoice-" + inv.Number + ".xml", Data: pdf.Data}, nil
}

func TestInvoiceUBL_namesTheSellerAsItWentOut(t *testing.T) {
	book := &sellerBook{}
	f := senderFixture(t, stubInvoices{"inv-s": issuedAs(ptr("s-outlet"), nil)}, func(d *appdocuments.Deps) { d.EInvoice = book })

	_, err := f.svc.InvoiceUBL(context.Background(), "inv-s")

	require.NoError(t, err)
	require.NotNil(t, book.seller)
	assert.Equal(t, "Example Outlet", book.seller.TradingName)
	assert.Equal(t, "Example Shop B.V.", book.seller.LegalName)
	assert.Equal(t, "NL02ABNA0123456789", book.seller.IBAN)
}

func TestQuotePDF_senders(t *testing.T) {
	day := time.Date(2026, 11, 27, 0, 0, 0, 0, time.UTC)
	f := senderFixture(t, nil, func(d *appdocuments.Deps) {
		d.Quotes = stubQuotes{
			"q-draft": {ID: "q-draft", QuoteDate: day},
			"q-final": {ID: "q-final", Number: 8, QuoteDate: day},
			"q-own":   {ID: "q-own", Number: 9, QuoteDate: day, SenderIdentityID: ptr("s-outlet")},
		}
	})

	for id, want := range map[string]string{"q-draft": "Example Market", "q-final": "Example Shop B.V.", "q-own": "Example Outlet"} {
		_, err := f.svc.QuotePDF(context.Background(), id)
		require.NoError(t, err)
		assert.Equal(t, want, f.r.doc.Sender.Name, id)
	}
}

func TestQuotePDF_followsTheCustomersWorkflow(t *testing.T) {
	day := time.Date(2026, 11, 27, 0, 0, 0, 0, time.UTC)
	f := senderFixture(t, nil, func(d *appdocuments.Deps) {
		d.Quotes = stubQuotes{"q-draft": {ID: "q-draft", QuoteDate: day, Customer: &quotes.CustomerRef{ID: "c-trade"}}}
		d.Customers = stubCustomers{"c-trade": {ID: "c-trade", Invoicing: customersDomain.Invoicing{WorkflowID: ptr("wf-trade")}}}
	})

	_, err := f.svc.QuotePDF(context.Background(), "q-draft")

	require.NoError(t, err)
	assert.Equal(t, "Example Shop B.V.", f.r.doc.Sender.Name)
}

func TestOrderPDF_senders(t *testing.T) {
	day := time.Date(2026, 11, 27, 0, 0, 0, 0, time.UTC)
	order := func(id *string) *oms.GetSalesOrderResult {
		return &oms.GetSalesOrderResult{SalesOrder: omsDomain.SalesOrder{ID: "so-2", Number: "CO-1002", OccurredAt: day, CurrencyCode: "EUR",
			SenderIdentityID: id}}
	}
	f := senderFixture(t, nil, func(d *appdocuments.Deps) {
		d.Orders = stubOrders{"so-2": order(nil), "so-3": order(ptr("s-outlet"))}
	})

	_, err := f.svc.OrderPDF(context.Background(), "so-2")
	require.NoError(t, err)
	assert.Equal(t, "Example Market", f.r.doc.Sender.Name, "its workflow's")
	_, err = f.svc.OrderPDF(context.Background(), "so-3")
	require.NoError(t, err)
	assert.Equal(t, "Example Outlet", f.r.doc.Sender.Name)
}

func TestInvoicePDF_unknownIdentity(t *testing.T) {
	f := senderFixture(t, stubInvoices{"inv-s": issuedAs(ptr("s-gone"), nil)})

	_, err := f.svc.InvoicePDF(context.Background(), "inv-s")

	assert.ErrorIs(t, err, senders.ErrNotFound)
}
