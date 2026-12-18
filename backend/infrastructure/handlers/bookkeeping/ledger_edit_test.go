package bookkeeping_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	genledger "github.com/adirkuhn/commerceos/api/ledger"
	"github.com/adirkuhn/commerceos/domain/ledger"
	bookkeepinghandler "github.com/adirkuhn/commerceos/infrastructure/handlers/bookkeeping"
)

const accID = "6f1c2b3a-0000-4000-8000-000000000001"

type stubEdit struct {
	usage   map[string]ledger.Usage
	err     error
	draft   ledger.Draft
	change  ledger.Change
	gotID   string
	archive bool
	// Merges (ledger_merge_test.go).
	plan      ledger.MergePlan
	mergeInto string
	merged    bool
}

func (s *stubEdit) Usage(context.Context) (map[string]ledger.Usage, error) { return s.usage, s.err }
func (s *stubEdit) Create(_ context.Context, d ledger.Draft) (ledger.Account, error) {
	s.draft = d
	return ledger.Account{ID: accID, Code: d.Code, Name: d.Name, Type: d.Type}, s.err
}
func (s *stubEdit) Update(_ context.Context, id string, c ledger.Change) (ledger.Account, error) {
	s.gotID, s.change = id, c
	return ledger.Account{ID: id, Code: "4010", Name: "Rent", Type: ledger.Expenses}, s.err
}
func (s *stubEdit) Archive(_ context.Context, id string) (ledger.Account, error) {
	s.gotID, s.archive = id, true
	now := time.Now()
	return ledger.Account{ID: id, Code: "4010", Name: "Rent", Type: ledger.Expenses, ArchivedAt: &now}, s.err
}
func (s *stubEdit) Restore(_ context.Context, id string) (ledger.Account, error) {
	s.gotID = id
	return ledger.Account{ID: id, Code: "4010", Name: "Rent", Type: ledger.Expenses}, s.err
}
func (s *stubEdit) Delete(_ context.Context, id string) error {
	s.gotID = id
	return s.err
}

func (s *stubEdit) Duplicates(context.Context) ([]ledger.DuplicatePair, error) {
	return []ledger.DuplicatePair{{A: ledger.Account{ID: "a", Code: "4500", Name: "Office", Type: ledger.Expenses},
		B: ledger.Account{ID: "b", Code: "4510", Name: "office", Type: ledger.Expenses}, Reasons: []string{ledger.DuplicateSameName}}}, s.err
}

func TestListLedgerAccountDuplicates(t *testing.T) {
	w := serveLedger(editHandler(&stubEdit{}), http.MethodGet, "/api/v1/ledger-accounts/duplicates", nil)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var body genledger.LedgerAccountDuplicateListResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	require.Len(t, body.Data, 1)
	assert.Equal(t, "4500", body.Data[0].A.Code)
	assert.Equal(t, []genledger.LedgerAccountDuplicateReason{genledger.SameName}, body.Data[0].Reasons)
}

func editHandler(e *stubEdit, accounts ...ledger.Account) *bookkeepinghandler.LedgerHandler {
	return bookkeepinghandler.NewLedgerHandler(stubGetChart{}, &stubSetUpChart{}, stubListAccounts{out: accounts}).WithEditing(e)
}

func TestListLedgerAccounts_withUsage(t *testing.T) {
	now := time.Now()
	e := &stubEdit{usage: map[string]ledger.Usage{"a": {Booked: true, Used: true}}}
	h := editHandler(e, ledger.Account{ID: "a", Code: "1", Name: "A", Type: ledger.Expenses},
		ledger.Account{ID: "b", Code: "2", Name: "B", Type: ledger.Expenses, ArchivedAt: &now})

	w := serveLedger(h, http.MethodGet, "/api/v1/ledger-accounts?usage=true", nil)
	require.Equal(t, http.StatusOK, w.Code)
	var body genledger.LedgerAccountListResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	list := *body.Data
	require.Len(t, list, 2)
	assert.Equal(t, &genledger.LedgerAccountUsage{Booked: true, Used: true}, list[0].Usage)
	assert.Equal(t, &genledger.LedgerAccountUsage{}, list[1].Usage)
	assert.False(t, list[0].Archived)
	assert.True(t, list[1].Archived)

	w = serveLedger(h, http.MethodGet, "/api/v1/ledger-accounts", nil)
	var plain genledger.LedgerAccountListResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &plain))
	assert.Nil(t, (*plain.Data)[0].Usage, "usage only when asked")
}

