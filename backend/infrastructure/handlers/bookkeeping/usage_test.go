package bookkeeping_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appbookkeeping "github.com/adirkuhn/commerceos/application/bookkeeping"
	"github.com/adirkuhn/commerceos/domain/vat"
	bookkeepinghandler "github.com/adirkuhn/commerceos/infrastructure/handlers/bookkeeping"
)

type stubCreate struct {
	name string
	rate int
	err  error
}

func (s *stubCreate) Execute(_ context.Context, name string, rate int) (vat.Code, error) {
	s.name, s.rate = name, rate
	return vat.Code{ID: "v9", Name: name, Kind: vat.Sales, RateBasisPoints: rate, Active: true, Boxes: []string{}}, s.err
}

type stubUsageUC struct{ out appbookkeeping.LineUsage }

func (s stubUsageUC) Execute(context.Context) (appbookkeeping.LineUsage, error) { return s.out, nil }

func withExtras(create *stubCreate, usage stubUsageUC) *bookkeepinghandler.Handler {
	return bookkeepinghandler.NewHandler(stubListVATCodes{}, &stubImport{}).WithExtras(create, usage)
}

func TestCreateVatCode(t *testing.T) {
	create := &stubCreate{}

	w := serve(withExtras(create, stubUsageUC{}), http.MethodPost, "/api/v1/vat-codes", `{"name":"13% VAT","rate_basis_points":1300}`)

	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	assert.Equal(t, "13% VAT", create.name)
	assert.Equal(t, 1300, create.rate)
	assert.Contains(t, w.Body.String(), `"id":"v9"`)
}

func TestCreateVatCode_Refused(t *testing.T) {
	w := serve(withExtras(&stubCreate{err: vat.ErrInvalidRate}, stubUsageUC{}), http.MethodPost, "/api/v1/vat-codes", `{"name":"x","rate_basis_points":20000}`)

	require.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Contains(t, w.Body.String(), "VAT_CODE_INVALID_RATE")
}

func TestGetLineUsage(t *testing.T) {
	usage := stubUsageUC{out: appbookkeeping.LineUsage{VATCodeIDs: []string{"v9"}, CategoryIDs: []string{"", "a1"}}}

	w := serve(withExtras(&stubCreate{}, usage), http.MethodGet, "/api/v1/line-usage")

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.JSONEq(t, `{"data":{"vat_code_ids":["v9"],"category_ids":["","a1"]}}`, w.Body.String())
}
