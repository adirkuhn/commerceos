package documents_test

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appdocuments "github.com/adirkuhn/commerceos/application/documents"
	"github.com/adirkuhn/commerceos/domain/docsend"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
	"github.com/adirkuhn/commerceos/domain/workflows"
)

// #409 phase 2: a quote goes with the Message Center's template, greeting
// the customer by first name.
func TestDocumentEmail_aQuoteGoesWithItsTemplate(t *testing.T) {
	emails := &builtInEmails{}
	f := setup(t, func(d *appdocuments.Deps) { d.QuoteSends, d.DB, d.Emails = newMemSends(), txDB(t, 2), emails })

	e, err := f.svc.DocumentEmail(context.Background(), appdocuments.SendQuote, "q-7")

	require.NoError(t, err)
	assert.Equal(t, mcDomain.DefaultQuote, e.TemplateKey)
	assert.Equal(t, "Orçamento Q-0007 de Example Shop B.V.", e.Subject)
	assert.Contains(t, e.Body, "Olá Jan,")

	_, err = f.svc.SendDocument(context.Background(), appdocuments.SendQuote, "q-7", docsend.Request{Method: docsend.Email,
		Recipients: []string{"a@example.com"}, Subject: e.Subject, Body: e.Body})

	require.NoError(t, err)
	m := f.mail.sent[0]
	assert.Contains(t, m.HTMLBody, `<table role="presentation"`, "unchanged: the template in the shop's look")
	assert.Contains(t, m.HTMLBody, "Olá Jan,")
	assert.Equal(t, "quote-Q-0007.pdf", m.Attachments[0].Filename)
	assert.Empty(t, emails.written)
}

func TestSendDocument_aChangedQuoteTextGoesAsWritten(t *testing.T) {
	emails := &builtInEmails{}
	f := setup(t, func(d *appdocuments.Deps) { d.QuoteSends, d.DB, d.Emails = newMemSends(), txDB(t, 2), emails })

	_, err := f.svc.SendDocument(context.Background(), appdocuments.SendQuote, "q-7", docsend.Request{Method: docsend.Email,
		Recipients: []string{"a@example.com"}, Subject: "Quote", Body: "Hello, see attached."})

	require.NoError(t, err)
	assert.Equal(t, "<frame>Hello, see attached.</frame>", f.mail.sent[0].HTMLBody)
	assert.Equal(t, "Quote", f.mail.sent[0].Subject)
}

func TestDocumentEmail_anOrderConfirmationGoesWithItsTemplate(t *testing.T) {
	emails := &builtInEmails{}
	f := setup(t, func(d *appdocuments.Deps) { d.OrderSends, d.DB, d.Emails = newMemSends(), txDB(t, 2), emails })

	e, err := f.svc.DocumentEmail(context.Background(), appdocuments.SendOrder, "so-1")

	require.NoError(t, err)
	assert.Equal(t, mcDomain.DefaultOrderDocument, e.TemplateKey)
	assert.Equal(t, "Confirmação do pedido #CO-1001 de Example Shop B.V.", e.Subject)
	assert.Contains(t, e.Body, "Olá Jan,")
}

