// Package owners serves the owners API (api/owners): the legal form, the
// partners and each financial year's profit split.
package owners

import (
	"context"
	"errors"
	"log"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	genowners "github.com/adirkuhn/commerceos/api/owners"
	appowners "github.com/adirkuhn/commerceos/application/owners"
	"github.com/adirkuhn/commerceos/domain/errs"
	"github.com/adirkuhn/commerceos/domain/owners"
	"github.com/adirkuhn/commerceos/domain/periods"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

// Service is application/owners.
type Service interface {
	LegalForm(ctx context.Context) (owners.LegalForm, error)
	SetLegalForm(ctx context.Context, f owners.LegalForm) error
	Partners(ctx context.Context) ([]owners.Partner, error)
	Partner(ctx context.Context, id string) (owners.Partner, error)
	CreatePartner(ctx context.Context, d owners.Draft) (owners.Partner, error)
	UpdatePartner(ctx context.Context, id string, c owners.Change) (owners.Partner, error)
	ArchivePartner(ctx context.Context, id string) (owners.Partner, error)
	Split(ctx context.Context, yearID string) (appowners.YearSplit, error)
	SetSplit(ctx context.Context, yearID string, shares []owners.Share) (appowners.YearSplit, error)
}

type Handler struct{ svc Service }

var _ genowners.ServerInterface = (*Handler)(nil)

func NewHandler(svc Service) *Handler { return &Handler{svc: svc} }

// Mount registers h on rg: every role reads, only owners and admins
// change, as everywhere in the books.
func Mount(rg gin.IRouter, h *Handler) {
	rg.Use(middleware.RequireRoleForWrites(middleware.RoleCustomerOwner, middleware.RoleCustomerAdmin, middleware.RoleSuperAdmin))
	genowners.RegisterHandlers(rg, h)
}

func fail(c *gin.Context, err error) {
	var coded *errs.Coded
	switch {
	case errors.Is(err, owners.ErrPartnerNotFound), errors.Is(err, periods.ErrYearNotFound):
		middleware.FailErr(c, http.StatusNotFound, "NOT_FOUND", err)
	case errors.Is(err, owners.ErrYearClosed):
		middleware.FailErr(c, http.StatusConflict, "CONFLICT", err)
	case errors.As(err, &coded):
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
	default:
		log.Printf("owners: %v", err)
		middleware.Fail(c, http.StatusInternalServerError, "INTERNAL_ERROR", "internal server error")
	}
}

func badRequest(c *gin.Context) {
	middleware.Fail(c, http.StatusBadRequest, "BAD_REQUEST", "the request body does not match the contract")
}

func legalForm(f owners.LegalForm) genowners.LegalFormResponse {
	return genowners.LegalFormResponse{Data: genowners.LegalFormState{LegalForm: genowners.LegalForm(f), SplitsProfit: f.SplitsProfit(), MaxPartners: f.MaxPartners()}}
}

func (h *Handler) GetLegalForm(c *gin.Context) {
	f, err := h.svc.LegalForm(c.Request.Context())
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, legalForm(f))
}

func (h *Handler) SetLegalForm(c *gin.Context) {
	var in genowners.LegalFormBody
	if err := c.ShouldBindJSON(&in); err != nil {
		badRequest(c)
		return
	}
	f := owners.LegalForm(in.LegalForm)
	if err := h.svc.SetLegalForm(c.Request.Context(), f); err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, legalForm(f))
}

func uid(s string) openapi_types.UUID {
	id, _ := uuid.Parse(s)
	return id
}

func partner(p owners.Partner) genowners.Partner {
	out := genowners.Partner{Id: uid(p.ID), Number: p.Number, Name: p.Name, CapitalAccountId: uid(p.CapitalAccountID),
		DepositsAccountId: uid(p.DepositsAccountID), WithdrawalsAccountId: uid(p.WithdrawalsAccountID), ArchivedAt: p.ArchivedAt}
	if p.JoinedOn != nil {
		out.JoinedOn = &openapi_types.Date{Time: *p.JoinedOn}
	}
	if p.LeftOn != nil {
		out.LeftOn = &openapi_types.Date{Time: *p.LeftOn}
	}
	return out
}

func (h *Handler) ListPartners(c *gin.Context) {
	list, err := h.svc.Partners(c.Request.Context())
	if err != nil {
		fail(c, err)
		return
	}
	out := genowners.PartnerListResponse{Data: make([]genowners.Partner, len(list))}
	for i, p := range list {
		out.Data[i] = partner(p)
	}
	c.JSON(http.StatusOK, out)
}

