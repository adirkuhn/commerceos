// Package incometax serves the income-tax API (api/incometax): what each
// partner copies into their income-tax return for a financial year.
package incometax

import (
	"context"
	"errors"
	"log"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	genincometax "github.com/adirkuhn/commerceos/api/incometax"
	appincometax "github.com/adirkuhn/commerceos/application/incometax"
	"github.com/adirkuhn/commerceos/domain/errs"
	"github.com/adirkuhn/commerceos/domain/incometax"
	"github.com/adirkuhn/commerceos/domain/owners"
	"github.com/adirkuhn/commerceos/domain/periods"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

// Service is application/incometax.
type Service interface {
	IncomeTax(ctx context.Context, yearID string) (appincometax.Report, error)
	SetCorrections(ctx context.Context, yearID, partnerID string, cs []incometax.Correction) (appincometax.Report, error)
}

type Handler struct{ svc Service }

var _ genincometax.ServerInterface = (*Handler)(nil)

func NewHandler(svc Service) *Handler { return &Handler{svc: svc} }

// Mount registers h on rg for owners and admins only, reads included: a
// partner's tax figures are personal.
func Mount(rg gin.IRouter, h *Handler) {
	rg.Use(middleware.RequireRole(middleware.RoleCustomerOwner, middleware.RoleCustomerAdmin, middleware.RoleSuperAdmin))
	genincometax.RegisterHandlers(rg, h)
}

func fail(c *gin.Context, err error) {
	var coded *errs.Coded
	switch {
	case errors.Is(err, owners.ErrPartnerNotFound), errors.Is(err, periods.ErrYearNotFound):
		middleware.FailErr(c, http.StatusNotFound, "NOT_FOUND", err)
	case errors.As(err, &coded):
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
	default:
		log.Printf("incometax: %v", err)
		middleware.Fail(c, http.StatusInternalServerError, "INTERNAL_ERROR", "internal server error")
	}
}

func (h *Handler) GetIncomeTax(c *gin.Context, id openapi_types.UUID) {
	r, err := h.svc.IncomeTax(c.Request.Context(), id.String())
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, genincometax.IncomeTaxResponse{Data: report(r)})
}

func (h *Handler) SetIncomeTaxCorrections(c *gin.Context, id openapi_types.UUID, partnerID openapi_types.UUID) {
	var in genincometax.CorrectionsBody
	if err := c.ShouldBindJSON(&in); err != nil {
		middleware.Fail(c, http.StatusBadRequest, "BAD_REQUEST", "the request body does not match the contract")
		return
	}
	cs := make([]incometax.Correction, len(in.Corrections))
	for i, x := range in.Corrections {
		cs[i] = incometax.Correction{Description: x.Description, AmountMinor: x.AmountMinor}
	}
	r, err := h.svc.SetCorrections(c.Request.Context(), id.String(), partnerID.String(), cs)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, genincometax.IncomeTaxResponse{Data: report(r)})
}

func uid(s string) openapi_types.UUID {
	id, _ := uuid.Parse(s)
	return id
}

func report(r appincometax.Report) genincometax.IncomeTax {
	out := genincometax.IncomeTax{
		YearId: uid(r.Year.ID), StartDate: openapi_types.Date{Time: r.Year.Start}, EndDate: openapi_types.Date{Time: r.Year.End},
		Closed: r.Year.ClosedAt != nil, LegalForm: genincometax.IncomeTaxLegalForm(r.Form),
		Balance: balance(r.Balance), Results: results(r.Results), Partners: []genincometax.PartnerTax{},
	}
	var coded *errs.Coded
	if errors.As(r.SplitProblem, &coded) {
		out.SplitProblem = &genincometax.Problem{Code: coded.Code(), Message: coded.Error()}
	}
	for _, p := range r.Partners {
		cs := make([]genincometax.Correction, len(p.Corrections))
		for i, x := range p.Corrections {
			cs[i] = genincometax.Correction{Description: x.Description, AmountMinor: x.AmountMinor}
		}
		out.Partners = append(out.Partners, genincometax.PartnerTax{
			PartnerId: uid(p.Partner.ID), Number: p.Partner.Number, Name: p.Partner.Name,
			LabourFeeMinor: p.Allocation.LabourFeeMinor, InterestMinor: p.Allocation.InterestMinor, ShareMinor: p.Allocation.ShareMinor,
			ProfitShareMinor: p.Allocation.TotalMinor, Corrections: cs, CorrectionsMinor: p.CorrectionsMinor, ProfitMinor: p.ProfitMinor,
			Capital: genincometax.Capital{StartMinor: p.Capital.StartMinor, ProfitMinor: p.Capital.ProfitMinor, DepositsMinor: p.Capital.DepositsMinor,
				WithdrawalsMinor: p.Capital.WithdrawalsMinor, OtherMinor: p.Capital.OtherMinor, EndMinor: p.Capital.EndMinor},
		})
	}
	return out
}

func balanceLines(ls []incometax.BalanceLine) []genincometax.BalanceLine {
	out := make([]genincometax.BalanceLine, len(ls))
	for i, l := range ls {
		as := make([]genincometax.BalanceAccount, len(l.Accounts))
		for j, a := range l.Accounts {
			as[j] = genincometax.BalanceAccount{AccountId: uid(a.AccountID), Code: a.Code, Name: a.Name, ByType: a.ByType, StartMinor: a.StartMinor, EndMinor: a.EndMinor}
		}
		out[i] = genincometax.BalanceLine{Key: genincometax.Line(l.Key), StartMinor: l.StartMinor, EndMinor: l.EndMinor, Accounts: as}
	}
	return out
}

func balance(b incometax.Balance) genincometax.Balance {
	return genincometax.Balance{Assets: balanceLines(b.Assets), Liabilities: balanceLines(b.Liabilities),
		AssetsStartMinor: b.AssetsStartMinor, AssetsEndMinor: b.AssetsEndMinor,
		LiabilitiesStartMinor: b.LiabilitiesStartMinor, LiabilitiesEndMinor: b.LiabilitiesEndMinor,
		UnclosedResultStartMinor: b.UnclosedResultStartMinor, UnclosedResultEndMinor: b.UnclosedResultEndMinor}
}

func resultLines(ls []incometax.ResultLine) []genincometax.ResultLine {
	out := make([]genincometax.ResultLine, len(ls))
	for i, l := range ls {
		as := make([]genincometax.ResultAccount, len(l.Accounts))
		for j, a := range l.Accounts {
			as[j] = genincometax.ResultAccount{AccountId: uid(a.AccountID), Code: a.Code, Name: a.Name, ByType: a.ByType, Minor: a.Minor}
		}
		out[i] = genincometax.ResultLine{Key: genincometax.Line(l.Key), Minor: l.Minor, Accounts: as}
	}
	return out
}

func results(r incometax.Results) genincometax.Results {
	return genincometax.Results{Income: resultLines(r.Income), Costs: resultLines(r.Costs), ResultMinor: r.ResultMinor}
}
