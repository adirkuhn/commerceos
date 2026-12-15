package bank_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	genbank "github.com/adirkuhn/commerceos/api/bank"
	apppaydedupe "github.com/adirkuhn/commerceos/application/paydedupe"
	"github.com/adirkuhn/commerceos/domain/dedupe"
	"github.com/adirkuhn/commerceos/domain/paydedupe"
	bankhandler "github.com/adirkuhn/commerceos/infrastructure/handlers/bank"
)

type fakePayments struct {
	merged [4]string
	err    error
}

func (f *fakePayments) pair() apppaydedupe.Pair {
	tx := "tx-1"
	return apppaydedupe.Pair{
		Document: apppaydedupe.Document{Kind: paydedupe.OnInvoice, ID: "inv-1", Number: "2026-0001", Currency: "EUR", Owed: 1000, Paid: 2000},
		Pair: paydedupe.Pair{
			Keep:   paydedupe.Payment{ID: "p-bank", PaidOn: time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC), AmountMinor: 1000, BankTransactionID: &tx},
			Drop:   paydedupe.Payment{ID: "p-imp", PaidOn: time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC), AmountMinor: 1000, Refs: []dedupe.Ref{{Source: paydedupe.SourceBookkeepingImport}}},
			Reason: paydedupe.ReasonBankAndRecorded,
		},
	}
}

func (f *fakePayments) Suspected(context.Context) ([]apppaydedupe.Pair, error) {
	return []apppaydedupe.Pair{f.pair()}, nil
}

func (f *fakePayments) ForDocument(_ context.Context, kind paydedupe.Kind, id string) ([]apppaydedupe.Pair, error) {
	if kind == paydedupe.OnInvoice && id == "inv-1" {
		return []apppaydedupe.Pair{f.pair()}, nil
	}
	return nil, nil
}

func (f *fakePayments) Merge(_ context.Context, kind paydedupe.Kind, doc, keep, drop string) error {
	f.merged = [4]string{string(kind), doc, keep, drop}
	return f.err
}

func paymentsRouter(f *fakePayments) *gin.Engine {
	r := gin.New()
	genbank.RegisterHandlers(r.Group("/api/v1"), bankhandler.NewHandler(newFake()).WithPaymentDedupe(f))
	return r
}

func TestPaymentDuplicates_list(t *testing.T) {
	r := paymentsRouter(&fakePayments{})
	w := do(t, r, http.MethodGet, "/api/v1/bank-payment-duplicates", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var list genbank.BankPaymentDuplicateListResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &list))
	require.Len(t, list.Data, 1)
	p := list.Data[0]
	assert.Equal(t, "p-bank", p.Keep.Id)
	assert.Equal(t, genbank.BankPaymentDuplicateSourceBank, p.Keep.Source)
	assert.Equal(t, genbank.BankPaymentDuplicateSourceBookkeepingImport, p.Drop.Source)
	assert.Equal(t, "2026-03-01", p.Drop.PaidOn.Format(time.DateOnly))
	assert.Equal(t, genbank.BankAndRecorded, p.Reason)
	assert.Equal(t, genbank.BankPaymentDuplicateKindInvoice, p.Document.Kind)

	w = do(t, r, http.MethodGet, "/api/v1/bank-payment-duplicates?kind=invoice&document_id=inv-1", "")
	require.Equal(t, http.StatusOK, w.Code)
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &list))
	assert.Len(t, list.Data, 1)
	assert.Equal(t, http.StatusUnprocessableEntity, do(t, r, http.MethodGet, "/api/v1/bank-payment-duplicates?document_id=inv-1", "").Code)
}

func TestPaymentDuplicates_merge(t *testing.T) {
	f := &fakePayments{}
	r := paymentsRouter(f)
	w := do(t, r, http.MethodPost, "/api/v1/bank-payment-duplicates/merge", `{"kind":"incoming","document_id":"d","keep_id":"k","drop_id":"x"}`)
	require.Equal(t, http.StatusNoContent, w.Code, w.Body.String())
	assert.Equal(t, [4]string{"incoming", "d", "k", "x"}, f.merged)

	assert.Equal(t, http.StatusUnprocessableEntity, do(t, r, http.MethodPost, "/api/v1/bank-payment-duplicates/merge", `{"kind":"invoice","document_id":"d"}`).Code)
	for err, code := range map[error]int{
		paydedupe.ErrMergeKeepBank:      http.StatusConflict,
		paydedupe.ErrMergeLocked:        http.StatusConflict,
		paydedupe.ErrMergeNotOverpaid:   http.StatusConflict,
		paydedupe.ErrMergeDates:         http.StatusUnprocessableEntity,
		apppaydedupe.ErrPaymentNotFound: http.StatusNotFound,
	} {
		f.err = err
		w := do(t, r, http.MethodPost, "/api/v1/bank-payment-duplicates/merge", `{"kind":"invoice","document_id":"d","keep_id":"k","drop_id":"x"}`)
		assert.Equal(t, code, w.Code, err.Error())
	}
}

func TestPaymentDuplicates_offIsAnEmptyList(t *testing.T) {
	w := do(t, router(newFake()), http.MethodGet, "/api/v1/bank-payment-duplicates", "")
	require.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"data":[]}`, w.Body.String())
}
