package procurement

import (
	"bytes"
	"github.com/adirkuhn/commerceos/infrastructure/httperrs"
	"io"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	genprocurement "github.com/adirkuhn/commerceos/api/procurement"
	appprocurement "github.com/adirkuhn/commerceos/application/procurement"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

// upload is a document read from a multipart request, its type sniffed
// from its bytes.
type upload struct {
	name, contentType string
	data              []byte
}

// readDocument reads the "file" field: at most 10 MB, and a PDF, XLSX or
// CSV by its bytes, whatever the browser called it. On a refusal it has
// answered the request.
func readDocument(c *gin.Context) (upload, bool) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, appprocurement.MaxDocumentBytes+1<<20)
	fileHeader, err := c.FormFile("file")
	if err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", httperrs.ErrFileRequiredMax10MB)
		return upload{}, false
	}
	f, err := fileHeader.Open()
	if err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return upload{}, false
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, appprocurement.MaxDocumentBytes+1))
	if err != nil || len(data) > appprocurement.MaxDocumentBytes {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", httperrs.ErrFileRequiredMax10MB)
		return upload{}, false
	}
	ct, err := appprocurement.SniffDocument(fileHeader.Filename, data)
	if err != nil {
		_ = mapError(c, err)
		return upload{}, false
	}
	return upload{name: fileHeader.Filename, contentType: ct, data: data}, true
}

// ── Document upload route handlers ───────────────────────────────────────────

func (h *Handler) AttachDocumentToPurchaseOrder(c *gin.Context, id genprocurement.Id) {
	up, ok := readDocument(c)
	if !ok {
		return
	}

	job, err := h.attachDocument.Execute(c.Request.Context(), appprocurement.AttachDocumentToPurchaseOrderInput{
		PurchaseOrderID: id, FileName: up.name, ContentType: up.contentType, Data: bytes.NewReader(up.data),
	})
	if err := mapError(c, err); err != nil {
		return
	}
	resp := toGenDocumentParsingJob(*job)
	c.JSON(http.StatusCreated, genprocurement.DocumentParsingJobResponse{Data: &resp})
}

func (h *Handler) RetryDocumentParsingJob(c *gin.Context, id genprocurement.Id) {
	job, err := h.retryDocumentParsingJob.Execute(c.Request.Context(), id)
	if err := mapError(c, err); err != nil {
		return
	}
	resp := toGenDocumentParsingJob(*job)
	c.JSON(http.StatusCreated, genprocurement.DocumentParsingJobResponse{Data: &resp})
}

func (h *Handler) DeletePurchaseOrderDocument(c *gin.Context, id genprocurement.Id) {
	err := h.deletePurchaseOrderDocument.Execute(c.Request.Context(), id)
	if err := mapError(c, err); err != nil {
		return
	}
	c.JSON(http.StatusOK, genprocurement.EmptyResponse{})
}

func (h *Handler) GetDocumentParsingJob(c *gin.Context, id genprocurement.Id) {
	job, err := h.getDocumentParsingJob.Execute(c.Request.Context(), id)
	if err := mapError(c, err); err != nil {
		return
	}
	resp := toGenDocumentParsingJob(*job)
	c.JSON(http.StatusOK, genprocurement.DocumentParsingJobResponse{Data: &resp})
}

func (h *Handler) GetReceivingParsingJob(c *gin.Context, id genprocurement.Id) {
	job, err := h.getReceivingParsingJob.Execute(c.Request.Context(), id)
	if err := mapError(c, err); err != nil {
		return
	}
	resp := toGenReceivingParsingJob(*job)
	c.JSON(http.StatusOK, genprocurement.ReceivingParsingJobResponse{Data: &resp})
}

func (h *Handler) CreatePurchaseOrderFromDocument(c *gin.Context) {
	up, ok := readDocument(c)
	if !ok {
		return
	}

	var supplierID *string
	if v := c.PostForm("supplier_id"); v != "" {
		supplierID = &v
	}
	var warehouseID *string
	if v := c.PostForm("warehouse_id"); v != "" {
		warehouseID = &v
	}
	var expectedDate *time.Time
	if v := c.PostForm("expected_date"); v != "" {
		if parsed, err := time.Parse("2006-01-02", v); err == nil {
			expectedDate = &parsed
		}
	}

	job, err := h.createPurchaseOrderFromDoc.Execute(c.Request.Context(), appprocurement.CreatePurchaseOrderFromDocumentInput{
		SupplierID: supplierID, WarehouseID: warehouseID, CurrencyCode: c.PostForm("currency_code"),
		ExpectedDate: expectedDate, FileName: up.name, ContentType: up.contentType, Data: bytes.NewReader(up.data),
	})
	if err := mapError(c, err); err != nil {
		return
	}
	resp := toGenDocumentParsingJob(*job)
	c.JSON(http.StatusCreated, genprocurement.DocumentParsingJobResponse{Data: &resp})
}

// ── Receiving route handlers ─────────────────────────────────────────────────

func (h *Handler) UploadInvoice(c *gin.Context, id genprocurement.Id) {
	up, ok := readDocument(c)
	if !ok {
		return
	}

	job, err := h.uploadInvoice.Execute(c.Request.Context(), appprocurement.UploadInvoiceInput{
		PurchaseOrderID: id, FileName: up.name, ContentType: up.contentType, Data: bytes.NewReader(up.data),
	})
	if err := mapError(c, err); err != nil {
		return
	}
	resp := toGenReceivingParsingJob(*job)
	c.JSON(http.StatusCreated, genprocurement.ReceivingParsingJobResponse{Data: &resp})
}
