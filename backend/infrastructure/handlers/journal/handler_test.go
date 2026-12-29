package journal_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"
	"github.com/getkin/kin-openapi/routers/gorillamux"
	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	genjournal "github.com/adirkuhn/commerceos/api/journal"
	apposting "github.com/adirkuhn/commerceos/application/posting"
	"github.com/adirkuhn/commerceos/domain/journal"
	"github.com/adirkuhn/commerceos/domain/ledger"
	handler "github.com/adirkuhn/commerceos/infrastructure/handlers/journal"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

func init() { gin.SetMode(gin.TestMode) }

const (
	secret  = "s"
	bank    = "11111111-1111-4111-8111-111111111111"
	sales   = "22222222-2222-4222-8222-222222222222"
	entryID = "33333333-3333-4333-8333-333333333333"
)

var day = time.Date(2026, 3, 31, 0, 0, 0, 0, time.UTC)

type fakeSvc struct {
	err         error
	gotDate     time.Time
	gotDesc     string
	gotLines    []journal.Line
	gotFilter   journal.Filter
	gotQuery    journal.AccountQuery
	gotFrom     *time.Time
	opening     *journal.Entry
	reversedOn  time.Time
	reversedID  string
	setOpenings int
	listed      *journal.Entry
}

func sample() *journal.Entry {
	return &journal.Entry{ID: entryID, Kind: journal.KindManual, Date: day, Description: "Accrual", CreatedAt: day,
		Lines: []journal.Line{{ID: "l1", AccountID: bank, AmountMinor: 500}, {ID: "l2", Position: 1, AccountID: sales, AmountMinor: -500, Description: "x"}}}
}

func (f *fakeSvc) CreateManual(_ context.Context, date time.Time, desc string, lines []journal.Line) (*journal.Entry, error) {
	f.gotDate, f.gotDesc, f.gotLines = date, desc, lines
	if f.err != nil {
		return nil, f.err
	}
	return sample(), nil
}

func (f *fakeSvc) ReverseManual(_ context.Context, id string, date time.Time) (*journal.Entry, error) {
	f.reversedID, f.reversedOn = id, date
	if f.err != nil {
		return nil, f.err
	}
	r, _ := sample().Reverse(date, day)
	r.ID = "44444444-4444-4444-8444-444444444444"
	return r, nil
}

func (f *fakeSvc) Get(_ context.Context, id string) (*journal.Entry, error) {
	if id != entryID {
		return nil, journal.ErrNotFound
	}
	e := sample()
	e.ReversedByID = "r1"
	return e, nil
}

func (f *fakeSvc) List(_ context.Context, fl journal.Filter) ([]journal.Entry, int, error) {
	f.gotFilter = fl
	if f.listed != nil {
		return []journal.Entry{*f.listed}, 1, f.err
	}
	return []journal.Entry{*sample()}, 7, f.err
}

func (f *fakeSvc) Opening(context.Context) (*journal.Entry, error) { return f.opening, f.err }

func (f *fakeSvc) SetOpening(_ context.Context, date time.Time, lines []journal.Line) (*journal.Entry, error) {
	f.setOpenings++
	f.gotDate, f.gotLines = date, lines
	if f.err != nil {
		return nil, f.err
	}
	if len(lines) == 0 {
		return nil, nil
	}
	e := sample()
	e.Kind = journal.KindOpening
	return e, nil
}

func (f *fakeSvc) AccountLines(_ context.Context, q journal.AccountQuery) (journal.AccountLedger, error) {
	f.gotQuery = q
	if q.AccountID != bank {
		return journal.AccountLedger{}, journal.ErrUnknownAccount
	}
	return journal.AccountLedger{OpeningMinor: 100, DebitMinor: 500, CreditMinor: 50, ClosingMinor: 550, Total: 2, Lines: []journal.LedgerLine{
		{EntryID: entryID, EntryKind: journal.KindManual, EntryDate: day, AmountMinor: 500, BalanceMinor: 600},
		{EntryID: entryID, EntryKind: journal.KindManual, EntryDate: day, AmountMinor: -50, BalanceMinor: 550},
	}}, nil
}

