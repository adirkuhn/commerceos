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
	Create(ctx context.Context, k layouts.Kind, name string, in layouts.Input) (*layouts.Layout, error)
	Update(ctx context.Context, id, name string, in layouts.Input) (*layouts.Layout, error)
	MakeDefault(ctx context.Context, id string) error
	Delete(ctx context.Context, id string) error
}

type previewer interface {
	Preview(ctx context.Context, k layouts.Kind, in layouts.Input) (*appdocuments.File, error)
	PreviewImage(ctx context.Context, k layouts.Kind, in layouts.Input) (*appdocuments.File, error)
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
		data[i] = genlayouts.LayoutInput{Style: genlayouts.LayoutStyle(p.Style), AccentColor: p.AccentColor, Font: genlayouts.LayoutFont(p.Font),
			LogoSide: genlayouts.LogoSide(p.LogoSide), AddressSide: genlayouts.LayoutSide(p.AddressSide), Footer: p.Footer,
			LogoSize: genlayouts.LogoSize(layouts.LogoMedium), TextSize: genlayouts.TextSize(layouts.TextNormal),
			HidePaymentText: p.HidePaymentText, ShowPaymentQr: p.ShowPaymentQR,
			HiddenDetails: []genlayouts.SenderDetail{}, HiddenFacts: []genlayouts.DocumentFact{}}
	}
	c.JSON(http.StatusOK, genlayouts.LayoutPresetsResponse{Data: &data})
}

func (h *Handler) PreviewLayout(c *gin.Context, params genlayouts.PreviewLayoutParams) {
	req, ok := bind(c)
	if !ok {
		return
	}
	in := inputOf(req)
	kind := layouts.KindInvoice
	if params.Kind != nil {
		kind = layouts.Kind(*params.Kind)
	}
	if params.Format != nil && *params.Format == genlayouts.Png {
		f, err := h.preview.PreviewImage(c.Request.Context(), kind, in)
		if err != nil {
			fail(c, err)
			return
		}
		c.Header("Cache-Control", "no-store")
		c.Data(http.StatusOK, "image/png", f.Data)
		return
	}
	f, err := h.preview.Preview(c.Request.Context(), kind, in)
	if err != nil {
		fail(c, err)
		return
	}
	dochttp.WritePDF(c, f)
}

func (h *Handler) CreateLayout(c *gin.Context) {
	req, ok := bind(c)
	if !ok {
		return
	}
	l, err := h.svc.Create(c.Request.Context(), layouts.Kind(req.Kind), req.Name, inputOf(req))
	if err != nil {
		fail(c, err)
		return
	}
	data := toGen(*l)
	c.JSON(http.StatusCreated, genlayouts.LayoutResponse{Data: &data})
}

func (h *Handler) UpdateLayout(c *gin.Context, id string) {
	req, ok := bind(c)
	if !ok {
		return
	}
	l, err := h.svc.Update(c.Request.Context(), id, req.Name, inputOf(req))
	if err != nil {
		fail(c, err)
		return
	}
	data := toGen(*l)
	c.JSON(http.StatusOK, genlayouts.LayoutResponse{Data: &data})
}

func (h *Handler) MakeLayoutDefault(c *gin.Context, id string) {
	if err := h.svc.MakeDefault(c.Request.Context(), id); err != nil {
		fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handler) DeleteLayout(c *gin.Context, id string) {
	if err := h.svc.Delete(c.Request.Context(), id); err != nil {
		fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// bind reads a layout as sent: its content, with a name and type when
// saved (LayoutCreate holds every field of LayoutInput and LayoutSave).
func bind(c *gin.Context) (genlayouts.LayoutCreate, bool) {
	var req genlayouts.LayoutCreate
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return req, false
	}
	return req, true
}

func inputOf(req genlayouts.LayoutCreate) layouts.Input {
	in := layouts.Input{Style: layouts.Style(req.Style), AccentColor: req.AccentColor, Font: layouts.Font(req.Font),
		LogoSide: layouts.Side(req.LogoSide), AddressSide: layouts.Side(req.AddressSide)}
	in.Footer = req.Footer
	if req.Logo != nil {
		in.Logo = &layouts.Logo{ContentType: string(req.Logo.ContentType), Data: req.Logo.Data}
	}
	in.LogoSize = layouts.LogoSize(req.LogoSize)
	in.TextSize = layouts.TextSize(req.TextSize)
	for _, d := range req.HiddenDetails {
		in.HiddenDetails = append(in.HiddenDetails, layouts.SenderDetail(d))
	}
	for _, f := range req.HiddenFacts {
		in.HiddenFacts = append(in.HiddenFacts, layouts.Fact(f))
	}
	in.HidePaymentText = req.HidePaymentText
	in.ShowPaymentQR = req.ShowPaymentQr
	return in
}

func toGen(l layouts.Layout) genlayouts.Layout {
	out := genlayouts.Layout{Id: l.ID, Kind: genlayouts.LayoutKind(l.Kind), Name: l.Name, IsDefault: l.IsDefault, Style: genlayouts.LayoutStyle(l.Style), AccentColor: l.AccentColor, Font: genlayouts.LayoutFont(l.Font),
		LogoSide: genlayouts.LogoSide(l.LogoSide), AddressSide: genlayouts.LayoutSide(l.AddressSide), Footer: l.Footer,
		LogoSize: genlayouts.LogoSize(l.LogoSize), TextSize: genlayouts.TextSize(l.TextSize), HidePaymentText: l.HidePaymentText, ShowPaymentQr: l.ShowPaymentQR,
		HiddenDetails: []genlayouts.SenderDetail{}, HiddenFacts: []genlayouts.DocumentFact{},
		CreatedAt: l.CreatedAt, UpdatedAt: l.UpdatedAt}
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
	case errors.Is(err, layouts.ErrNameTaken), errors.Is(err, layouts.ErrDefaultInUse):
		middleware.FailErr(c, http.StatusConflict, "CONFLICT", err)
	case errors.Is(err, layouts.ErrInvalidStyle), errors.Is(err, layouts.ErrInvalidKind),
		errors.Is(err, layouts.ErrInvalidColor), errors.Is(err, layouts.ErrInvalidFont), errors.Is(err, layouts.ErrInvalidSide),
		errors.Is(err, layouts.ErrFooterTooLong), errors.Is(err, layouts.ErrInvalidLogo), errors.Is(err, layouts.ErrLogoTooLarge),
		errors.Is(err, layouts.ErrInvalidLogoSize), errors.Is(err, layouts.ErrInvalidTextSize), errors.Is(err, layouts.ErrInvalidDetail),
		errors.Is(err, layouts.ErrInvalidFact), errors.Is(err, layouts.ErrNameRequired), errors.Is(err, layouts.ErrNameTooLong):
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
	default:
		log.Printf("layouts: %v", err)
		middleware.Fail(c, http.StatusInternalServerError, "INTERNAL", "internal server error")
	}
}