func (h *Handler) GetPartner(c *gin.Context, id openapi_types.UUID) {
	p, err := h.svc.Partner(c.Request.Context(), id.String())
	h.partner(c, http.StatusOK, p, err)
}

func (h *Handler) partner(c *gin.Context, status int, p owners.Partner, err error) {
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(status, genowners.PartnerResponse{Data: partner(p)})
}

func (h *Handler) CreatePartner(c *gin.Context) {
	var in genowners.NewPartner
	if err := c.ShouldBindJSON(&in); err != nil {
		badRequest(c)
		return
	}
	d := owners.Draft{Name: in.Name}
	if in.JoinedOn != nil {
		d.JoinedOn = &in.JoinedOn.Time
	}
	p, err := h.svc.CreatePartner(c.Request.Context(), d)
	h.partner(c, http.StatusCreated, p, err)
}

func (h *Handler) UpdatePartner(c *gin.Context, id openapi_types.UUID) {
	var in genowners.PartnerUpdate
	if err := c.ShouldBindJSON(&in); err != nil {
		badRequest(c)
		return
	}
	ch := owners.Change{Name: &in.Name, ClearJoinedOn: in.JoinedOn == nil, ClearLeftOn: in.LeftOn == nil}
	if in.JoinedOn != nil {
		ch.JoinedOn = &in.JoinedOn.Time
	}
	if in.LeftOn != nil {
		ch.LeftOn = &in.LeftOn.Time
	}
	p, err := h.svc.UpdatePartner(c.Request.Context(), id.String(), ch)
	h.partner(c, http.StatusOK, p, err)
}

func (h *Handler) ArchivePartner(c *gin.Context, id openapi_types.UUID) {
	p, err := h.svc.ArchivePartner(c.Request.Context(), id.String())
	h.partner(c, http.StatusOK, p, err)
}

func (h *Handler) GetProfitSplit(c *gin.Context, id openapi_types.UUID) {
	s, err := h.svc.Split(c.Request.Context(), id.String())
	h.split(c, s, err)
}

func (h *Handler) SetProfitSplit(c *gin.Context, id openapi_types.UUID) {
	var in genowners.ProfitSplitBody
	if err := c.ShouldBindJSON(&in); err != nil {
		badRequest(c)
		return
	}
	shares := make([]owners.Share, len(in.Shares))
	for i, sh := range in.Shares {
		shares[i] = owners.Share{PartnerID: sh.PartnerId.String(), LabourFeeMinor: sh.LabourFeeMinor,
			InterestBasisPoints: sh.InterestBasisPoints, ShareBasisPoints: sh.ShareBasisPoints}
	}
	s, err := h.svc.SetSplit(c.Request.Context(), id.String(), shares)
	h.split(c, s, err)
}

func (h *Handler) split(c *gin.Context, s appowners.YearSplit, err error) {
	if err != nil {
		fail(c, err)
		return
	}
	out := genowners.ProfitSplit{YearId: uid(s.Year.ID), StartDate: openapi_types.Date{Time: s.Year.Start}, EndDate: openapi_types.Date{Time: s.Year.End},
		Closed: s.Year.ClosedAt != nil, LegalForm: genowners.LegalForm(s.Form), Set: s.Set, ResultMinor: s.ResultMinor,
		Partners: make([]genowners.YearPartner, len(s.Partners)), Shares: make([]genowners.Share, len(s.Split.Shares)),
		Allocations: make([]genowners.Allocation, len(s.Allocations))}
	var coded *errs.Coded
	if errors.As(s.Problem, &coded) {
		out.Problem = &genowners.Problem{Code: coded.Code(), Message: coded.Error()}
	}
	for i, p := range s.Partners {
		out.Partners[i] = genowners.YearPartner{PartnerId: uid(p.ID), Name: p.Name, CapitalAtStartMinor: s.CapitalAtStart[p.ID]}
	}
	for i, sh := range s.Split.Shares {
		out.Shares[i] = genowners.Share{PartnerId: uid(sh.PartnerID), LabourFeeMinor: sh.LabourFeeMinor,
			InterestBasisPoints: sh.InterestBasisPoints, ShareBasisPoints: sh.ShareBasisPoints}
	}
	for i, a := range s.Allocations {
		out.Allocations[i] = genowners.Allocation{PartnerId: uid(a.PartnerID), LabourFeeMinor: a.LabourFeeMinor,
			InterestMinor: a.InterestMinor, ShareMinor: a.ShareMinor, TotalMinor: a.TotalMinor}
	}
	c.JSON(http.StatusOK, genowners.ProfitSplitResponse{Data: out})
}
