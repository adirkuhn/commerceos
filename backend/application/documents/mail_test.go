package documents_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/invoices"
)

func TestSendInvoiceByItself_toTheBillingAddressInTheInvoiceLanguage(t *testing.T) {
	f := setup(t)

	require.NoError(t, f.svc.SendInvoiceByItself(context.Background(), "inv-1"))

	require.Len(t, f.mail.sent, 1)
	m := f.mail.sent[0]
	assert.Equal(t, "billing@example.com", m.To)
	assert.Equal(t, "Factuur 2026-0001 van Example Shop B.V.", m.Subject)
	assert.Contains(t, m.HTMLBody, "In de bijlage vind je factuur 2026-0001 van EUR 0,00.")
	assert.Len(t, m.Attachments, 1)
	assert.ErrorIs(t, f.svc.SendInvoiceByItself(context.Background(), "inv-dft"), invoices.ErrNotIssued)
}