func (f *fakeSvc) TrialBalance(_ context.Context, from, _ *time.Time) ([]journal.Balance, error) {
	f.gotFrom = from
	return []journal.Balance{
		{AccountID: bank, Code: "1100", Name: "Bank", Type: "liquid_assets", OpeningMinor: 100, DebitMinor: 500},
		{AccountID: sales, Code: "8000", Name: "Sales", Type: "revenue", OpeningMinor: -100, CreditMinor: 500},
	}, f.err
}

type fakePosting struct {
	status   apposting.Status
	problems []apposting.Problem
	retried  string
	after    *apposting.Problem
	asked    int
	full     bool
	err      error
}

func (p *fakePosting) Status(context.Context) (apposting.Status, error) { return p.status, p.err }
func (p *fakePosting) Problems(context.Context) ([]apposting.Problem, error) {
	return p.problems, p.err
}
func (p *fakePosting) Retry(_ context.Context, id string) (*apposting.Problem, error) {
	p.retried = id
	if id != "p-1" {
		return nil, apposting.ErrProblemNotFound
	}
	return p.after, p.err
}
func (p *fakePosting) RequestCatchUp(_ context.Context, full bool) error {
	p.asked++
	p.full = full
	return p.err
}

func newRouter(f *fakeSvc) *gin.Engine { return newRouterWith(f, &fakePosting{}) }

func newRouterWith(f *fakeSvc, p *fakePosting) *gin.Engine {
	return newRouterFull(f, p, &fakePeriods{})
}

func newRouterFull(f *fakeSvc, p *fakePosting, pr *fakePeriods) *gin.Engine {
	r := gin.New()
	g := r.Group("/api/v1")
	g.Use(middleware.JWT([]byte(secret)))
	handler.Mount(g, handler.NewHandler(f, p, pr))
	return r
}

func token(t *testing.T, role middleware.Role) string {
	t.Helper()
	tok, err := jwt.NewWithClaims(jwt.SigningMethodHS256, middleware.Claims{UserID: "00000000-0000-4000-8000-000000000001", TenantID: "00000000-0000-4000-8000-0000000000a1", Role: role,
		RegisteredClaims: jwt.RegisteredClaims{ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))}}).SignedString([]byte(secret))
	require.NoError(t, err)
	return tok
}

// do sends the request as role and checks the response against the
// OpenAPI contract.
func do(t *testing.T, r *gin.Engine, method, path string, body any, role middleware.Role) *httptest.ResponseRecorder {
	t.Helper()
	var buf []byte
	if body != nil {
		var err error
		buf, err = json.Marshal(body)
		require.NoError(t, err)
	}
	req := httptest.NewRequest(method, path, bytes.NewReader(buf))
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Authorization", "Bearer "+token(t, role))
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	assertMatchesContract(t, method, path, buf, w)
	return w
}

func assertMatchesContract(t *testing.T, method, path string, body []byte, w *httptest.ResponseRecorder) {
	t.Helper()
	spec, err := genjournal.GetSpec()
	require.NoError(t, err)
	spec.Servers = nil
	router, err := gorillamux.NewRouter(spec)
	require.NoError(t, err)
	probe := httptest.NewRequest(method, path[len("/api/v1"):], bytes.NewReader(body))
	if body != nil {
		probe.Header.Set("Content-Type", "application/json")
	}
	route, pathParams, err := router.FindRoute(probe)
	if errors.Is(err, routers.ErrPathNotFound) {
		t.Fatalf("no contract for %s %s", method, path)
	}
	require.NoError(t, err)
	in := &openapi3filter.RequestValidationInput{Request: probe, PathParams: pathParams, Route: route,
		Options: &openapi3filter.Options{AuthenticationFunc: openapi3filter.NoopAuthenticationFunc, ExcludeRequestBody: true}}
	out := &openapi3filter.ResponseValidationInput{
		RequestValidationInput: in, Status: w.Code, Header: w.Header(),
		Body:    io.NopCloser(bytes.NewReader(w.Body.Bytes())),
		Options: &openapi3filter.Options{IncludeResponseStatus: true},
	}
	require.NoError(t, openapi3filter.ValidateResponse(context.Background(), out), "response breaks the contract: %d %s", w.Code, w.Body.String())
}

