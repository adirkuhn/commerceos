package mbimport

import (
	"context"
	"encoding/json"

	"github.com/adirkuhn/commerceos/domain/mbimport"
)

// existingTransactions looks, before each batch of bank transactions, for
// the rows the accounts already have from a bank connection or a
// statement file that they are: one read per account for the batch. A
// transaction linked before (to be matched again) is left out.
func (r *run) existingTransactions(ctx context.Context, raws []json.RawMessage) error {
	r.existingTxs = nil
	accounts := map[mbimport.ID]string{}
	var in []TransactionCandidate
	for _, raw := range raws {
		var m mbimport.FinancialMutation
		if json.Unmarshal(raw, &m) != nil || m.ID == "" {
			continue
		}
		if _, linked, err := r.target(ctx, linkMutation, m.ID); err != nil {
			return err
		} else if linked {
			continue
		}
		account, seen := accounts[m.FinancialAccountID]
		if !seen {
			id, ok, err := r.target(ctx, linkFinancial, m.FinancialAccountID)
			if err != nil {
				return err
			}
			if !ok {
				id = ""
			}
			accounts[m.FinancialAccountID], account = id, id
		}
		if account == "" {
			continue
		}
		t, err := transactionOf(m)
		if err != nil {
			// Refused when it is taken in, as a problem.
			continue
		}
		in = append(in, TransactionCandidate{SourceID: m.ID, AccountID: account, Transaction: t})
	}
	if len(in) == 0 {
		return nil
	}
	found, err := r.s.d.Targets.ExistingTransactions(ctx, in)
	if err != nil {
		return err
	}
	r.existingTxs = found
	return nil
}

// adoptOrRecord takes a bank transaction in on account: as the row the
// account has already from the bank when there is one (existingTxs), so
// the money is counted once, else as a row of its own.
func (r *run) adoptOrRecord(ctx context.Context, account string, m mbimport.FinancialMutation) (string, error) {
	if id, ok := r.existingTxs[m.ID]; ok {
		if err := r.s.d.Targets.AdoptTransaction(ctx, id); err != nil {
			return "", err
		}
		return id, r.note(ctx, mbimport.StepFinancialMutations, m.ID, "on the account already from the bank; linked to it, not added again")
	}
	t, err := transactionOf(m)
	if err != nil {
		return "", err
	}
	return r.s.d.Targets.RecordTransaction(ctx, account, t)
}
