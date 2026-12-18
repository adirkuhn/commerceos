package paymentmethods_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	apppm "github.com/adirkuhn/commerceos/application/paymentmethods"
	"github.com/adirkuhn/commerceos/domain/paymentmethods"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

func mockDB(t *testing.T, n int) *gorm.DB {
	t.Helper()
	conn, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { conn.Close() })
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: conn}), &gorm.Config{})
	require.NoError(t, err)
	mock.MatchExpectationsInOrder(false)
	for i := 0; i < n; i++ {
		mock.ExpectBegin()
		mock.ExpectExec(`SELECT set_config`).WillReturnResult(sqlmock.NewResult(0, 0))
		mock.ExpectCommit()
	}
	return db
}

type stubRepo struct {
	methods  []paymentmethods.Method
	seen     []paymentmethods.Seen
	accounts []paymentmethods.Account
	saves    int
	saveErr  error
	removed  []string

	recent      []paymentmethods.RecentOrder
	recentAsked string
	recentN     int
}

func (r *stubRepo) Methods(context.Context) ([]paymentmethods.Method, error) {
	return append([]paymentmethods.Method(nil), r.methods...), nil
}
func (r *stubRepo) Seen(context.Context) ([]paymentmethods.Seen, error) { return r.seen, nil }
func (r *stubRepo) Accounts(context.Context) ([]paymentmethods.Account, error) {
	return r.accounts, nil
}
func (r *stubRepo) Save(_ context.Context, ms []paymentmethods.Method) error {
	if r.saveErr != nil {
		return r.saveErr
	}
	r.saves++
next:
	for _, m := range ms {
		for i, o := range r.methods {
			if o.Key() == m.Key() {
				m.Code = o.Code
				r.methods[i] = m
				continue next
			}
		}
		r.methods = append(r.methods, m)
	}
	return nil
}
func (r *stubRepo) Remove(_ context.Context, ms []paymentmethods.Method) error {
	for _, m := range ms {
		r.removed = append(r.removed, m.Channel+":"+m.Code)
		r.methods = slices.DeleteFunc(r.methods, func(o paymentmethods.Method) bool { return o.Key() == m.Key() })
	}
	return nil
}
func (r *stubRepo) MethodFor(_ context.Context, channel, code string) (*paymentmethods.Method, error) {
	for _, m := range r.methods {
		if m.Key() == paymentmethods.KeyOf(channel, code) {
			return &m, nil
		}
	}
	return nil, nil
}
func (r *stubRepo) Recent(_ context.Context, channel, code string, n int) ([]paymentmethods.RecentOrder, error) {
	r.recentAsked = channel + ":" + code
	r.recentN = n
	return r.recent, nil
}
func (r *stubRepo) BookingFor(context.Context, string, string) (paymentmethods.Booking, error) {
	return paymentmethods.Booking{}, paymentmethods.ErrNoAccount
}

func ptr(s string) *string { return &s }

var monday = time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)

func shop() *stubRepo {
	return &stubRepo{
		accounts: []paymentmethods.Account{
			{ID: "fa-stripe", Name: "Stripe", Kind: "payment_provider", Provider: "stripe", Active: true, LedgerCode: ptr("1120")},
			{ID: "fa-till", Name: "Till", Kind: "cash", Active: true},
		},
		seen: []paymentmethods.Seen{
			{Channel: "pos", Code: "Card", Title: "", Orders: 12, LastSeen: monday},
			{Channel: "woocommerce", Code: "stripe_cc", Title: "Credit card", Orders: 3, LastSeen: monday},
			{Channel: "woocommerce", Code: "bacs", Title: "Bank transfer", Orders: 1, LastSeen: monday},
		},
		methods: []paymentmethods.Method{
			{Channel: "pos", Code: "card", Name: "Card terminal", Kind: paymentmethods.KindCardOnline, AccountID: ptr("fa-stripe")},
			{Channel: "pos", Code: "voucher", Name: "Gift card", Kind: paymentmethods.KindVoucher},
		},
	}
}

