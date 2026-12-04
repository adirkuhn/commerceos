// Package assets serves the fixed assets API (api/assets).
package assets

import (
	"context"
	"errors"
	"log"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"
	"gorm.io/gorm"

	genassets "github.com/adirkuhn/commerceos/api/assets"
	appassets "github.com/adirkuhn/commerceos/application/assets"
	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/assets"
	"github.com/adirkuhn/commerceos/domain/errs"
	"github.com/adirkuhn/commerceos/domain/ledger"
	statementshandler "github.com/adirkuhn/commerceos/infrastructure/handlers/statements"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

// Service is application/assets.
type Service interface {
	Accounts(ctx context.Context) (appassets.Accounts, error)
	SetUpAccounts(ctx context.Context, picks map[ledger.Role]string) (appassets.Accounts, error)
	List(ctx context.Context, f assets.Filter) ([]appassets.Row, error)
	Get(ctx context.Context, id string) (*appassets.Detail, error)
	Create(ctx context.Context, in appassets.Input) (*assets.Asset, error)
	Update(ctx context.Context, id string, in appassets.Input) (*assets.Asset, error)
	Delete(ctx context.Context, id string) error
	Dispose(ctx context.Context, id string, in appassets.DisposeInput) (*assets.Asset, error)
	UndoDisposal(ctx context.Context, id string) (*assets.Asset, error)
}

type Handler struct{ svc Service }

func NewHandler(svc Service) *Handler { return &Handler{svc: svc} }

// Register mounts the fixed assets API on rg.
func Register(rg gin.IRouter, db *gorm.DB, outbox eventrecord.Enqueuer) {
	Mount(rg, NewHandler(statementshandler.NewAssetService(db, outbox)))
}

// Mount registers h on rg; owners and admins change, every role reads.
func Mount(rg gin.IRouter, h *Handler) {
	rg.Use(middleware.RequireRoleForWrites(middleware.RoleCustomerOwner, middleware.RoleCustomerAdmin, middleware.RoleSuperAdmin))
	genassets.RegisterHandlers(rg, h)
}

var conflict = []error{assets.ErrDisposed, assets.ErrNotDisposed, assets.ErrLineAlreadyAsset, assets.ErrFromLineImmutable}

func fail(c *gin.Context, err error) {
	var coded *errs.Coded
	isAny := func(list []error) bool {
		for _, e := range list {
			if errors.Is(err, e) {
				return true
			}
		}
		return false
	}
	switch {
	case errors.Is(err, assets.ErrNotFound):
		middleware.FailErr(c, http.StatusNotFound, "NOT_FOUND", err)
	case isAny(conflict):
		middleware.FailErr(c, http.StatusConflict, "CONFLICT", err)
	case errors.As(err, &coded):
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
	default:
		log.Printf("assets: %v", err)
		middleware.Fail(c, http.StatusInternalServerError, "INTERNAL_ERROR", "internal server error")
	}
}


func uid(s string) openapi_types.UUID {
	id, _ := uuid.Parse(s)
	return id
}

func toAccounts(a appassets.Accounts) genassets.FixedAssetAccounts {
	out := genassets.FixedAssetAccounts{Ledger: a.Ledger, Complete: a.Complete(), Accounts: []genassets.FixedAssetAccount{}}
	for _, r := range ledger.AssetRoles() {
		x := genassets.FixedAssetAccount{Role: genassets.FixedAssetRole(r)}
		if acc := a.Roles[r]; acc.ID != "" {
			id, code, name := uid(acc.ID), acc.Code, acc.Name
			x.AccountId, x.Code, x.Name = &id, &code, &name
		}
		out.Accounts = append(out.Accounts, x)
	}
	return out
}

func (h *Handler) GetFixedAssetAccounts(c *gin.Context) {
	a, err := h.svc.Accounts(c.Request.Context())
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, genassets.FixedAssetAccountsResponse{Data: toAccounts(a)})
}

