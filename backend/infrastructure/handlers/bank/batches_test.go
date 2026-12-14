package bank_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appbanking "github.com/adirkuhn/commerceos/application/banking"
	"github.com/adirkuhn/commerceos/domain/banking"
)

var lastBatchInput banking.BatchInput

func sampleBatch() banking.PaymentBatch {
	return banking.PaymentBatch{ID: "b-1", AccountID: "acc-1", ExecutionDate: day, CreatedAt: day, Items: []banking.BatchItem{
		{ID: "i-1", DocumentID: "doc-1", AmountMinor: 6050, PaidMinor: 6050, CreditorName: "Beispiel GmbH", CreditorIBAN: "NL20INGB0001234567", Remittance: "INV-1"},
		{ID: "i-2", DocumentID: "doc-2", AmountMinor: 3000, CreditorName: "Beispiel GmbH", CreditorIBAN: "NL20INGB0001234567"},
	}}
}

func (f *fakeSvc) Payables(_ context.Context, ids []string) ([]banking.Payee, error) {
	return []banking.Payee{
		{DocumentID: "doc-1", Reference: "INV-1", SupplierName: "Beispiel GmbH", IBAN: "NL20INGB0001234567", OpenMinor: 6050, Currency: "EUR", Payable: true},
		{DocumentID: "doc-2", Reference: "INV-2", SupplierName: "Example Cloud Ltd", OpenMinor: 100, Currency: "EUR", Payable: true},
		{DocumentID: "doc-3", Reference: "INV-3", SupplierName: "Beispiel GmbH", IBAN: "NL20INGB0001234567", OpenMinor: 100, Currency: "EUR", Payable: true, InOpenBatch: true,
			Batch: &banking.OpenBatchItem{BatchID: "b-1", DocumentID: "doc-3", ExecutionDate: day, Exported: true, Method: banking.MethodRevolut}},
	}, nil
}

func (f *fakeSvc) CheckBatch(_ context.Context, in banking.BatchInput) ([]banking.ItemProblem, error) {
	lastBatchInput = in
	return []banking.ItemProblem{{DocumentID: "doc-2", Err: banking.ErrBatchSupplierIBAN}}, nil
}

func (f *fakeSvc) CreateBatch(_ context.Context, in banking.BatchInput) (*banking.PaymentBatch, []banking.ItemProblem, error) {
	lastBatchInput = in
	if len(in.Items) == 2 {
		return nil, []banking.ItemProblem{{DocumentID: "doc-2", Err: banking.ErrBatchSupplierIBAN}}, banking.ErrBatchItemsInvalid
	}
	b := sampleBatch()
	return &b, nil, nil
}

func (f *fakeSvc) GetBatch(_ context.Context, id string) (*banking.PaymentBatch, error) {
	if id != "b-1" {
		return nil, banking.ErrBatchNotFound
	}
	b := sampleBatch()
	return &b, nil
}

func (f *fakeSvc) ListBatches(context.Context) ([]banking.PaymentBatch, error) {
	return []banking.PaymentBatch{sampleBatch()}, nil
}

func (f *fakeSvc) DeleteBatch(_ context.Context, id string) error {
	if id == "b-1" {
		return banking.ErrBatchPaid
	}
	return nil
}

func (f *fakeSvc) ExportBatch(_ context.Context, id string) (*appbanking.File, error) {
	return &appbanking.File{Name: "payments-2026-11-03.xml", Data: []byte("<Document/>")}, nil
}

func (f *fakeSvc) SendBatchToRevolut(_ context.Context, id string) (*banking.PaymentBatch, error) {
	switch id {
	case "b-sent":
		return nil, banking.ErrBatchRevolutSent
	case "b-unsure":
		return nil, banking.ErrBatchRevolutUnsure
	}
	b := sampleBatch()
	b.Method, b.RevolutDraftID = banking.MethodRevolut, "draft-1"
	b.ExportedAt = &day
	return &b, nil
}

func (f *fakeSvc) RevolutPayOptions(context.Context) (appbanking.RevolutPayOptions, error) {
	return appbanking.RevolutPayOptions{Offered: true, DefaultAccountID: "acc-1", AccountIDs: []string{"acc-1"}}, nil
}

func (f *fakeSvc) MatchBatch(_ context.Context, txID, batchID string) (*appbanking.Matches, error) {
	if batchID != "b-1" {
		return nil, banking.ErrBatchAmountDiffers
	}
	return &appbanking.Matches{Transaction: f.txs[txID]}, nil
}

