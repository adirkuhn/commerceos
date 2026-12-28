// Package journal serves the journal API (api/journal): journal entries,
// the opening balance, an account's lines and the trial balance.
package journal

import (
	"context"
	"errors"
	"log"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	openapi_types "github.com/oapi-codegen/runtime/types"
	"gorm.io/gorm"

	genjournal "github.com/adirkuhn/commerceos/api/journal"
	appbookkeeping "github.com/adirkuhn/commerceos/application/bookkeeping"
	"github.com/adirkuhn/commerceos/application/eventrecord"
	appjournal "github.com/adirkuhn/commerceos/application/journal"
	appperiods "github.com/adirkuhn/commerceos/application/periods"
	apposting "github.com/adirkuhn/commerceos/application/posting"
	"github.com/adirkuhn/commerceos/domain/errs"
	"github.com/adirkuhn/commerceos/domain/journal"
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/domain/periods"
	"github.com/adirkuhn/commerceos/domain/stockbooks"
	ownershandler "github.com/adirkuhn/commerceos/infrastructure/handlers/owners"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
)

// Service is what the API needs of the journal use cases.
type Service interface {
	CreateManual(ctx context.Context, date time.Time, description string, lines []journal.Line) (*journal.Entry, error)
	ReverseManual(ctx context.Context, id string, date time.Time) (*journal.Entry, error)
	Get(ctx context.Context, id string) (*journal.Entry, error)
	List(ctx context.Context, f journal.Filter) ([]journal.Entry, int, error)
	Opening(ctx context.Context) (*journal.Entry, error)
	SetOpening(ctx context.Context, date time.Time, lines []journal.Line) (*journal.Entry, error)
	AccountLines(ctx context.Context, q journal.AccountQuery) (journal.AccountLedger, error)
	TrialBalance(ctx context.Context, from, to *time.Time) ([]journal.Balance, error)
}

type Handler struct {
	svc     Service
	posting Posting
	periods Periods
	stock   StockBooks
	roles   Roles
}

func NewHandler(svc Service, posting Posting, periods Periods) *Handler {
	return &Handler{svc: svc, posting: posting, periods: periods}
}

// NewService wires the journal's use cases: posting by hand, the opening
// balance and reading the books.
func NewService(db *gorm.DB, outbox eventrecord.Enqueuer) *appjournal.Service {
	repo := repositories.NewJournalRepo(db)
	periodsRepo := repositories.NewPeriodsRepo(db)
	poster := appjournal.NewPoster(repo, repositories.NewLedgerRepo(db), periodsRepo, outbox)
	return appjournal.NewService(db, poster, repo, repo, periodsRepo).WithNames(repositories.NewFinancialReportsRepo(db))
}

// Register mounts the journal API on rg.
func Register(rg gin.IRouter, db *gorm.DB, outbox eventrecord.Enqueuer) {
	repo := repositories.NewJournalRepo(db)
	periodsRepo := repositories.NewPeriodsRepo(db)
	ledgerRepo := repositories.NewLedgerRepo(db)
	poster := appjournal.NewPoster(repo, ledgerRepo, periodsRepo, outbox)
	periodsSvc := appperiods.NewService(appperiods.Deps{DB: db, Store: periodsRepo, Books: repositories.NewBooksStartRepo(db), Poster: poster, Entries: repo, Chart: ledgerRepo,
		Outbox: outbox, Reopened: repositories.NewInvoiceRepo(db), Distribution: ownershandler.NewService(db, outbox)})
	Mount(rg, NewHandler(NewService(db, outbox), NewPostingService(db, outbox), periodsSvc).
		WithStock(NewStockBooksService(db, outbox)).
		WithRoles(appbookkeeping.NewLedgerRolesUseCase(db, ledgerRepo, outbox).WithRebooker(repositories.NewPostingRepo(db))))
}

// Mount registers h on rg: every role reads, only owners and admins post.
func Mount(rg gin.IRouter, h *Handler) {
	rg.Use(middleware.RequireRoleForWrites(middleware.RoleCustomerOwner, middleware.RoleCustomerAdmin, middleware.RoleSuperAdmin))
	genjournal.RegisterHandlers(rg, h)
}

var (
	notFound = []error{journal.ErrNotFound, journal.ErrUnknownAccount, apposting.ErrProblemNotFound, periods.ErrYearNotFound,
		ledger.ErrRoleUnknown}
	conflict = []error{journal.ErrAlreadyReversed, journal.ErrReverseReversal, journal.ErrNotReversible, ledger.ErrNotSetUp,
		periods.ErrYearClosed, periods.ErrYearOpen, periods.ErrYearNotOver, periods.ErrEarlierYearOpen, periods.ErrLaterYearClosed,
		periods.ErrVATFiledInYear, periods.ErrHasReopenedInvoice, periods.ErrNoResultAccount, periods.ErrBooksStartBlocked, stockbooks.ErrNotOn, ledger.ErrRoleInUse}
	forbidden = []error{appperiods.ErrOwnerOnly, appperiods.ErrBooksStartOwnerOnly}
)

