package bookkeeping_test

import (
	"context"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appbookkeeping "github.com/adirkuhn/commerceos/application/bookkeeping"
	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	"github.com/adirkuhn/commerceos/domain/chartscheme"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/domain/vat"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// manyTxDB allows a few tenant transactions, committed or rolled back.
func manyTxDB(t *testing.T) *gorm.DB {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	mock.MatchExpectationsInOrder(false)
	for i := 0; i < 5; i++ {
		mock.ExpectBegin()
		mock.ExpectExec(`SELECT set_config`).WillReturnResult(sqlmock.NewResult(0, 0))
		mock.ExpectCommit()
		mock.ExpectRollback()
	}
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
	require.NoError(t, err)
	return db
}

// revenueCodes is a VAT code store that keeps revenue accounts.
type revenueCodes struct{ stubVATRepo }

func (r *revenueCodes) SetRevenueAccounts(_ context.Context, accounts map[string]string) error {
	for i, c := range r.codes {
		if id, ok := accounts[c.ID]; ok {
			if id == "" {
				r.codes[i].RevenueAccountID = nil
			} else {
				id := id
				r.codes[i].RevenueAccountID = &id
			}
		}
	}
	return nil
}

func (r *revenueCodes) CreateAll(ctx context.Context, codes []vat.Code) error {
	for i := range codes {
		codes[i].ID = "code-" + codes[i].Key
	}
	return r.stubVATRepo.CreateAll(ctx, codes)
}

func (r *revenueCodes) revenue(key string) string {
	for _, c := range r.codes {
		if c.Key == key && c.RevenueAccountID != nil {
			return *c.RevenueAccountID
		}
	}
	return ""
}

func seededCodes() *revenueCodes {
	codes := vat.SeedFor("NL", "nl")
	for i := range codes {
		codes[i].ID = "code-" + codes[i].Key
	}
	return &revenueCodes{stubVATRepo{codes: codes}}
}

// idsByCode gives accounts their number as id, as the store would.
type idsByCode struct{ stubLedger }

func (s *idsByCode) CreateAll(ctx context.Context, a []ledger.Account) error {
	for i := range a {
		a[i].ID = a[i].Code
	}
	return s.stubLedger.CreateAll(ctx, a)
}

func TestSetUpChart_LinksTheSalesCodesToTheirTurnoverAccounts(t *testing.T) {
	accounts, codes := &idsByCode{}, seededCodes()
	uc := appbookkeeping.NewSetUpChartUseCase(newMockGormDB(t), accounts, &stubSetups{}, dutchShop(), &eventrecordtest.Outbox{}).
		WithRevenue(appbookkeeping.NewRevenueLinker(accounts, codes))

	_, err := uc.Execute(shopCtx(), chartscheme.DutchRGS, ledger.SuggestedSections(chartscheme.DutchRGS))

	require.NoError(t, err)
	assert.Equal(t, "8002010", codes.revenue("sales_high"))
	assert.Equal(t, "8002020", codes.revenue("sales_low"))
	assert.Equal(t, "8002060", codes.revenue("sales_zero"))
	assert.Equal(t, "", codes.revenue("sales_exempt"), "no box, so on the sales account")
	assert.Equal(t, "", codes.revenue("purchase_high"))
}

func TestImportVATCodes_LinksTheNewCodesToTheChart(t *testing.T) {
	chart := &stubLedger{accounts: []ledger.Account{{ID: "omzet-laag", Taxonomy: "WOmzNohOlv", Type: ledger.Revenue}}}
	codes := &revenueCodes{}
	uc := appbookkeeping.NewImportVATCodesUseCase(newMockGormDB(t), codes, dutchShop(), &eventrecordtest.Outbox{}).
		WithRevenue(appbookkeeping.NewRevenueLinker(chart, codes))

	_, err := uc.Execute(shopCtx(), "NL")

	require.NoError(t, err)
	assert.Equal(t, "omzet-laag", codes.revenue("sales_low"))
	assert.Equal(t, "", codes.revenue("sales_high"), "the chart has no 1a account")
}

func TestRevenueLinker_WithoutAChartLinksNothing(t *testing.T) {
	codes := seededCodes()
	require.NoError(t, appbookkeeping.NewRevenueLinker(&stubLedger{}, codes).Link(context.Background()))
	assert.Equal(t, "", codes.revenue("sales_high"))
	var none *appbookkeeping.RevenueLinker
	assert.NoError(t, none.Link(context.Background()))
}

type recheck struct{ codes []string }

func (r *recheck) ForgetSalesInvoicesAt(_ context.Context, id string) error {
	r.codes = append(r.codes, id)
	return nil
}

func setRevenueFixture(t *testing.T) (*appbookkeeping.SetRevenueAccountUseCase, *revenueCodes, *recheck, *eventrecordtest.Outbox) {
	chart := &stubLedger{accounts: []ledger.Account{
		{ID: "omzet", Type: ledger.Revenue}, {ID: "rent", Type: ledger.Expenses},
	}}
	codes, rc, outbox := seededCodes(), &recheck{}, &eventrecordtest.Outbox{}
	uc := appbookkeeping.NewSetRevenueAccountUseCase(manyTxDB(t), codes, chart, &stubSetups{setup: &ledger.Setup{}}, rc, outbox)
	return uc, codes, rc, outbox
}

func TestSetRevenueAccount_PostsTheCodesInvoicesAgain(t *testing.T) {
	uc, codes, rc, outbox := setRevenueFixture(t)
	account := "omzet"

	got, err := uc.Execute(shopCtx(), "code-sales_low", &account)

	require.NoError(t, err)
	assert.Equal(t, &account, got.RevenueAccountID)
	assert.Equal(t, "omzet", codes.revenue("sales_low"))
	assert.Equal(t, []string{"code-sales_low"}, rc.codes)
	require.Len(t, outbox.Events, 1)
	assert.Equal(t, []string{events.PostingCatchUpRequested.Subject}, outbox.Subjects())

	got, err = uc.Execute(shopCtx(), "code-sales_low", nil)
	require.NoError(t, err)
	assert.Nil(t, got.RevenueAccountID, "taken away: on the sales account again")
	assert.Equal(t, "", codes.revenue("sales_low"))
}

func TestSetRevenueAccount_SameAccountChangesNothing(t *testing.T) {
	uc, _, rc, outbox := setRevenueFixture(t)
	account := "omzet"
	_, err := uc.Execute(shopCtx(), "code-sales_low", &account)
	require.NoError(t, err)
	_, err = uc.Execute(shopCtx(), "code-sales_low", &account)
	require.NoError(t, err)
	assert.Len(t, rc.codes, 1)
	assert.Len(t, outbox.Events, 1)
}

func TestSetRevenueAccount_Refused(t *testing.T) {
	uc, _, rc, _ := setRevenueFixture(t)
	rent, omzet := "rent", "omzet"
	_, err := uc.Execute(shopCtx(), "code-sales_low", &rent)
	assert.ErrorIs(t, err, vat.ErrRevenueAccount)
	_, err = uc.Execute(shopCtx(), "code-purchase_high", &omzet)
	assert.ErrorIs(t, err, vat.ErrRevenueNotSales)
	_, err = uc.Execute(shopCtx(), "nope", &omzet)
	assert.ErrorIs(t, err, vat.ErrCodeNotFound)
	assert.Empty(t, rc.codes)
}
