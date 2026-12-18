package journal_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appperiods "github.com/adirkuhn/commerceos/application/periods"
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/domain/periods"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

func date(s string) time.Time {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		panic(err)
	}
	return t
}

type fakePeriods struct {
	ov       appperiods.Overview
	preview  appperiods.Preview
	err      error
	gotFreq  periods.Frequency
	gotMonth int
	closed   string
	reopened string
	books    appperiods.BooksStartPreview
	// gotBooks are the days asked for, "none" for no date.
	gotBooks []string
}

func (f *fakePeriods) PreviewBooksStart(_ context.Context, to *time.Time) (appperiods.BooksStartPreview, error) {
	f.gotBooks = append(f.gotBooks, dayOrNone(to))
	return f.books, f.err
}
func (f *fakePeriods) SetBooksStart(_ context.Context, to *time.Time) (appperiods.Overview, error) {
	f.gotBooks = append(f.gotBooks, dayOrNone(to))
	ov := f.ov
	ov.BooksFrom = to
	return ov, f.err
}

func dayOrNone(t *time.Time) string {
	if t == nil {
		return "none"
	}
	return t.Format(time.DateOnly)
}

func (f *fakePeriods) Overview(context.Context) (appperiods.Overview, error) { return f.ov, f.err }
func (f *fakePeriods) Lock(context.Context) (periods.Lock, error)            { return f.ov.Lock, f.err }
func (f *fakePeriods) SetFrequency(_ context.Context, fr periods.Frequency) (appperiods.Overview, error) {
	f.gotFreq = fr
	if !fr.Valid() {
		return appperiods.Overview{}, periods.ErrInvalidFreq
	}
	return f.ov, f.err
}
func (f *fakePeriods) SetStartMonth(_ context.Context, m int) (appperiods.Overview, error) {
	f.gotMonth = m
	if m < 1 || m > 12 {
		return appperiods.Overview{}, periods.ErrStartMonthInvalid
	}
	if f.err != nil {
		return appperiods.Overview{}, f.err
	}
	ov := f.ov
	ov.StartMonth = m
	return ov, nil
}
func (f *fakePeriods) ClosingPreview(context.Context, string) (appperiods.Preview, error) {
	return f.preview, f.err
}
func (f *fakePeriods) Close(_ context.Context, id string) (periods.Year, error) {
	f.closed = id
	at := date("2026-02-01")
	return periods.Year{ID: id, Start: date("2025-01-01"), End: date("2025-12-31"), ClosedAt: &at, ClosedBy: "u-1"}, f.err
}
func (f *fakePeriods) Reopen(_ context.Context, id string) (periods.Year, error) {
	f.reopened = id
	if f.err != nil {
		return periods.Year{}, f.err
	}
	return periods.Year{ID: id, Start: date("2025-01-01"), End: date("2025-12-31")}, nil
}

func overview() appperiods.Overview {
	at := date("2026-01-20")
	years := []periods.Year{
		{ID: "y25", Start: date("2025-01-01"), End: date("2025-12-31"), ClosedAt: &at, ClosedBy: "u-1"},
		{ID: "y26", Start: date("2026-01-01"), End: date("2026-12-31")},
	}
	vat := []periods.VATPeriod{
		{ID: "q1", Start: date("2026-01-01"), End: date("2026-03-31"), Frequency: periods.Quarterly, FiledAt: &at},
		{ID: "q2", Start: date("2026-04-01"), End: date("2026-06-30"), Frequency: periods.Quarterly},
	}
	return appperiods.Overview{Years: years, VAT: vat, Frequency: periods.Quarterly, Lock: periods.LockOf(years, vat), Today: date("2026-05-01")}
}

