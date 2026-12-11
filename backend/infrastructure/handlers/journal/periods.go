package journal

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	openapi_types "github.com/oapi-codegen/runtime/types"

	genjournal "github.com/adirkuhn/commerceos/api/journal"
	appperiods "github.com/adirkuhn/commerceos/application/periods"
	"github.com/adirkuhn/commerceos/domain/errs"
	"github.com/adirkuhn/commerceos/domain/periods"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

var errBooksFromMissing = errors.New("from is required: a date, or null for no start date")

// Periods is what the API needs of application/periods.
type Periods interface {
	Overview(ctx context.Context) (appperiods.Overview, error)
	Lock(ctx context.Context) (periods.Lock, error)
	SetFrequency(ctx context.Context, f periods.Frequency) (appperiods.Overview, error)
	SetStartMonth(ctx context.Context, month int) (appperiods.Overview, error)
	PreviewBooksStart(ctx context.Context, to *time.Time) (appperiods.BooksStartPreview, error)
	SetBooksStart(ctx context.Context, to *time.Time) (appperiods.Overview, error)
	ClosingPreview(ctx context.Context, id string) (appperiods.Preview, error)
	Close(ctx context.Context, id string) (periods.Year, error)
	Reopen(ctx context.Context, id string) (periods.Year, error)
}

func dateRef(t *time.Time) *openapi_types.Date {
	if t == nil {
		return nil
	}
	return &openapi_types.Date{Time: *t}
}

func toLock(l periods.Lock) genjournal.PeriodLock {
	return genjournal.PeriodLock{LockedUntil: dateRef(l.Date()), YearsLockedUntil: dateRef(l.YearsTo),
		VatLockedUntil: dateRef(l.VATTo), FirstOpenDate: dateRef(l.FirstOpen()), BooksFrom: dateRef(l.BooksFrom)}
}

// toYear sets closable and reopenable from the shop's years and VAT
// periods when given (ov), else leaves them false.
func toYear(y periods.Year, ov *appperiods.Overview) genjournal.FinancialYear {
	out := genjournal.FinancialYear{Id: y.ID, StartDate: openapi_types.Date{Time: y.Start}, EndDate: openapi_types.Date{Time: y.End},
		Status: genjournal.FinancialYearStatusOpen, ClosedAt: y.ClosedAt}
	if y.Closed() {
		out.Status = genjournal.FinancialYearStatusClosed
		if y.ClosedBy != "" {
			by := y.ClosedBy
			out.ClosedBy = &by
		}
	}
	if ov != nil {
		out.Closable = periods.CanClose(ov.Years, y.ID, ov.Today) == nil
		out.Reopenable = periods.CanReopen(ov.Years, ov.VAT, y.ID) == nil
	}
	return out
}

func toPeriods(ov appperiods.Overview) genjournal.Periods {
	out := genjournal.Periods{Years: make([]genjournal.FinancialYear, len(ov.Years)),
		VatPeriods: make([]genjournal.VATPeriod, len(ov.VAT)), VatFrequency: genjournal.VATFrequency(ov.Frequency), FiscalYearStartMonth: ov.StartMonth, BooksFrom: dateRef(ov.BooksFrom), Lock: toLock(ov.Lock)}
	for i, y := range ov.Years {
		out.Years[i] = toYear(y, &ov)
	}
	for i, p := range ov.VAT {
		v := genjournal.VATPeriod{Id: p.ID, StartDate: openapi_types.Date{Time: p.Start}, EndDate: openapi_types.Date{Time: p.End},
			Frequency: genjournal.VATFrequency(p.Frequency), Status: genjournal.VATPeriodStatusOpen, FiledAt: p.FiledAt}
		if p.Filed() {
			v.Status = genjournal.VATPeriodStatusFiled
		}
		out.VatPeriods[i] = v
	}
	return out
}