func fail(c *gin.Context, err error) {
	is := func(list []error) bool {
		for _, e := range list {
			if errors.Is(err, e) {
				return true
			}
		}
		return false
	}
	var coded *errs.Coded
	switch {
	case is(notFound):
		middleware.FailErr(c, http.StatusNotFound, "NOT_FOUND", err)
	case is(conflict):
		middleware.FailErr(c, http.StatusConflict, "CONFLICT", err)
	case is(forbidden):
		middleware.FailErr(c, http.StatusForbidden, "FORBIDDEN", err)
	case errors.As(err, &coded):
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
	default:
		log.Printf("journal: %v", err)
		middleware.Fail(c, http.StatusInternalServerError, "INTERNAL_ERROR", "internal server error")
	}
}

// bodyFail answers an unknown account in a body with 422 (one in the URL
// is a 404).
func bodyFail(c *gin.Context, err error) {
	if errors.Is(err, journal.ErrUnknownAccount) {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	fail(c, err)
}

func lines(in []genjournal.JournalLineInput) ([]journal.Line, error) {
	out := make([]journal.Line, len(in))
	for i, l := range in {
		line, err := journal.LineFromSides(l.LedgerAccountId.String(), deref(l.DebitMinor), deref(l.CreditMinor), deref(l.Description))
		if err != nil {
			return nil, err
		}
		out[i] = line
	}
	return out, nil
}

func openingLines(in []genjournal.OpeningLineInput) ([]journal.Line, error) {
	out := make([]journal.Line, len(in))
	for i, l := range in {
		line, err := journal.LineFromSides(l.LedgerAccountId.String(), deref(l.DebitMinor), deref(l.CreditMinor), deref(l.Description))
		if err != nil {
			return nil, err
		}
		if l.CustomerId != nil {
			id := l.CustomerId.String()
			line.CustomerID = &id
		}
		if l.SupplierId != nil {
			id := l.SupplierId.String()
			line.SupplierID = &id
		}
		out[i] = line
	}
	return out, nil
}

func deref[T any](p *T) T {
	var zero T
	if p == nil {
		return zero
	}
	return *p
}

func dateOf(d *openapi_types.Date) *time.Time {
	if d == nil {
		return nil
	}
	t := d.Time
	return &t
}

func toEntry(e journal.Entry) genjournal.JournalEntry {
	out := genjournal.JournalEntry{Id: e.ID, Kind: genjournal.JournalEntryKind(e.Kind), EntryDate: openapi_types.Date{Time: e.Date},
		Description: e.Description, TotalMinor: e.Total(), CreatedAt: e.CreatedAt, Lines: make([]genjournal.JournalLine, len(e.Lines))}
	if e.Source != nil {
		out.Source = &genjournal.JournalSource{Type: e.Source.Type, Id: e.Source.ID, Version: e.Source.Version}
		if e.Source.ParentID != "" {
			out.Source.ParentId = &e.Source.ParentID
		}
	}
	if e.ReversesID != "" {
		out.ReversesEntryId = &e.ReversesID
	}
	if e.ReversedByID != "" {
		out.ReversedByEntryId = &e.ReversedByID
	}
	if !e.DocumentDate.IsZero() {
		out.DocumentDate = &openapi_types.Date{Time: e.DocumentDate}
	}
	if p := e.CorrectsVATPeriod; p != nil {
		out.CorrectsVatPeriod = &genjournal.VATPeriodRef{Id: p.ID, StartDate: openapi_types.Date{Time: p.Start}, EndDate: openapi_types.Date{Time: p.End}}
	}
	for i, l := range e.Lines {
		out.Lines[i] = genjournal.JournalLine{Id: l.ID, Position: l.Position, LedgerAccountId: l.AccountID,
			DebitMinor: l.Debit(), CreditMinor: l.Credit(), Description: l.Description,
			VatCodeId: l.VATCodeID, CustomerId: l.CustomerID, SupplierId: l.SupplierID}
		if l.PartyName != "" {
			name := l.PartyName
			out.Lines[i].PartyName = &name
		}
		if l.ForeignCurrency != "" {
			cur, amount := l.ForeignCurrency, l.ForeignAmountMinor
			out.Lines[i].ForeignCurrency, out.Lines[i].ForeignAmountMinor = &cur, &amount
		}
	}
	return out
}

func pageOf(p, per *int) (int, int) {
	page, perPage := 1, 50
	if p != nil {
		page = *p
	}
	if per != nil {
		perPage = *per
	}
	return page, perPage
}

func (h *Handler) ListJournalEntries(c *gin.Context, p genjournal.ListJournalEntriesParams) {
	page, per := pageOf(p.Page, p.PerPage)
	f := journal.Filter{From: dateOf(p.From), To: dateOf(p.To), Text: deref(p.Q), Page: page, PerPage: per}
	if p.AccountId != nil {
		f.AccountID = p.AccountId.String()
	}
	if p.Kind != nil {
		f.Kind = journal.Kind(*p.Kind)
	}
	if p.SourceType != nil || p.SourceId != nil {
		if p.SourceType == nil || p.SourceId == nil {
			middleware.Fail(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", "source_type and source_id go together")
			return
		}
		f.SourceType, f.SourceID = string(*p.SourceType), p.SourceId.String()
	}
	list, total, err := h.svc.List(c.Request.Context(), f)
	if err != nil {
		fail(c, err)
		return
	}
	out := make([]genjournal.JournalEntry, len(list))
	for i, e := range list {
		out[i] = toEntry(e)
	}
	c.JSON(http.StatusOK, genjournal.JournalEntryListResponse{Data: out, Meta: genjournal.PageMeta{Total: total, Page: page, PerPage: per}})
}

func (h *Handler) CreateJournalEntry(c *gin.Context) {
	var req genjournal.JournalEntryInput
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	ls, err := lines(req.Lines)
	if err != nil {
		bodyFail(c, err)
		return
	}
	e, err := h.svc.CreateManual(c.Request.Context(), req.EntryDate.Time, deref(req.Description), ls)
	if err != nil {
		bodyFail(c, err)
		return
	}
	c.JSON(http.StatusCreated, genjournal.JournalEntryResponse{Data: toEntry(*e)})
}

func (h *Handler) GetJournalEntry(c *gin.Context, id string) {
	e, err := h.svc.Get(c.Request.Context(), id)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, genjournal.JournalEntryResponse{Data: toEntry(*e)})
}

func (h *Handler) ReverseJournalEntry(c *gin.Context, id string) {
	var req genjournal.ReverseInput
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	r, err := h.svc.ReverseManual(c.Request.Context(), id, req.EntryDate.Time)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusCreated, genjournal.JournalEntryResponse{Data: toEntry(*r)})
}

