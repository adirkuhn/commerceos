package bank_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	genbank "github.com/adirkuhn/commerceos/api/bank"
	"github.com/adirkuhn/commerceos/domain/banking"
)

func (f *fakeSvc) Duplicates(_ context.Context, accountID string) ([]banking.DuplicatePair, error) {
	if _, ok := f.accounts[accountID]; !ok {
		return nil, banking.ErrNotFound
	}
	return []banking.DuplicatePair{{Keep: f.txs["tx-1"], Drop: f.txs["tx-2"], Reason: banking.DuplicateAmountDate}}, nil
}

func (f *fakeSvc) Merge(_ context.Context, keepID, duplicateID string) (*banking.Transaction, error) {
	switch {
	case keepID == duplicateID:
		return nil, banking.ErrMergeSame
	case duplicateID == "matched":
		return nil, banking.ErrMergeBothMatched
	}
	t, ok := f.txs[keepID]
	if _, dok := f.txs[duplicateID]; !ok || !dok {
		return nil, banking.ErrTransactionNotFound
	}
	delete(f.txs, duplicateID)
	return &t, nil
}

func (f *fakeSvc) BalanceCheck(_ context.Context, accountID string) (*banking.BalanceCheck, error) {
	if accountID == "nope" {
		return nil, banking.ErrNotFound
	}
	if accountID != "acc-1" {
		return nil, nil
	}
	c := banking.NewBalanceCheck(banking.ReportedBalance{AmountMinor: 1000, On: time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)}, 1250)
	return &c, nil
}

func (f *fakeSvc) UnusableBalanceTypes(_ context.Context, accountID string) ([]string, error) {
	if accountID == "acc-3" {
		return []string{"ITAV", "XPCD"}, nil
	}
	return nil, nil
}

func TestDuplicates(t *testing.T) {
	r := router(newFake())
	w := do(t, r, http.MethodGet, "/api/v1/bank-accounts/acc-1/duplicates", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var list genbank.BankDuplicateListResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &list))
	require.Len(t, list.Data, 1)
	assert.Equal(t, "tx-1", list.Data[0].Keep.Id)
	assert.Equal(t, "tx-2", list.Data[0].Drop.Id)
	assert.Equal(t, "EUR", list.Data[0].Drop.Currency)
	assert.Equal(t, genbank.AmountAndDate, list.Data[0].Reason, "a weak pair says so")
	assert.Equal(t, http.StatusNotFound, do(t, r, http.MethodGet, "/api/v1/bank-accounts/nope/duplicates", "").Code)
}

func TestMerge(t *testing.T) {
	f := newFake()
	r := router(f)
	assert.Equal(t, http.StatusUnprocessableEntity, do(t, r, http.MethodPost, "/api/v1/bank-transactions/tx-1/merge", `{}`).Code)
	w := do(t, r, http.MethodPost, "/api/v1/bank-transactions/tx-1/merge", `{"duplicate_id":"tx-1"}`)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Contains(t, w.Body.String(), "BANK_MERGE_SAME")
	w = do(t, r, http.MethodPost, "/api/v1/bank-transactions/tx-1/merge", `{"duplicate_id":"matched"}`)
	assert.Equal(t, http.StatusConflict, w.Code)
	assert.Contains(t, w.Body.String(), "BANK_MERGE_BOTH_MATCHED")
	assert.Equal(t, http.StatusNotFound, do(t, r, http.MethodPost, "/api/v1/bank-transactions/tx-1/merge", `{"duplicate_id":"gone"}`).Code)

	w = do(t, r, http.MethodPost, "/api/v1/bank-transactions/tx-1/merge", `{"duplicate_id":"tx-2"}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"id":"tx-1"`)
	assert.NotContains(t, f.txs, "tx-2")
}

func TestBalanceCheck(t *testing.T) {
	f := newFake()
	f.accounts["acc-2"] = banking.Summary{Account: banking.Account{ID: "acc-2", Currency: "EUR"}}
	r := router(f)
	w := do(t, r, http.MethodGet, "/api/v1/bank-accounts/acc-1/balance-check", "")
	require.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"data":{"check":{"reported_minor":1000,"reported_on":"2026-11-30","own_minor":1250,"difference_minor":250},"unusable_balance_types":[]}}`, w.Body.String())
	w = do(t, r, http.MethodGet, "/api/v1/bank-accounts/acc-2/balance-check", "")
	require.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"data":{"check":null,"unusable_balance_types":[]}}`, w.Body.String())
	// #328: the bank gave no booked balance.
	w = do(t, r, http.MethodGet, "/api/v1/bank-accounts/acc-3/balance-check", "")
	require.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"data":{"check":null,"unusable_balance_types":["ITAV","XPCD"]}}`, w.Body.String())
	assert.Equal(t, http.StatusNotFound, do(t, r, http.MethodGet, "/api/v1/bank-accounts/nope/balance-check", "").Code)
}
