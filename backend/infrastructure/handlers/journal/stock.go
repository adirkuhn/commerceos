package journal

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"
	"gorm.io/gorm"

	genjournal "github.com/adirkuhn/commerceos/api/journal"
	"github.com/adirkuhn/commerceos/application/eventrecord"
	appjournal "github.com/adirkuhn/commerceos/application/journal"
	appstockbooks "github.com/adirkuhn/commerceos/application/stockbooks"
	"github.com/adirkuhn/commerceos/domain/journal"
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/domain/stockbooks"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
)

// StockBooks is application/stockbooks.
type StockBooks interface {
	Get(ctx context.Context) (appstockbooks.Settings, error)
	Enable(ctx context.Context, from time.Time, picks map[ledger.Role]string) (appstockbooks.Settings, error)
	Disable(ctx context.Context) (appstockbooks.Settings, error)
	Opening(ctx context.Context) (stockbooks.Valuation, error)
	PostOpening(ctx context.Context, counter string) (*journal.Entry, error)
}

// NewStockBooksService wires application/stockbooks to its repositories.
func NewStockBooksService(db *gorm.DB, outbox eventrecord.Enqueuer) *appstockbooks.Service {
	journalRepo := repositories.NewJournalRepo(db)
	ledgerRepo := repositories.NewLedgerRepo(db)
	return appstockbooks.NewService(appstockbooks.Deps{DB: db, Store: repositories.NewStockBooksRepo(db), Chart: ledgerRepo,
		Setups: repositories.NewLedgerSetupRepo(db), Settings: repositories.NewTenantSettingsRepo(db),
		Poster: appjournal.NewPoster(journalRepo, ledgerRepo, repositories.NewPeriodsRepo(db), outbox), Outbox: outbox})
}

// WithStock adds the stock books to h.
func (h *Handler) WithStock(s StockBooks) *Handler {
	h.stock = s
	return h
}

func toStockBooks(s appstockbooks.Settings) genjournal.StockBooks {
	out := genjournal.StockBooks{Ledger: s.Ledger, Enabled: s.From != nil, Accounts: []genjournal.StockBooksAccount{}}
	if s.From != nil {
		out.From = &openapi_types.Date{Time: *s.From}
	}
	for _, r := range ledger.StockRoles() {
		a := genjournal.StockBooksAccount{Role: genjournal.StockRole(r)}
		if acc, ok := s.Accounts[r]; ok && acc.ID != "" {
			id, code, name := uuid.MustParse(acc.ID), acc.Code, acc.Name
			a.AccountId, a.Code, a.Name = &id, &code, &name
		}
		out.Accounts = append(out.Accounts, a)
	}
	return out
}

func (h *Handler) GetStockBooks(c *gin.Context) {
	s, err := h.stock.Get(c.Request.Context())
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, genjournal.StockBooksResponse{Data: toStockBooks(s)})
}

var errStockFromMissing = errors.New("from is required to start")

func (h *Handler) UpdateStockBooks(c *gin.Context) {
	var in genjournal.StockBooksInput
	if err := c.ShouldBindJSON(&in); err != nil {
		middleware.FailErr(c, http.StatusBadRequest, "BAD_REQUEST", err)
		return
	}
	var s appstockbooks.Settings
	var err error
	if in.Enabled {
		if in.From == nil {
			middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", errStockFromMissing)
			return
		}
		picks := map[ledger.Role]string{}
		if a := in.Accounts; a != nil {
			for role, id := range map[ledger.Role]*openapi_types.UUID{ledger.RoleStock: a.Stock, ledger.RoleGoodsReceived: a.GoodsReceived,
				ledger.RoleCostOfSales: a.CostOfSales, ledger.RoleStockDifferences: a.StockDifferences, ledger.RolePriceDifferences: a.PriceDifferences} {
				if id != nil {
					picks[role] = id.String()
				}
			}
		}
		s, err = h.stock.Enable(c.Request.Context(), in.From.Time, picks)
	} else {
		s, err = h.stock.Disable(c.Request.Context())
	}
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, genjournal.StockBooksResponse{Data: toStockBooks(s)})
}

func (h *Handler) GetStockOpening(c *gin.Context) {
	v, err := h.stock.Opening(c.Request.Context())
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, genjournal.StockOpeningResponse{Data: genjournal.StockOpening{Date: openapi_types.Date{Time: v.AsOf},
		Total: v.Total, Skus: len(v.Rows) - v.Unvalued, Unvalued: v.Unvalued}})
}

func (h *Handler) PostStockOpening(c *gin.Context) {
	var in genjournal.StockOpeningInput
	if err := c.ShouldBindJSON(&in); err != nil {
		middleware.FailErr(c, http.StatusBadRequest, "BAD_REQUEST", err)
		return
	}
	e, err := h.stock.PostOpening(c.Request.Context(), in.CounterAccountId.String())
	if err != nil {
		bodyFail(c, err)
		return
	}
	var out genjournal.StockOpeningPosted
	out.Data.EntryId = uuid.MustParse(e.ID)
	c.JSON(http.StatusCreated, out)
}
