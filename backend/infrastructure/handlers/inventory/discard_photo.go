package inventory

import (
	"context"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"
	openapi_types "github.com/oapi-codegen/runtime/types"

	appinventory "github.com/adirkuhn/commerceos/application/inventory"
	invDomain "github.com/adirkuhn/commerceos/domain/inventory"
)

// photoStore keeps discard photos and reads them back.
type photoStore interface {
	invDomain.FileStorage
	Get(ctx context.Context, url string) (io.ReadCloser, error)
}

type discardPhotoUC interface {
	Execute(ctx context.Context, id string) (*appinventory.DiscardPhoto, error)
}

// WithDiscardPhotos serves the photos taken of discarded stock.
func (h *Handler) WithDiscardPhotos(uc discardPhotoUC) *Handler {
	h.discardPhoto = uc
	return h
}

// GetDiscardPhoto sends the photo inline, sandboxed like every uploaded
// file that is not a PDF.
func (h *Handler) GetDiscardPhoto(c *gin.Context, id openapi_types.UUID) {
	p, err := h.discardPhoto.Execute(c.Request.Context(), id.String())
	if mapError(c, err) != nil {
		return
	}
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Content-Security-Policy", "sandbox")
	c.Header("Cache-Control", "private, max-age=60")
	c.Header("Content-Disposition", "inline")
	c.Data(http.StatusOK, p.ContentType, p.Data)
}
