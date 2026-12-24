package deliveries_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	gendeliveries "github.com/adirkuhn/commerceos/api/deliveries"
	appdeliveries "github.com/adirkuhn/commerceos/application/deliveries"
	deliveriesDomain "github.com/adirkuhn/commerceos/domain/deliveries"
	handler "github.com/adirkuhn/commerceos/infrastructure/handlers/deliveries"
)

const (
	customerID = "4f5a6b7c-8d9e-4f0a-9b1c-2d3e4f5a6b7c"
	fileID     = "5a6b7c8d-9e0f-4a1b-8c2d-3e4f5a6b7c8d"
)

type stubPayouts struct {
	err      error
	create   appdeliveries.CreatePayoutInput
	markPaid deliveriesDomain.MarkPaidInput
	page     [2]int
}

func payout() *deliveriesDomain.Payout {
	paidOn := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	return &deliveriesDomain.Payout{ID: payoutID, CourierID: courierID, CourierName: "Jan", CurrencyCode: "EUR",
		Totals: deliveriesDomain.Totals{SubtotalMinor: 1000, VATMinor: 210, TotalMinor: 1210}, Status: deliveriesDomain.PayoutPaid,
		CreatedAt: time.Date(2026, 12, 19, 9, 0, 0, 0, time.UTC), PaidOn: &paidOn, Deliveries: 1,
		Lines: []deliveriesDomain.PayoutLine{{SalesOrderID: soID, OrderNumber: "1001", RecipientName: "Ana", RecipientCity: "Utrecht", CustomerID: customerID, AmountMinor: 1000}},
		Files: []deliveriesDomain.PayoutFile{{ID: fileID, FileName: "transfer.pdf", ContentType: "application/pdf", SizeBytes: 9, URL: "https://files/transfer.pdf"}},
	}
}

func (s *stubPayouts) Statement(context.Context, string, time.Time, time.Time) (*deliveriesDomain.Statement, error) {
	if s.err != nil {
		return nil, s.err
	}
	st := deliveriesDomain.NewStatement(jan(), time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC),
		[]deliveriesDomain.Assignment{assignmentOf(soID), {SalesOrderID: so2ID, CourierID: courierID, ShippingMethod: "own_van", OrderNumber: "1002"}},
		map[string]string{so2ID: payoutID})
	st.Lines[1].CustomerID = customerID
	return &st, nil
}
func (s *stubPayouts) Create(_ context.Context, in appdeliveries.CreatePayoutInput) (*deliveriesDomain.Payout, error) {
	s.create = in
	if s.err != nil {
		return nil, s.err
	}
	p := payout()
	p.Status, p.PaidOn = deliveriesDomain.PayoutOpen, nil
	return p, nil
}
func (s *stubPayouts) MarkPaid(_ context.Context, _ string, in deliveriesDomain.MarkPaidInput) (*deliveriesDomain.Payout, error) {
	s.markPaid = in
	if s.err != nil {
		return nil, s.err
	}
	return payout(), nil
}
func (s *stubPayouts) List(_ context.Context, _ string, page, perPage int) (*appdeliveries.PayoutList, error) {
	s.page = [2]int{page, perPage}
	if s.err != nil {
		return nil, s.err
	}
	return &appdeliveries.PayoutList{Items: []deliveriesDomain.Payout{*payout()}, Total: 41}, nil
}
func (s *stubPayouts) Get(context.Context, string) (*deliveriesDomain.Payout, error) {
	if s.err != nil {
		return nil, s.err
	}
	return payout(), nil
}
func (s *stubPayouts) Void(context.Context, string) (*deliveriesDomain.Payout, error) {
	if s.err != nil {
		return nil, s.err
	}
	p := payout()
	p.Status = deliveriesDomain.PayoutVoided
	return p, nil
}

type stubPayoutFiles struct {
	err     error
	added   appdeliveries.FileUpload
	removed string
	opened  string
	open    *appdeliveries.StoredFile
}

