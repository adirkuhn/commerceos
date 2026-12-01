// Package layouts serves the document layouts API (api/layouts).
package layouts

import (
	"context"
	"errors"
	"log"
	"net/http"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	genlayouts "github.com/adirkuhn/commerceos/api/layouts"
	appdocuments "github.com/adirkuhn/commerceos/application/documents"
	"github.com/adirkuhn/commerceos/application/eventrecord"
	applayouts "github.com/adirkuhn/commerceos/application/layouts"
	"github.com/adirkuhn/commerceos/domain/layouts"
	dochttp "github.com/adirkuhn/commerceos/infrastructure/handlers/documents"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
)

type service interface {
	List(ctx context.Context) ([]layouts.Layout, error)
	Get(ctx context.Context, id string) (*layouts.Layout, error)
	Create(ctx context.Context, in layouts.Input) (*layouts.Layout, error)
	Update(ctx context.Context, id string, in layouts.Input) (*layouts.Layout, error)
	Delete(ctx context.Context, id string) error
	SetDefaults(ctx context.Context, id string, kinds []layouts.Kind) (*layouts.Layout, error)
}

type previewer interface {
	Preview(ctx context.Context, in layouts.Input) (*appdocuments.File, error)
	PreviewImage(ctx context.Context, in layouts.Input) (*appdocuments.File, error)
}

type Handler struct {
	svc     service
	preview previewer
}

func NewHandler(svc service, preview previewer) *Handler { return &Handler{svc: svc, preview: preview} }

var _ genlayouts.ServerInterface = (*Handler)(nil)

// Register mounts the layout routes on rg.
func Register(rg gin.IRouter, db *gorm.DB, outbox eventrecord.Enqueuer, preview previewer) {
	genlayouts.RegisterHandlers(rg, NewHandler(applayouts.NewService(db, repositories.NewLayoutRepo(db), outbox), preview))
}

func (h *Handler) ListLayouts(c *gin.Context) {
	list, err := h.svc.List(c.Request.Context())
	if err != nil {
		fail(c, err)
		return
	}
	data := make([]genlayouts.Layout, len(list))
	for i, l := range list {
		data[i] = toGen(l)
	}
	c.JSON(http.StatusOK, genlayouts.LayoutListResponse{Data: &data})
}

func (h *Handler) ListLayoutPresets(c *gin.Context) {
	presets := layouts.Presets()
	data := make([]genlayouts.LayoutInput, len(presets))
	for i, p := range presets {
		footer := p.Footer
		data[i] = genlayouts.LayoutInput{Name: p.Name, Style: genlayouts.LayoutStyle(p.Style), AccentColor: p.AccentColor, Font: genlayouts.LayoutFont(p.Font),
			LogoSide: genlayouts.LogoSide(p.LogoSide), AddressSide: genlayouts.LayoutSide(p.AddressSide), Footer: &footer}
	}
	c.JSON(http.StatusOK, genlayouts.LayoutPresetsResponse{Data: &data})
}

func (h *Handler) CreateLayout(c *gin.Context) {
	in, ok := bind(c)
	if !ok {
		return
	}
	l, err := h.svc.Create(c.Request.Context(), in)
	if err != nil {
		fail(c, err)
		return
	}
	data := toGen(*l)
	c.JSON(http.StatusCreated, genlayouts.LayoutResponse{Data: &data})
}

func (h *Handler) PreviewLayout(c *gin.Context, params genlayouts.PreviewLayoutParams) {
	in, ok := bind(c)
	if !ok {
		return
	}
	if params.Format != nil && *params.Format == genlayouts.Png {
		f, err := h.preview.PreviewImage(c.Request.Context(), in)
		if err != nil {
			fail(c, err)
			return
		}
		c.Header("Cache-Control", "no-store")
		c.Data(http.StatusOK, "image/png", f.Data)
		return
	}
	f, err := h.preview.Preview(c.Request.Context(), in)
	if err != nil {
		fail(c, err)
		return
	}
	dochttp.WritePDF(c, f)
}

func (h *Handler) GetLayout(c *gin.Context, id genlayouts.Id) {
	l, err := h.svc.Get(c.Request.Context(), id.String())
	h.write(c, l, err)
}

func (h *Handler) UpdateLayout(c *gin.Context, id genlayouts.Id) {
	in, ok := bind(c)
	if !ok {
		return
	}
	l, err := h.svc.Update(c.Request.Context(), id.String(), in)
	h.write(c, l, err)
}

