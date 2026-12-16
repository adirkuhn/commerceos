package bank_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	genbank "github.com/adirkuhn/commerceos/api/bank"
	appbanking "github.com/adirkuhn/commerceos/application/banking"
	"github.com/adirkuhn/commerceos/domain/bankfile"
	"github.com/adirkuhn/commerceos/domain/banking"
	bankhandler "github.com/adirkuhn/commerceos/infrastructure/handlers/bank"
)

func init() { gin.SetMode(gin.TestMode) }

var day = time.Date(2026, 11, 3, 0, 0, 0, 0, time.UTC)

type fakeSvc struct {
	accounts   map[string]banking.Summary
	txs        map[string]banking.Transaction
	created    banking.AccountInput
	imported   appbanking.Upload
	importedTo string
	mapping    *bankfile.CSVMapping
	err        error
	deleteErr  error
	feedsOn    bool
	appID      string
	keyPEM     string
	cleanup    int
}

func newFake() *fakeSvc {
	return &fakeSvc{
		cleanup:  30,
		accounts: map[string]banking.Summary{"acc-1": {Account: banking.Account{ID: "acc-1", Name: "Main", Kind: banking.KindBank, IBAN: "NL91ABNA0417164300", Currency: "EUR", Active: true}, BalanceMinor: 1250, StatementBalanceMinor: ptrInt64(1700), Transactions: 2}},
		txs: map[string]banking.Transaction{
			"tx-1": {ID: "tx-1", AccountID: "acc-1", BookingDate: day, AmountMinor: -450, Description: "coffee", Source: banking.SourceManual},
			"tx-2": {ID: "tx-2", AccountID: "acc-1", BookingDate: day, AmountMinor: 1700, Source: banking.SourceFile},
		},
	}
}

func (f *fakeSvc) ListAccounts(context.Context) ([]banking.Summary, error) {
	return []banking.Summary{f.accounts["acc-1"]}, f.err
}
func (f *fakeSvc) GetAccount(_ context.Context, id string) (*banking.Summary, error) {
	s, ok := f.accounts[id]
	if !ok {
		return nil, banking.ErrNotFound
	}
	return &s, nil
}
func (f *fakeSvc) CreateAccount(_ context.Context, in banking.AccountInput) (*banking.Summary, error) {
	f.created = in
	a, err := banking.NewAccount("t", in, day)
	if err != nil {
		return nil, err
	}
	a.ID = "acc-2"
	return &banking.Summary{Account: *a}, nil
}
func (f *fakeSvc) UpdateAccount(_ context.Context, id string, _ banking.AccountInput) (*banking.Summary, error) {
	return nil, banking.ErrCurrencyLocked
}
func (f *fakeSvc) DeleteAccount(_ context.Context, id string) error {
	if f.deleteErr != nil {
		return f.deleteErr
	}
	return banking.ErrHasTransactions
}
func (f *fakeSvc) ListTransactions(_ context.Context, fl banking.Filter) ([]banking.Transaction, int, error) {
	if fl.Direction == "out" {
		return []banking.Transaction{f.txs["tx-1"]}, 1, nil
	}
	return []banking.Transaction{f.txs["tx-1"], f.txs["tx-2"]}, 2, nil
}
func (f *fakeSvc) GetTransaction(_ context.Context, id string) (*banking.Transaction, error) {
	t, ok := f.txs[id]
	if !ok {
		return nil, banking.ErrTransactionNotFound
	}
	return &t, nil
}
func (f *fakeSvc) CreateTransaction(_ context.Context, accountID string, in banking.TransactionInput) (*banking.Transaction, error) {
	a := f.accounts[accountID]
	return banking.NewManual(a.Account, in, day.AddDate(0, 0, 1))
}
func (f *fakeSvc) UpdateTransaction(_ context.Context, id string, _ banking.TransactionInput) (*banking.Transaction, error) {
	return nil, banking.ErrNotManual
}
func (f *fakeSvc) DeleteTransaction(context.Context, string) error { return nil }
func (f *fakeSvc) Preview(_ context.Context, data []byte, _ string) (*appbanking.Preview, error) {
	return &appbanking.Preview{Format: "csv", Delimiter: ";", Rows: [][]string{{"a", "b"}}}, nil
}
func (f *fakeSvc) Import(_ context.Context, u appbanking.Upload, accountID string) ([]banking.Import, error) {
	f.imported, f.importedTo = u, accountID
	if f.err != nil {
		return nil, f.err
	}
	return []banking.Import{{ID: "imp-1", AccountID: "acc-1", Format: "camt", Added: 2, Skipped: 1, CreatedAt: day}}, nil
}
func (f *fakeSvc) ListImports(context.Context, string) ([]banking.Import, error) { return nil, nil }
func (f *fakeSvc) UndoImport(_ context.Context, id string) error {
	if id == "used" {
		return banking.ErrImportInUse
	}
	return nil
}
func (f *fakeSvc) Mapping(context.Context, string) (*bankfile.CSVMapping, error) {
	return f.mapping, nil
}
func (f *fakeSvc) SaveMapping(_ context.Context, _ string, m bankfile.CSVMapping) error {
	if err := m.Validate(); err != nil {
		return banking.ErrInvalidMapping
	}
	f.mapping = &m
	return nil
}

