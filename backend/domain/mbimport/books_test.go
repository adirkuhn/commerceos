package mbimport_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/domain/mbimport"
)

func TestSyncPeriods_go_back_ten_years_at_a_time_from_next_year(t *testing.T) {
	got := mbimport.SyncPeriods(2026)
	require.NotEmpty(t, got)
	assert.Equal(t, "201801..202712", got[0], "the newest window ends with next year")
	assert.Equal(t, "200801..201712", got[1])
	assert.Equal(t, "199001..199712", got[len(got)-1], "nothing is looked for before 1990")
}

func TestFinancialMutation_reads_its_payments_and_bookings(t *testing.T) {
	var m mbimport.FinancialMutation
	require.NoError(t, json.Unmarshal([]byte(`{"id":"7","financial_account_id":"3","date":"2025-02-01","amount":"-60.5",
		"payments":[{"id":"9","invoice_type":"Document","invoice_id":"11","price":"60.5","price_base":"60.5","payment_date":"2025-02-01",
			"financial_mutation_id":"7","ledger_account_id":"5"}],
		"ledger_account_bookings":[{"id":"12","ledger_account_id":"6","price":"-1.25"}]}`), &m))
	require.Len(t, m.Payments, 1)
	assert.Equal(t, "Document", m.Payments[0].InvoiceType)
	assert.Equal(t, mbimport.ID("11"), m.Payments[0].InvoiceID)
	assert.Equal(t, mbimport.ID("7"), mbimport.Ref(m.Payments[0].FinancialMutationID))
	require.Len(t, m.Bookings, 1)
	assert.Equal(t, mbimport.ID("6"), m.Bookings[0].LedgerAccountID)
	assert.Equal(t, mbimport.Decimal("-1.25"), m.Bookings[0].Price)
}

func TestPaidElsewhere_keeps_money_on_its_way_on_the_suspense_account(t *testing.T) {
	for _, c := range []struct {
		name string
		acc  ledger.Account
		want bool
	}{
		{"a lease", ledger.Account{Type: ledger.LongTermLiabilities, Taxonomy: "BLasFlv"}, true},
		{"rounding", ledger.Account{Type: ledger.Expenses, Taxonomy: "WBedAdlBov"}, true},
		{"a settlement account", ledger.Account{Type: ledger.CurrentAssets, Taxonomy: "BVorTusTbt"}, true},
		{"money to be classified", ledger.Account{Type: ledger.CurrentAssets, Taxonomy: "BLimKruSto"}, false},
		{"a bank account", ledger.Account{Type: ledger.LiquidAssets}, false},
		{"the suspense account", ledger.Account{Type: ledger.CurrentLiabilities, Role: ledger.RoleSuspense}, false},
		{"the debtors", ledger.Account{Type: ledger.CurrentAssets, Role: ledger.RoleDebtors}, false},
		{"the creditors", ledger.Account{Type: ledger.CurrentLiabilities, Role: ledger.RoleCreditors}, false},
	} {
		assert.Equal(t, c.want, mbimport.PaidElsewhere(c.acc), c.name)
	}
}

func TestPurchaseLineAccount_takes_any_category_but_money_and_the_books_own(t *testing.T) {
	assert.True(t, mbimport.PurchaseLineAccount(ledger.Account{Type: ledger.Expenses}))
	assert.True(t, mbimport.PurchaseLineAccount(ledger.Account{Type: ledger.FixedAssets, Role: ledger.RoleFixedAssets}), "a van")
	assert.True(t, mbimport.PurchaseLineAccount(ledger.Account{Type: ledger.CurrentAssets}), "prepaid expenses")
	assert.False(t, mbimport.PurchaseLineAccount(ledger.Account{Type: ledger.LiquidAssets}))
	assert.False(t, mbimport.PurchaseLineAccount(ledger.Account{Type: ledger.Revenue}))
	for _, r := range []ledger.Role{ledger.RoleCreditors, ledger.RoleDebtors, ledger.RoleInputVAT, ledger.RoleVATPayable, ledger.RoleSuspense} {
		assert.False(t, mbimport.PurchaseLineAccount(ledger.Account{Type: ledger.CurrentLiabilities, Role: r}), r)
	}
}

func TestAssetAccounts_finds_the_write_off_accounts_beside_the_asset(t *testing.T) {
	tax := func(code string) *struct {
		Code string `json:"code"`
	} {
		return &struct {
			Code string `json:"code"`
		}{code}
	}
	parent := mbimport.ID("1")
	costs := mbimport.ID("4")
	accounts := []mbimport.LedgerAccount{
		{ID: "1", AccountType: "non_current_assets", Taxonomy: tax("BMvaTevVvp")},
		{ID: "2", AccountType: "non_current_assets", Taxonomy: tax("BMvaTevCae"), ParentID: &parent},
		{ID: "3", AccountType: "expenses", Taxonomy: tax("WAfsAmvTev"), ParentID: &costs},
		{ID: "5", AccountType: "expenses", Taxonomy: tax("WAfsAmvBeg")},
	}
	dep, expense := mbimport.AssetAccounts(accounts, "1")
	assert.Equal(t, mbimport.ID("2"), dep)
	assert.Equal(t, mbimport.ID("3"), expense)

	dep, expense = mbimport.AssetAccounts(accounts, "9")
	assert.Empty(t, dep, "an asset account not there")
	assert.Empty(t, expense)
}

func TestAsset_ProratesFirstMonth_when_Moneybird_wrote_off_part_of_it(t *testing.T) {
	read := func(s string) mbimport.Asset {
		var a mbimport.Asset
		require.NoError(t, json.Unmarshal([]byte(s), &a))
		return a
	}
	part := read(`{"purchase_date":"2025-01-14","value_change_plan":{"active":true,"lifespan_in_years":"6.0","residual_value":"0","monthly_depreciation":"100.0"},
		"value_changes":[{"type":"linear","date":"2025-01-31","amount":"-58.06"},{"type":"linear","date":"2025-02-28","amount":"-100.0"}],
		"sources":[{"detail_id":"44"}]}`)
	assert.True(t, part.ProratesFirstMonth())
	assert.Equal(t, mbimport.ID("44"), part.SourceDetailID())

	whole := read(`{"purchase_date":"2025-01-01","value_change_plan":{"active":true,"monthly_depreciation":"100.0"},
		"value_changes":[{"type":"linear","date":"2025-01-31","amount":"-100.0"}]}`)
	assert.False(t, whole.ProratesFirstMonth())
	assert.Empty(t, whole.SourceDetailID())

	none := read(`{"purchase_date":"2025-01-14","value_change_plan":{"active":true,"monthly_depreciation":"100.0"},"value_changes":[]}`)
	assert.False(t, none.ProratesFirstMonth(), "nothing written off yet: Moneybird's own way is not known")
}
