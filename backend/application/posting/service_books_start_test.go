package posting_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/domain/posting"
)

// An event on a document from before the books start posts nothing, and
// what would have been a problem (no ledger account) is none.
func TestSync_beforeTheBooksStart(t *testing.T) {
	f := setUp(t)
	f.docs.txs["t1"] = &banking.Transaction{ID: "t1", AccountID: "a1", BookingDate: day, AmountMinor: 100}
	f.docs.accounts["a1"] = &banking.Summary{Account: banking.Account{ID: "a1", Currency: "EUR"}}
	assert.ErrorIs(t, f.svc.Sync(shopCtx(), posting.BankTransaction, "t1"), posting.ErrAccountWithoutLedger)
	require.Len(t, f.index.problems, 1)

	f.index.before = map[string]bool{"bank_transaction/t1": true}
	require.NoError(t, f.svc.Sync(shopCtx(), posting.BankTransaction, "t1"))
	assert.Empty(t, f.books.entries)
	assert.Empty(t, f.index.problems)
}
