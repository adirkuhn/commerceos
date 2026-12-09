package invoices_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/senders"
)

func TestSetSender(t *testing.T) {
	outlet, empty := "s1", ""
	inv := invoices.Invoice{Status: invoices.Draft}
	require.NoError(t, inv.SetSender(&outlet))
	assert.Equal(t, &outlet, inv.SenderIdentityID)
	require.NoError(t, inv.SetSender(&empty))
	assert.Nil(t, inv.SenderIdentityID)

	issued := invoices.Invoice{Status: invoices.Issued}
	assert.ErrorIs(t, issued.SetSender(&outlet), senders.ErrFixed)
	assert.Nil(t, issued.SenderIdentityID)
}

func TestFixSender(t *testing.T) {
	outlet, market := "s1", "s2"

	draft := invoices.Invoice{Status: invoices.Draft}
	draft.FixSender(&market)
	assert.Equal(t, &market, draft.SenderIdentityID, "takes its workflow's")

	own := invoices.Invoice{Status: invoices.Draft, SenderIdentityID: &outlet}
	own.FixSender(&market)
	assert.Equal(t, &outlet, own.SenderIdentityID, "keeps its own pick")

	credits := "inv-1"
	note := invoices.Invoice{Status: invoices.Draft, CreditsInvoiceID: &credits}
	note.FixSender(&market)
	assert.Nil(t, note.SenderIdentityID, "a credit note goes out as its invoice did")
}

func TestCreditNote_goesOutAsItsInvoice(t *testing.T) {
	outlet := "s1"
	inv := invoices.Invoice{ID: "inv-1", Status: invoices.Issued, Number: "2026-0001", Currency: "EUR", SenderIdentityID: &outlet,
		Lines: []invoices.Line{{QuantityMilli: 1000, UnitPriceMinor: 1000}}}
	note, err := inv.CreditNote()
	require.NoError(t, err)
	require.NotNil(t, note.SenderIdentityID)
	assert.Equal(t, "s1", *note.SenderIdentityID)
	assert.NotSame(t, inv.SenderIdentityID, note.SenderIdentityID)
	assert.True(t, note.SenderFixed())
}
