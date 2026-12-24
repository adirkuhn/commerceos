package procurement

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"

	appprocurement "github.com/adirkuhn/commerceos/application/procurement"
	"github.com/adirkuhn/commerceos/infrastructure/contentdisposition"
)

type storedFilesUC interface {
	Document(ctx context.Context, id string) (*appprocurement.StoredFile, error)
	ReceivingInvoice(ctx context.Context, id string) (*appprocurement.StoredFile, error)
}

// WithStoredFiles serves the uploaded documents' and invoices' files.
func (h *Handler) WithStoredFiles(uc storedFilesUC) *Handler {
	h.storedFiles = uc
	return h
}

func (h *Handler) GetPurchaseOrderDocumentFile(c *gin.Context, id string) {
	f, err := h.storedFiles.Document(c.Request.Context(), id)
	if mapError(c, err) != nil {
		return
	}
	sendStoredFile(c, f)
}

func (h *Handler) GetReceivingRecordInvoiceFile(c *gin.Context, id string) {
	f, err := h.storedFiles.ReceivingInvoice(c.Request.Context(), id)
	if mapError(c, err) != nil {
		return
	}
	sendStoredFile(c, f)
}

// sendStoredFile sends an uploaded file as the incoming documents' files
// are sent: a PDF or picture inline, anything else as a download, and
// everything but a PDF sandboxed (a browser's PDF viewer does not run in
// a sandboxed document).
func sendStoredFile(c *gin.Context, f *appprocurement.StoredFile) {
	kind, disposition := "application/octet-stream", "attachment"
	switch f.ContentType {
	case "application/pdf", "image/png", "image/jpeg":
		kind, disposition = f.ContentType, "inline"
	}
	c.Header("X-Content-Type-Options", "nosniff")
	if kind != "application/pdf" {
		c.Header("Content-Security-Policy", "sandbox")
	}
	c.Header("Cache-Control", "private, no-store")
	c.Header("Content-Disposition", contentdisposition.Format(disposition, f.Name))
	c.Data(http.StatusOK, kind, f.Data)
}
