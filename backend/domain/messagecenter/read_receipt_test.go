package messagecenter_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	mc "github.com/adirkuhn/commerceos/domain/messagecenter"
)

func TestAsksReadReceipt_customerEmailsOnly(t *testing.T) {
	asks := map[mc.SentEmailSource]bool{
		mc.SentEmailSourceInvoice: true, mc.SentEmailSourceQuote: true, mc.SentEmailSourceOrder: true,
	}
	for _, s := range []mc.SentEmailSource{mc.SentEmailSourceAutomation, mc.SentEmailSourceNotification, mc.SentEmailSourceSignInLink,
		mc.SentEmailSourceNewsletter, mc.SentEmailSourceSupplierIssues, mc.SentEmailSourceInvoice, mc.SentEmailSourceQuote, mc.SentEmailSourceOrder,
		mc.SentEmailSourcePaymentReminder, mc.SentEmailSourceSignedQuote, mc.SentEmailSourceOrderUpdate, mc.SentEmailSourceWhatsAppBot} {
		assert.Equal(t, asks[s], s.AsksReadReceipt(false), "%s to someone else", s)
		want := asks[s] || s == mc.SentEmailSourceAutomation
		assert.Equal(t, want, s.AsksReadReceipt(true), "%s to the customer", s)
	}
}

func TestReadReceiptSettings_defaultAsks(t *testing.T) {
	s := mc.DefaultReadReceiptSettings()
	assert.True(t, s.Ask)
	assert.Empty(t, s.Address)
}

func TestReadReceiptSettings_ReceiptTo(t *testing.T) {
	on := mc.ReadReceiptSettings{Ask: true}
	assert.Equal(t, "shop@example.com", on.ReceiptTo(true, "shop@example.com"), "the sender's address by default")
	assert.Empty(t, on.ReceiptTo(false, "shop@example.com"), "a kind that does not ask")
	assert.Empty(t, on.ReceiptTo(true, ""), "no address to send it to")

	other := mc.ReadReceiptSettings{Ask: true, Address: "receipts@example.com"}
	assert.Equal(t, "receipts@example.com", other.ReceiptTo(true, "shop@example.com"))

	off := mc.ReadReceiptSettings{Ask: false, Address: "receipts@example.com"}
	assert.Empty(t, off.ReceiptTo(true, "shop@example.com"), "switched off")
}

func TestReadReceiptSettings_Validate(t *testing.T) {
	assert.NoError(t, mc.ReadReceiptSettings{Ask: true}.Validate())
	assert.NoError(t, mc.ReadReceiptSettings{Address: "receipts@example.com"}.Validate())
	for _, bad := range []string{"receipts", "Shop <receipts@example.com>", "a@b.c, d@e.f", "a@example.com\r\nBcc: x@example.com"} {
		assert.ErrorIs(t, mc.ReadReceiptSettings{Address: bad}.Validate(), mc.ErrReadReceiptAddress, bad)
	}
}

func TestReadReceiptSettings_Normalized(t *testing.T) {
	assert.Equal(t, "receipts@example.com", mc.ReadReceiptSettings{Address: "  receipts@example.com "}.Normalized().Address)
}

func TestReadReceipt_Displayed(t *testing.T) {
	assert.True(t, mc.ReadReceipt{Disposition: "displayed"}.Displayed())
	assert.True(t, mc.ReadReceipt{Disposition: "Displayed"}.Displayed())
	for _, d := range []string{"deleted", "dispatched", "processed", "", "denied"} {
		assert.False(t, mc.ReadReceipt{Disposition: d}.Displayed(), d)
	}
}

func TestReadReceipt_IsFrom(t *testing.T) {
	r := mc.ReadReceipt{FinalRecipient: "Anna@Example.com"}
	assert.True(t, r.IsFrom("anna@example.com"))
	assert.False(t, r.IsFrom("bob@example.com"))

	forwarded := mc.ReadReceipt{FinalRecipient: "anna@mail.example.org", OriginalRecipient: "anna@example.com"}
	assert.True(t, forwarded.IsFrom("anna@example.com"), "the address it was sent to")
	assert.True(t, forwarded.IsFrom("anna@mail.example.org"))
	assert.False(t, forwarded.IsFrom(""))
}