func router(f *fakeSvc) *gin.Engine {
	r := gin.New()
	genbank.RegisterHandlers(r.Group("/api/v1"), bankhandler.NewHandler(f))
	return r
}

func do(t *testing.T, r *gin.Engine, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func upload(t *testing.T, r *gin.Engine, path string, data []byte, accountID string) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, err := mw.CreateFormFile("file", "statement.xml")
	require.NoError(t, err)
	_, _ = fw.Write(data)
	if accountID != "" {
		require.NoError(t, mw.WriteField("account_id", accountID))
	}
	require.NoError(t, mw.Close())
	req := httptest.NewRequest(http.MethodPost, path, &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestAccounts(t *testing.T) {
	f := newFake()
	r := router(f)

	w := do(t, r, http.MethodGet, "/api/v1/bank-accounts", "")
	require.Equal(t, http.StatusOK, w.Code)
	var list genbank.BankAccountListResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &list))
	require.Len(t, list.Data, 1)
	assert.Equal(t, int64(1250), list.Data[0].BalanceMinor)
	require.NotNil(t, list.Data[0].StatementBalanceMinor)
	assert.Equal(t, int64(1700), *list.Data[0].StatementBalanceMinor, "the statement's balance beside the books'")

	w = do(t, r, http.MethodPost, "/api/v1/bank-accounts", `{"name":"Till","kind":"cash","currency":"EUR","active":true,"opening_date":"2026-01-01"}`)
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	assert.Equal(t, banking.KindCash, f.created.Kind)
	require.NotNil(t, f.created.OpeningDate)

	w = do(t, r, http.MethodPost, "/api/v1/bank-accounts", `{"name":"","kind":"cash","currency":"EUR","active":true}`)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Contains(t, w.Body.String(), "BANK_ACCOUNT_NAME_REQUIRED")

	assert.Equal(t, http.StatusConflict, do(t, r, http.MethodPut, "/api/v1/bank-accounts/acc-1", `{"name":"x","kind":"bank","currency":"USD","active":true}`).Code)
	assert.Equal(t, http.StatusConflict, do(t, r, http.MethodDelete, "/api/v1/bank-accounts/acc-1", "").Code)
	assert.Equal(t, http.StatusNotFound, do(t, r, http.MethodGet, "/api/v1/bank-accounts/nope", "").Code)
}

