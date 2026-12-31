package oms_test

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appdocuments "github.com/adirkuhn/commerceos/application/documents"
	"github.com/adirkuhn/commerceos/domain/docsend"
	"github.com/adirkuhn/commerceos/domain/layouts"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	dochttp "github.com/adirkuhn/commerceos/infrastructure/handlers/documents"
)

type stubDocs struct {
	gotID string
	sent  docsend.Request
	err   error
	// noPDF names an order that cannot be printed.
	noPDF string
}

var testDocs = &stubDocs{}

func (s *stubDocs) OrderPDF(_ context.Context, id string) (*appdocuments.File, error) {
	s.gotID = id
	if s.err != nil {
		return nil, s.err
	}
	if id == s.noPDF {
		return nil, omsDomain.ErrSalesOrderNotFound
	}
	return &appdocuments.File{Name: "orderbevestiging-CO-1001.pdf", Data: []byte("%PDF-o")}, nil
}

func (s *stubDocs) DocumentEmail(_ context.Context, _ appdocuments.SendKind, id string) (*appdocuments.DocumentEmail, error) {
	s.gotID = id
	if s.err != nil {
		return nil, s.err
	}
	if id == "so-none" {
		return &appdocuments.DocumentEmail{Subject: "Orderbevestiging"}, nil
	}
	if id == "so-template" {
		return &appdocuments.DocumentEmail{Subject: "Orderbevestiging", TemplateKey: "order_document"}, nil
	}
	return &appdocuments.DocumentEmail{To: []string{"jan@example.com"}, Subject: "Orderbevestiging", Body: "Hallo", Language: "nl"}, nil
}

func (s *stubDocs) SendDocument(_ context.Context, _ appdocuments.SendKind, id string, in docsend.Request) (*docsend.Send, error) {
	s.gotID, s.sent = id, in
	if s.err != nil {
		return nil, s.err
	}
	return docsend.New(id, in, "", time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC))
}

func (s *stubDocs) DocumentSends(_ context.Context, _ appdocuments.SendKind, id string) ([]docsend.Send, error) {
	at := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	return []docsend.Send{{ID: "s-1", DocumentID: id, Method: docsend.Manual, SentAt: &at, CreatedAt: at}}, s.err
}

func (s *stubDocs) CancelDocumentSend(_ context.Context, _ appdocuments.SendKind, id, sendID string) (*docsend.Send, error) {
	s.gotID = id + "/" + sendID
	if s.err != nil {
		return nil, s.err
	}
	at := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	return &docsend.Send{ID: sendID, Method: docsend.Email, CancelledAt: &at, CreatedAt: at}, nil
}

func TestGetSalesOrderPdf(t *testing.T) {
	*testDocs = stubDocs{}
	t.Cleanup(func() { *testDocs = stubDocs{} })

	w := draftsRouterDo(t, http.MethodGet, "/api/v1/sales-orders/so-1/pdf", "")

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "so-1", testDocs.gotID)
	assert.Equal(t, "application/pdf", w.Header().Get("Content-Type"))
	assert.Equal(t, "%PDF-o", w.Body.String())
}

func TestSendSalesOrder(t *testing.T) {
	*testDocs = stubDocs{}
	t.Cleanup(func() { *testDocs = stubDocs{} })

	w := draftsRouterDo(t, http.MethodPost, "/api/v1/sales-orders/so-1/send",
		`{"method":"email","recipients":["jan@example.com","piet@example.com"],"subject":"Orderbevestiging","body":"Hallo","idempotency_key":"click-1"}`)

	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	assert.Equal(t, docsend.Request{Method: docsend.Email, Recipients: []string{"jan@example.com", "piet@example.com"}, Subject: "Orderbevestiging", Body: "Hallo",
		IdempotencyKey: "click-1"}, testDocs.sent)
	assert.Contains(t, w.Body.String(), `"waiting":false`)
	assert.Contains(t, w.Body.String(), `"sent_at":null`, "the stub's send was only taken, so it is not sent")
	assert.Contains(t, w.Body.String(), `"state":"unknown"`, "taken long ago by the stub's clock and never ended")
	assert.Contains(t, w.Body.String(), `"failed_at":null`)
}

func TestSendSalesOrder_refused(t *testing.T) {
	t.Cleanup(func() { *testDocs = stubDocs{} })
	for err, want := range map[error]int{
		omsDomain.ErrSalesOrderNotFound:              http.StatusNotFound,
		docsend.ErrInvalidRecipient:                  http.StatusUnprocessableEntity,
		appdocuments.ErrNoEmail:                      http.StatusUnprocessableEntity,
		docsend.ErrKey:                               http.StatusUnprocessableEntity,
		docsend.ErrKeyReused:                         http.StatusConflict,
		fmt.Errorf("%w: 550", dochttp.ErrMailFailed): http.StatusBadGateway,
	} {
		*testDocs = stubDocs{err: err}
		w := draftsRouterDo(t, http.MethodPost, "/api/v1/sales-orders/so-1/send", `{"method":"manual"}`)
		assert.Equal(t, want, w.Code, err.Error())
	}
}