func (s *stubPayoutFiles) AddFile(_ context.Context, _ string, up appdeliveries.FileUpload) (*deliveriesDomain.PayoutFile, error) {
	s.added = up
	if s.err != nil {
		return nil, s.err
	}
	return &deliveriesDomain.PayoutFile{ID: fileID, FileName: up.Name, ContentType: "application/pdf", SizeBytes: int64(len(up.Data)), URL: "https://files/x.pdf"}, nil
}
func (s *stubPayoutFiles) OpenFile(_ context.Context, _, fileID string) (*appdeliveries.StoredFile, error) {
	s.opened = fileID
	if s.err != nil {
		return nil, s.err
	}
	return s.open, nil
}
func (s *stubPayoutFiles) RemoveFile(_ context.Context, _, fileID string) error {
	s.removed = fileID
	return s.err
}

func filesRouter(t *testing.T, f *stubPayoutFiles) *gin.Engine {
	return newRouter(t, handler.NewHandler(handler.UseCases{Payouts: &stubPayouts{}, PayoutFiles: f}))
}

func upload(t *testing.T, r *gin.Engine, name string, data []byte) *httptest.ResponseRecorder {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile("file", name)
	require.NoError(t, err)
	_, err = fw.Write(data)
	require.NoError(t, err)
	require.NoError(t, mw.Close())
	req := httptest.NewRequest(http.MethodPost, "/api/v1/deliveries/payouts/"+payoutID+"/files", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+token(t))
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestStatementRoute(t *testing.T) {
	r := newRouter(t, payoutsHandler(&stubCouriers{}, &stubAssignments{}, &stubPayouts{}))

	w := do(t, r, http.MethodGet, "/api/v1/deliveries/couriers/"+courierID+"/statement?from=2026-12-01&to=2026-12-31", "", true)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var st gendeliveries.CourierStatementResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &st))
	require.Len(t, st.Data.Lines, 2)
	assert.Equal(t, "1001", st.Data.Lines[1].OrderNumber)
	assert.Equal(t, int64(800), st.Data.Lines[1].AmountMinor, "own_van 300 + 12.5km x 40")
	assert.NotNil(t, st.Data.Lines[0].PayoutId, "the paid one names its payout")
	assert.Equal(t, gendeliveries.Totals{SubtotalMinor: 800, VatMinor: 168, TotalMinor: 968}, st.Data.Unpaid)
	assert.Equal(t, customerID, st.Data.Lines[1].CustomerId.String())
	assert.Nil(t, st.Data.Lines[0].CustomerId, "a guest order")

	w = do(t, r, http.MethodGet, "/api/v1/deliveries/couriers/"+courierID+"/statement?from=2026-12-31&to=2026-12-01", "", true)
	require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
}