func errorCode(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	var body struct {
		Error struct{ Code string } `json:"error"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	return body.Error.Code
}

func entryBody(lines ...map[string]any) map[string]any {
	return map[string]any{"entry_date": "2026-03-31", "description": "Accrual", "lines": lines}
}

func TestCreate_postsDebitsAndCredits(t *testing.T) {
	f := &fakeSvc{}
	w := do(t, newRouter(f), http.MethodPost, "/api/v1/journal-entries", entryBody(
		map[string]any{"ledger_account_id": bank, "debit_minor": 500},
		map[string]any{"ledger_account_id": sales, "credit_minor": 500, "description": "x"},
	), middleware.RoleCustomerAdmin)
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	assert.Equal(t, day, f.gotDate)
	assert.Equal(t, "Accrual", f.gotDesc)
	assert.Equal(t, []journal.Line{{AccountID: bank, AmountMinor: 500}, {AccountID: sales, AmountMinor: -500, Description: "x"}}, f.gotLines)

	var got genjournal.JournalEntryResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
	assert.Equal(t, int64(500), got.Data.TotalMinor)
	assert.Equal(t, int64(500), got.Data.Lines[1].CreditMinor)
	assert.Equal(t, int64(0), got.Data.Lines[1].DebitMinor)
	assert.Nil(t, got.Data.Source)
}

func TestCreate_errors(t *testing.T) {
	cases := map[string]struct {
		err    error
		lines  []map[string]any
		status int
		code   string
	}{
		"both sides": {nil, []map[string]any{{"ledger_account_id": bank, "debit_minor": 1, "credit_minor": 1}, {"ledger_account_id": sales, "credit_minor": 1}},
			http.StatusUnprocessableEntity, "JOURNAL_LINE_BOTH_SIDES"},
		"unbalanced":      {journal.ErrUnbalanced, nil, http.StatusUnprocessableEntity, "UNBALANCED_ENTRY"},
		"unknown account": {journal.ErrUnknownAccount, nil, http.StatusUnprocessableEntity, "JOURNAL_LINE_UNKNOWN_ACCOUNT"},
		"no chart":        {ledger.ErrNotSetUp, nil, http.StatusConflict, "CHART_NOT_SET_UP"},
		"broken":          {errors.New("db down"), nil, http.StatusInternalServerError, "INTERNAL_ERROR"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			lines := c.lines
			if lines == nil {
				lines = []map[string]any{{"ledger_account_id": bank, "debit_minor": 5}, {"ledger_account_id": sales, "credit_minor": 4}}
			}
			w := do(t, newRouter(&fakeSvc{err: c.err}), http.MethodPost, "/api/v1/journal-entries", entryBody(lines...), middleware.RoleCustomerOwner)
			assert.Equal(t, c.status, w.Code)
			assert.Equal(t, c.code, errorCode(t, w))
			assert.NotContains(t, w.Body.String(), "db down")
		})
	}
}

func TestWrites_needOwnerOrAdmin(t *testing.T) {
	f := &fakeSvc{}
	r := newRouter(f)
	w := do(t, r, http.MethodPost, "/api/v1/journal-entries", entryBody(
		map[string]any{"ledger_account_id": bank, "debit_minor": 5}, map[string]any{"ledger_account_id": sales, "credit_minor": 5},
	), middleware.RoleCustomerUser)
	assert.Equal(t, http.StatusForbidden, w.Code)
	w = do(t, r, http.MethodPut, "/api/v1/opening-balance", map[string]any{"entry_date": "2026-01-01", "lines": []any{}}, middleware.RoleCustomerUser)
	assert.Equal(t, http.StatusForbidden, w.Code)
	assert.Zero(t, f.setOpenings)

	w = do(t, r, http.MethodGet, "/api/v1/journal-entries", nil, middleware.RoleCustomerUser)
	assert.Equal(t, http.StatusOK, w.Code, "every role reads")
}

func TestList_filtersAndPages(t *testing.T) {
	f := &fakeSvc{}
	w := do(t, newRouter(f), http.MethodGet, "/api/v1/journal-entries?from=2026-01-01&to=2026-03-31&account_id="+bank+"&kind=manual&q=rent&page=2&per_page=10", nil, middleware.RoleCustomerAdmin)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, bank, f.gotFilter.AccountID)
	assert.Equal(t, journal.KindManual, f.gotFilter.Kind)
	assert.Equal(t, "rent", f.gotFilter.Text)
	assert.Equal(t, 2, f.gotFilter.Page)
	require.NotNil(t, f.gotFilter.From)
	assert.Equal(t, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), *f.gotFilter.From)
	var got genjournal.JournalEntryListResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
	assert.Equal(t, genjournal.PageMeta{Total: 7, Page: 2, PerPage: 10}, got.Meta)
}

func TestList_entriesOfADocument(t *testing.T) {
	f := &fakeSvc{}
	r := newRouter(f)
	w := do(t, r, http.MethodGet, "/api/v1/journal-entries?source_type=sales_invoice&source_id="+entryID, nil, middleware.RoleCustomerUser)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "sales_invoice", f.gotFilter.SourceType)
	assert.Equal(t, entryID, f.gotFilter.SourceID)

	w = do(t, r, http.MethodGet, "/api/v1/journal-entries?source_type=sales_invoice", nil, middleware.RoleCustomerUser)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
}

func TestPosting(t *testing.T) {
	seen := time.Date(2026, 5, 6, 9, 0, 0, 0, time.UTC)
	problem := apposting.Problem{ID: "p-1", SourceType: "bank_transaction", SourceID: entryID, Label: "Example Shop B.V.",
		Code: "POSTING_FOREIGN_CURRENCY", Attempts: 2, FirstSeenAt: seen, LastSeenAt: seen}
	p := &fakePosting{status: apposting.Status{Ledger: true, Problems: 1}, problems: []apposting.Problem{problem}, after: &problem}
	r := newRouterWith(&fakeSvc{}, p)

	w := do(t, r, http.MethodGet, "/api/v1/posting-status", nil, middleware.RoleCustomerUser)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var st genjournal.PostingStatusResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &st))
	assert.Equal(t, genjournal.PostingStatus{Ledger: true, Problems: 1}, st.Data)

	w = do(t, r, http.MethodGet, "/api/v1/posting-problems", nil, middleware.RoleCustomerUser)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var list genjournal.PostingProblemListResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &list))
	require.Len(t, list.Data, 1)
	assert.Equal(t, "POSTING_FOREIGN_CURRENCY", list.Data[0].Code)

	w = do(t, r, http.MethodPost, "/api/v1/posting-problems/p-1/retry", nil, middleware.RoleCustomerUser)
	assert.Equal(t, http.StatusForbidden, w.Code, "only owners and admins post")
	w = do(t, r, http.MethodPost, "/api/v1/posting-problems/p-1/retry", nil, middleware.RoleCustomerAdmin)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "p-1", p.retried)
	p.after = nil
	w = do(t, r, http.MethodPost, "/api/v1/posting-problems/p-1/retry", nil, middleware.RoleCustomerAdmin)
	require.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"data":null}`, w.Body.String(), "posted: no problem left")
	w = do(t, r, http.MethodPost, "/api/v1/posting-problems/nope/retry", nil, middleware.RoleCustomerAdmin)
	assert.Equal(t, http.StatusNotFound, w.Code)

	w = do(t, r, http.MethodPost, "/api/v1/posting-catch-up", nil, middleware.RoleCustomerOwner)
	assert.Equal(t, http.StatusAccepted, w.Code, w.Body.String())
	assert.Equal(t, 1, p.asked)
	assert.False(t, p.full, "by default only the documents changed since they were looked at")
	w = do(t, r, http.MethodPost, "/api/v1/posting-catch-up?full=true", nil, middleware.RoleCustomerOwner)
	assert.Equal(t, http.StatusAccepted, w.Code, w.Body.String())
	assert.True(t, p.full)
	p.err = ledger.ErrNotSetUp
	w = do(t, r, http.MethodPost, "/api/v1/posting-catch-up", nil, middleware.RoleCustomerOwner)
	assert.Equal(t, http.StatusConflict, w.Code)
}

