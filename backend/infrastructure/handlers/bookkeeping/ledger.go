package bookkeeping

import (
	"context"
	"errors"
	"log"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	openapi_types "github.com/oapi-codegen/runtime/types"
	"gorm.io/gorm"

	genledger "github.com/adirkuhn/commerceos/api/ledger"
	appbookkeeping "github.com/adirkuhn/commerceos/application/bookkeeping"
	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/errs"
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
)

type getChartUC interface {
	Execute(ctx context.Context) (appbookkeeping.Chart, error)
}
type setUpChartUC interface {
	Execute(ctx context.Context, scheme string, sections []string) ([]ledger.Account, error)
}
type listLedgerAccountsUC interface {
	Execute(ctx context.Context) ([]ledger.Account, error)
}
type editLedgerAccountsUC interface {
	Usage(ctx context.Context) (map[string]ledger.Usage, error)
	Create(ctx context.Context, d ledger.Draft) (ledger.Account, error)
	Update(ctx context.Context, id string, c ledger.Change) (ledger.Account, error)
	Archive(ctx context.Context, id string) (ledger.Account, error)
	Restore(ctx context.Context, id string) (ledger.Account, error)
	Delete(ctx context.Context, id string) error
	Duplicates(ctx context.Context) ([]ledger.DuplicatePair, error)
	MergePreview(ctx context.Context, fromID, intoID string) (ledger.MergePlan, error)
	Merge(ctx context.Context, fromID, intoID string) (ledger.MergePlan, error)
}

type chartActionUC interface {
	Execute(ctx context.Context) error
}

// LedgerHandler serves the chart of accounts API (api/ledger).
type LedgerHandler struct {
	getChart     getChartUC
	setUpChart   setUpChartUC
	listAccounts listLedgerAccountsUC
	edit         editLedgerAccountsUC
	confirm      chartActionUC
	reset        chartActionUC
}

// WithReview lets the handler start bookkeeping on a held chart and
// reset a chart.
func (h *LedgerHandler) WithReview(confirm, reset chartActionUC) *LedgerHandler {
	h.confirm, h.reset = confirm, reset
	return h
}

func NewLedgerHandler(getChart getChartUC, setUpChart setUpChartUC, listAccounts listLedgerAccountsUC) *LedgerHandler {
	return &LedgerHandler{getChart: getChart, setUpChart: setUpChart, listAccounts: listAccounts}
}

// WithEditing lets the handler edit the chart once it is set up.
func (h *LedgerHandler) WithEditing(edit editLedgerAccountsUC) *LedgerHandler {
	h.edit = edit
	return h
}

// RegisterLedger mounts the chart of accounts routes on rg.
func RegisterLedger(rg gin.IRouter, db *gorm.DB, outbox eventrecord.Enqueuer) {
	accounts := repositories.NewLedgerRepo(db)
	setups := repositories.NewLedgerSetupRepo(db)
	settings := repositories.NewTenantSettingsRepo(db)
	resets := repositories.NewChartResetRepo(db)
	genledger.RegisterHandlers(rg, NewLedgerHandler(
		appbookkeeping.NewGetChartUseCase(db, setups, settings, repositories.NewCompanyProfileRepo(db)).WithReset(resets),
		appbookkeeping.NewSetUpChartUseCase(db, accounts, setups, settings, outbox).
			WithRevenue(appbookkeeping.NewRevenueLinker(accounts, repositories.NewVATCodeRepo(db))),
		appbookkeeping.NewListLedgerAccountsUseCase(db, accounts),
	).WithEditing(appbookkeeping.NewLedgerAccountsUseCase(db, accounts, outbox)).
		WithReview(appbookkeeping.NewConfirmChartUseCase(db, setups, repositories.NewBankingRepo(db), outbox, time.Now),
			appbookkeeping.NewResetChartUseCase(db, setups, resets, outbox)))
}

