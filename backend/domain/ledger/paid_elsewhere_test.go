package ledger_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/ledger"
)

func TestPostedByTheBooks_are_the_accounts_documents_and_the_bank_post(t *testing.T) {
	for _, r := range []ledger.Role{ledger.RoleDebtors, ledger.RoleCreditors, ledger.RoleVATPayable, ledger.RoleInputVAT,
		ledger.RoleSuspense, ledger.RoleBank, ledger.RoleCash} {
		assert.True(t, ledger.PostedByTheBooks(ledger.Account{Role: r}), r)
	}
	assert.False(t, ledger.PostedByTheBooks(ledger.Account{Role: ledger.RoleSales}))
	assert.False(t, ledger.PostedByTheBooks(ledger.Account{}))
}

func TestLiquid_is_money_on_an_account_or_on_its_way(t *testing.T) {
	assert.True(t, ledger.Liquid(ledger.Account{Type: ledger.LiquidAssets}))
	assert.True(t, ledger.Liquid(ledger.Account{Type: ledger.CurrentAssets, Taxonomy: "BLimKasKas"}))
	assert.False(t, ledger.Liquid(ledger.Account{Type: ledger.CurrentAssets, Taxonomy: "BVorDebHad"}))
}

func TestTakesPaymentElsewhere(t *testing.T) {
	archived := time.Now()
	cases := map[string]struct {
		a    ledger.Account
		want bool
	}{
		"a loan":              {ledger.Account{Type: ledger.LongTermLiabilities}, true},
		"a private account":   {ledger.Account{Type: ledger.Equity}, true},
		"a write-off cost":    {ledger.Account{Type: ledger.Expenses}, true},
		"the bank":            {ledger.Account{Type: ledger.LiquidAssets, Role: ledger.RoleBank}, false},
		"cash on its way":     {ledger.Account{Type: ledger.CurrentAssets, Taxonomy: "BLimKruSto"}, false},
		"the debtors":         {ledger.Account{Type: ledger.CurrentAssets, Role: ledger.RoleDebtors}, false},
		"the suspense itself": {ledger.Account{Type: ledger.CurrentLiabilities, Role: ledger.RoleSuspense}, false},
		"an archived loan":    {ledger.Account{Type: ledger.LongTermLiabilities, ArchivedAt: &archived}, false},
	}
	for name, c := range cases {
		assert.Equal(t, c.want, ledger.TakesPaymentElsewhere(c.a), name)
	}
}