func TestGet(t *testing.T) {
	r := newRouter(&fakeSvc{})
	w := do(t, r, http.MethodGet, "/api/v1/journal-entries/"+entryID, nil, middleware.RoleCustomerAdmin)
	require.Equal(t, http.StatusOK, w.Code)
	var got genjournal.JournalEntryResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
	require.NotNil(t, got.Data.ReversedByEntryId)
	assert.Equal(t, "r1", *got.Data.ReversedByEntryId)
	assert.Nil(t, got.Data.DocumentDate)
	assert.Nil(t, got.Data.CorrectsVatPeriod)

	w = do(t, r, http.MethodGet, "/api/v1/journal-entries/nope", nil, middleware.RoleCustomerAdmin)
	assert.Equal(t, http.StatusNotFound, w.Code)
	assert.Equal(t, "JOURNAL_ENTRY_NOT_FOUND", errorCode(t, w))
}

func TestList_aLateEntryNamesThePeriodItCorrects(t *testing.T) {
	q1 := journal.PeriodRef{ID: "vp-1", Start: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), End: time.Date(2026, 3, 31, 0, 0, 0, 0, time.UTC)}
	e := *sample()
	e.DocumentDate, e.CorrectsVATPeriod = time.Date(2026, 3, 20, 0, 0, 0, 0, time.UTC), &q1
	w := do(t, newRouter(&fakeSvc{listed: &e}), http.MethodGet, "/api/v1/journal-entries", nil, middleware.RoleCustomerAdmin)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var got genjournal.JournalEntryListResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
	require.Len(t, got.Data, 1)
	out := got.Data[0]
	require.NotNil(t, out.DocumentDate)
	assert.Equal(t, "2026-03-20", out.DocumentDate.String())
	require.NotNil(t, out.CorrectsVatPeriod)
	assert.Equal(t, "vp-1", out.CorrectsVatPeriod.Id)
	assert.Equal(t, "2026-01-01", out.CorrectsVatPeriod.StartDate.String())
	assert.Equal(t, "2026-03-31", out.CorrectsVatPeriod.EndDate.String())
}

