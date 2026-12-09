package documents_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/documents"
	"github.com/adirkuhn/commerceos/domain/senders"
)

func TestSenderAs_companyProfileWithoutIdentity(t *testing.T) {
	assert.Equal(t, documents.SenderFrom(profile()), documents.SenderAs(profile(), nil))
}

func TestSenderAs_identity(t *testing.T) {
	id := &senders.Identity{Input: senders.Input{
		TradingName: "Example Outlet", Address: senders.Address{Street: "Voorbeeldstraat", HouseNumber: "2", PostalCode: "4321 BA", City: "Rotterdam"},
		Email: "outlet@example.com", ReplyTo: "help@example.com", IBAN: "NL02ABNA0123456789",
		Logo: &senders.Logo{ContentType: "image/png", Data: []byte("png")},
	}}

	s := documents.SenderAs(profile(), id)

	assert.Equal(t, "Example Outlet", s.Name)
	assert.Equal(t, "Example Shop B.V.", s.LegalName, "the same business")
	assert.Equal(t, []string{"Voorbeeldstraat 2", "4321 BA Rotterdam"}, s.Lines)
	assert.Equal(t, "outlet@example.com", s.Email)
	assert.Equal(t, "help@example.com", s.ReplyTo)
	assert.Equal(t, "NL02ABNA0123456789", s.IBAN)
	assert.Empty(t, s.BIC, "its own account, not the company's BIC")
	assert.Equal(t, "NL123456782B01", s.VATNumber)
	assert.Equal(t, "12345678", s.ChamberOfCommerce)
	assert.Equal(t, &documents.Logo{ContentType: "image/png", Data: []byte("png")}, s.Logo)
}

func TestSenderAs_paymentTextUsesTheIdentitysAccount(t *testing.T) {
	id := &senders.Identity{Input: senders.Input{TradingName: "Example Outlet", IBAN: "NL02ABNA0123456789", BankAccountName: "Example Outlet"}}
	d := documents.Document{Kind: documents.KindInvoice, Language: "en", Currency: "EUR", Payable: true, Sender: documents.SenderAs(profile(), id),
		Gross: 1000, Unpaid: 1000, PaymentReference: "RF18539007547034"}

	text := documents.FillPaymentText(d, "Pay to {iban} ({account_holder}) -- {company}")

	assert.Contains(t, text, "NL02ABNA0123456789")
	assert.Contains(t, text, "Example Outlet")
	assert.NotContains(t, text, "NL91")
}
