// Package tax serves the channel tax-class links (api/tax): which of the
// shop's sales VAT codes a sales channel's own tax class stands for.
package tax

import (
	"context"
	"errors"
	"log"
	"net/http"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	gentax "github.com/adirkuhn/commerceos/api/tax"
	apptax "github.com/adirkuhn/commerceos/application/tax"
	taxDomain "github.com/adirkuhn/commerceos/domain/tax"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
)

type upsertExternalTaxClassLinkUC interface {
	Execute(ctx context.Context, in apptax.UpsertExternalTaxClassLinkInput) (*taxDomain.ExternalTaxClassLink, error)
}
type deleteExternalTaxClassLinkUC interface {
	Execute(ctx context.Context, id string) error
}
type listExternalTaxClassLinksUC interface {
	Execute(ctx context.Context) ([]taxDomain.ExternalTaxClassLink, error)
}

type Handler struct {
	upsertExternalTaxClassLink upsertExternalTaxClassLinkUC
	deleteExternalTaxClassLink deleteExternalTaxClassLinkUC
	listExternalTaxClassLinks  listExternalTaxClassLinksUC
}

func NewHandler(upsert upsertExternalTaxClassLinkUC, del deleteExternalTaxClassLinkUC, list listExternalTaxClassLinksUC) *Handler {
	return &Handler{upsertExternalTaxClassLink: upsert, deleteExternalTaxClassLink: del, listExternalTaxClassLinks: list}
}

func Register(rg gin.IRouter, db *gorm.DB) {
	linkRepo := repositories.NewExternalTaxClassLinkRepo(db)
	outboxRepo := repositories.NewOutboxRepository(db)
	gentax.RegisterHandlers(rg, NewHandler(
		apptax.NewUpsertExternalTaxClassLinkUseCase(db, linkRepo, repositories.NewVATCodeRepo(db), outboxRepo),
		apptax.NewDeleteExternalTaxClassLinkUseCase(db, linkRepo, outboxRepo),
		apptax.NewListExternalTaxClassLinksUseCase(db, linkRepo),
	))
}

func (h *Handler) ListExternalTaxClassLinks(c *gin.Context) {
	links, err := h.listExternalTaxClassLinks.Execute(c.Request.Context())
	if err := mapError(c, err); err != nil {
		return
	}
	middleware.OK(c, toGenExternalTaxClassLinks(links))
}

func (h *Handler) UpsertExternalTaxClassLink(c *gin.Context) {
	var req gentax.UpsertExternalTaxClassLinkRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	link, err := h.upsertExternalTaxClassLink.Execute(c.Request.Context(), apptax.UpsertExternalTaxClassLinkInput{
		Provider: req.Provider, ExternalSlug: req.ExternalSlug, VATCodeID: req.VatCodeId,
	})
	if err := mapError(c, err); err != nil {
		return
	}
	middleware.OK(c, toGenExternalTaxClassLink(*link))
}

func (h *Handler) DeleteExternalTaxClassLink(c *gin.Context, id gentax.Id) {
	if err := mapError(c, h.deleteExternalTaxClassLink.Execute(c.Request.Context(), id)); err != nil {
		return
	}
	middleware.OK(c, nil)
}

func toGenExternalTaxClassLink(l taxDomain.ExternalTaxClassLink) gentax.ExternalTaxClassLink {
	return gentax.ExternalTaxClassLink{
		Id: l.ID, Provider: l.Provider, ExternalSlug: l.ExternalSlug, VatCodeId: l.VATCodeID,
		CreatedAt: l.CreatedAt, UpdatedAt: l.UpdatedAt,
	}
}

func toGenExternalTaxClassLinks(links []taxDomain.ExternalTaxClassLink) []gentax.ExternalTaxClassLink {
	out := make([]gentax.ExternalTaxClassLink, len(links))
	for i, l := range links {
		out[i] = toGenExternalTaxClassLink(l)
	}
	return out
}

func mapError(c *gin.Context, err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, taxDomain.ErrExternalTaxClassLinkNotFound):
		middleware.FailErr(c, http.StatusNotFound, "NOT_FOUND", err)
	case errors.Is(err, taxDomain.ErrProviderRequired), errors.Is(err, taxDomain.ErrUnknownVATCode):
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
	default:
		log.Printf("tax: unhandled error: %v", err)
		middleware.Fail(c, http.StatusInternalServerError, "INTERNAL", "internal server error")
	}
	return err
}