func TestReverse(t *testing.T) {
	f := &fakeSvc{}
	w := do(t, newRouter(f), http.MethodPost, "/api/v1/journal-entries/"+entryID+"/reverse", map[string]any{"entry_date": "2026-04-01"}, middleware.RoleCustomerAdmin)
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	assert.Equal(t, entryID, f.reversedID)
	assert.Equal(t, time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC), f.reversedOn)
	var got genjournal.JournalEntryResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
	assert.Equal(t, genjournal.JournalEntryKind("reversal"), got.Data.Kind)
	require.NotNil(t, got.Data.ReversesEntryId)

	for err, status := range map[error]int{
		journal.ErrAlreadyReversed:     http.StatusConflict,
		journal.ErrNotReversible:       http.StatusConflict,
		journal.ErrReversalBeforeEntry: http.StatusUnprocessableEntity,
		journal.ErrNotFound:            http.StatusNotFound,
	} {
		w := do(t, newRouter(&fakeSvc{err: err}), http.MethodPost, "/api/v1/journal-entries/"+entryID+"/reverse", map[string]any{"entry_date": "2026-04-01"}, middleware.RoleCustomerAdmin)
		assert.Equal(t, status, w.Code, err.Error())
	}
}

func TestOpeningBalance(t *testing.T) {
	f := &fakeSvc{}
	r := newRouter(f)
	w := do(t, r, http.MethodGet, "/api/v1/opening-balance", nil, middleware.RoleCustomerAdmin)
	require.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"data":null}`, w.Body.String())

	w = do(t, r, http.MethodPut, "/api/v1/opening-balance", map[string]any{"entry_date": "2026-01-01", "lines": []map[string]any{
		{"ledger_account_id": bank, "debit_minor": 500}, {"ledger_account_id": sales, "credit_minor": 500},
	}}, middleware.RoleCustomerOwner)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var got genjournal.OpeningBalanceResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
	require.NotNil(t, got.Data)
	assert.Equal(t, genjournal.JournalEntryKind("opening"), got.Data.Kind)
	assert.Len(t, f.gotLines, 2)

	w = do(t, r, http.MethodPut, "/api/v1/opening-balance", map[string]any{"entry_date": "2026-01-01", "lines": []any{}}, middleware.RoleCustomerOwner)
	require.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"data":null}`, w.Body.String(), "cleared")

	const customer = "99999999-9999-9999-9999-999999999999"
	w = do(t, r, http.MethodPut, "/api/v1/opening-balance", map[string]any{"entry_date": "2026-01-01", "lines": []map[string]any{
		{"ledger_account_id": bank, "debit_minor": 500, "customer_id": customer}, {"ledger_account_id": sales, "credit_minor": 500, "customer_id": nil},
	}}, middleware.RoleCustomerOwner)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.NotNil(t, f.gotLines[0].CustomerID)
	assert.Equal(t, customer, *f.gotLines[0].CustomerID)
	assert.Nil(t, f.gotLines[1].CustomerID)

	f.opening = sample()
	w = do(t, r, http.MethodGet, "/api/v1/opening-balance", nil, middleware.RoleCustomerAdmin)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), entryID)

	w = do(t, newRouter(&fakeSvc{err: journal.ErrUnbalanced}), http.MethodPut, "/api/v1/opening-balance", map[string]any{"entry_date": "2026-01-01", "lines": []map[string]any{
		{"ledger_account_id": bank, "debit_minor": 500}, {"ledger_account_id": sales, "credit_minor": 400},
	}}, middleware.RoleCustomerOwner)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Equal(t, "UNBALANCED_ENTRY", errorCode(t, w))
}