func TestCreateLedgerAccount_handler(t *testing.T) {
	e := &stubEdit{}
	w := serveLedger(editHandler(e), http.MethodPost, "/api/v1/ledger-accounts", map[string]any{"code": "4200", "name": "Software", "type": "expenses"})
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	assert.Equal(t, ledger.Draft{Code: "4200", Name: "Software", Type: ledger.Expenses}, e.draft)
	var body genledger.LedgerAccountResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	assert.Equal(t, accID, body.Data.Id)
}

func TestUpdateLedgerAccount_handler(t *testing.T) {
	e := &stubEdit{}
	w := serveLedger(editHandler(e), http.MethodPatch, "/api/v1/ledger-accounts/"+accID, map[string]any{"name": "Rent", "type": "cost_of_sales"})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, accID, e.gotID)
	assert.Nil(t, e.change.Code)
	require.NotNil(t, e.change.Name)
	assert.Equal(t, "Rent", *e.change.Name)
	require.NotNil(t, e.change.Type)
	assert.Equal(t, ledger.CostOfSales, *e.change.Type)
}

func TestArchiveRestoreDeleteLedgerAccount_handler(t *testing.T) {
	e := &stubEdit{}
	w := serveLedger(editHandler(e), http.MethodPost, "/api/v1/ledger-accounts/"+accID+"/archive", nil)
	require.Equal(t, http.StatusOK, w.Code)
	var body genledger.LedgerAccountResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	assert.True(t, body.Data.Archived)

	w = serveLedger(editHandler(e), http.MethodPost, "/api/v1/ledger-accounts/"+accID+"/restore", nil)
	require.Equal(t, http.StatusOK, w.Code)
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	assert.False(t, body.Data.Archived)

	w = serveLedger(editHandler(e), http.MethodDelete, "/api/v1/ledger-accounts/"+accID, nil)
	assert.Equal(t, http.StatusNoContent, w.Code)
	assert.Equal(t, accID, e.gotID)
}

func TestLedgerAccountEdits_mapErrors(t *testing.T) {
	cases := map[error]int{
		ledger.ErrAccountNotFound:     http.StatusNotFound,
		ledger.ErrAccountCodeTaken:    http.StatusConflict,
		ledger.ErrAccountTypeBooked:   http.StatusConflict,
		ledger.ErrAccountHasRole:      http.StatusConflict,
		ledger.ErrAccountInUse:        http.StatusConflict,
		ledger.ErrNotSetUp:            http.StatusConflict,
		ledger.ErrAccountCodeRequired: http.StatusUnprocessableEntity,
		ledger.ErrAccountNameRequired: http.StatusUnprocessableEntity,
		ledger.ErrAccountTypeInvalid:  http.StatusUnprocessableEntity,
		ledger.ErrRoleAccountType:     http.StatusUnprocessableEntity,
	}
	for domainErr, status := range cases {
		e := &stubEdit{err: fmt.Errorf("uc: %w", domainErr)}
		w := serveLedger(editHandler(e), http.MethodDelete, "/api/v1/ledger-accounts/"+accID, nil)
		assert.Equal(t, status, w.Code, domainErr.Error())
		var body struct {
			Error struct{ Code string } `json:"error"`
		}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
		assert.NotEmpty(t, body.Error.Code)
	}
	e := &stubEdit{err: ledger.ErrAccountInUse}
	w := serveLedger(editHandler(e), http.MethodDelete, "/api/v1/ledger-accounts/"+accID, nil)
	assert.Contains(t, w.Body.String(), "LEDGER_ACCOUNT_IN_USE")
}
