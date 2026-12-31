package messagecenter_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appmc "github.com/adirkuhn/commerceos/application/messagecenter"
	"github.com/adirkuhn/commerceos/domain/locale"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

func composer(t *testing.T, templates *stubMessageTemplateRepo) *appmc.ComposeDocumentEmailUseCase {
	t.Helper()
	profile := fixedProfile{p: &settingsDomain.CompanyProfile{TradingName: "Loja Exemplo", Email: "oi@loja.example"}}
	return appmc.NewComposeDocumentEmailUseCase(newMockGormDB(t, 1), templates, profile, dutchSettings()).
		WithEmailLook(fixedLook{mcDomain.EmailLook{Color: "#00a86b"}})
}

var paidOrderValues = map[string]any{"order_number": "4512", "customer_first_name": "Ana", "invoice_number": "2026-0042"}

func ctxOf() context.Context { return tenant.AsTenant(context.Background(), "tenant-1") }

// #409: an invoice email is the shop's Message Center template, in the
// invoice's language, in the shop's look.
func TestComposeDocumentEmail_FromTheShopsTemplate(t *testing.T) {
	shop, _ := mcDomain.DefaultTemplateFor(mcDomain.DefaultInvoicePaid, locale.Dutch)
	own := shop.Template
	own.Subject = "Je factuur, bestelling {{order_number}}"
	templates := &stubMessageTemplateRepo{all: []mcDomain.MessageTemplate{{DefaultKey: mcDomain.DefaultOrderStatus, Subject: "other"}, own}}

	nl, err := composer(t, templates).Template(ctxOf(), mcDomain.DefaultInvoicePaid, locale.Dutch, paidOrderValues)
	require.NoError(t, err)
	assert.Equal(t, "Je factuur, bestelling 4512", nl.Subject, "the shop's own words")
	assert.Contains(t, nl.HTML, "#00a86b", "the shop's look")
	assert.Contains(t, nl.HTML, "Loja Exemplo")
	assert.Contains(t, nl.Text, "Hoi Ana,")

	pt, err := composer(t, templates).Template(ctxOf(), mcDomain.DefaultInvoicePaid, locale.Portuguese, paidOrderValues)
	require.NoError(t, err)
	assert.Equal(t, "Fatura do seu pedido #4512", pt.Subject, "the invoice's language: the template's translation")
	assert.Equal(t, locale.Portuguese, pt.Language)
}

func TestComposeDocumentEmail_BuiltInWhenTheShopHasNone(t *testing.T) {
	out, err := composer(t, &stubMessageTemplateRepo{}).Template(ctxOf(), mcDomain.DefaultInvoicePaid, locale.English, paidOrderValues)
	require.NoError(t, err)
	assert.Equal(t, "Invoice for your order #4512", out.Subject)
	assert.Contains(t, out.Text, "Hi Ana,")
}

// #409: no language given (a supplier's email) is the shop's.
func TestComposeDocumentEmail_NoLanguageIsTheShops(t *testing.T) {
	out, err := composer(t, &stubMessageTemplateRepo{}).Template(ctxOf(), mcDomain.DefaultInvoicePaid, "", paidOrderValues)
	require.NoError(t, err)
	assert.Equal(t, "Factuur voor je bestelling #4512", out.Subject, "the shop speaks Dutch")
	assert.Equal(t, locale.Dutch, out.Language)
}

func TestComposeDocumentEmail_UnknownKey(t *testing.T) {
	_, err := composer(t, &stubMessageTemplateRepo{}).Template(ctxOf(), mcDomain.DefaultOrderStatus, locale.English, nil)
	assert.ErrorIs(t, err, mcDomain.ErrTemplateNotFound)
}

// A text written by hand (a workflow's own, or one changed when sending)
// goes in the shop's frame, as written.
func TestComposeDocumentEmail_Written(t *testing.T) {
	out, err := composer(t, &stubMessageTemplateRepo{}).Written(ctxOf(), "Factuur 2026-0042", "Hallo,\n\nIn de bijlage {{x}}.")
	require.NoError(t, err)
	assert.Equal(t, "Factuur 2026-0042", out.Subject)
	assert.Equal(t, "Hallo,\n\nIn de bijlage {{x}}.", out.Text)
	assert.Contains(t, out.HTML, "In de bijlage {{x}}.")
	assert.Contains(t, out.HTML, "#00a86b")
	assert.Contains(t, out.HTML, "Loja Exemplo")
}