func TestAccountLines(t *testing.T) {
	f := &fakeSvc{}
	r := newRouter(f)
	w := do(t, r, http.MethodGet, "/api/v1/ledger-accounts/"+bank+"/lines?from=2026-03-01&page=1&per_page=2", nil, middleware.RoleCustomerUser)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.NotNil(t, f.gotQuery.From)
	assert.Equal(t, 2, f.gotQuery.PerPage)
	var got genjournal.AccountLinesResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
	assert.Equal(t, int64(100), got.Data.OpeningMinor)
	assert.Equal(t, int64(550), got.Data.ClosingMinor)
	require.Len(t, got.Data.Lines, 2)
	assert.Equal(t, int64(50), got.Data.Lines[1].CreditMinor)
	assert.Equal(t, int64(550), got.Data.Lines[1].BalanceMinor)
	assert.Equal(t, 2, got.Meta.Total)

	w = do(t, r, http.MethodGet, "/api/v1/ledger-accounts/"+sales+"/lines", nil, middleware.RoleCustomerUser)
	assert.Equal(t, http.StatusNotFound, w.Code)
	assert.Equal(t, "JOURNAL_LINE_UNKNOWN_ACCOUNT", errorCode(t, w))
}

func TestTrialBalance(t *testing.T) {
	f := &fakeSvc{}
	w := do(t, newRouter(f), http.MethodGet, "/api/v1/trial-balance?from=2026-01-01&to=2026-03-31", nil, middleware.RoleCustomerUser)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.NotNil(t, f.gotFrom)
	var got genjournal.TrialBalanceResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
	require.Len(t, got.Data.Rows, 2)
	assert.Equal(t, int64(600), got.Data.Rows[0].ClosingMinor)
	assert.Equal(t, genjournal.TrialBalanceTotals{OpeningMinor: 0, DebitMinor: 500, CreditMinor: 500, ClosingMinor: 0}, got.Data.Totals)
}