func (h *Handler) GetPeriods(c *gin.Context) {
	ov, err := h.periods.Overview(c.Request.Context())
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, genjournal.PeriodsResponse{Data: toPeriods(ov)})
}

func (h *Handler) GetPeriodLock(c *gin.Context) {
	l, err := h.periods.Lock(c.Request.Context())
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, genjournal.PeriodLockResponse{Data: toLock(l)})
}

func (h *Handler) SetVATFrequency(c *gin.Context) {
	var req genjournal.VATFrequencyInput
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	ov, err := h.periods.SetFrequency(c.Request.Context(), periods.Frequency(req.Frequency))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, genjournal.PeriodsResponse{Data: toPeriods(ov)})
}

func (h *Handler) SetFiscalYearStart(c *gin.Context) {
	var req genjournal.FiscalYearStartInput
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	ov, err := h.periods.SetStartMonth(c.Request.Context(), req.Month)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, genjournal.PeriodsResponse{Data: toPeriods(ov)})
}

func (h *Handler) PreviewBooksStart(c *gin.Context, p genjournal.PreviewBooksStartParams) {
	v, err := h.periods.PreviewBooksStart(c.Request.Context(), dateOf(p.From))
	if err != nil {
		fail(c, err)
		return
	}
	out := genjournal.BooksStartPreview{From: dateRef(v.To), Previous: dateRef(v.From), Entries: v.State.Entries,
		VatPeriodsFiledElsewhere: v.State.VATElsewhere, OwnEntries: v.State.OwnEntries, Blockers: []genjournal.BooksStartBlocker{}}
	for _, b := range v.State.Blockers() {
		out.Blockers = append(out.Blockers, genjournal.BooksStartBlocker(b))
	}
	c.JSON(http.StatusOK, genjournal.BooksStartPreviewResponse{Data: out})
}

func (h *Handler) SetBooksStart(c *gin.Context) {
	// from is required, null included: leaving it out by mistake must not
	// take the date away.
	var req struct {
		From json.RawMessage `json:"from"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	if len(req.From) == 0 {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", errBooksFromMissing)
		return
	}
	var from *openapi_types.Date
	if err := json.Unmarshal(req.From, &from); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	ov, err := h.periods.SetBooksStart(c.Request.Context(), dateOf(from))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, genjournal.PeriodsResponse{Data: toPeriods(ov)})
}

func (h *Handler) GetFinancialYearClosingPreview(c *gin.Context, id string) {
	p, err := h.periods.ClosingPreview(c.Request.Context(), id)
	if err != nil {
		fail(c, err)
		return
	}
	out := genjournal.ClosingPreview{Year: toYear(p.Year, nil), ResultMinor: p.ResultMinor, Lines: make([]genjournal.ClosingLine, len(p.Balances))}
	out.Year.Closable = p.Blocked == nil
	if p.ResultAccount != nil {
		out.ResultAccount.Id, out.ResultAccount.Code, out.ResultAccount.Name = p.ResultAccount.ID, p.ResultAccount.Code, p.ResultAccount.Name
	}
	for i, b := range p.Balances {
		out.Lines[i] = genjournal.ClosingLine{LedgerAccountId: b.AccountID, Code: b.Code, Name: b.Name, BalanceMinor: b.BalanceMinor}
	}
	if p.Blocked != nil {
		if code, _, ok := errs.CodeOf(p.Blocked); ok {
			out.BlockedCode = &code
		}
	}
	c.JSON(http.StatusOK, genjournal.ClosingPreviewResponse{Data: out})
}

func (h *Handler) CloseFinancialYear(c *gin.Context, id string) {
	y, err := h.periods.Close(c.Request.Context(), id)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, genjournal.FinancialYearResponse{Data: toYear(y, nil)})
}

func (h *Handler) ReopenFinancialYear(c *gin.Context, id string) {
	y, err := h.periods.Reopen(c.Request.Context(), id)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, genjournal.FinancialYearResponse{Data: toYear(y, nil)})
}
