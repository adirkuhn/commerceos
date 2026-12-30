package messagecenter

import (
	"context"
	"encoding/json"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"

	genmc "github.com/adirkuhn/commerceos/api/messagecenter"
	appmc "github.com/adirkuhn/commerceos/application/messagecenter"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
	"github.com/adirkuhn/commerceos/infrastructure/httperrs"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

type emailLookUC interface {
	Get(ctx context.Context) (mcDomain.EmailLook, error)
	Update(ctx context.Context, in appmc.EmailLookUpdate) (mcDomain.EmailLook, error)
	UploadLogo(ctx context.Context, file io.Reader) (mcDomain.EmailLook, error)
}

// WithEmailLook adds the shop's look in its built-in emails (#387).
func (h *Handler) WithEmailLook(uc emailLookUC) *Handler {
	h.emailLook = uc
	return h
}

func emailLookResponse(l mcDomain.EmailLook) genmc.EmailLook {
	vars := l.Variables()
	return genmc.EmailLook{
		Color: l.Color, LogoUrl: l.LogoURL,
		BrandColor: vars["brand_color"].(string), BrandTextColor: vars["brand_text_color"].(string),
	}
}

func (h *Handler) GetEmailLook(c *gin.Context) {
	l, err := h.emailLook.Get(c.Request.Context())
	if err := mapError(c, err); err != nil {
		return
	}
	middleware.OK(c, emailLookResponse(l))
}

// emailLookRequest: both fields are required, so a body without one
// never clears the colour or the logo; an unknown field (a logo address)
// is refused.
type emailLookRequest struct {
	Color      *string `json:"color" binding:"required"`
	RemoveLogo *bool   `json:"remove_logo" binding:"required"`
}

// bindStrict binds a JSON body that may carry only out's fields.
func bindStrict(c *gin.Context, out any) error {
	dec := json.NewDecoder(c.Request.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(out); err != nil {
		return err
	}
	return binding.Validator.ValidateStruct(out)
}

func (h *Handler) UpdateEmailLook(c *gin.Context) {
	var req emailLookRequest
	if err := bindStrict(c, &req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "INVALID_REQUEST", err)
		return
	}
	l, err := h.emailLook.Update(c.Request.Context(), appmc.EmailLookUpdate{Color: *req.Color, RemoveLogo: *req.RemoveLogo})
	if err := mapError(c, err); err != nil {
		return
	}
	middleware.OK(c, emailLookResponse(l))
}

func (h *Handler) UploadEmailLookLogo(c *gin.Context) {
	file, err := c.FormFile("file")
	if err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", httperrs.ErrFileRequired)
		return
	}
	f, err := file.Open()
	if err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", httperrs.ErrUploadUnreadable)
		return
	}
	defer f.Close()
	l, err := h.emailLook.UploadLogo(c.Request.Context(), f)
	if err := mapError(c, err); err != nil {
		return
	}
	middleware.OK(c, emailLookResponse(l))
}
