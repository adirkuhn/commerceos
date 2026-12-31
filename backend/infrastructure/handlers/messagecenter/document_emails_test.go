package messagecenter_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appmc "github.com/adirkuhn/commerceos/application/messagecenter"
	"github.com/adirkuhn/commerceos/domain/locale"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
)

type stubOverrides struct {
	out map[string][]appmc.WorkflowOverride
	err error
}

func (s stubOverrides) For(_ context.Context, key string) ([]appmc.WorkflowOverride, error) {
	return s.out[key], s.err
}

func invoiceTemplates() *stubListTemplates {
	now := time.Now()
	return &stubListTemplates{out: []mcDomain.MessageTemplate{
		{ID: "t-due", Name: "Invoice", Category: mcDomain.CategoryInvoices, DefaultKey: mcDomain.DefaultInvoiceDue, CreatedAt: now, UpdatedAt: now},
		{ID: "t-order", Name: "Order", Category: mcDomain.CategoryPurchase, DefaultKey: mcDomain.DefaultOrderStatus, CreatedAt: now, UpdatedAt: now},
	}}
}

// #409: an invoice template says the invoices send it, what it previews
// with, and which workflows send their own text instead.
func TestListMessageTemplates_invoiceTemplatesShowWhatSendsThemAndTheirOverrides(t *testing.T) {
	h := newHandler(invoiceTemplates(), nil, nil, nil, nil, nil, nil, nil).WithTemplateOverrides(stubOverrides{out: map[string][]appmc.WorkflowOverride{
		mcDomain.DefaultInvoiceDue: {{WorkflowID: "wf-b2b", WorkflowName: "B2B", Languages: []locale.Locale{locale.Dutch}}},
	}})

	w := doRequest(newTestRouter(h), http.MethodGet, "/api/v1/message-templates", "")

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	body := w.Body.String()
	assert.Contains(t, body, `"overridden_by":[{"languages":["nl"],"workflow_id":"wf-b2b","workflow_name":"B2B"}],"preview_trigger":"documents.invoice.email_due","sent_with":"invoices"`)
	assert.Equal(t, 1, countOf(body, `"sent_with"`), "an order template is sent by rules")
}

// #409 phase 2: each document template names what sends it -- not the
// invoices for all.
func TestListMessageTemplates_aQuoteOrOrderTemplateNamesItsOwnSender(t *testing.T) {
	now := time.Now()
	list := &stubListTemplates{out: []mcDomain.MessageTemplate{
		{ID: "t-q", Name: "Quote", Category: mcDomain.CategoryQuotes, DefaultKey: mcDomain.DefaultQuote, CreatedAt: now, UpdatedAt: now},
		{ID: "t-o", Name: "Order", Category: mcDomain.CategoryPurchase, DefaultKey: mcDomain.DefaultOrderDocument, CreatedAt: now, UpdatedAt: now},
		{ID: "t-s", Name: "Sign-in", Category: mcDomain.CategoryAccount, DefaultKey: mcDomain.DefaultSignInLink, CreatedAt: now, UpdatedAt: now},
		{ID: "t-w", Name: "WhatsApp", Category: mcDomain.CategoryAccount, DefaultKey: mcDomain.DefaultWhatsAppLink, CreatedAt: now, UpdatedAt: now},
		{ID: "t-si", Name: "Supplier issues", Category: mcDomain.CategorySuppliers, DefaultKey: mcDomain.DefaultSupplierIssues, CreatedAt: now, UpdatedAt: now},
		{ID: "t-sn", Name: "Team notification", Category: mcDomain.CategoryStaff, DefaultKey: mcDomain.DefaultStaffNotification, CreatedAt: now, UpdatedAt: now},
	}}

	w := doRequest(newTestRouter(newHandler(list, nil, nil, nil, nil, nil, nil, nil)), http.MethodGet, "/api/v1/message-templates", "")

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"preview_trigger":"documents.quote.email","sent_with":"quotes"`)
	assert.Contains(t, w.Body.String(), `"preview_trigger":"documents.sales_order.email","sent_with":"orders"`)
	assert.Contains(t, w.Body.String(), `"category":"account"`)
	assert.Contains(t, w.Body.String(), `"preview_trigger":"storefront.customer.email_sign_in","sent_with":"storefront"`)
	assert.Contains(t, w.Body.String(), `"preview_trigger":"customers.channel_contact.email_whatsapp_link","sent_with":"customers"`)
	assert.Contains(t, w.Body.String(), `"preview_trigger":"procurement.supplier_issues.email","sent_with":"purchase_orders"`)
	assert.Contains(t, w.Body.String(), `"preview_trigger":"notifications.notification.email","sent_with":"notifications"`)
}

func TestListMessageTemplates_unreadableWorkflowsStillListTheTemplates(t *testing.T) {
	h := newHandler(invoiceTemplates(), nil, nil, nil, nil, nil, nil, nil).WithTemplateOverrides(stubOverrides{err: errors.New("boom")})

	w := doRequest(newTestRouter(h), http.MethodGet, "/api/v1/message-templates", "")

	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"sent_with":"invoices"`)
	assert.NotContains(t, w.Body.String(), "overridden_by")
}

func TestListMessageTriggers_theInvoiceEmailsNoRuleFiresOn(t *testing.T) {
	h := newHandler(nil, nil, nil, nil, nil, nil, nil, nil)

	w := doRequest(newTestRouter(h), http.MethodGet, "/api/v1/message-triggers", "")

	require.Equal(t, http.StatusOK, w.Code)
	var out struct {
		Data []struct {
			Subject  string `json:"subject"`
			SentWith string `json:"sent_with"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &out))
	sentWith := map[string]string{}
	for _, tr := range out.Data {
		sentWith[tr.Subject] = tr.SentWith
	}
	assert.Equal(t, "invoices", sentWith["documents.credit_note.email"])
	assert.Equal(t, "invoices", sentWith["documents.invoice.email_reminder"])
	assert.Empty(t, sentWith["storefront.order.placed"], "a rule fires on it")
}

func countOf(s, sub string) int {
	n := 0
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			n++
		}
	}
	return n
}
