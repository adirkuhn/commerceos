// Package senders serves the sender identities API (api/senders).
package senders

import (
	"context"
	"errors"
	"log"
	"net/http"

	"github.com/gin-gonic/gin"
	openapi_types "github.com/oapi-codegen/runtime/types"
	"gorm.io/gorm"

	gensenders "github.com/adirkuhn/commerceos/api/senders"
	"github.com/adirkuhn/commerceos/application/eventrecord"
	appsenders "github.com/adirkuhn/commerceos/application/senders"
	"github.com/adirkuhn/commerceos/domain/senders"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
)

type service interface {
	List(ctx context.Context) ([]senders.Identity, error)
	Get(ctx context.Context, id string) (*senders.Identity, error)
	Create(ctx context.Context, in senders.Input) (*senders.Identity, error)
	Update(ctx context.Context, id string, in senders.Input) (*senders.Identity, error)
	Archive(ctx context.Context, id string) (*senders.Identity, error)
	Restore(ctx context.Context, id string) (*senders.Identity, error)
}

type Handler struct{ svc service }

func NewHandler(svc service) *Handler { return &Handler{svc: svc} }

var _ gensenders.ServerInterface = (*Handler)(nil)

// Register mounts the sender identity routes on rg.
func Register(rg gin.IRouter, db *gorm.DB, outbox eventrecord.Enqueuer) {
	gensenders.RegisterHandlers(rg, NewHandler(NewService(db, outbox)))
}

// NewService is the sender identities' use cases on the shop's database.
func NewService(db *gorm.DB, outbox eventrecord.Enqueuer) *appsenders.Service {
	return appsenders.NewService(db, repositories.NewSenderIdentityRepo(db), outbox)
}

func (h *Handler) ListSenderIdentities(c *gin.Context) {
	list, err := h.svc.List(c.Request.Context())
	if err != nil {
		fail(c, err)
		return
	}
	data := make([]gensenders.SenderIdentity, len(list))
	for i, s := range list {
		data[i] = toGen(s)
	}
	c.JSON(http.StatusOK, gensenders.SenderIdentityListResponse{Data: &data})
}

func (h *Handler) CreateSenderIdentity(c *gin.Context) {
	in, ok := bind(c)
	if !ok {
		return
	}
	i, err := h.svc.Create(c.Request.Context(), in)
	h.answer(c, http.StatusCreated, i, err)
}

func (h *Handler) GetSenderIdentity(c *gin.Context, id openapi_types.UUID) {
	i, err := h.svc.Get(c.Request.Context(), id.String())
	h.answer(c, http.StatusOK, i, err)
}

func (h *Handler) UpdateSenderIdentity(c *gin.Context, id openapi_types.UUID) {
	in, ok := bind(c)
	if !ok {
		return
	}
	i, err := h.svc.Update(c.Request.Context(), id.String(), in)
	h.answer(c, http.StatusOK, i, err)
}

func (h *Handler) ArchiveSenderIdentity(c *gin.Context, id openapi_types.UUID) {
	i, err := h.svc.Archive(c.Request.Context(), id.String())
	h.answer(c, http.StatusOK, i, err)
}

func (h *Handler) RestoreSenderIdentity(c *gin.Context, id openapi_types.UUID) {
	i, err := h.svc.Restore(c.Request.Context(), id.String())
	h.answer(c, http.StatusOK, i, err)
}

func (h *Handler) answer(c *gin.Context, status int, i *senders.Identity, err error) {
	if err != nil {
		fail(c, err)
		return
	}
	data := toGen(*i)
	c.JSON(status, gensenders.SenderIdentityResponse{Data: &data})
}

func bind(c *gin.Context) (senders.Input, bool) {
	var req gensenders.SenderIdentityInput
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return senders.Input{}, false
	}
	return inputOf(req), true
}

func inputOf(req gensenders.SenderIdentityInput) senders.Input {
	in := senders.Input{
		TradingName: req.TradingName, LegalName: str(req.LegalName), VATNumber: str(req.VatNumber), ChamberOfCommerce: str(req.ChamberOfCommerce),
		Email: str(req.Email), ReplyTo: str(req.ReplyTo), Phone: str(req.Phone), Website: str(req.Website),
		IBAN: str(req.Iban), BIC: str(req.Bic), BankAccountName: str(req.BankAccountName),
	}
	if a := req.Address; a != nil {
		in.Address = senders.Address{Street: str(a.Street), HouseNumber: str(a.HouseNumber), PostalCode: str(a.PostalCode), City: str(a.City),
			Country: str(a.Country)}
	}
	if req.Logo != nil {
		in.Logo = &senders.Logo{ContentType: string(req.Logo.ContentType), Data: req.Logo.Data}
	}
	return in
}

func toGen(i senders.Identity) gensenders.SenderIdentity {
	a := i.Address
	out := gensenders.SenderIdentity{
		Id: i.ID, TradingName: i.TradingName, LegalName: i.LegalName, VatNumber: i.VATNumber, ChamberOfCommerce: i.ChamberOfCommerce,
		Address: gensenders.SenderAddress{Street: &a.Street, HouseNumber: &a.HouseNumber, PostalCode: &a.PostalCode, City: &a.City, Country: &a.Country},
		Email:   i.Email, ReplyTo: i.ReplyTo, Phone: i.Phone, Website: i.Website, Iban: i.IBAN, Bic: i.BIC, BankAccountName: i.BankAccountName,
		ArchivedAt: i.ArchivedAt, CreatedAt: i.CreatedAt, UpdatedAt: i.UpdatedAt,
	}
	if i.Logo != nil {
		out.Logo = &gensenders.SenderLogo{ContentType: gensenders.SenderLogoContentType(i.Logo.ContentType), Data: i.Logo.Data}
	}
	return out
}

func str(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func fail(c *gin.Context, err error) {
	switch {
	case errors.Is(err, senders.ErrNotFound):
		middleware.FailErr(c, http.StatusNotFound, "NOT_FOUND", err)
	case errors.Is(err, senders.ErrNameTaken):
		middleware.FailErr(c, http.StatusConflict, "CONFLICT", err)
	case errors.Is(err, senders.ErrNameRequired), errors.Is(err, senders.ErrNameTooLong), errors.Is(err, senders.ErrFieldTooLong),
		errors.Is(err, senders.ErrInvalidEmail), errors.Is(err, senders.ErrInvalidIBAN), errors.Is(err, senders.ErrInvalidBIC),
		errors.Is(err, senders.ErrBankDetailsWithoutIBAN), errors.Is(err, senders.ErrInvalidVATNumber), errors.Is(err, senders.ErrInvalidCountry),
		errors.Is(err, senders.ErrInvalidWebsite), errors.Is(err, senders.ErrInvalidLogo), errors.Is(err, senders.ErrLogoTooLarge):
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
	default:
		log.Printf("senders: %v", err)
		middleware.Fail(c, http.StatusInternalServerError, "INTERNAL", "internal server error")
	}
}

// PickError answers a refused sender identity pick on a workflow or a
// document; handled reports whether err was one.
func PickError(c *gin.Context, err error) (handled bool) {
	switch {
	case errors.Is(err, senders.ErrNotFound), errors.Is(err, senders.ErrArchived):
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
	case errors.Is(err, senders.ErrFixed):
		middleware.FailErr(c, http.StatusConflict, "CONFLICT", err)
	default:
		return false
	}
	return true
}
