package bookkeeping_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	genledger "github.com/adirkuhn/commerceos/api/ledger"
	appbookkeeping "github.com/adirkuhn/commerceos/application/bookkeeping"
	"github.com/adirkuhn/commerceos/domain/chartscheme"
	"github.com/adirkuhn/commerceos/domain/ledger"
	bookkeepinghandler "github.com/adirkuhn/commerceos/infrastructure/handlers/bookkeeping"
)

type stubGetChart struct{ out appbookkeeping.Chart }

func (s stubGetChart) Execute(context.Context) (appbookkeeping.Chart, error) { return s.out, nil }

type stubSetUpChart struct {
	scheme   string
	sections []string
	err      error
}

func (s *stubSetUpChart) Execute(_ context.Context, scheme string, sections []string) ([]ledger.Account, error) {
	s.scheme, s.sections = scheme, sections
	if s.err != nil {
		return nil, s.err
	}
	return ledger.Plan(scheme, sections, "en")
}

type stubListAccounts struct{ out []ledger.Account }

func (s stubListAccounts) Execute(context.Context) ([]ledger.Account, error) { return s.out, nil }

func serveLedger(h *bookkeepinghandler.LedgerHandler, method, path string, body any) *httptest.ResponseRecorder {
	r := gin.New()
	genledger.RegisterHandlers(r.Group("/api/v1"), h)
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestGetChart_NotSetUpOffersTheSchemeWithSuggestedSections(t *testing.T) {
	rgs, _ := chartscheme.Lookup(chartscheme.DutchRGS)
	h := bookkeepinghandler.NewLedgerHandler(stubGetChart{out: appbookkeeping.Chart{Schemes: []*chartscheme.Scheme{rgs}}}, &stubSetUpChart{}, stubListAccounts{})

	w := serveLedger(h, http.MethodGet, "/api/v1/chart", nil)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var body genledger.ChartResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	assert.Nil(t, body.Data.Setup)
	require.Len(t, body.Data.Schemes, 1)
	s := body.Data.Schemes[0]
	assert.Equal(t, chartscheme.DutchRGS, s.Id)
	assert.NotEmpty(t, s.Headings)
	found := false
	for _, h := range s.Headings {
		for _, sec := range h.Sections {
			if sec.Code == "WBedKan" {
				found = true
				assert.True(t, sec.Suggested)
				assert.Equal(t, len(rgs.Accounts("WBedKan")), sec.Accounts)
			}
		}
	}
	assert.True(t, found)
}

func TestGetChart_SetUp(t *testing.T) {
	at := time.Date(2026, 11, 26, 10, 0, 0, 0, time.UTC)
	h := bookkeepinghandler.NewLedgerHandler(stubGetChart{out: appbookkeeping.Chart{Setup: &ledger.Setup{Scheme: "", SetUpAt: at}}}, &stubSetUpChart{}, stubListAccounts{})

	w := serveLedger(h, http.MethodGet, "/api/v1/chart", nil)

	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"setup":{"confirmed":true,"reset_blocked_by":[],"scheme":"","set_up_at":"2026-11-26T10:00:00Z"}`)
	assert.Contains(t, w.Body.String(), `"schemes":[]`)
}

func TestGetChart_HeldAndWhatBlocksAReset(t *testing.T) {
	setup := &ledger.Setup{SetUpAt: time.Now(), Held: true}
	h := bookkeepinghandler.NewLedgerHandler(stubGetChart{out: appbookkeeping.Chart{Setup: setup,
		ResetBlockers: []ledger.ResetBlocker{ledger.BlockOwnEntries, ledger.BlockVATFiled}}}, &stubSetUpChart{}, stubListAccounts{})

	w := serveLedger(h, http.MethodGet, "/api/v1/chart", nil)

	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"confirmed":false`)
	assert.Contains(t, w.Body.String(), `"reset_blocked_by":["own_entries","vat_filed"]`)
}

