package oms_test

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appdocuments "github.com/adirkuhn/commerceos/application/documents"
	"github.com/adirkuhn/commerceos/domain/layouts"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	dochttp "github.com/adirkuhn/commerceos/infrastructure/handlers/documents"
)

type stubDocs struct {
	gotID string
	sent  appdocuments.SendInput
	err   error
}

var testDocs = &stubDocs{}

func (s *stubDocs) OrderPDF(_ context.Context, id string) (*appdocuments.File, error) {
	s.gotID = id
	if s.err != nil {
		return nil, s.err
	}
	return &appdocuments.File{Name: "orderbevestiging-CO-1001.pdf", Data: []byte("%PDF-o")}, nil
}

func (s *stubDocs) SendOrder(_ context.Context, id string, in appdocuments.SendInput) error {
	s.gotID, s.sent = id, in
	return s.err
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

	w := draftsRouterDo(t, http.MethodPost, "/api/v1/sales-orders/so-1/send", `{"to":"jan@example.com","subject":"Orderbevestiging","message":"Hallo"}`)

	require.Equal(t, http.StatusNoContent, w.Code, w.Body.String())
	assert.Equal(t, appdocuments.SendInput{To: "jan@example.com", Subject: "Orderbevestiging", Message: "Hallo"}, testDocs.sent)
}

func TestSendSalesOrder_refused(t *testing.T) {
	t.Cleanup(func() { *testDocs = stubDocs{} })
	for err, want := range map[error]int{
		omsDomain.ErrSalesOrderNotFound:              http.StatusNotFound,
		appdocuments.ErrInvalidRecipient:             http.StatusUnprocessableEntity,
		fmt.Errorf("%w: 550", dochttp.ErrMailFailed): http.StatusBadGateway,
	} {
		*testDocs = stubDocs{err: err}
		w := draftsRouterDo(t, http.MethodPost, "/api/v1/sales-orders/so-1/send", `{"to":"jan@example.com","subject":"x"}`)
		assert.Equal(t, want, w.Code, err.Error())
	}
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
