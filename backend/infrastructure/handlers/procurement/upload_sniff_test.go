package procurement_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	procurementhandler "github.com/adirkuhn/commerceos/infrastructure/handlers/procurement"
)

func uploadHandler(upload *stubUploadInvoice) *procurementhandler.Handler {
	return procurementhandler.NewHandler(
		&stubListPurchaseOrders{}, &stubCreatePurchaseOrder{}, &stubGetPurchaseOrder{}, &stubUpdatePurchaseOrder{}, &stubDeletePurchaseOrder{},
		&stubAddLineItem{}, &stubUpdateLineItem{}, &stubRemoveLineItem{}, &stubAttachDocument{}, &stubGetDocumentParsingJob{}, &stubGetReceivingParsingJob{}, &stubCreatePurchaseOrderFromDocument{}, &stubLinkLineItemToSKU{}, &stubCreateProductAndLinkLineItem{}, &stubCreateSupplierAndAssign{},
		upload, &stubListReceivingRecords{}, &stubGetReceivingRecord{}, &stubCompleteReceiving{},
		&stubStartOrResumeBooking{}, &stubGetBooking{}, &stubScanBookingItem{}, &stubResolveBookingScanCode{}, &stubDeleteBookingScan{}, &stubPauseBooking{}, &stubCompleteBooking{},
		&stubDeletePurchaseOrderDocument{}, &stubRetryDocumentParsingJob{}, &stubListBookingDiscrepancies{}, &stubGetLandedUnitCost{}, &stubAcknowledgeReceivingDiscrepancy{}, &stubLinkReceivingDiscrepancies{}, &stubFlagDamagedLineItem{})
}

func TestUploadInvoice_TypeIsReadFromTheBytes(t *testing.T) {
	upload := &stubUploadInvoice{}
	w := doMultipartRequest(newTestRouter(uploadHandler(upload)), "/api/v1/procurement/purchase-orders/po-1/invoices", "invoice.pdf", "%PDF-1.4\nx", nil)

	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	assert.Equal(t, "application/pdf", upload.gotInput.ContentType)
}

func TestUploadInvoice_RefusesWhatIsNotADocument(t *testing.T) {
	upload := &stubUploadInvoice{}
	w := doMultipartRequest(newTestRouter(uploadHandler(upload)), "/api/v1/procurement/purchase-orders/po-1/invoices", "invoice.pdf", "<html><script>x</script></html>", nil)

	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Contains(t, w.Body.String(), "DOCUMENT_FILE_TYPE_UNSUPPORTED")
	assert.Empty(t, upload.gotInput.PurchaseOrderID, "never reaches the use case")
}

func TestUploadInvoice_RefusesOver10MB(t *testing.T) {
	upload := &stubUploadInvoice{}
	big := "%PDF-1.4\n" + strings.Repeat("x", 10<<20)
	w := doMultipartRequest(newTestRouter(uploadHandler(upload)), "/api/v1/procurement/purchase-orders/po-1/invoices", "invoice.pdf", big, nil)

	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Contains(t, w.Body.String(), "FILE_REQUIRED_MAX_10MB")
	assert.Empty(t, upload.gotInput.PurchaseOrderID)
}