func TestGetPeriods(t *testing.T) {
	pr := &fakePeriods{ov: overview()}
	w := do(t, newRouterFull(&fakeSvc{}, &fakePosting{}, pr), http.MethodGet, "/api/v1/periods", nil, middleware.RoleCustomerUser)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var body struct {
		Data struct {
			Years []struct {
				ID         string `json:"id"`
				Status     string `json:"status"`
				Closable   bool   `json:"closable"`
				Reopenable bool   `json:"reopenable"`
			} `json:"years"`
			VATPeriods []struct {
				Status    string `json:"status"`
				Frequency string `json:"frequency"`
			} `json:"vat_periods"`
			Lock struct {
				LockedUntil   string `json:"locked_until"`
				FirstOpenDate string `json:"first_open_date"`
			} `json:"lock"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	require.Len(t, body.Data.Years, 2)
	assert.Equal(t, "closed", body.Data.Years[0].Status)
	assert.True(t, body.Data.Years[0].Reopenable, "a VAT return in 2026 is filed, but not in 2025: reopenable")
	assert.False(t, body.Data.Years[1].Closable, "2026 is not over")
	assert.Equal(t, "filed", body.Data.VATPeriods[0].Status)
	assert.Equal(t, "quarter", body.Data.VATPeriods[1].Frequency)
	assert.Equal(t, "2026-03-31", body.Data.Lock.LockedUntil)
	assert.Equal(t, "2026-04-01", body.Data.Lock.FirstOpenDate)
}

func TestGetPeriodLock(t *testing.T) {
	w := do(t, newRouterFull(&fakeSvc{}, &fakePosting{}, &fakePeriods{}), http.MethodGet, "/api/v1/period-lock", nil, middleware.RoleCustomerUser)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.JSONEq(t, `{"data":{}}`, w.Body.String())

	from := date("2026-01-01")
	w = do(t, newRouterFull(&fakeSvc{}, &fakePosting{}, &fakePeriods{ov: appperiods.Overview{Lock: periods.Lock{BooksFrom: &from}}}),
		http.MethodGet, "/api/v1/period-lock", nil, middleware.RoleCustomerUser)
	assert.JSONEq(t, `{"data":{"locked_until":"2025-12-31","first_open_date":"2026-01-01","books_from":"2026-01-01"}}`, w.Body.String())
}

func TestSetVATFrequency(t *testing.T) {
	pr := &fakePeriods{ov: overview()}
	r := newRouterFull(&fakeSvc{}, &fakePosting{}, pr)
	w := do(t, r, http.MethodPut, "/api/v1/vat-frequency", map[string]any{"frequency": "month"}, middleware.RoleCustomerAdmin)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, periods.Monthly, pr.gotFreq)

	w = do(t, r, http.MethodPut, "/api/v1/vat-frequency", map[string]any{"frequency": "month"}, middleware.RoleCustomerUser)
	assert.Equal(t, http.StatusForbidden, w.Code)
}

func TestPreviewBooksStart(t *testing.T) {
	from := date("2026-01-01")
	pr := &fakePeriods{books: appperiods.BooksStartPreview{To: &from, State: periods.BooksStartState{Entries: 12, VATElsewhere: 3, OwnEntries: 2}}}
	r := newRouterFull(&fakeSvc{}, &fakePosting{}, pr)
	w := do(t, r, http.MethodGet, "/api/v1/books-start/preview?from=2026-01-01", nil, middleware.RoleCustomerAdmin)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.JSONEq(t, `{"data":{"from":"2026-01-01","entries":12,"vat_periods_filed_elsewhere":3,"own_entries":2,"blockers":["own_entries"]}}`, w.Body.String())

	w = do(t, r, http.MethodGet, "/api/v1/books-start/preview", nil, middleware.RoleCustomerAdmin)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, []string{"2026-01-01", "none"}, pr.gotBooks)
}

func TestSetBooksStart(t *testing.T) {
	pr := &fakePeriods{ov: overview()}
	r := newRouterFull(&fakeSvc{}, &fakePosting{}, pr)
	put := func(body map[string]any) (int, string) {
		w := do(t, r, http.MethodPut, "/api/v1/books-start", body, middleware.RoleCustomerOwner)
		return w.Code, w.Body.String()
	}
	code, body := put(map[string]any{"from": "2026-01-01"})
	require.Equal(t, http.StatusOK, code, body)
	assert.Contains(t, body, `"books_from":"2026-01-01"`)
	code, body = put(map[string]any{"from": nil})
	require.Equal(t, http.StatusOK, code, body)
	assert.NotContains(t, body, "books_from")
	code, _ = put(map[string]any{})
	assert.Equal(t, http.StatusUnprocessableEntity, code, "left out is not the same as null")
	code, _ = put(map[string]any{"from": "January"})
	assert.Equal(t, http.StatusUnprocessableEntity, code)
	assert.Equal(t, []string{"2026-01-01", "none"}, pr.gotBooks)

	for err, want := range map[error]int{periods.ErrBooksStartDay: 422, periods.ErrBooksStartFuture: 422,
		periods.BooksStartState{YearClosed: true}.Check(): 409, appperiods.ErrBooksStartOwnerOnly: 403} {
		pr.err = err
		code, body = put(map[string]any{"from": "2026-01-01"})
		assert.Equal(t, want, code, body)
	}
	assert.NotEmpty(t, body)
}

func TestSetFiscalYearStart(t *testing.T) {
	pr := &fakePeriods{ov: overview()}
	r := newRouterFull(&fakeSvc{}, &fakePosting{}, pr)
	w := do(t, r, http.MethodPut, "/api/v1/fiscal-year-start", map[string]any{"month": 7}, middleware.RoleCustomerAdmin)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, 7, pr.gotMonth)
	assert.Contains(t, w.Body.String(), `"fiscal_year_start_month":7`)

	w = do(t, r, http.MethodPut, "/api/v1/fiscal-year-start", map[string]any{"month": 13}, middleware.RoleCustomerAdmin)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Contains(t, w.Body.String(), "FISCAL_YEAR_START_INVALID")

	pr.err = periods.ErrStartSplitsVAT
	w = do(t, r, http.MethodPut, "/api/v1/fiscal-year-start", map[string]any{"month": 2}, middleware.RoleCustomerAdmin)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Contains(t, w.Body.String(), "FISCAL_YEAR_START_SPLITS_VAT")

	w = do(t, r, http.MethodPut, "/api/v1/fiscal-year-start", map[string]any{"month": 7}, middleware.RoleCustomerUser)
	assert.Equal(t, http.StatusForbidden, w.Code)
}

func TestClosingPreview(t *testing.T) {
	pr := &fakePeriods{preview: appperiods.Preview{
		Year:          periods.Year{ID: "y26", Start: date("2026-01-01"), End: date("2026-12-31")},
		Balances:      []periods.AccountBalance{{AccountID: "rev", Code: "8000", Name: "Sales", BalanceMinor: -1000}},
		ResultMinor:   1000,
		ResultAccount: &ledger.Account{ID: "res", Code: "0500", Name: "Result"},
		Blocked:       periods.ErrYearNotOver,
	}}
	w := do(t, newRouterFull(&fakeSvc{}, &fakePosting{}, pr), http.MethodGet, "/api/v1/financial-years/y26/closing-preview", nil, middleware.RoleCustomerUser)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var body struct {
		Data struct {
			ResultMinor int64  `json:"result_minor"`
			BlockedCode string `json:"blocked_code"`
			Year        struct {
				Closable bool `json:"closable"`
			} `json:"year"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	assert.Equal(t, int64(1000), body.Data.ResultMinor)
	assert.Equal(t, "FINANCIAL_YEAR_NOT_OVER", body.Data.BlockedCode)
	assert.False(t, body.Data.Year.Closable)
}

func TestCloseAndReopen(t *testing.T) {
	pr := &fakePeriods{}
	r := newRouterFull(&fakeSvc{}, &fakePosting{}, pr)
	w := do(t, r, http.MethodPost, "/api/v1/financial-years/y25/close", nil, middleware.RoleCustomerUser)
	assert.Equal(t, http.StatusForbidden, w.Code, "readers cannot close")

	w = do(t, r, http.MethodPost, "/api/v1/financial-years/y25/close", nil, middleware.RoleCustomerAdmin)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "y25", pr.closed)
	assert.Contains(t, w.Body.String(), `"status":"closed"`)

	w = do(t, r, http.MethodPost, "/api/v1/financial-years/y25/reopen", nil, middleware.RoleCustomerOwner)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "y25", pr.reopened)
}