func (h *Handler) DeleteLayout(c *gin.Context, id genlayouts.Id) {
	if err := h.svc.Delete(c.Request.Context(), id.String()); err != nil {
		fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handler) SetLayoutDefaults(c *gin.Context, id genlayouts.Id) {
	var req genlayouts.SetLayoutDefaultsJSONRequestBody
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	kinds := make([]layouts.Kind, len(req.Kinds))
	for i, k := range req.Kinds {
		kinds[i] = layouts.Kind(k)
	}
	l, err := h.svc.SetDefaults(c.Request.Context(), id.String(), kinds)
	h.write(c, l, err)
}

func (h *Handler) write(c *gin.Context, l *layouts.Layout, err error) {
	if err != nil {
		fail(c, err)
		return
	}
	data := toGen(*l)
	c.JSON(http.StatusOK, genlayouts.LayoutResponse{Data: &data})
}

func bind(c *gin.Context) (layouts.Input, bool) {
	var req genlayouts.LayoutInput
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return layouts.Input{}, false
	}
	in := layouts.Input{Name: req.Name, Style: layouts.Style(req.Style), AccentColor: req.AccentColor, Font: layouts.Font(req.Font),
		LogoSide: layouts.Side(req.LogoSide), AddressSide: layouts.Side(req.AddressSide)}
	if req.Footer != nil {
		in.Footer = *req.Footer
	}
	if req.Logo != nil {
		in.Logo = &layouts.Logo{ContentType: string(req.Logo.ContentType), Data: req.Logo.Data}
	}
	if req.LogoSize != nil {
		in.LogoSize = layouts.LogoSize(*req.LogoSize)
	}
	if req.TextSize != nil {
		in.TextSize = layouts.TextSize(*req.TextSize)
	}
	if req.HiddenDetails != nil {
		for _, d := range *req.HiddenDetails {
			in.HiddenDetails = append(in.HiddenDetails, layouts.SenderDetail(d))
		}
	}
	if req.HiddenFacts != nil {
		for _, f := range *req.HiddenFacts {
			in.HiddenFacts = append(in.HiddenFacts, layouts.Fact(f))
		}
	}
	in.HidePaymentText = req.HidePaymentText != nil && *req.HidePaymentText
	in.ShowPaymentQR = req.ShowPaymentQr != nil && *req.ShowPaymentQr
	return in, true
}

func toGen(l layouts.Layout) genlayouts.Layout {
	out := genlayouts.Layout{Id: l.ID, Name: l.Name, Style: genlayouts.LayoutStyle(l.Style), AccentColor: l.AccentColor, Font: genlayouts.LayoutFont(l.Font),
		LogoSide: genlayouts.LogoSide(l.LogoSide), AddressSide: genlayouts.LayoutSide(l.AddressSide), Footer: l.Footer,
		LogoSize: genlayouts.LogoSize(l.LogoSize), TextSize: genlayouts.TextSize(l.TextSize), HidePaymentText: l.HidePaymentText, ShowPaymentQr: l.ShowPaymentQR,
		HiddenDetails: []genlayouts.SenderDetail{}, HiddenFacts: []genlayouts.DocumentFact{},
		DefaultFor: defaultFor(l.Defaults), CreatedAt: l.CreatedAt, UpdatedAt: l.UpdatedAt}
	for _, d := range l.HiddenDetails {
		out.HiddenDetails = append(out.HiddenDetails, genlayouts.SenderDetail(d))
	}
	for _, f := range l.HiddenFacts {
		out.HiddenFacts = append(out.HiddenFacts, genlayouts.DocumentFact(f))
	}
	if l.Logo != nil {
		out.Logo = &genlayouts.Logo{ContentType: genlayouts.LogoContentType(l.Logo.ContentType), Data: l.Logo.Data}
	}
	return out
}

func fail(c *gin.Context, err error) {
	switch {
	case errors.Is(err, layouts.ErrNotFound):
		middleware.FailErr(c, http.StatusNotFound, "NOT_FOUND", err)
	case errors.Is(err, layouts.ErrLastLayout):
		middleware.FailErr(c, http.StatusConflict, "CONFLICT", err)
	case errors.Is(err, layouts.ErrNameRequired), errors.Is(err, layouts.ErrNameTooLong), errors.Is(err, layouts.ErrInvalidStyle), errors.Is(err, layouts.ErrInvalidKind),
		errors.Is(err, layouts.ErrInvalidColor), errors.Is(err, layouts.ErrInvalidFont), errors.Is(err, layouts.ErrInvalidSide),
		errors.Is(err, layouts.ErrFooterTooLong), errors.Is(err, layouts.ErrInvalidLogo), errors.Is(err, layouts.ErrLogoTooLarge),
		errors.Is(err, layouts.ErrInvalidLogoSize), errors.Is(err, layouts.ErrInvalidTextSize), errors.Is(err, layouts.ErrInvalidDetail),
		errors.Is(err, layouts.ErrInvalidFact):
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
	default:
		log.Printf("layouts: %v", err)
		middleware.Fail(c, http.StatusInternalServerError, "INTERNAL", "internal server error")
	}
}

func defaultFor(kinds []layouts.Kind) []genlayouts.LayoutKind {
	out := make([]genlayouts.LayoutKind, len(kinds))
	for i, k := range kinds {
		out[i] = genlayouts.LayoutKind(k)
	}
	return out
}