// The online quote's template has the link as a button; the form keeps
// {link}, made when the email goes out.
func TestSendOnline_theTemplateWithItsButton(t *testing.T) {
	emails := &builtInEmails{}
	f := onlineSetup(t, signing)
	f.fixture = setup(t, func(d *appdocuments.Deps) {
		d.DB, d.Quotes, d.QuoteSends = looseDB(t), f.online.quotes, newMemSends()
		d.Workflows = stubWorkflows{{ID: "wf", Name: "Std", IsDefault: true, Quotes: signing}}
		d.QuoteOnline, d.Notifier, d.QuoteOrders, d.OnlineURL, d.Emails = f.online, f.notes, f.orders, "https://shop.example.com/", emails
	})

	e, err := f.svc.QuoteOnlineEmail(shopCtx(), "q-7")
	require.NoError(t, err)
	assert.Equal(t, mcDomain.DefaultQuoteOnline, e.TemplateKey)
	assert.Contains(t, e.Body, "{link}")

	_, err = f.svc.SendDocument(shopCtx(), appdocuments.SendQuote, "q-7", docsend.Request{Method: docsend.Email,
		Recipients: []string{"jan@example.com"}, Subject: e.Subject, Body: e.Body, Online: true})

	require.NoError(t, err)
	html := f.mail.sent[0].HTMLBody
	m := linkPattern.FindStringSubmatch(html)
	require.Len(t, m, 2, html)
	assert.Contains(t, html, `href="https://shop.example.com/q/`+m[1]+`"`)
	assert.Contains(t, html, "Ver e responder ao orçamento")
	assert.Equal(t, 1, strings.Count(html, "Ver e responder ao orçamento"), "one button")
	assert.Contains(t, f.mail.sent[0].Body, "https://shop.example.com/q/"+m[1], "the plain text has the link")
}

// A workflow's own online quote text still goes, in the shop's frame,
// with the button under it.
func TestSendOnline_aWorkflowsOwnTextInTheShopsFrame(t *testing.T) {
	emails := &builtInEmails{}
	f := onlineSetup(t, signing)
	own := workflows.Workflow{ID: "wf", Name: "Std", IsDefault: true, Quotes: signing,
		QuoteEmailSubjects: map[string]string{"pt-BR": "Seu orçamento {quote_number}"}, QuoteEmailBodies: map[string]string{"pt-BR": "Veja: {link}"}}
	f.fixture = setup(t, func(d *appdocuments.Deps) {
		d.DB, d.Quotes, d.QuoteSends = looseDB(t), f.online.quotes, newMemSends()
		d.Workflows = stubWorkflows{own}
		d.QuoteOnline, d.Notifier, d.QuoteOrders, d.OnlineURL, d.Emails = f.online, f.notes, f.orders, "https://shop.example.com/", emails
	})

	e, err := f.svc.QuoteOnlineEmail(shopCtx(), "q-7")
	require.NoError(t, err)
	assert.Empty(t, e.TemplateKey)
	assert.Equal(t, "Seu orçamento Q-0007", e.Subject)

	_, err = f.svc.SendDocument(shopCtx(), appdocuments.SendQuote, "q-7", docsend.Request{Method: docsend.Email,
		Recipients: []string{"jan@example.com"}, Subject: e.Subject, Body: e.Body, Online: true})

	require.NoError(t, err)
	html := f.mail.sent[0].HTMLBody
	assert.Contains(t, html, "<frame>Veja: https://shop.example.com/q/")
	assert.Contains(t, html, "Ver e responder ao orçamento", "the button under it")
}

func TestAcceptQuote_theSignedQuoteGoesWithItsTemplate(t *testing.T) {
	emails := &builtInEmails{}
	f := onlineSetup(t, signing)
	token := f.sendOnline(t)
	f.mail.sent = nil
	f.fixture = setup(t, func(d *appdocuments.Deps) {
		d.DB, d.Quotes, d.QuoteSends = looseDB(t), f.online.quotes, newMemSends()
		d.Workflows = stubWorkflows{{ID: "wf", Name: "Std", IsDefault: true, Quotes: signing}}
		d.QuoteOnline, d.Notifier, d.QuoteOrders, d.OnlineURL, d.Emails = f.online, f.notes, f.orders, "https://shop.example.com/", emails
	})

	_, err := f.svc.AcceptQuote(context.Background(), token, appdocuments.AnswerInput{Name: "Jan Voorbeeld", Email: "jan@example.com", Signature: drawing(t)})

	require.NoError(t, err)
	require.Len(t, f.mail.sent, 1)
	assert.Equal(t, "Orçamento assinado Q-0007 de Example Shop B.V.", f.mail.sent[0].Subject)
	assert.Contains(t, f.mail.sent[0].HTMLBody, "Olá,", "it goes to the shop too: no first name")
	assert.Equal(t, []string{mcDomain.DefaultQuoteSigned}, emails.keys)
}