func TestPeriodErrors(t *testing.T) {
	for _, c := range []struct {
		err  error
		code int
		want string
	}{
		{appperiods.ErrOwnerOnly, http.StatusForbidden, "FINANCIAL_YEAR_OWNER_ONLY"},
		{appperiods.ErrNoShop, http.StatusUnprocessableEntity, "PERIODS_NO_SHOP"},
		{periods.ErrYearNotFound, http.StatusNotFound, "FINANCIAL_YEAR_NOT_FOUND"},
		{periods.ErrVATFiledInYear, http.StatusConflict, "FINANCIAL_YEAR_VAT_FILED"},
		{periods.ErrLaterYearClosed, http.StatusConflict, "FINANCIAL_YEAR_LATER_CLOSED"},
	} {
		w := do(t, newRouterFull(&fakeSvc{}, &fakePosting{}, &fakePeriods{err: c.err}), http.MethodPost, "/api/v1/financial-years/y25/reopen", nil,
			middleware.RoleCustomerAdmin)
		assert.Equal(t, c.code, w.Code, c.want)
		assert.Equal(t, c.want, errorCode(t, w))
	}
	w := do(t, newRouterFull(&fakeSvc{}, &fakePosting{}, &fakePeriods{err: periods.ErrYearNotOver}), http.MethodPost,
		"/api/v1/financial-years/y26/close", nil, middleware.RoleCustomerAdmin)
	assert.Equal(t, http.StatusConflict, w.Code)
	assert.Equal(t, "FINANCIAL_YEAR_NOT_OVER", errorCode(t, w))
}

func TestReverse_lockedPeriodIs422(t *testing.T) {
	f := &fakeSvc{err: periods.ErrLocked}
	w := do(t, newRouter(f), http.MethodPost, "/api/v1/journal-entries/e1/reverse", map[string]any{"entry_date": "2026-03-31"}, middleware.RoleCustomerAdmin)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Equal(t, "PERIOD_LOCKED", errorCode(t, w))
}
