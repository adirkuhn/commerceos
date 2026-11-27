// Package bookkeeping serves the bookkeeping API (api/bookkeeping): VAT
// codes and the chart of accounts.
package bookkeeping

import (
	"context"
	"errors"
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

type importVATCodesUC interface {
	Execute(ctx context.Context, country string) ([]vat.Code, error)
}

type Handler struct {
	listVATCodes   listVATCodesUC
	importVATCodes importVATCodesUC
}

func NewHandler(listVATCodes listVATCodesUC, importVATCodes importVATCodesUC) *Handler {
	return &Handler{listVATCodes: listVATCodes, importVATCodes: importVATCodes}
}

// Register mounts the bookkeeping routes on rg.
func Register(rg gin.IRouter, db *gorm.DB) {
	codes := repositories.NewVATCodeRepo(db)
	h := NewHandler(appbookkeeping.NewListVATCodesUseCase(db, codes),
		appbookkeeping.NewImportVATCodesUseCase(db, codes, repositories.NewTenantSettingsRepo(db), repositories.NewOutboxRepository(db)))
	genbookkeeping.RegisterHandlers(rg, h)
}

func (h *Handler) ImportVatCodes(c *gin.Context) {
	var req genbookkeeping.ImportVatCodesJSONRequestBody
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	codes, err := h.importVATCodes.Execute(c.Request.Context(), req.Country)
	switch {
	case errors.Is(err, vat.ErrUnsupportedCountry):
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
	case err != nil:
		log.Printf("bookkeeping: import vat codes: %v", err)
		middleware.Fail(c, http.StatusInternalServerError, "INTERNAL", "internal server error")
	default:
		c.JSON(http.StatusOK, genbookkeeping.VatCodeListResponse{Data: toGenCodes(codes)})
	}
}

func (h *Handler) ListTaxCountries(c *gin.Context) {
	out := []genbookkeeping.TaxCountry{}
	for _, tc := range appbookkeeping.TaxCountries() {
		out = append(out, genbookkeeping.TaxCountry{Country: tc.Country, VatCodes: tc.VATCodes, ChartSchemes: tc.ChartSchemes})
	}
	c.JSON(http.StatusOK, genbookkeeping.TaxCountryListResponse{Data: &out})
}

func (h *Handler) ListVatCodes(c *gin.Context) {
	codes, err := h.listVATCodes.Execute(c.Request.Context())
	if err != nil {
		log.Printf("bookkeeping: list vat codes: %v", err)
		middleware.Fail(c, http.StatusInternalServerError, "INTERNAL", "internal server error")
		return
	}
	c.JSON(http.StatusOK, genbookkeeping.VatCodeListResponse{Data: toGenCodes(codes)})
}

func toGenCodes(codes []vat.Code) *[]genbookkeeping.VatCode {
	out := make([]genbookkeeping.VatCode, 0, len(codes))
	for _, v := range codes {
		boxes := v.Boxes
		if boxes == nil {
			boxes = []string{}
		}
		out = append(out, genbookkeeping.VatCode{
			Id: v.ID, Key: v.Key, Name: v.Name, Kind: genbookkeeping.VatCodeKind(v.Kind),
			RateBasisPoints: v.RateBasisPoints, Boxes: boxes, Active: v.Active, Position: v.Position, IsDefault: v.IsDefault,
		})
	}
	return &out
}