func TestDeleteBankAccount_WithBookingsIsConflict(t *testing.T) {
	f := newFake()
	f.deleteErr = fmt.Errorf("deleteBankAccount: %w", banking.ErrHasBookings)

	w := do(t, router(f), http.MethodDelete, "/api/v1/bank-accounts/acc-1", "")

	assert.Equal(t, http.StatusConflict, w.Code)
	assert.Contains(t, w.Body.String(), "BANK_ACCOUNT_HAS_BOOKINGS")
}

func TestTransactions(t *testing.T) {
	r := router(newFake())

	w := do(t, r, http.MethodGet, "/api/v1/bank-transactions?direction=out&per_page=10", "")
	require.Equal(t, http.StatusOK, w.Code)
	var list genbank.BankTransactionListResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &list))
	require.Len(t, list.Data, 1)
	assert.Equal(t, "EUR", list.Data[0].Currency, "the account's currency")
	assert.Equal(t, 10, list.Meta.PerPage)

	w = do(t, r, http.MethodPost, "/api/v1/bank-accounts/acc-1/transactions", `{"booking_date":"2026-11-03","amount_minor":-300,"description":"milk"}`)
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"source":"manual"`)

	assert.Equal(t, http.StatusConflict, do(t, r, http.MethodPut, "/api/v1/bank-transactions/tx-2", `{"booking_date":"2026-11-03","amount_minor":1}`).Code)
	assert.Equal(t, http.StatusNoContent, do(t, r, http.MethodDelete, "/api/v1/bank-transactions/tx-1", "").Code)
	assert.Equal(t, http.StatusNotFound, do(t, r, http.MethodGet, "/api/v1/bank-transactions/nope", "").Code)
}

func TestImport(t *testing.T) {
	f := newFake()
	r := router(f)

	w := upload(t, r, "/api/v1/bank-imports", []byte("<Document/>"), "acc-1")
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	assert.Equal(t, "acc-1", f.importedTo)
	assert.Equal(t, "statement.xml", f.imported.Name)
	assert.Contains(t, w.Body.String(), `"skipped":1`)

	f.err = banking.ErrNoMapping
	w = upload(t, r, "/api/v1/bank-imports", []byte("a;b"), "")
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Contains(t, w.Body.String(), "BANK_IMPORT_NEEDS_MAPPING")

	f.err = banking.ErrFileTooLarge
	assert.Equal(t, http.StatusRequestEntityTooLarge, upload(t, r, "/api/v1/bank-imports", []byte("x"), "").Code)

	w = upload(t, r, "/api/v1/bank-imports/preview", []byte("a;b"), "")
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"delimiter":"semicolon"`)
}

func TestCSVMapping(t *testing.T) {
	f := newFake()
	r := router(f)

	w := do(t, r, http.MethodGet, "/api/v1/bank-accounts/acc-1/csv-mapping", "")
	require.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"data":null}`, w.Body.String())

	w = do(t, r, http.MethodPut, "/api/v1/bank-accounts/acc-1/csv-mapping",
		`{"delimiter":"tab","decimal_comma":true,"date_format":"dd-mm-yyyy","skip_rows":1,"date_column":0,"amount_column":2}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.NotNil(t, f.mapping)
	assert.Equal(t, '\t', f.mapping.Delimiter)
	assert.Contains(t, w.Body.String(), `"delimiter":"tab"`)

	w = do(t, r, http.MethodPut, "/api/v1/bank-accounts/acc-1/csv-mapping", `{"delimiter":"tab","decimal_comma":true,"date_format":"dd-mm-yyyy","skip_rows":1,"date_column":0}`)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Contains(t, w.Body.String(), "BANK_IMPORT_INVALID_MAPPING")
}

func TestUndoImport(t *testing.T) {
	r := router(newFake())
	assert.Equal(t, http.StatusNoContent, do(t, r, http.MethodDelete, "/api/v1/bank-imports/imp-1", "").Code)
	assert.Equal(t, http.StatusConflict, do(t, r, http.MethodDelete, "/api/v1/bank-imports/used", "").Code)
}

func ptrInt64(v int64) *int64 { return &v }
