package procurement_test

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appprocurement "github.com/adirkuhn/commerceos/application/procurement"
	procurementDomain "github.com/adirkuhn/commerceos/domain/procurement"
)

type stubStoredFiles struct {
	file   *appprocurement.StoredFile
	err    error
	gotID  string
	called string
}

func (s *stubStoredFiles) Document(_ context.Context, id string) (*appprocurement.StoredFile, error) {
	s.gotID, s.called = id, "document"
	return s.file, s.err
}

func (s *stubStoredFiles) ReceivingInvoice(_ context.Context, id string) (*appprocurement.StoredFile, error) {
	s.gotID, s.called = id, "receiving"
	return s.file, s.err
}

func storedFilesRouter(files *stubStoredFiles) *gin.Engine {
	h := newTestHandler(&stubListPurchaseOrders{}, &stubCreatePurchaseOrder{}, &stubGetPurchaseOrder{}, &stubUpdatePurchaseOrder{}, &stubDeletePurchaseOrder{}, &stubAddLineItem{}, &stubUpdateLineItem{}, &stubRemoveLineItem{})
	return newTestRouter(h.WithStoredFiles(files))
}

func TestGetPurchaseOrderDocumentFile_sendsThePDFInline(t *testing.T) {
	files := &stubStoredFiles{file: &appprocurement.StoredFile{Name: "order 12.pdf", ContentType: "application/pdf", Data: []byte("%PDF-1.7")}}
	w := doRequest(storedFilesRouter(files), http.MethodGet, "/api/v1/procurement/purchase-order-documents/doc-1/file", nil)

	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "document", files.called)
	assert.Equal(t, "doc-1", files.gotID)
	assert.Equal(t, "application/pdf", w.Header().Get("Content-Type"))
	assert.Contains(t, w.Header().Get("Content-Disposition"), "inline")
	assert.Contains(t, w.Header().Get("Content-Disposition"), "order 12.pdf")
	assert.Equal(t, "nosniff", w.Header().Get("X-Content-Type-Options"))
	assert.Empty(t, w.Header().Get("Content-Security-Policy"), "a browser's PDF viewer does not run sandboxed")
	assert.Equal(t, "%PDF-1.7", w.Body.String())
}

func TestGetPurchaseOrderDocumentFile_sendsOtherFilesAsSandboxedDownloads(t *testing.T) {
	files := &stubStoredFiles{file: &appprocurement.StoredFile{Name: "order.csv", ContentType: "text/csv", Data: []byte("<script>")}}
	w := doRequest(storedFilesRouter(files), http.MethodGet, "/api/v1/procurement/purchase-order-documents/doc-1/file", nil)

	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "application/octet-stream", w.Header().Get("Content-Type"))
	assert.Contains(t, w.Header().Get("Content-Disposition"), "attachment")
	assert.Equal(t, "sandbox", w.Header().Get("Content-Security-Policy"))
}

func TestGetReceivingRecordInvoiceFile_sendsAnImageInlineSandboxed(t *testing.T) {
	files := &stubStoredFiles{file: &appprocurement.StoredFile{Name: "invoice.jpg", ContentType: "image/jpeg", Data: []byte{0xff, 0xd8, 0xff}}}
	w := doRequest(storedFilesRouter(files), http.MethodGet, "/api/v1/procurement/receiving-records/rec-1/invoice-file", nil)

	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "receiving", files.called)
	assert.Equal(t, "rec-1", files.gotID)
	assert.Equal(t, "image/jpeg", w.Header().Get("Content-Type"))
	assert.Contains(t, w.Header().Get("Content-Disposition"), "inline")
	assert.Equal(t, "sandbox", w.Header().Get("Content-Security-Policy"))
}

func TestStoredFileRoutes_notFound(t *testing.T) {
	for path, err := range map[string]error{
		"/api/v1/procurement/purchase-order-documents/doc-1/file":  procurementDomain.ErrDocumentNotFound,
		"/api/v1/procurement/receiving-records/rec-1/invoice-file": procurementDomain.ErrReceivingRecordNotFound,
	} {
		w := doRequest(storedFilesRouter(&stubStoredFiles{err: err}), http.MethodGet, path, nil)
		assert.Equal(t, http.StatusNotFound, w.Code, path)
	}
}

func TestStoredFileRoutes_storageFailureIsInternal(t *testing.T) {
	w := doRequest(storedFilesRouter(&stubStoredFiles{err: errors.New("bucket down")}), http.MethodGet, "/api/v1/procurement/purchase-order-documents/doc-1/file", nil)
	assert.Equal(t, http.StatusInternalServerError, w.Code)
	assert.NotContains(t, w.Body.String(), "bucket")
}