func TestOverview(t *testing.T) {
	repo := shop()
	svc := apppm.NewService(mockDB(t, 1), repo, &eventrecordtest.Outbox{})
	got, err := svc.Overview(tenant.WithTenantID(context.Background(), "t-1"))
	require.NoError(t, err)
	assert.Equal(t, repo.accounts, got.Accounts)
	assert.Equal(t, []apppm.Entry{
		{Method: paymentmethods.Method{Channel: "pos", Code: "card", Name: "Card terminal", Kind: paymentmethods.KindCardOnline, AccountID: ptr("fa-stripe")},
			Orders: 12, LastSeen: &monday, Saved: true},
		{Method: paymentmethods.Method{Channel: "pos", Code: "voucher", Name: "Gift card", Kind: paymentmethods.KindVoucher}, Saved: true},
		{Method: paymentmethods.Method{Channel: "woocommerce", Code: "bacs"}, Title: "Bank transfer", Orders: 1, LastSeen: &monday,
			Suggestion: &paymentmethods.Suggestion{NotPaidAtCheckout: true}},
		{Method: paymentmethods.Method{Channel: "woocommerce", Code: "stripe_cc"}, Title: "Credit card", Orders: 3, LastSeen: &monday,
			Suggestion: &paymentmethods.Suggestion{AccountID: ptr("fa-stripe")}},
	}, got.Methods, "set and seen ones together, the code as set; a suggestion only where no account is set")
}

func TestSave(t *testing.T) {
	ctx := tenant.WithTenantID(context.Background(), "t-1")

	t.Run("saves and records which methods changed", func(t *testing.T) {
		repo, outbox := shop(), &eventrecordtest.Outbox{}
		svc := apppm.NewService(mockDB(t, 1), repo, outbox)
		got, err := svc.Save(ctx, []apppm.Input{
			{Channel: "woocommerce", Code: "stripe_cc", AccountID: ptr("fa-stripe"), Kind: "card_online"},
			{Channel: "woocommerce", Code: "bacs", NotPaidAtCheckout: true},
			{Channel: "pos", Code: "CARD", Name: "Card terminal", Kind: "card_online", AccountID: ptr("fa-stripe")},
			{Channel: "pos", Code: "voucher", Name: "Gift voucher", Kind: "voucher"},
		}, nil)
		require.NoError(t, err)
		assert.Len(t, got.Methods, 4)
		assert.True(t, got.Methods[2].NotPaidAtCheckout)
		assert.Nil(t, got.Methods[2].Suggestion, "set: no suggestion")
		ev, err := outbox.Only()
		require.NoError(t, err)
		assert.Equal(t, "settings.payment_methods.updated", ev.Subject)
		assert.Equal(t, map[string]any{"changed": []any{"pos:voucher", "woocommerce:bacs", "woocommerce:stripe_cc"}}, ev.Data(), "the till's card did not change")
		assert.Equal(t, map[string][2]any{
			"pos:voucher": {
				map[string]any{"name": "Gift card", "kind": "voucher", "account_id": nil, "not_paid_at_checkout": false},
				map[string]any{"name": "Gift voucher", "kind": "voucher", "account_id": nil, "not_paid_at_checkout": false}},
			"woocommerce:bacs": {nil,
				map[string]any{"name": "", "kind": "", "account_id": nil, "not_paid_at_checkout": true}},
			"woocommerce:stripe_cc": {nil,
				map[string]any{"name": "", "kind": "card_online", "account_id": "fa-stripe", "not_paid_at_checkout": false}},
		}, ev.Changes(), "each changed method as it was (nil: never saved) and as it is")
	})

	t.Run("nothing changed: nothing saved", func(t *testing.T) {
		repo, outbox := shop(), &eventrecordtest.Outbox{}
		svc := apppm.NewService(mockDB(t, 1), repo, outbox)
		_, err := svc.Save(ctx, []apppm.Input{{Channel: "pos", Code: "Voucher", Name: "Gift card", Kind: "voucher"}}, nil)
		require.NoError(t, err)
		assert.Zero(t, repo.saves)
		assert.Empty(t, outbox.Events)
	})

	t.Run("invalid", func(t *testing.T) {
		cases := map[string]struct {
			in    []apppm.Input
			unset []apppm.Ref
			want  error
		}{
			"unknown kind":     {[]apppm.Input{{Channel: "pos", Code: "cash", Kind: "gift"}}, nil, paymentmethods.ErrKindInvalid},
			"twice any case":   {[]apppm.Input{{Channel: "pos", Code: "cash"}, {Channel: "pos", Code: "CASH"}}, nil, paymentmethods.ErrTwice},
			"set and unset":    {[]apppm.Input{{Channel: "pos", Code: "cash"}}, []apppm.Ref{{Channel: "pos", Code: "Cash"}}, paymentmethods.ErrTwice},
			"unset no channel": {nil, []apppm.Ref{{Channel: "till", Code: "cash"}}, paymentmethods.ErrInvalid},
		}
		for name, c := range cases {
			t.Run(name, func(t *testing.T) {
				repo := shop()
				_, err := apppm.NewService(mockDB(t, 1), repo, &eventrecordtest.Outbox{}).Save(ctx, c.in, c.unset)
				assert.ErrorIs(t, err, c.want)
				assert.Zero(t, repo.saves)
			})
		}
	})

	t.Run("the store's error", func(t *testing.T) {
		repo := shop()
		repo.saveErr = paymentmethods.ErrAccountNotFound
		_, err := apppm.NewService(mockDB(t, 1), repo, &eventrecordtest.Outbox{}).Save(ctx, []apppm.Input{{Channel: "pos", Code: "cash", AccountID: ptr("nope")}}, nil)
		assert.True(t, errors.Is(err, paymentmethods.ErrAccountNotFound))
	})
}