func TestSalesOrderEmailAndSends(t *testing.T) {
	*testDocs = stubDocs{}
	t.Cleanup(func() { *testDocs = stubDocs{} })

	w := draftsRouterDo(t, http.MethodGet, "/api/v1/sales-orders/so-1/email", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.JSONEq(t, `{"data":{"to":["jan@example.com"],"subject":"Orderbevestiging","body":"Hallo","language":"nl"}}`, w.Body.String())

	w = draftsRouterDo(t, http.MethodGet, "/api/v1/sales-orders/so-template/email", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"template_key":"order_document"`, "#409: where the shop edits it")

	w = draftsRouterDo(t, http.MethodGet, "/api/v1/sales-orders/so-1/sends", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"id":"s-1"`)

	w = draftsRouterDo(t, http.MethodDelete, "/api/v1/sales-orders/so-1/sends/s-2", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "so-1/s-2", testDocs.gotID)

	*testDocs = stubDocs{err: docsend.ErrNotWaiting}
	w = draftsRouterDo(t, http.MethodDelete, "/api/v1/sales-orders/so-1/sends/s-2", "")
	assert.Equal(t, http.StatusConflict, w.Code)
	*testDocs = stubDocs{err: omsDomain.ErrSalesOrderNotFound}
	w = draftsRouterDo(t, http.MethodGet, "/api/v1/sales-orders/so-1/sends", "")
	assert.Equal(t, http.StatusNotFound, w.Code)
}

func TestBulkSalesOrders(t *testing.T) {
	*testDocs = stubDocs{}
	t.Cleanup(func() { *testDocs = stubDocs{} })

	w := draftsRouterDo(t, http.MethodPost, "/api/v1/sales-orders/bulk/send", `{"ids":["so-1","so-none"]}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.JSONEq(t, `{"data":[{"id":"so-1","ok":true},{"id":"so-none","ok":false,"error_code":"BULK_NO_EMAIL"}]}`, w.Body.String())

	w = draftsRouterDo(t, http.MethodPost, "/api/v1/sales-orders/bulk/mark-sent", `{"ids":["so-1"]}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, docsend.Manual, testDocs.sent.Method)

	w = draftsRouterDo(t, http.MethodPost, "/api/v1/sales-orders/bulk/send", `{"ids":[]}`)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Contains(t, w.Body.String(), "BULK_EMPTY")
}

func TestBulkSalesOrderPdfs(t *testing.T) {
	*testDocs = stubDocs{noPDF: "so-2"}
	t.Cleanup(func() { *testDocs = stubDocs{} })

	w := draftsRouterDo(t, http.MethodPost, "/api/v1/sales-orders/bulk/pdf", `{"ids":["so-1","so-2"]}`)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "application/zip", w.Header().Get("Content-Type"))
	assert.Equal(t, "so-2", w.Header().Get("X-Sales-Orders-Left-Out"))
	assert.Regexp(t, `orders-\d{4}-\d{2}-\d{2}\.zip`, w.Header().Get("Content-Disposition"))

	w = draftsRouterDo(t, http.MethodPost, "/api/v1/sales-orders/bulk/pdf", `{"ids":["so-2"]}`)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Contains(t, w.Body.String(), "BULK_NO_PDF")
}

type stubLayout struct {
	gotID     string
	gotLayout *string
	err       error
}

var testLayout = &stubLayout{}

func (s *stubLayout) Execute(_ context.Context, id string, layoutID *string) error {
	s.gotID, s.gotLayout = id, layoutID
	return s.err
}

func TestSetSalesOrderLayout(t *testing.T) {
	*testLayout = stubLayout{}
	t.Cleanup(func() { *testLayout = stubLayout{} })

	w := draftsRouterDo(t, http.MethodPut, "/api/v1/sales-orders/so-1/layout", `{"layout_id":"7b1e2c3d-4f5a-4b6c-8d7e-9f0a1b2c3d4e"}`)

	require.Equal(t, http.StatusNoContent, w.Code, w.Body.String())
	assert.Equal(t, "so-1", testLayout.gotID)
	require.NotNil(t, testLayout.gotLayout)

	testLayout.err = layouts.ErrNotFound
	w = draftsRouterDo(t, http.MethodPut, "/api/v1/sales-orders/so-1/layout", `{"layout_id":null}`)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
}