func (h *Handler) GetOpeningBalance(c *gin.Context) {
	e, err := h.svc.Opening(c.Request.Context())
	if err != nil {
		fail(c, err)
		return
	}
	out := genjournal.OpeningBalanceResponse{}
	if e != nil {
		v := toEntry(*e)
		out.Data = &v
	}
	c.JSON(http.StatusOK, out)
}

func (h *Handler) SetOpeningBalance(c *gin.Context) {
	var req genjournal.OpeningBalanceInput
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	ls, err := openingLines(req.Lines)
	if err != nil {
		bodyFail(c, err)
		return
	}
	e, err := h.svc.SetOpening(c.Request.Context(), req.EntryDate.Time, ls)
	if err != nil {
		bodyFail(c, err)
		return
	}
	out := genjournal.OpeningBalanceResponse{}
	if e != nil {
		v := toEntry(*e)
		out.Data = &v
	}
	c.JSON(http.StatusOK, out)
}

func (h *Handler) ListLedgerAccountLines(c *gin.Context, id string, p genjournal.ListLedgerAccountLinesParams) {
	page, per := pageOf(p.Page, p.PerPage)
	l, err := h.svc.AccountLines(c.Request.Context(), journal.AccountQuery{AccountID: id, From: dateOf(p.From), To: dateOf(p.To), Page: page, PerPage: per})
	if err != nil {
		fail(c, err)
		return
	}
	out := genjournal.AccountLines{OpeningMinor: l.OpeningMinor, ClosingMinor: l.ClosingMinor, DebitMinor: l.DebitMinor,
		CreditMinor: l.CreditMinor, Lines: make([]genjournal.AccountLine, len(l.Lines))}
	for i, x := range l.Lines {
		line := journal.Line{AmountMinor: x.AmountMinor}
		out.Lines[i] = genjournal.AccountLine{EntryId: x.EntryID, EntryKind: genjournal.JournalEntryKind(x.EntryKind),
			EntryDate: openapi_types.Date{Time: x.EntryDate}, EntryDescription: x.EntryDescription, Description: x.Description,
			DebitMinor: line.Debit(), CreditMinor: line.Credit(), BalanceMinor: x.BalanceMinor}
	}
	c.JSON(http.StatusOK, genjournal.AccountLinesResponse{Data: out, Meta: genjournal.PageMeta{Total: l.Total, Page: page, PerPage: per}})
}

func (h *Handler) GetTrialBalance(c *gin.Context, p genjournal.GetTrialBalanceParams) {
	rows, err := h.svc.TrialBalance(c.Request.Context(), dateOf(p.From), dateOf(p.To))
	if err != nil {
		fail(c, err)
		return
	}
	out := genjournal.TrialBalance{Rows: make([]genjournal.TrialBalanceRow, len(rows))}
	for i, b := range rows {
		out.Rows[i] = genjournal.TrialBalanceRow{LedgerAccountId: b.AccountID, Code: b.Code, Name: b.Name, Type: b.Type,
			OpeningMinor: b.OpeningMinor, DebitMinor: b.DebitMinor, CreditMinor: b.CreditMinor, ClosingMinor: b.ClosingMinor()}
		out.Totals.OpeningMinor += b.OpeningMinor
		out.Totals.DebitMinor += b.DebitMinor
		out.Totals.CreditMinor += b.CreditMinor
		out.Totals.ClosingMinor += b.ClosingMinor()
	}
	c.JSON(http.StatusOK, genjournal.TrialBalanceResponse{Data: out})
}
