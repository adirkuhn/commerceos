package bookkeeping_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	genledger "github.com/adirkuhn/commerceos/api/ledger"
	"github.com/adirkuhn/commerceos/domain/ledger"
)

const keepID = "6f1c2b3a-0000-4000-8000-000000000002"

func (s *stubEdit) MergePreview(_ context.Context, from, into string) (ledger.MergePlan, error) {
	s.gotID, s.mergeInto = from, into
	return s.plan, s.err
}

func (s *stubEdit) Merge(_ context.Context, from, into string) (ledger.MergePlan, error) {
	s.gotID, s.mergeInto, s.merged = from, into, true
	return s.plan, s.err
}

func mergePlan(uses ...ledger.MergeUse) ledger.MergePlan {
	return ledger.MergePlan{
		From: ledger.Account{ID: accID, Code: "4510", Name: "office", Type: ledger.Expenses},
		Into: ledger.Account{ID: keepID, Code: "4500", Name: "Office", Type: ledger.Expenses},
		Uses: uses,
	}
}

func TestPreviewLedgerAccountMerge_listsMovesAndBlocks(t *testing.T) {
	e := &stubEdit{plan: mergePlan(ledger.MergeUse{Ref: "bank_rules", Moves: 2}, ledger.MergeUse{Ref: "invoice_lines", Moves: 1, Blocks: 3})}
	w := serveLedger(editHandler(e), http.MethodGet, "/api/v1/ledger-accounts/"+accID+"/merge-preview?into="+keepID, nil)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, accID, e.gotID)
	assert.Equal(t, keepID, e.mergeInto)
	var body genledger.LedgerAccountMergePlanResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	assert.Equal(t, "4500", body.Data.Into.Code)
	assert.Equal(t, []genledger.LedgerAccountMergeCount{{Ref: "bank_rules", Count: 2}, {Ref: "invoice_lines", Count: 1}}, body.Data.Moves)
	assert.Equal(t, []genledger.LedgerAccountMergeCount{{Ref: "invoice_lines", Count: 3}}, body.Data.Blocks)
	assert.Equal(t, "LEDGER_MERGE_ACCOUNT_USED", body.Data.Refusal)
	assert.False(t, e.merged)
}

func TestMergeLedgerAccount(t *testing.T) {
	e := &stubEdit{plan: mergePlan(ledger.MergeUse{Ref: "vat_codes", Moves: 1})}
	w := serveLedger(editHandler(e), http.MethodPost, "/api/v1/ledger-accounts/"+accID+"/merge", map[string]any{"into": keepID})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.True(t, e.merged)
	assert.Equal(t, keepID, e.mergeInto)
	var body genledger.LedgerAccountMergePlanResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	assert.Equal(t, []genledger.LedgerAccountMergeCount{{Ref: "vat_codes", Count: 1}}, body.Data.Moves)
	assert.Empty(t, body.Data.Refusal)
}

func TestMergeLedgerAccount_refusals(t *testing.T) {
	for err, status := range map[error]int{
		ledger.ErrMergeAccountUsed:      http.StatusConflict,
		ledger.ErrMergeBothBankAccounts: http.StatusConflict,
		ledger.ErrMergeNotDuplicate:     http.StatusConflict,
		ledger.ErrMergeIntoArchived:     http.StatusConflict,
		ledger.ErrAccountHasRole:        http.StatusConflict,
		ledger.ErrMergeSameAccount:      http.StatusUnprocessableEntity,
		ledger.ErrAccountNotFound:       http.StatusNotFound,
	} {
		w := serveLedger(editHandler(&stubEdit{err: err}), http.MethodPost, "/api/v1/ledger-accounts/"+accID+"/merge", map[string]any{"into": keepID})
		assert.Equal(t, status, w.Code, err.Error())
	}
}