func TestPayoutRoutes(t *testing.T) {
	p := &stubPayouts{}
	r := newRouter(t, payoutsHandler(&stubCouriers{}, &stubAssignments{}, p))

	w := do(t, r, http.MethodPost, "/api/v1/deliveries/payouts",
		fmt.Sprintf(`{"courier_id":%q,"from":"2026-12-01","to":"2026-12-31","sales_order_ids":[%q],"note":"december"}`, courierID, soID), true)
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	assert.Equal(t, "december", p.create.Note)
	assert.Equal(t, []string{soID}, p.create.SalesOrderIDs)
	assert.Contains(t, w.Body.String(), `"status":"open"`)

	w = do(t, r, http.MethodPost, "/api/v1/deliveries/payouts/"+payoutID+"/paid", `{"paid_on":"2026-12-20","invoice_reference":"INV-12"}`, true)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "INV-12", p.markPaid.InvoiceReference)
	assert.Equal(t, "2026-12-20", p.markPaid.PaidOn.Format(time.DateOnly))
	assert.Nil(t, p.markPaid.Note, "no note sent keeps the note")

	w = do(t, r, http.MethodGet, "/api/v1/deliveries/couriers/"+courierID+"/payouts?page=3&per_page=10", "", true)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, [2]int{3, 10}, p.page)
	var list gendeliveries.PayoutListResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &list))
	assert.Equal(t, gendeliveries.PageMeta{Total: 41, Page: 3, PerPage: 10}, list.Meta)
	assert.Equal(t, 1, list.Data[0].Deliveries)

	w = do(t, r, http.MethodGet, "/api/v1/deliveries/payouts/"+payoutID, "", true)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var got gendeliveries.PayoutResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
	assert.Equal(t, customerID, got.Data.Lines[0].CustomerId.String())
	assert.Equal(t, "Ana", got.Data.Lines[0].RecipientName)
	assert.Equal(t, "2026-12-20", got.Data.PaidOn.String())
	require.Len(t, got.Data.Files, 1)
	assert.Equal(t, "transfer.pdf", got.Data.Files[0].FileName)

	w = do(t, r, http.MethodPost, "/api/v1/deliveries/payouts/"+payoutID+"/void", "", true)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"status":"voided"`)
}

func TestPayoutRoutes_Errors(t *testing.T) {
	createBody := fmt.Sprintf(`{"courier_id":%q,"from":"2026-12-01","to":"2026-12-31","sales_order_ids":[%q]}`, courierID, soID)
	paidPath := "/api/v1/deliveries/payouts/" + payoutID + "/paid"
	cases := []struct {
		name, method, path, body string
		token                    bool
		err                      error
		status                   int
		code                     string
	}{
		{"no token", http.MethodGet, "/api/v1/deliveries/payouts/" + payoutID, "", false, nil, http.StatusUnauthorized, ""},
		{"on a payment already", http.MethodPost, "/api/v1/deliveries/payouts", createBody, true, deliveriesDomain.ErrPayoutAlreadyPaid, http.StatusConflict, "DELIVERY_PAYOUT_ALREADY_PAID"},
		{"km missing", http.MethodPost, "/api/v1/deliveries/payouts", createBody, true, deliveriesDomain.ErrPayoutNeedsKm, http.StatusUnprocessableEntity, ""},
		{"not an admin", http.MethodPost, "/api/v1/deliveries/payouts", createBody, true, deliveriesDomain.ErrCourierForbidden, http.StatusForbidden, ""},
		{"invoice on create is gone", http.MethodPost, "/api/v1/deliveries/payouts", fmt.Sprintf(`{"courier_id":%q,"from":"2026-12-01","to":"2026-12-31","sales_order_ids":[%q],"invoice_reference":"x"}`, courierID, soID), true, nil, http.StatusBadRequest, ""},
		{"paid twice", http.MethodPost, paidPath, `{"paid_on":"2026-12-20"}`, true, deliveriesDomain.ErrPayoutNotOpen, http.StatusConflict, "DELIVERY_PAYOUT_NOT_OPEN"},
		{"paid without a day", http.MethodPost, paidPath, `{}`, true, nil, http.StatusBadRequest, ""},
		{"paid unknown", http.MethodPost, paidPath, `{"paid_on":"2026-12-20"}`, true, deliveriesDomain.ErrPayoutNotFound, http.StatusNotFound, ""},
		{"voided twice", http.MethodPost, "/api/v1/deliveries/payouts/" + payoutID + "/void", "", true, deliveriesDomain.ErrPayoutAlreadyVoided, http.StatusConflict, ""},
		{"unknown payout", http.MethodGet, "/api/v1/deliveries/payouts/" + payoutID, "", true, deliveriesDomain.ErrPayoutNotFound, http.StatusNotFound, ""},
		{"list fails", http.MethodGet, "/api/v1/deliveries/couriers/" + courierID + "/payouts", "", true, fmt.Errorf("db down"), http.StatusInternalServerError, ""},
		{"page too big", http.MethodGet, "/api/v1/deliveries/couriers/" + courierID + "/payouts?per_page=500", "", true, nil, http.StatusBadRequest, ""},
		{"statement unknown courier", http.MethodGet, "/api/v1/deliveries/couriers/" + courierID + "/statement?from=2026-12-01&to=2026-12-31", "", true, deliveriesDomain.ErrCourierNotFound, http.StatusNotFound, ""},
		{"statement without period", http.MethodGet, "/api/v1/deliveries/couriers/" + courierID + "/statement", "", true, nil, http.StatusBadRequest, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newRouter(t, payoutsHandler(&stubCouriers{}, &stubAssignments{}, &stubPayouts{err: tc.err}))
			w := do(t, r, tc.method, tc.path, tc.body, tc.token)
			require.Equal(t, tc.status, w.Code, w.Body.String())
			if tc.code != "" {
				assert.Contains(t, w.Body.String(), tc.code)
			}
		})
	}
}

func TestPayoutFileRoutes(t *testing.T) {
	f := &stubPayoutFiles{}
	r := filesRouter(t, f)

	w := upload(t, r, "transfer.pdf", []byte("%PDF-1.4"))
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	assert.Equal(t, "transfer.pdf", f.added.Name)
	assert.Equal(t, []byte("%PDF-1.4"), f.added.Data)
	assert.Contains(t, w.Body.String(), `"file_name":"transfer.pdf"`)

	w = do(t, r, http.MethodDelete, "/api/v1/deliveries/payouts/"+payoutID+"/files/"+fileID, "", true)
	require.Equal(t, http.StatusNoContent, w.Code, w.Body.String())
	assert.Equal(t, fileID, f.removed)
}

func TestPayoutFileRoutes_Errors(t *testing.T) {
	cases := map[string]struct {
		err    error
		status int
	}{
		"not a pdf or picture": {deliveriesDomain.ErrPayoutFileType, http.StatusUnprocessableEntity},
		"too big":              {deliveriesDomain.ErrPayoutFileTooBig, http.StatusRequestEntityTooLarge},
		"voided payment":       {deliveriesDomain.ErrPayoutAlreadyVoided, http.StatusConflict},
		"not an admin":         {deliveriesDomain.ErrCourierForbidden, http.StatusForbidden},
		"unknown payment":      {deliveriesDomain.ErrPayoutNotFound, http.StatusNotFound},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			w := upload(t, filesRouter(t, &stubPayoutFiles{err: tc.err}), "x.pdf", []byte("%PDF"))
			require.Equal(t, tc.status, w.Code, w.Body.String())
		})
	}

	t.Run("a file over the limit never reaches the use case", func(t *testing.T) {
		f := &stubPayoutFiles{}
		w := upload(t, filesRouter(t, f), "big.pdf", bytes.Repeat([]byte("a"), deliveriesDomain.MaxPayoutFileBytes+1))
		require.Equal(t, http.StatusRequestEntityTooLarge, w.Code, w.Body.String())
		assert.Empty(t, f.added.Name)
	})

	t.Run("unknown file", func(t *testing.T) {
		w := do(t, filesRouter(t, &stubPayoutFiles{err: deliveriesDomain.ErrPayoutFileNotFound}), http.MethodDelete, "/api/v1/deliveries/payouts/"+payoutID+"/files/"+fileID, "", true)
		require.Equal(t, http.StatusNotFound, w.Code, w.Body.String())
	})
}

func TestPayoutFileRoutes_Open(t *testing.T) {
	path := "/api/v1/deliveries/payouts/" + payoutID + "/files/" + fileID

	t.Run("a PDF opens inline", func(t *testing.T) {
		f := &stubPayoutFiles{open: &appdeliveries.StoredFile{Name: "transfer.pdf", ContentType: "application/pdf", Data: []byte("%PDF-1.4")}}
		w := do(t, filesRouter(t, f), http.MethodGet, path, "", true)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		assert.Equal(t, fileID, f.opened)
		assert.Equal(t, "application/pdf", w.Header().Get("Content-Type"))
		assert.Contains(t, w.Header().Get("Content-Disposition"), "transfer.pdf")
		assert.Empty(t, w.Header().Get("Content-Security-Policy"))
		assert.Equal(t, "%PDF-1.4", w.Body.String())
	})
	t.Run("a picture opens inline, sandboxed", func(t *testing.T) {
		f := &stubPayoutFiles{open: &appdeliveries.StoredFile{Name: "proof.webp", ContentType: "image/webp", Data: []byte("RIFF")}}
		w := do(t, filesRouter(t, f), http.MethodGet, path, "", true)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		assert.Equal(t, "image/webp", w.Header().Get("Content-Type"))
		assert.Equal(t, "sandbox", w.Header().Get("Content-Security-Policy"))
		assert.Equal(t, "nosniff", w.Header().Get("X-Content-Type-Options"))
	})
	t.Run("signed out", func(t *testing.T) {
		w := do(t, filesRouter(t, &stubPayoutFiles{}), http.MethodGet, path, "", false)
		require.Equal(t, http.StatusUnauthorized, w.Code, w.Body.String())
	})
	t.Run("unknown file", func(t *testing.T) {
		w := do(t, filesRouter(t, &stubPayoutFiles{err: deliveriesDomain.ErrPayoutFileNotFound}), http.MethodGet, path, "", true)
		require.Equal(t, http.StatusNotFound, w.Code, w.Body.String())
	})
}