func (h *LedgerHandler) ConfirmChart(c *gin.Context) {
	if err := h.confirm.Execute(c.Request.Context()); err != nil {
		failLedger(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *LedgerHandler) ResetChart(c *gin.Context) {
	if err := h.reset.Execute(c.Request.Context()); err != nil {
		failLedger(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *LedgerHandler) GetChart(c *gin.Context) {
	chart, err := h.getChart.Execute(c.Request.Context())
	if err != nil {
		failLedger(c, err)
		return
	}
	out := genledger.Chart{Schemes: []genledger.ChartScheme{}}
	if chart.Setup != nil {
		out.Setup = &genledger.ChartSetup{Scheme: chart.Setup.Scheme, SetUpAt: chart.Setup.SetUpAt,
			Confirmed: !chart.Setup.Held, ResetBlockedBy: []genledger.ChartResetBlocker{}}
		for _, b := range chart.ResetBlockers {
			out.Setup.ResetBlockedBy = append(out.Setup.ResetBlockedBy, genledger.ChartResetBlocker(b))
		}
	}
	for _, s := range chart.Schemes {
		suggested := map[string]bool{}
		for _, code := range ledger.SuggestedSections(s.ID) {
			suggested[code] = true
		}
		scheme := genledger.ChartScheme{Id: s.ID, Name: s.Name, Version: s.Version, Source: s.Source, Headings: []genledger.ChartHeading{}}
		for _, hd := range s.Headings() {
			heading := genledger.ChartHeading{Code: hd.Code, Name: hd.Name, Sections: []genledger.ChartSection{}}
			for _, sec := range hd.Sections {
				n := len(s.Accounts(sec.Code))
				if n == 0 {
					continue
				}
				heading.Sections = append(heading.Sections, genledger.ChartSection{
					Code: sec.Code, Name: sec.Name, Accounts: n, Suggested: suggested[sec.Code],
				})
			}
			if len(heading.Sections) > 0 {
				scheme.Headings = append(scheme.Headings, heading)
			}
		}
		out.Schemes = append(out.Schemes, scheme)
	}
	c.JSON(http.StatusOK, genledger.ChartResponse{Data: &out})
}

func (h *LedgerHandler) SetUpChart(c *gin.Context) {
	var req genledger.SetUpChartRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	accounts, err := h.setUpChart.Execute(c.Request.Context(), req.Scheme, req.Sections)
	if err != nil {
		failLedger(c, err)
		return
	}
	c.JSON(http.StatusCreated, genledger.LedgerAccountListResponse{Data: toGenAccounts(accounts)})
}

func (h *LedgerHandler) ListLedgerAccounts(c *gin.Context, params genledger.ListLedgerAccountsParams) {
	accounts, err := h.listAccounts.Execute(c.Request.Context())
	if err != nil {
		failLedger(c, err)
		return
	}
	out := toGenAccounts(accounts)
	if params.Usage != nil && *params.Usage && h.edit != nil {
		usage, err := h.edit.Usage(c.Request.Context())
		if err != nil {
			failLedger(c, err)
			return
		}
		for i := range *out {
			u := usage[(*out)[i].Id]
			(*out)[i].Usage = &genledger.LedgerAccountUsage{Booked: u.Booked, Used: u.Used}
		}
	}
	c.JSON(http.StatusOK, genledger.LedgerAccountListResponse{Data: out})
}

func (h *LedgerHandler) CreateLedgerAccount(c *gin.Context) {
	var req genledger.NewLedgerAccount
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	a, err := h.edit.Create(c.Request.Context(), ledger.Draft{Code: req.Code, Name: req.Name, Type: ledger.Type(req.Type)})
	if err != nil {
		failLedger(c, err)
		return
	}
	one := toGenAccount(a)
	c.JSON(http.StatusCreated, genledger.LedgerAccountResponse{Data: &one})
}

func (h *LedgerHandler) UpdateLedgerAccount(c *gin.Context, id openapi_types.UUID) {
	var req genledger.LedgerAccountPatch
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	change := ledger.Change{Code: req.Code, Name: req.Name}
	if req.Type != nil {
		t := ledger.Type(*req.Type)
		change.Type = &t
	}
	a, err := h.edit.Update(c.Request.Context(), id.String(), change)
	h.respondAccount(c, a, err)
}

func (h *LedgerHandler) ArchiveLedgerAccount(c *gin.Context, id openapi_types.UUID) {
	a, err := h.edit.Archive(c.Request.Context(), id.String())
	h.respondAccount(c, a, err)
}

func (h *LedgerHandler) RestoreLedgerAccount(c *gin.Context, id openapi_types.UUID) {
	a, err := h.edit.Restore(c.Request.Context(), id.String())
	h.respondAccount(c, a, err)
}

func (h *LedgerHandler) DeleteLedgerAccount(c *gin.Context, id openapi_types.UUID) {
	if err := h.edit.Delete(c.Request.Context(), id.String()); err != nil {
		failLedger(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *LedgerHandler) respondAccount(c *gin.Context, a ledger.Account, err error) {
	if err != nil {
		failLedger(c, err)
		return
	}
	one := toGenAccount(a)
	c.JSON(http.StatusOK, genledger.LedgerAccountResponse{Data: &one})
}

func toGenAccount(a ledger.Account) genledger.LedgerAccount {
	return genledger.LedgerAccount{
		Id: a.ID, Code: a.Code, Name: a.Name, Type: genledger.LedgerAccountType(a.Type),
		Taxonomy: a.Taxonomy, Role: genledger.LedgerAccountRole(a.Role), Archived: a.Archived(),
	}
}

func toGenAccounts(accounts []ledger.Account) *[]genledger.LedgerAccount {
	out := make([]genledger.LedgerAccount, 0, len(accounts))
	for _, a := range accounts {
		out = append(out, toGenAccount(a))
	}
	return &out
}

func failLedger(c *gin.Context, err error) {
	switch {
	case errors.Is(err, ledger.ErrAlreadySetUp):
		middleware.FailErr(c, http.StatusConflict, "CONFLICT", err)
	case errors.Is(err, ledger.ErrAccountNotFound):
		middleware.FailErr(c, http.StatusNotFound, "NOT_FOUND", err)
	case errors.Is(err, ledger.ErrAccountCodeTaken), errors.Is(err, ledger.ErrAccountTypeBooked),
		errors.Is(err, ledger.ErrAccountHasRole), errors.Is(err, ledger.ErrAccountInUse), errors.Is(err, ledger.ErrNotSetUp),
		errors.Is(err, ledger.ErrChartConfirmed), errors.Is(err, ledger.ErrResetBlocked),
		errors.Is(err, ledger.ErrMergeNotDuplicate), errors.Is(err, ledger.ErrMergeIntoArchived),
		errors.Is(err, ledger.ErrMergeAccountUsed), errors.Is(err, ledger.ErrMergeBothBankAccounts):
		middleware.FailErr(c, http.StatusConflict, "CONFLICT", err)
	case errors.Is(err, ledger.ErrUnknownScheme), errors.Is(err, ledger.ErrUnknownSection),
		errors.Is(err, ledger.ErrAccountCodeRequired), errors.Is(err, ledger.ErrAccountNameRequired),
		errors.Is(err, ledger.ErrAccountTypeInvalid), errors.Is(err, ledger.ErrRoleAccountType),
		errors.Is(err, ledger.ErrMergeSameAccount):
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
	default:
		log.Printf("bookkeeping: chart: %v", err)
		middleware.Fail(c, http.StatusInternalServerError, "INTERNAL", "internal server error")
	}
}

// ListLedgerAccountDuplicates lists the accounts that look like one
// account twice; one of a pair may be merged into the other
// (MergeLedgerAccount).
func (h *LedgerHandler) ListLedgerAccountDuplicates(c *gin.Context) {
	out := []genledger.LedgerAccountDuplicatePair{}
	if h.edit == nil {
		c.JSON(http.StatusOK, genledger.LedgerAccountDuplicateListResponse{Data: out})
		return
	}
	pairs, err := h.edit.Duplicates(c.Request.Context())
	if err != nil {
		failLedger(c, err)
		return
	}
	for _, p := range pairs {
		reasons := make([]genledger.LedgerAccountDuplicateReason, len(p.Reasons))
		for i, r := range p.Reasons {
			reasons[i] = genledger.LedgerAccountDuplicateReason(r)
		}
		out = append(out, genledger.LedgerAccountDuplicatePair{A: toGenAccount(p.A), B: toGenAccount(p.B), Reasons: reasons})
	}
	c.JSON(http.StatusOK, genledger.LedgerAccountDuplicateListResponse{Data: out})
}

// PreviewLedgerAccountMerge says what merging id into params.Into would
// move, and what refuses it.
func (h *LedgerHandler) PreviewLedgerAccountMerge(c *gin.Context, id openapi_types.UUID, params genledger.PreviewLedgerAccountMergeParams) {
	plan, err := h.edit.MergePreview(c.Request.Context(), id.String(), params.Into.String())
	if err != nil {
		failLedger(c, err)
		return
	}
	refusal := ""
	if err := plan.Check(); err != nil {
		refusal, _, _ = errs.CodeOf(err)
	}
	out := toGenMergePlan(plan, refusal)
	c.JSON(http.StatusOK, genledger.LedgerAccountMergePlanResponse{Data: out})
}

// MergeLedgerAccount merges id into the account to keep.
func (h *LedgerHandler) MergeLedgerAccount(c *gin.Context, id openapi_types.UUID) {
	var req genledger.LedgerAccountMergeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	plan, err := h.edit.Merge(c.Request.Context(), id.String(), req.Into.String())
	if err != nil {
		failLedger(c, err)
		return
	}
	c.JSON(http.StatusOK, genledger.LedgerAccountMergePlanResponse{Data: toGenMergePlan(plan, "")})
}

func toGenMergePlan(p ledger.MergePlan, refusal string) genledger.LedgerAccountMergePlan {
	out := genledger.LedgerAccountMergePlan{
		From: toGenAccount(p.From), Into: toGenAccount(p.Into), Refusal: refusal,
		Moves: []genledger.LedgerAccountMergeCount{}, Blocks: []genledger.LedgerAccountMergeCount{},
	}
	for _, u := range p.Uses {
		ref := genledger.LedgerAccountMergeRef(u.Ref)
		if u.Moves > 0 {
			out.Moves = append(out.Moves, genledger.LedgerAccountMergeCount{Ref: ref, Count: u.Moves})
		}
		if u.Blocks > 0 {
			out.Blocks = append(out.Blocks, genledger.LedgerAccountMergeCount{Ref: ref, Count: u.Blocks})
		}
	}
	return out
}
