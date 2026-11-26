// Package bookkeeping serves the bookkeeping API (api/bookkeeping): VAT
// codes and the chart of accounts.
package bookkeeping

import (
	"context"
	"log"
	"net/http"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	genbookkeeping "github.com/adirkuhn/commerceos/api/bookkeeping"
	appbookkeeping "github.com/adirkuhn/commerceos/application/bookkeeping"
	"github.com/adirkuhn/commerceos/domain/vat"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
)

type listVATCodesUC interface {
	Execute(ctx context.Context) ([]vat.Code, error)
}

type Handler struct {
	listVATCodes listVATCodesUC
}

func NewHandler(listVATCodes listVATCodesUC) *Handler {
	return &Handler{listVATCodes: listVATCodes}
}

// Register mounts the bookkeeping routes on rg.
func Register(rg gin.IRouter, db *gorm.DB) {
	h := NewHandler(appbookkeeping.NewListVATCodesUseCase(db, repositories.NewVATCodeRepo(db)))
	genbookkeeping.RegisterHandlers(rg, h)
}

func (h *Handler) ListVatCodes(c *gin.Context) {
	codes, err := h.listVATCodes.Execute(c.Request.Context())
	if err != nil {
		log.Printf("bookkeeping: list vat codes: %v", err)
		middleware.Fail(c, http.StatusInternalServerError, "INTERNAL", "internal server error")
		return
	}
	out := make([]genbookkeeping.VatCode, 0, len(codes))
	for _, v := range codes {
		boxes := v.Boxes
		if boxes == nil {
			boxes = []string{}
		}
		out = append(out, genbookkeeping.VatCode{
			Id: v.ID, Key: v.Key, Name: v.Name, Kind: genbookkeeping.VatCodeKind(v.Kind),
			RateBasisPoints: v.RateBasisPoints, Boxes: boxes, Active: v.Active, Position: v.Position,
		})
	}
	c.JSON(http.StatusOK, genbookkeeping.VatCodeListResponse{Data: &out})
}
