package invoices_test

import (
	"archive/zip"
	"bytes"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appinvoices "github.com/adirkuhn/commerceos/application/invoices"
	"github.com/adirkuhn/commerceos/domain/invoices"
)

func TestBulkDeleteInvoices(t *testing.T) {
	s := &stubService{}

	w := serve(s, http.MethodPost, "/api/v1/invoices/bulk/delete", map[string]any{"ids": []string{"inv-1", "inv-1"}})

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.JSONEq(t, `{"data":[{"id":"inv-1","ok":true}]}`, w.Body.String(), "each invoice once")

	w = serve(&stubService{err: invoices.ErrNotDraft}, http.MethodPost, "/api/v1/invoices/bulk/delete", map[string]any{"ids": []string{"inv-2"}})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.JSONEq(t, `{"data":[{"id":"inv-2","ok":false,"error_code":"INVOICE_NOT_DRAFT"}]}`, w.Body.String())
}

func TestBulkMarkInvoicesSent(t *testing.T) {
	*docs = stubDocs{}
	s := &stubService{inv: invoices.Invoice{ID: "inv-1", Status: invoices.Issued}}

	w := serve(s, http.MethodPost, "/api/v1/invoices/bulk/mark-sent", map[string]any{"ids": []string{"inv-1"}})

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.JSONEq(t, `{"data":[{"id":"inv-1","ok":true}]}`, w.Body.String())
	assert.Equal(t, invoices.SendManual, docs.sent.Method)
}

func TestBulk_SelectionRefused(t *testing.T) {
	for _, path := range []string{"send", "mark-sent", "pay", "delete", "pdf"} {
		w := serve(&stubService{}, http.MethodPost, "/api/v1/invoices/bulk/"+path, map[string]any{"ids": []string{}})
		assert.Equal(t, http.StatusUnprocessableEntity, w.Code, path)
		assert.Contains(t, w.Body.String(), "INVOICE_BULK_EMPTY", path)
	}
}

func TestBulkInvoicePdfs(t *testing.T) {
	*docs = stubDocs{}

	w := serve(&stubService{}, http.MethodPost, "/api/v1/invoices/bulk/pdf", map[string]any{"ids": []string{"inv-1", "inv-2"}})

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "application/zip", w.Header().Get("Content-Type"))
	assert.True(t, strings.HasPrefix(w.Header().Get("Content-Disposition"), `attachment; filename="invoices-`))
	assert.Empty(t, w.Header().Get("X-Invoices-Left-Out"))
	zr, err := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len()))
	require.NoError(t, err)
	var names []string
	for _, f := range zr.File {
		names = append(names, f.Name)
	}
	assert.Equal(t, []string{"Café Zé - inv-1.pdf", "Café Zé - inv-2.pdf"}, names)
}

func TestBulkInvoicePdfs_NoneCouldBePrinted(t *testing.T) {
	*docs = stubDocs{err: invoices.ErrNotFound}
	defer func() { *docs = stubDocs{} }()

	w := serve(&stubService{}, http.MethodPost, "/api/v1/invoices/bulk/pdf", map[string]any{"ids": []string{"inv-1"}})

	assert.Equal(t, http.StatusUnprocessableEntity, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), "INVOICE_BULK_NO_PDF")
}

// An invoice whose order was paid at checkout, its payment not recorded,
// is not emailed: the outcome says so and why (#174).
func TestBulkSendInvoices_HoldsBackAPaidOrderWhosePaymentIsNotRecorded(t *testing.T) {
	*docs = stubDocs{}
	s := &stubService{inv: invoices.Invoice{ID: "inv-1", Status: invoices.Issued}, orderPay: appinvoices.OrderPayment{State: appinvoices.OrderPaymentNoAccount}}

	w := serve(s, http.MethodPost, "/api/v1/invoices/bulk/send", map[string]any{"ids": []string{"inv-1"}, "issue_drafts": true})

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.JSONEq(t, `{"data":[{"id":"inv-1","ok":false,"error_code":"INVOICE_BULK_ORDER_PAYMENT_NOT_RECORDED","reason":"no_account"}]}`, w.Body.String())
	assert.Empty(t, docs.sentID, "not emailed")
}