func (h *Handler) SetUpFixedAssetAccounts(c *gin.Context) {
	var in genassets.FixedAssetAccountsInput
	if err := c.ShouldBindJSON(&in); err != nil {
		middleware.FailErr(c, http.StatusBadRequest, "BAD_REQUEST", err)
		return
	}
	picks := map[ledger.Role]string{}
	for role, id := range map[ledger.Role]*openapi_types.UUID{ledger.RoleFixedAssets: in.FixedAssets,
		ledger.RoleAccumulatedDepreciation: in.AccumulatedDepreciation, ledger.RoleDepreciation: in.Depreciation,
		ledger.RoleDisposalResult: in.DisposalResult} {
		if id != nil {
			picks[role] = id.String()
		}
	}
	a, err := h.svc.SetUpAccounts(c.Request.Context(), picks)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, genassets.FixedAssetAccountsResponse{Data: toAccounts(a)})
}

func toAsset(r appassets.Row) genassets.FixedAsset {
	a := r.Asset
	out := genassets.FixedAsset{Id: uid(a.ID), Name: a.Name, Description: a.Description, AssetAccountId: uid(a.AssetAccountID),
		DepreciationAccountId: uid(a.DepreciationAccountID), ExpenseAccountId: uid(a.ExpenseAccountID),
		PurchaseDate: openapi_types.Date{Time: a.PurchaseDate}, CostMinor: a.Cost, ResidualMinor: a.Residual, LifeMonths: a.LifeMonths,
		StartMonth: openapi_types.Date{Time: a.StartMonth}, AccumulatedMinor: r.Accumulated, BookValueMinor: r.BookValue, CreatedAt: a.CreatedAt}
	if s := a.Schedule(); len(s) > 0 {
		out.MonthlyMinor = s[0].Amount
	}
	if a.From != nil {
		out.PurchaseLine = &genassets.PurchaseLine{DocumentId: uid(a.From.DocumentID), Position: a.From.Position}
	}
	if d, ok := a.Disposal(); ok {
		on, proceeds, result := openapi_types.Date{Time: d.On}, d.Proceeds, d.Result
		out.DisposedOn, out.ProceedsMinor, out.ResultMinor = &on, &proceeds, &result
		if a.ProceedsAccountID != nil {
			id := uid(*a.ProceedsAccountID)
			out.ProceedsAccountId = &id
		}
	}
	return out
}

func toDetail(d *appassets.Detail) genassets.FixedAssetDetail {
	a := toAsset(d.Row)
	out := genassets.FixedAssetDetail{Id: a.Id, Name: a.Name, Description: a.Description, AssetAccountId: a.AssetAccountId,
		DepreciationAccountId: a.DepreciationAccountId, ExpenseAccountId: a.ExpenseAccountId, PurchaseDate: a.PurchaseDate,
		CostMinor: a.CostMinor, ResidualMinor: a.ResidualMinor, LifeMonths: a.LifeMonths, StartMonth: a.StartMonth,
		MonthlyMinor: a.MonthlyMinor, PurchaseLine: a.PurchaseLine, DisposedOn: a.DisposedOn, ProceedsMinor: a.ProceedsMinor,
		ProceedsAccountId: a.ProceedsAccountId, ResultMinor: a.ResultMinor, AccumulatedMinor: a.AccumulatedMinor,
		BookValueMinor: a.BookValueMinor, CreatedAt: a.CreatedAt, Schedule: []genassets.ScheduleMonth{}}
	for _, m := range d.Schedule {
		sm := genassets.ScheduleMonth{Month: openapi_types.Date{Time: m.Month.Month}, AmountMinor: m.Amount, Written: m.Written,
			AccumulatedMinor: m.After}
		if m.EntryID != "" {
			id := m.EntryID
			sm.EntryId = &id
		}
		out.Schedule = append(out.Schedule, sm)
	}
	return out
}

