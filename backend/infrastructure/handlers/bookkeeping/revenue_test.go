package bookkeeping_test

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/vat"
)

type stubSetRevenue struct {
	err     error
	code    string
	account *string
}

func (s *stubSetRevenue) Execute(_ context.Context, codeID string, accountID *string) (vat.Code, error) {
	s.code, s.account = codeID, accountID
	return vat.Code{ID: codeID, Key: "sales_low", Kind: vat.Sales, Boxes: []string{"1b"}, RevenueAccountID: accountID}, s.err
}

func TestSetVatCodeRevenueAccount(t *testing.T) {
	set := &stubSetRevenue{}
	h := handler(stubListVATCodes{}).WithRevenue(set)

	w := serve(h, http.MethodPut, "/api/v1/vat-codes/v1/revenue-account", `{"revenue_account_id":"acc-1b"}`)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "v1", set.code)
	require.NotNil(t, set.account)
	assert.Equal(t, "acc-1b", *set.account)
	assert.Contains(t, w.Body.String(), `"revenue_account_id":"acc-1b"`)

	w = serve(h, http.MethodPut, "/api/v1/vat-codes/v1/revenue-account", `{"revenue_account_id":null}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Nil(t, set.account, "null books on the sales account")
}

func TestSetVatCodeRevenueAccount_Refused(t *testing.T) {
	for _, tc := range []struct {
		err    error
		status int
		code   string
	}{
		{vat.ErrCodeNotFound, http.StatusNotFound, "VAT_CODE_NOT_FOUND"},
		{vat.ErrRevenueNotSales, http.StatusUnprocessableEntity, "VAT_CODE_REVENUE_NOT_SALES"},
		{vat.ErrRevenueAccount, http.StatusUnprocessableEntity, "VAT_CODE_REVENUE_ACCOUNT"},
		{fmt.Errorf("boom"), http.StatusInternalServerError, "INTERNAL"},
	} {
		h := handler(stubListVATCodes{}).WithRevenue(&stubSetRevenue{err: fmt.Errorf("setRevenueAccount: %w", tc.err)})
		w := serve(h, http.MethodPut, "/api/v1/vat-codes/v1/revenue-account", `{"revenue_account_id":"rent"}`)
		assert.Equal(t, tc.status, w.Code, tc.code)
		assert.Contains(t, w.Body.String(), tc.code)
	}
}