func TestSave_UnsetPutsAMethodBackToNeverSaved(t *testing.T) {
	ctx := tenant.WithTenantID(context.Background(), "t-1")
	repo, outbox := shop(), &eventrecordtest.Outbox{}
	svc := apppm.NewService(mockDB(t, 2), repo, outbox)

	// Mapped, then undone: the code goes back to only what orders carry.
	_, err := svc.Save(ctx, []apppm.Input{{Channel: "woocommerce", Code: "stripe_cc", AccountID: ptr("fa-stripe")}}, nil)
	require.NoError(t, err)
	got, err := svc.Save(ctx, nil, []apppm.Ref{{Channel: "woocommerce", Code: "Stripe_CC"}, {Channel: "woocommerce", Code: "bacs"}})

	require.NoError(t, err)
	assert.Equal(t, []string{"woocommerce:stripe_cc"}, repo.removed, "only a saved one is removed")
	i := slices.IndexFunc(got.Methods, func(e apppm.Entry) bool { return e.Code == "stripe_cc" })
	require.GreaterOrEqual(t, i, 0)
	assert.False(t, got.Methods[i].Saved, "New again")
	assert.Equal(t, &paymentmethods.Suggestion{AccountID: ptr("fa-stripe")}, got.Methods[i].Suggestion)
	require.Len(t, outbox.Events, 2)
	ev := outbox.Events[1]
	assert.Equal(t, map[string]any{"changed": []any{"woocommerce:stripe_cc"}}, ev.Data())
	assert.Equal(t, map[string][2]any{"woocommerce:stripe_cc": {
		map[string]any{"name": "", "kind": "", "account_id": "fa-stripe", "not_paid_at_checkout": false}, nil}}, ev.Changes())
}

func TestOverview_OrdersWithoutAMethodAreCountedPerChannel(t *testing.T) {
	repo := shop()
	repo.seen = append(repo.seen,
		paymentmethods.Seen{Channel: "manual", Code: "", Orders: 2, LastSeen: monday},
		paymentmethods.Seen{Channel: "manual", Code: " ", Orders: 1, LastSeen: monday.Add(time.Hour)})
	got, err := apppm.NewService(mockDB(t, 1), repo, &eventrecordtest.Outbox{}).Overview(tenant.WithTenantID(context.Background(), "t-1"))
	require.NoError(t, err)
	later := monday.Add(time.Hour)
	assert.Equal(t, []apppm.WithoutMethod{{Channel: "manual", Orders: 3, LastSeen: &later}}, got.WithoutMethod)
	assert.Len(t, got.Methods, 4, "not a method: nothing to name or map")
}

func TestMethod(t *testing.T) {
	ctx := tenant.WithTenantID(context.Background(), "t-1")

	repo := shop()
	repo.recent = []paymentmethods.RecentOrder{{ID: "o-9", Number: "1009", OccurredAt: monday, TotalMinor: 2450, Currency: "EUR"}}
	got, err := apppm.NewService(mockDB(t, 1), repo, &eventrecordtest.Outbox{}).Method(ctx, "woocommerce", " STRIPE_CC ")
	require.NoError(t, err)
	assert.Equal(t, apppm.Detail{Method: paymentmethods.Method{Channel: "woocommerce", Code: "STRIPE_CC"}, Recent: repo.recent}, got,
		"carried by orders, never set")
	assert.Equal(t, "woocommerce: STRIPE_CC ", repo.recentAsked)
	assert.Equal(t, 3, repo.recentN, "the last three")

	got, err = apppm.NewService(mockDB(t, 1), shop(), &eventrecordtest.Outbox{}).Method(ctx, "pos", "voucher")
	require.NoError(t, err)
	assert.True(t, got.Saved, "set, though no order carries it")
	assert.Equal(t, "Gift card", got.Name)
	assert.Empty(t, got.Recent)

	_, err = apppm.NewService(mockDB(t, 1), shop(), &eventrecordtest.Outbox{}).Method(ctx, "pos", "stripe_cc")
	assert.ErrorIs(t, err, paymentmethods.ErrNotFound, "not set, and no order")
}