func (h *Handler) ListFixedAssets(c *gin.Context, params genassets.ListFixedAssetsParams) {
	var f assets.Filter
	if params.Status != nil && *params.Status != genassets.All {
		disposed := *params.Status == genassets.Disposed
		f.Disposed = &disposed
	}
	rows, err := h.svc.List(c.Request.Context(), f)
	if err != nil {
		fail(c, err)
		return
	}
	out := make([]genassets.FixedAsset, len(rows))
	for i, r := range rows {
		out[i] = toAsset(r)
	}
	c.JSON(http.StatusOK, genassets.FixedAssetListResponse{Data: out})
}

func input(in genassets.FixedAssetInput) appassets.Input {
	str := func(id *openapi_types.UUID) string {
		if id == nil {
			return ""
		}
		return id.String()
	}
	out := appassets.Input{Name: in.Name, AssetAccountID: str(in.AssetAccountId), DepreciationAccountID: str(in.DepreciationAccountId),
		ExpenseAccountID: str(in.ExpenseAccountId), PurchaseDate: in.PurchaseDate.Time, Cost: in.CostMinor, LifeMonths: in.LifeMonths}
	if in.Description != nil {
		out.Description = *in.Description
	}
	if in.ResidualMinor != nil {
		out.Residual = *in.ResidualMinor
	}
	if in.StartMonth != nil {
		m := in.StartMonth.Time
		out.StartMonth = &m
	}
	if in.PurchaseLine != nil {
		out.From = &assets.FromLine{DocumentID: in.PurchaseLine.DocumentId.String(), Position: in.PurchaseLine.Position}
	}
	return out
}

// detail answers with the asset as its page shows it.
func (h *Handler) detail(c *gin.Context, status int, id string) {
	d, err := h.svc.Get(c.Request.Context(), id)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(status, genassets.FixedAssetResponse{Data: toDetail(d)})
}

func (h *Handler) CreateFixedAsset(c *gin.Context) {
	var in genassets.FixedAssetInput
	if err := c.ShouldBindJSON(&in); err != nil {
		middleware.FailErr(c, http.StatusBadRequest, "BAD_REQUEST", err)
		return
	}
	a, err := h.svc.Create(c.Request.Context(), input(in))
	if err != nil {
		fail(c, err)
		return
	}
	h.detail(c, http.StatusCreated, a.ID)
}

func (h *Handler) GetFixedAsset(c *gin.Context, id genassets.ID) { h.detail(c, http.StatusOK, id.String()) }

func (h *Handler) UpdateFixedAsset(c *gin.Context, id genassets.ID) {
	var in genassets.FixedAssetInput
	if err := c.ShouldBindJSON(&in); err != nil {
		middleware.FailErr(c, http.StatusBadRequest, "BAD_REQUEST", err)
		return
	}
	if _, err := h.svc.Update(c.Request.Context(), id.String(), input(in)); err != nil {
		fail(c, err)
		return
	}
	h.detail(c, http.StatusOK, id.String())
}

func (h *Handler) DeleteFixedAsset(c *gin.Context, id genassets.ID) {
	if err := h.svc.Delete(c.Request.Context(), id.String()); err != nil {
		fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handler) DisposeFixedAsset(c *gin.Context, id genassets.ID) {
	var in genassets.DisposeInput
	if err := c.ShouldBindJSON(&in); err != nil {
		middleware.FailErr(c, http.StatusBadRequest, "BAD_REQUEST", err)
		return
	}
	d := appassets.DisposeInput{On: in.DisposedOn.Time}
	if in.ProceedsMinor != nil {
		d.Proceeds = *in.ProceedsMinor
	}
	if in.ProceedsAccountId != nil {
		s := in.ProceedsAccountId.String()
		d.ProceedsAccountID = &s
	}
	if _, err := h.svc.Dispose(c.Request.Context(), id.String(), d); err != nil {
		fail(c, err)
		return
	}
	h.detail(c, http.StatusOK, id.String())
}

func (h *Handler) RestoreFixedAsset(c *gin.Context, id genassets.ID) {
	if _, err := h.svc.UndoDisposal(c.Request.Context(), id.String()); err != nil {
		fail(c, err)
		return
	}
	h.detail(c, http.StatusOK, id.String())
}
