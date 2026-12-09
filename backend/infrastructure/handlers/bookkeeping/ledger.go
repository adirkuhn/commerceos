package bookkeeping

import (
	"context"
	"errors"
	"log"
	"net/http"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	genledger "github.com/adirkuhn/commerceos/api/ledger"
	appbookkeeping "github.com/adirkuhn/commerceos/application/bookkeeping"
	"github.com/adirkuhn/commerceos/application/eventrecord"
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

// LedgerHandler serves the chart of accounts API (api/ledger).
type LedgerHandler struct {
	getChart     getChartUC
	setUpChart   setUpChartUC
	listAccounts listLedgerAccountsUC
}

func NewLedgerHandler(getChart getChartUC, setUpChart setUpChartUC, listAccounts listLedgerAccountsUC) *LedgerHandler {
	return &LedgerHandler{getChart: getChart, setUpChart: setUpChart, listAccounts: listAccounts}
}

// RegisterLedger mounts the chart of accounts routes on rg.
func RegisterLedger(rg gin.IRouter, db *gorm.DB, outbox eventrecord.Enqueuer) {
	accounts := repositories.NewLedgerRepo(db)
	setups := repositories.NewLedgerSetupRepo(db)
	settings := repositories.NewTenantSettingsRepo(db)
	genledger.RegisterHandlers(rg, NewLedgerHandler(
		appbookkeeping.NewGetChartUseCase(db, setups, settings, repositories.NewCompanyProfileRepo(db)),
		appbookkeeping.NewSetUpChartUseCase(db, accounts, setups, settings, outbox),
		appbookkeeping.NewListLedgerAccountsUseCase(db, accounts),
	))
}

func (h *LedgerHandler) GetChart(c *gin.Context) {
	chart, err := h.getChart.Execute(c.Request.Context())
	if err != nil {
		failLedger(c, err)
		return
	}
	out := genledger.Chart{Schemes: []genledger.ChartScheme{}}
	if chart.Setup != nil {
		out.Setup = &genledger.ChartSetup{Scheme: chart.Setup.Scheme, SetUpAt: chart.Setup.SetUpAt}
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

func (h *LedgerHandler) ListLedgerAccounts(c *gin.Context) {
	accounts, err := h.listAccounts.Execute(c.Request.Context())
	if err != nil {
		failLedger(c, err)
		return
	}
	c.JSON(http.StatusOK, genledger.LedgerAccountListResponse{Data: toGenAccounts(accounts)})
}

func toGenAccounts(accounts []ledger.Account) *[]genledger.LedgerAccount {
	out := make([]genledger.LedgerAccount, 0, len(accounts))
	for _, a := range accounts {
		out = append(out, genledger.LedgerAccount{
			Id: a.ID, Code: a.Code, Name: a.Name, Type: genledger.LedgerAccountType(a.Type),
			Taxonomy: a.Taxonomy, Role: genledger.LedgerAccountRole(a.Role),
		})
	}
	return &out
}

func failLedger(c *gin.Context, err error) {
	switch {
	case errors.Is(err, ledger.ErrAlreadySetUp):
		middleware.FailErr(c, http.StatusConflict, "CONFLICT", err)
	case errors.Is(err, ledger.ErrUnknownScheme), errors.Is(err, ledger.ErrUnknownSection):
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
	default:
		log.Printf("bookkeeping: chart: %v", err)
		middleware.Fail(c, http.StatusInternalServerError, "INTERNAL", "internal server error")
	}
}
