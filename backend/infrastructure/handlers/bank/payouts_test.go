package bank_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	genbank "github.com/adirkuhn/commerceos/api/bank"
	appbanking "github.com/adirkuhn/commerceos/application/banking"
	"github.com/adirkuhn/commerceos/domain/bankfile"
	"github.com/adirkuhn/commerceos/domain/banking"
)

var payoutFixture = banking.ProviderPayout{ID: "po-1", AccountID: "acc-p", ExternalID: "po_T1", PaidOn: day, CreatedAt: day,
	Lines: []banking.PayoutLine{
		{ID: "l-1", ExternalID: "txn_1", Kind: bankfile.PayoutCharge, OccurredOn: day, GrossMinor: 10000, FeeMinor: 165, PaymentRef: "pi_1",
			InvoiceID: "inv-1", InvoiceNumber: "2026-0001"},
		{ID: "l-2", ExternalID: "txn_2", Kind: bankfile.PayoutRefund, OccurredOn: day, GrossMinor: -2000},
	}}

func (f *fakeSvc) ImportPayouts(_ context.Context, accountID string, u appbanking.Upload) (*appbanking.PayoutImport, error) {
	f.imported, f.importedTo = u, accountID
	if f.err != nil {
		return nil, f.err
	}
	s := banking.PayoutSummary{ProviderPayout: payoutFixture, Totals: payoutFixture.Totals()}
	s.Lines = nil
	return &appbanking.PayoutImport{Import: banking.Import{ID: "imp-9", AccountID: accountID, Format: "stripe_payouts", CreatedAt: day},
		Added: 1, Payouts: []banking.PayoutSummary{s},
		Skipped: []banking.SkippedPayout{{ExternalID: "po-part", Currency: "EUR", Reason: banking.SkipIncomplete}},
		Booking: &appbanking.PayoutBooking{FeesBooked: 1, RowsMatched: 1, LinesLinked: 2, Locked: []string{"po_OLD"}}}, nil
}

func (f *fakeSvc) ListProviderPayouts(_ context.Context, accountID string, page, perPage int) ([]banking.PayoutSummary, int, error) {
	if accountID == "nope" {
		return nil, 0, banking.ErrNotFound
	}
	s := banking.PayoutSummary{ProviderPayout: payoutFixture, Totals: payoutFixture.Totals()}
	return []banking.PayoutSummary{s}, 7, nil
}

func (f *fakeSvc) GetProviderPayout(_ context.Context, id string) (*banking.ProviderPayout, error) {
	if id != "po-1" {
		return nil, banking.ErrProviderPayoutNotFound
	}
	p := payoutFixture
	return &p, nil
}

func TestImportProviderPayouts(t *testing.T) {
	f := newFake()
	r := router(f)

	w := upload(t, r, "/api/v1/bank-accounts/acc-p/payouts", []byte("report"), "")
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	var got genbank.PayoutImportResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
	assert.Equal(t, "acc-p", f.importedTo)
	assert.Equal(t, 1, got.Data.Added)
	assert.Equal(t, genbank.ImportFormat("stripe_payouts"), got.Data.Import.Format)
	require.Len(t, got.Data.Payouts, 1)
	assert.Equal(t, int64(7835), got.Data.Payouts[0].Totals.NetMinor)
	assert.Equal(t, int64(165), got.Data.Payouts[0].Totals.FeesMinor)
	require.NotNil(t, got.Data.Booking)
	assert.Equal(t, 1, got.Data.Booking.FeesBooked)
	assert.Equal(t, []string{"po_OLD"}, got.Data.Booking.Locked)
	assert.Equal(t, []genbank.SkippedPayout{{ExternalId: "po-part", Currency: "EUR", Reason: genbank.Incomplete}}, got.Data.Skipped)

	f.err = banking.ErrPayoutsNeedMapping
	w = upload(t, r, "/api/v1/bank-accounts/acc-p/payouts", []byte("x"), "")
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Contains(t, w.Body.String(), "BANK_PAYOUTS_NEED_MAPPING")
	f.err = banking.ErrPayoutsIncomplete
	w = upload(t, r, "/api/v1/bank-accounts/acc-p/payouts", []byte("x"), "")
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Contains(t, w.Body.String(), "BANK_PAYOUTS_INCOMPLETE")
	f.err = banking.ErrNotFound
	assert.Equal(t, http.StatusNotFound, upload(t, r, "/api/v1/bank-accounts/nope/payouts", []byte("x"), "").Code)
}

func TestListAndGetProviderPayouts(t *testing.T) {
	r := router(newFake())

	w := do(t, r, http.MethodGet, "/api/v1/bank-accounts/acc-p/payouts?page=2&per_page=10", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var list genbank.ProviderPayoutListResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &list))
	assert.Equal(t, 7, list.Meta.Total)
	assert.Equal(t, 2, list.Meta.Page)
	assert.Equal(t, 10, list.Meta.PerPage)
	require.Len(t, list.Data, 1)
	assert.Equal(t, int64(10000), list.Data[0].Totals.ChargesMinor)
	assert.Equal(t, int64(-2000), list.Data[0].Totals.RefundsMinor)
	assert.Equal(t, http.StatusNotFound, do(t, r, http.MethodGet, "/api/v1/bank-accounts/nope/payouts", "").Code)

	w = do(t, r, http.MethodGet, "/api/v1/bank-payouts/po-1", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var one genbank.ProviderPayoutResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &one))
	require.Len(t, one.Data.Lines, 2)
	assert.Equal(t, int64(9835), one.Data.Lines[0].NetMinor)
	assert.Equal(t, "pi_1", one.Data.Lines[0].PaymentRef)
	require.NotNil(t, one.Data.Lines[0].InvoiceId)
	assert.Equal(t, "inv-1", *one.Data.Lines[0].InvoiceId)
	assert.Equal(t, "2026-0001", one.Data.Lines[0].InvoiceNumber)
	assert.Nil(t, one.Data.Lines[1].InvoiceId)
	assert.Equal(t, genbank.PayoutKind("refund"), one.Data.Lines[1].Kind)
	assert.Equal(t, http.StatusNotFound, do(t, r, http.MethodGet, "/api/v1/bank-payouts/nope", "").Code)
}

func TestCsvMapping_PayoutColumns(t *testing.T) {
	f := newFake()
	r := router(f)
	w := do(t, r, http.MethodPut, "/api/v1/bank-accounts/acc-1/csv-mapping", `{"delimiter":"comma","decimal_comma":false,"date_format":"yyyy-mm-dd",
		"skip_rows":1,"date_column":1,"amount_column":2,"debit_column":null,"credit_column":null,"counterparty_column":null,"iban_column":null,
		"description_column":null,"reference_column":4,"payout_column":0,"fee_column":3}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.NotNil(t, f.mapping.Payout)
	assert.Equal(t, 0, *f.mapping.Payout)
	assert.Equal(t, 3, *f.mapping.Fee)
	assert.Contains(t, w.Body.String(), `"payout_column":0`)
}
