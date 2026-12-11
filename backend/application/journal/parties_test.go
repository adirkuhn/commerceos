package journal_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/journal"
	"github.com/adirkuhn/commerceos/domain/ledger"
)

type names struct{}

func pick(ids []string, known map[string]string) map[string]string {
	out := map[string]string{}
	for _, id := range ids {
		if n, ok := known[id]; ok {
			out[id] = n
		}
	}
	return out
}

func (names) CustomerNames(_ context.Context, ids []string) (map[string]string, error) {
	return pick(ids, map[string]string{"c1": "Jan Voorbeeld"}), nil
}
func (names) SupplierNames(_ context.Context, ids []string) (map[string]string, error) {
	return pick(ids, map[string]string{"s1": "Groothandel"}), nil
}

func TestSetOpening_splitsWhatIsOwedByParty(t *testing.T) {
	svc, store, _ := setup(t, accounts{{ID: "deb", Role: ledger.RoleDebtors}, {ID: "cred", Role: ledger.RoleCreditors}, {ID: "bank", Role: ledger.RoleBank}})
	svc.WithNames(names{})
	ref := func(s string) *string { return &s }
	open := func(debtor, creditor journal.Line) (*journal.Entry, error) {
		debtor.AmountMinor, creditor.AmountMinor = 500, -500
		return svc.SetOpening(shopCtx(), day, []journal.Line{debtor, creditor})
	}

	e, err := open(journal.Line{AccountID: "deb", CustomerID: ref("c1")}, journal.Line{AccountID: "cred", SupplierID: ref("s1")})
	require.NoError(t, err)
	assert.Equal(t, "Jan Voorbeeld", e.Lines[0].PartyName)
	assert.Equal(t, "Groothandel", e.Lines[1].PartyName)
	got, err := svc.Opening(shopCtx())
	require.NoError(t, err)
	assert.Equal(t, "Jan Voorbeeld", got.Lines[0].PartyName)

	for name, c := range map[string]struct {
		debtor, creditor journal.Line
		want             error
	}{
		"customer on the bank":      {journal.Line{AccountID: "bank", CustomerID: ref("c1")}, journal.Line{AccountID: "cred"}, journal.ErrPartyAccount},
		"customer on creditors":     {journal.Line{AccountID: "deb"}, journal.Line{AccountID: "cred", CustomerID: ref("c1")}, journal.ErrPartyAccount},
		"supplier on debtors":       {journal.Line{AccountID: "deb", SupplierID: ref("s1")}, journal.Line{AccountID: "cred"}, journal.ErrPartyAccount},
		"a customer not the shop's": {journal.Line{AccountID: "deb", CustomerID: ref("c9")}, journal.Line{AccountID: "cred"}, journal.ErrUnknownParty},
		"a supplier not the shop's": {journal.Line{AccountID: "deb"}, journal.Line{AccountID: "cred", SupplierID: ref("s9")}, journal.ErrUnknownParty},
		"both":                      {journal.Line{AccountID: "deb", CustomerID: ref("c1"), SupplierID: ref("s1")}, journal.Line{AccountID: "cred"}, journal.ErrTwoParties},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := open(c.debtor, c.creditor)
			assert.ErrorIs(t, err, c.want)
		})
	}
	assert.Len(t, store.entries, 1, "a refused one leaves the opening balance as it was")
}