func TestPayables(t *testing.T) {
	w := do(t, router(newFake()), http.MethodGet, "/api/v1/bank-payables", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var body struct {
		Data []struct {
			DocumentID string `json:"document_id"`
			Problem    string `json:"problem"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	require.Len(t, body.Data, 3)
	assert.Equal(t, "", body.Data[0].Problem)
	assert.Equal(t, "BANK_BATCH_SUPPLIER_IBAN", body.Data[1].Problem)
	assert.Contains(t, w.Body.String(), `"open_batch":null`)
	assert.Contains(t, w.Body.String(), `"open_batch":{"batch_id":"b-1","execution_date":"2026-11-03","method":"revolut_draft","sent":true}`)
}

func TestPaymentBatch_RevolutDraft(t *testing.T) {
	r := router(newFake())
	w := do(t, r, http.MethodPost, "/api/v1/payment-batches", `{"method":"revolut_draft","account_id":"acc-1","execution_date":"2026-11-04","items":[{"document_id":"doc-1"}]}`)
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	assert.Equal(t, banking.MethodRevolut, lastBatchInput.Method)
	assert.Contains(t, w.Body.String(), `"method":"sepa_file"`, "a batch without a method is a SEPA file")
	assert.Equal(t, http.StatusUnprocessableEntity, do(t, r, http.MethodPost, "/api/v1/payment-batches", `{"method":"cheque","account_id":"acc-1","execution_date":"2026-11-04","items":[{"document_id":"doc-1"}]}`).Code)

	w = do(t, r, http.MethodPost, "/api/v1/payment-batches/b-1/revolut-draft", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"method":"revolut_draft"`)
	assert.Contains(t, w.Body.String(), `"status":"exported"`)
	w = do(t, r, http.MethodPost, "/api/v1/payment-batches/b-sent/revolut-draft", "")
	assert.Equal(t, http.StatusConflict, w.Code)
	assert.Contains(t, w.Body.String(), "BANK_BATCH_REVOLUT_SENT")
	w = do(t, r, http.MethodPost, "/api/v1/payment-batches/b-unsure/revolut-draft", "")
	assert.Equal(t, http.StatusBadGateway, w.Code)
	assert.Contains(t, w.Body.String(), "BANK_BATCH_REVOLUT_UNSURE")

	w = do(t, r, http.MethodGet, "/api/v1/payment-batches/revolut-options", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.JSONEq(t, `{"data":{"offered":true,"default_account_id":"acc-1","account_ids":["acc-1"]}}`, w.Body.String())
}

func TestCreateAndCheckPaymentBatch(t *testing.T) {
	r := router(newFake())
	w := do(t, r, http.MethodPost, "/api/v1/payment-batches", `{"account_id":"acc-1","execution_date":"2026-11-04","items":[{"document_id":"doc-1","amount_minor":500}]}`)
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	assert.Equal(t, int64(500), lastBatchInput.Items[0].AmountMinor)
	assert.Equal(t, "2026-11-04", lastBatchInput.ExecutionDate.Format("2006-01-02"))
	var body struct {
		Data struct {
			Status     string `json:"status"`
			TotalMinor int64  `json:"total_minor"`
			OpenMinor  int64  `json:"open_minor"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	assert.Equal(t, "draft", body.Data.Status)
	assert.Equal(t, int64(9050), body.Data.TotalMinor)
	assert.Equal(t, int64(3000), body.Data.OpenMinor)

	w = do(t, r, http.MethodPost, "/api/v1/payment-batches", `{"account_id":"acc-1","execution_date":"2026-11-04","items":[{"document_id":"doc-1"},{"document_id":"doc-2"}]}`)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Contains(t, w.Body.String(), "BANK_BATCH_ITEMS_INVALID")

	w = do(t, r, http.MethodPost, "/api/v1/payment-batches/check", `{"account_id":"acc-1","execution_date":"2026-11-04","items":[{"document_id":"doc-2"}]}`)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"code":"BANK_BATCH_SUPPLIER_IBAN"`)
}

func TestPaymentBatch_GetDeleteExport(t *testing.T) {
	r := router(newFake())
	assert.Equal(t, http.StatusOK, do(t, r, http.MethodGet, "/api/v1/payment-batches/b-1", "").Code)
	assert.Equal(t, http.StatusNotFound, do(t, r, http.MethodGet, "/api/v1/payment-batches/nope", "").Code)
	assert.Equal(t, http.StatusOK, do(t, r, http.MethodGet, "/api/v1/payment-batches", "").Code)
	assert.Equal(t, http.StatusConflict, do(t, r, http.MethodDelete, "/api/v1/payment-batches/b-1", "").Code)
	assert.Equal(t, http.StatusNoContent, do(t, r, http.MethodDelete, "/api/v1/payment-batches/b-2", "").Code)

	w := do(t, r, http.MethodPost, "/api/v1/payment-batches/b-1/export", "")
	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "application/xml", w.Header().Get("Content-Type"))
	assert.Contains(t, w.Header().Get("Content-Disposition"), "payments-2026-11-03.xml")
	assert.Equal(t, "<Document/>", w.Body.String())
}

func TestMatchBankPaymentBatch(t *testing.T) {
	r := router(newFake())
	assert.Equal(t, http.StatusOK, do(t, r, http.MethodPost, "/api/v1/bank-transactions/tx-1/matches/batch", `{"batch_id":"b-1"}`).Code)
	w := do(t, r, http.MethodPost, "/api/v1/bank-transactions/tx-1/matches/batch", `{"batch_id":"b-9"}`)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Contains(t, w.Body.String(), "BANK_BATCH_AMOUNT_DIFFERS")
	assert.Equal(t, http.StatusUnprocessableEntity, do(t, r, http.MethodPost, "/api/v1/bank-transactions/tx-1/matches/batch", `{}`).Code)
}