type stubChartAction struct {
	err   error
	calls int
}

func (s *stubChartAction) Execute(context.Context) error {
	s.calls++
	return s.err
}

func TestConfirmAndResetChart(t *testing.T) {
	cases := []struct {
		path string
		err  error
		want int
		code string
	}{
		{"/api/v1/chart/confirm", nil, http.StatusNoContent, ""},
		{"/api/v1/chart/confirm", ledger.ErrChartConfirmed, http.StatusConflict, "CHART_ALREADY_CONFIRMED"},
		{"/api/v1/chart/confirm", ledger.ErrNotSetUp, http.StatusConflict, "CHART_NOT_SET_UP"},
		{"/api/v1/chart/reset", nil, http.StatusNoContent, ""},
		{"/api/v1/chart/reset", fmt.Errorf("%w: own_entries", ledger.ErrResetBlocked), http.StatusConflict, "CHART_RESET_BLOCKED"},
	}
	for _, c := range cases {
		action := &stubChartAction{err: c.err}
		h := bookkeepinghandler.NewLedgerHandler(stubGetChart{}, &stubSetUpChart{}, stubListAccounts{}).WithReview(action, action)
		w := serveLedger(h, http.MethodPost, c.path, nil)
		assert.Equal(t, c.want, w.Code, c.path)
		assert.Equal(t, 1, action.calls)
		if c.code != "" {
			assert.Contains(t, w.Body.String(), c.code)
		}
		if c.err != nil && errors.Is(c.err, ledger.ErrResetBlocked) {
			assert.Contains(t, w.Body.String(), "own_entries", "the reasons reach the client")
		}
	}
}

func TestSetUpChart_PassesTheChoiceAndReturnsTheAccounts(t *testing.T) {
	setUp := &stubSetUpChart{}
	h := bookkeepinghandler.NewLedgerHandler(stubGetChart{}, setUp, stubListAccounts{})

	w := serveLedger(h, http.MethodPost, "/api/v1/chart", map[string]any{"scheme": chartscheme.DutchRGS, "sections": []string{"WBedKan"}})

	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	assert.Equal(t, chartscheme.DutchRGS, setUp.scheme)
	assert.Equal(t, []string{"WBedKan"}, setUp.sections)
	assert.Contains(t, w.Body.String(), `"role":"debtors"`)
}

func TestSetUpChart_Errors(t *testing.T) {
	cases := map[error]int{
		ledger.ErrAlreadySetUp:   http.StatusConflict,
		ledger.ErrUnknownScheme:  http.StatusUnprocessableEntity,
		ledger.ErrUnknownSection: http.StatusUnprocessableEntity,
		fmt.Errorf("db down"):    http.StatusInternalServerError,
	}
	for domainErr, status := range cases {
		t.Run(domainErr.Error(), func(t *testing.T) {
			h := bookkeepinghandler.NewLedgerHandler(stubGetChart{}, &stubSetUpChart{err: fmt.Errorf("setUpChart: %w", domainErr)}, stubListAccounts{})

			w := serveLedger(h, http.MethodPost, "/api/v1/chart", map[string]any{"scheme": "", "sections": []string{}})

			assert.Equal(t, status, w.Code, w.Body.String())
			assert.NotContains(t, w.Body.String(), "db down")
		})
	}
}

func TestListLedgerAccounts(t *testing.T) {
	plan, _ := ledger.Plan("", nil, "en")
	h := bookkeepinghandler.NewLedgerHandler(stubGetChart{}, &stubSetUpChart{}, stubListAccounts{out: plan})

	w := serveLedger(h, http.MethodGet, "/api/v1/ledger-accounts", nil)

	require.Equal(t, http.StatusOK, w.Code)
	var body genledger.LedgerAccountListResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	require.Len(t, *body.Data, len(plan))
	assert.Equal(t, genledger.LedgerAccountType("liquid_assets"), (*body.Data)[0].Type)
}
