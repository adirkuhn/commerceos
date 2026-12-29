package invoices_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	geninvoices "github.com/adirkuhn/commerceos/api/invoices"
	"github.com/adirkuhn/commerceos/application/paymentmoves"
	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/domain/invoices"
	invoicehandler "github.com/adirkuhn/commerceos/infrastructure/handlers/invoices"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

// Moving booked payments between money accounts (#325).

type moverStub struct {
	gotFrom, gotTo string
	gotFilter      invoices.PaymentMoveFilter
	gotIDs         []string
	preview        paymentmoves.Preview
	outcomes       []paymentmoves.Outcome
	failWith       error
}

func (m *moverStub) Preview(_ context.Context, from, to string, f invoices.PaymentMoveFilter) (paymentmoves.Preview, error) {
	m.gotFrom, m.gotTo, m.gotFilter = from, to, f
	return m.preview, m.failWith
}

func (m *moverStub) Move(_ context.Context, from, to string, ids []string) ([]paymentmoves.Outcome, error) {
	m.gotFrom, m.gotTo, m.gotIDs = from, to, ids
	return m.outcomes, m.failWith
}

func movesRouter(m *moverStub) *gin.Engine {
	r := gin.New()
	g := r.Group("/api/v1")
	g.Use(middleware.JWT([]byte(refundSecret)))
	h := invoicehandler.NewHandler(&stubService{}, docs)
	if m != nil {
		h = h.WithPaymentMoves(m)
	}
	geninvoices.RegisterHandlers(g, h)
	return r
}

const movePreviewPath, movePath = "/api/v1/invoices/payment-moves/preview", "/api/v1/invoices/payment-moves"

func TestPreviewPaymentMoves(t *testing.T) {
	paid := time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)
	m := &moverStub{preview: paymentmoves.Preview{
		From: paymentmoves.Account{ID: "fa-1", Name: "Stripe", Currency: "EUR", BalanceMinor: 5000, AfterMinor: 3790},
		To:   paymentmoves.Account{ID: "fa-2", Name: "Revolut", Currency: "EUR", BalanceMinor: -800, AfterMinor: 410},
		Payments: []paymentmoves.PaymentCheck{
			{BookedPayment: invoices.BookedPayment{PaymentID: "p-1", InvoiceID: "inv-1", InvoiceNumber: "2026-0001", PaidOn: paid, AmountMinor: 1210, Currency: "EUR"},
				BooksOn: paid.AddDate(0, 0, 1), Locked: true},
			{BookedPayment: invoices.BookedPayment{PaymentID: "p-2", PaidOn: paid}, BooksOn: paid, Err: invoices.ErrPaymentInPayout},
		},
		Count: 1, TotalMinor: 1210,
	}}

	w := post(movesRouter(m), movePreviewPath, bearer(t, middleware.RoleCustomerAdmin),
		`{"from_account_id":"fa-1","to_account_id":"fa-2","from":"2026-11-01","to":"2026-11-30","without_order":true,"number_prefix":"MB-","payment_methods":["stripe"]}`)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "fa-1", m.gotFrom)
	assert.Equal(t, "fa-2", m.gotTo)
	assert.True(t, m.gotFilter.WithoutOrder)
	assert.Equal(t, "MB-", m.gotFilter.NumberPrefix)
	assert.Equal(t, []string{"stripe"}, m.gotFilter.PaymentMethods)
	var body geninvoices.PaymentMovesPreviewResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	assert.Equal(t, int64(3790), body.Data.FromAccount.AfterMinor)
	assert.Equal(t, int64(410), body.Data.ToAccount.AfterMinor)
	assert.Equal(t, 1, body.Data.Count)
	require.Len(t, body.Data.Payments, 2)
	assert.True(t, body.Data.Payments[0].Movable)
	assert.True(t, body.Data.Payments[0].Locked)
	assert.Equal(t, "2026-11-03", body.Data.Payments[0].BooksOn.String())
	assert.False(t, body.Data.Payments[1].Movable)
	assert.Equal(t, "PAYMENT_MOVE_IN_PAYOUT", *body.Data.Payments[1].ErrorCode)
}

func TestMovePayments(t *testing.T) {
	m := &moverStub{outcomes: []paymentmoves.Outcome{{PaymentID: "p-1"}, {PaymentID: "p-2", Err: invoices.ErrPaymentNotOnAccount}}}

	w := post(movesRouter(m), movePath, bearer(t, middleware.RoleCustomerOwner), `{"from_account_id":"fa-1","to_account_id":"fa-2","payment_ids":["p-1","p-2"]}`)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, []string{"p-1", "p-2"}, m.gotIDs)
	var body geninvoices.MovePaymentsResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	require.Len(t, body.Data, 2)
	assert.True(t, body.Data[0].Ok)
	assert.Equal(t, "PAYMENT_MOVE_NOT_ON_ACCOUNT", *body.Data[1].ErrorCode)
}

func TestPaymentMoves_ownersAndAdminsOnly(t *testing.T) {
	m := &moverStub{}
	body := `{"from_account_id":"fa-1","to_account_id":"fa-2","payment_ids":["p-1"]}`
	assert.Equal(t, http.StatusUnauthorized, post(movesRouter(m), movePath, "", body).Code)
	assert.Equal(t, http.StatusForbidden, post(movesRouter(m), movePath, bearer(t, middleware.RoleCustomerUser), body).Code)
	assert.Equal(t, http.StatusForbidden, post(movesRouter(m), movePreviewPath, bearer(t, middleware.RoleCustomerUser), `{}`).Code)
	assert.Nil(t, m.gotIDs)
}

func TestPaymentMoves_errors(t *testing.T) {
	tok := bearer(t, middleware.RoleCustomerOwner)
	preview := `{"from_account_id":"fa-1","to_account_id":"fa-2","from":"2026-11-01","to":"2026-11-30"}`
	assert.Equal(t, http.StatusUnprocessableEntity, post(movesRouter(&moverStub{}), movePreviewPath, tok, `{"from":"x"}`).Code)
	cases := map[error]int{
		banking.ErrNotFound:             http.StatusNotFound,
		invoices.ErrPaymentMoveAccounts: http.StatusUnprocessableEntity,
		invoices.ErrPaymentMoveNoLedger: http.StatusUnprocessableEntity,
		invoices.ErrPaymentMoveCurrency: http.StatusUnprocessableEntity,
		invoices.ErrPaymentMoveRange:    http.StatusUnprocessableEntity,
	}
	for err, status := range cases {
		w := post(movesRouter(&moverStub{failWith: err}), movePreviewPath, tok, preview)
		assert.Equal(t, status, w.Code, err.Error())
	}
	for _, err := range []error{invoices.ErrPaymentMoveEmpty, invoices.ErrPaymentMoveTooMany} {
		w := post(movesRouter(&moverStub{failWith: err}), movePath, tok, `{"from_account_id":"fa-1","to_account_id":"fa-2","payment_ids":[]}`)
		assert.Equal(t, http.StatusUnprocessableEntity, w.Code, err.Error())
	}
	assert.Equal(t, http.StatusInternalServerError, post(movesRouter(nil), movePreviewPath, tok, preview).Code, "not wired")
}
