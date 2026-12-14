package bank_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appbanking "github.com/adirkuhn/commerceos/application/banking"
	"github.com/adirkuhn/commerceos/domain/banking"
)

var lastConfirmed []string

func (f *fakeSvc) ListProposals(_ context.Context, fl banking.ProposalFilter) ([]banking.ProposalView, int, error) {
	if fl.AccountID == "none" {
		return nil, 0, nil
	}
	return []banking.ProposalView{{
		Proposal: banking.Proposal{ID: "prop-1", TransactionID: "tx-1", Kind: banking.TargetIncoming, TargetID: "doc-1",
			Reasons: []banking.Reason{banking.ReasonNumber, banking.ReasonAmount}, CreatedAt: day},
		Transaction: f.txs["tx-1"], Label: "2026-985941", PartyName: "Example Software B.V.",
	}}, 1, nil
}

func (f *fakeSvc) SearchProposals(context.Context) (*appbanking.ProposalRun, error) {
	return &appbanking.ProposalRun{Checked: 12, Added: 3, Dropped: 1, Open: 4}, nil
}

func (f *fakeSvc) ConfirmProposal(_ context.Context, id string) (*appbanking.Matches, error) {
	switch id {
	case "gone":
		return nil, banking.ErrProposalNotFound
	case "stale":
		return nil, banking.ErrProposalStale
	}
	t := f.txs["tx-1"]
	t.LinkedMinor = t.AmountMinor
	return &appbanking.Matches{Transaction: t}, nil
}

func (f *fakeSvc) ConfirmProposals(_ context.Context, ids []string) (*appbanking.ConfirmResult, error) {
	lastConfirmed = ids
	return &appbanking.ConfirmResult{Confirmed: len(ids) - 1, Skipped: 1}, nil
}

func (f *fakeSvc) RejectProposal(_ context.Context, id string) error {
	if id == "gone" {
		return banking.ErrProposalNotFound
	}
	return nil
}

func TestProposals_list(t *testing.T) {
	r := router(newFake())

	w := do(t, r, http.MethodGet, "/api/v1/bank-match-proposals?account_id=acc-1", "")

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var body struct {
		Data []struct {
			ID          string   `json:"id"`
			Kind        string   `json:"kind"`
			DocumentID  string   `json:"document_id"`
			Label       string   `json:"label"`
			PartyName   string   `json:"party_name"`
			Reasons     []string `json:"reasons"`
			Transaction struct {
				ID       string `json:"id"`
				Currency string `json:"currency"`
				State    string `json:"state"`
			} `json:"transaction"`
		} `json:"data"`
		Meta struct{ Total int } `json:"meta"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	require.Len(t, body.Data, 1)
	got := body.Data[0]
	assert.Equal(t, "prop-1", got.ID)
	assert.Equal(t, "incoming", got.Kind)
	assert.Equal(t, "doc-1", got.DocumentID)
	assert.Equal(t, "2026-985941", got.Label)
	assert.Equal(t, []string{"number", "amount"}, got.Reasons)
	assert.Equal(t, "tx-1", got.Transaction.ID)
	assert.Equal(t, "EUR", got.Transaction.Currency)
	assert.Equal(t, "unmatched", got.Transaction.State)
	assert.Equal(t, 1, body.Meta.Total)
}

func TestProposals_search(t *testing.T) {
	w := do(t, router(newFake()), http.MethodPost, "/api/v1/bank-match-proposals/search", "")

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.JSONEq(t, `{"data":{"checked":12,"added":3,"dropped":1,"open":4}}`, w.Body.String())
}

func TestProposals_confirm(t *testing.T) {
	r := router(newFake())

	w := do(t, r, http.MethodPost, "/api/v1/bank-match-proposals/prop-1/confirm", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"state":"matched"`)

	w = do(t, r, http.MethodPost, "/api/v1/bank-match-proposals/gone/confirm", "")
	assert.Equal(t, http.StatusNotFound, w.Code)
	w = do(t, r, http.MethodPost, "/api/v1/bank-match-proposals/stale/confirm", "")
	assert.Equal(t, http.StatusConflict, w.Code)
	assert.Contains(t, w.Body.String(), "BANK_PROPOSAL_STALE")
}

func TestProposals_confirmAll(t *testing.T) {
	r := router(newFake())

	w := do(t, r, http.MethodPost, "/api/v1/bank-match-proposals/confirm", `{"ids":["prop-1","prop-2"]}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.JSONEq(t, `{"data":{"confirmed":1,"skipped":1}}`, w.Body.String())
	assert.Equal(t, []string{"prop-1", "prop-2"}, lastConfirmed)

	w = do(t, r, http.MethodPost, "/api/v1/bank-match-proposals/confirm", `{"ids":[]}`)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	w = do(t, r, http.MethodPost, "/api/v1/bank-match-proposals/confirm", `{`)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
}

func TestProposals_reject(t *testing.T) {
	r := router(newFake())

	w := do(t, r, http.MethodPost, "/api/v1/bank-match-proposals/prop-1/reject", "")
	assert.Equal(t, http.StatusNoContent, w.Code)
	w = do(t, r, http.MethodPost, "/api/v1/bank-match-proposals/gone/reject", "")
	assert.Equal(t, http.StatusNotFound, w.Code)
}
