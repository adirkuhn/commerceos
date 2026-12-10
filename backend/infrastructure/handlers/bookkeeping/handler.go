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

type createVATCodeUC interface {
	Execute(ctx context.Context, name string, rateBasisPoints int) (vat.Code, error)
}

type setRevenueAccountUC interface {
	Execute(ctx context.Context, codeID string, accountID *string) (vat.Code, error)
}

type lineUsageUC interface {
	Execute(ctx context.Context) (appbookkeeping.LineUsage, error)
}

type Handler struct {
	listVATCodes   listVATCodesUC
	importVATCodes importVATCodesUC
	createVATCode  createVATCodeUC
	lineUsage      lineUsageUC
	setRevenue     setRevenueAccountUC
}

func NewHandler(listVATCodes listVATCodesUC, importVATCodes importVATCodesUC) *Handler {
	return &Handler{listVATCodes: listVATCodes, importVATCodes: importVATCodes}
}

// WithExtras adds adding a code and the lines' most used codes.
func (h *Handler) WithExtras(create createVATCodeUC, usage lineUsageUC) *Handler {
	h.createVATCode, h.lineUsage = create, usage
	return h
}

// WithRevenue adds picking a sales code's revenue account.
func (h *Handler) WithRevenue(set setRevenueAccountUC) *Handler {
	h.setRevenue = set
	return h
}

// Register mounts the bookkeeping routes on rg. Every role reads; only
// owners and admins change the shop's VAT codes.
func Register(rg gin.IRouter, db *gorm.DB) {
	codes := repositories.NewVATCodeRepo(db)
	outbox := repositories.NewOutboxRepository(db)
	h := NewHandler(appbookkeeping.NewListVATCodesUseCase(db, codes),
		appbookkeeping.NewImportVATCodesUseCase(db, codes, repositories.NewTenantSettingsRepo(db), outbox).
			WithRevenue(appbookkeeping.NewRevenueLinker(repositories.NewLedgerRepo(db), codes))).
		WithExtras(appbookkeeping.NewCreateVATCodeUseCase(db, codes, outbox),
			appbookkeeping.NewLineUsageUseCase(db, repositories.NewLineUsageRepo(db))).
		WithRevenue(appbookkeeping.NewSetRevenueAccountUseCase(db, codes, repositories.NewLedgerRepo(db),
			repositories.NewLedgerSetupRepo(db), repositories.NewPostingRepo(db), outbox))
	rg.Use(middleware.RequireRoleForWrites(middleware.RoleCustomerOwner, middleware.RoleCustomerAdmin, middleware.RoleSuperAdmin))
	genbookkeeping.RegisterHandlers(rg, h)
}

func (h *Handler) CreateVatCode(c *gin.Context) {
	var req genbookkeeping.CreateVatCodeJSONRequestBody
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	code, err := h.createVATCode.Execute(c.Request.Context(), req.Name, req.RateBasisPoints)
	switch {
	case errors.Is(err, vat.ErrNameRequired), errors.Is(err, vat.ErrInvalidRate):
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
	case err != nil:
		log.Printf("bookkeeping: create vat code: %v", err)
		middleware.Fail(c, http.StatusInternalServerError, "INTERNAL", "internal server error")
	default:
		c.JSON(http.StatusCreated, genbookkeeping.VatCodeResponse{Data: &(*toGenCodes([]vat.Code{code}))[0]})
	}
}

func (h *Handler) SetVatCodeRevenueAccount(c *gin.Context, id string) {
	var req genbookkeeping.SetVatCodeRevenueAccountJSONRequestBody
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	code, err := h.setRevenue.Execute(c.Request.Context(), id, req.RevenueAccountId)
	switch {
	case errors.Is(err, vat.ErrCodeNotFound):
		middleware.FailErr(c, http.StatusNotFound, "NOT_FOUND", err)
	case errors.Is(err, vat.ErrRevenueNotSales), errors.Is(err, vat.ErrRevenueAccount):
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
	case err != nil:
		log.Printf("bookkeeping: set vat code revenue account: %v", err)
		middleware.Fail(c, http.StatusInternalServerError, "INTERNAL", "internal server error")
	default:
		c.JSON(http.StatusOK, genbookkeeping.VatCodeResponse{Data: &(*toGenCodes([]vat.Code{code}))[0]})
	}
}

func (h *Handler) GetLineUsage(c *gin.Context) {
	usage, err := h.lineUsage.Execute(c.Request.Context())
	if err != nil {
		log.Printf("bookkeeping: line usage: %v", err)
		middleware.Fail(c, http.StatusInternalServerError, "INTERNAL", "internal server error")
		return
	}
	c.JSON(http.StatusOK, genbookkeeping.LineUsageResponse{Data: &genbookkeeping.LineUsage{
		VatCodeIds: nonNil(usage.VATCodeIDs), CategoryIds: nonNil(usage.CategoryIDs)}})
}

func nonNil(ids []string) []string {
	if ids == nil {
		return []string{}
	}
	return ids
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
			Country: countryRef(v.Country), RevenueAccountId: v.RevenueAccountID,
		})
	}
	return &out
}

// countryRef is an OSS code's country, nil for the shop's own codes.
func countryRef(c string) *string {
	if c == "" {
		return nil
	}
	return &c
}
