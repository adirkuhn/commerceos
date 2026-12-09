package statements_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	genstatements "github.com/adirkuhn/commerceos/api/statements"
	appstatements "github.com/adirkuhn/commerceos/application/statements"
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/domain/statements"
	"github.com/adirkuhn/commerceos/domain/vat"
)

func (f *fake) CashFlow(_ context.Context, r statements.Range) (statements.CashFlow, error) {
	if f.err != nil {
		return statements.CashFlow{}, f.err
	}
	bank := statements.CashAccount{AccountID: acc, Code: "1100", Name: "Bank", Opening: 1000, In: 12100, Out: 2100, Closing: 11000,
		Lines: []statements.CashFlowLine{{Category: statements.CashCustomers, In: 12100}, {Category: statements.CashVAT, Out: 2100}}}
	return statements.CashFlow{Range: r, Accounts: []statements.CashAccount{bank}, Total: bank}, nil
}

func (f *fake) Trend(_ context.Context, r statements.Range, g statements.Grain, compare bool) (statements.Trend, error) {
	if g != statements.Month && g != statements.Quarter {
		return statements.Trend{}, statements.ErrUnknownGrain
	}
	buckets := []statements.Range{{From: r.From, To: day(1, 31)}, {From: day(2, 1), To: r.To}}
	var cmp []statements.Range
	cols := 2
	if compare {
		cmp = statements.YearEarlier(buckets)
		cols = 4
	}
	res := make([]int64, cols)
	for i := range res {
		res[i] = 500
	}
	return statements.Trend{Grain: g, Buckets: buckets, Compare: cmp, ProfitAndLoss: statements.ProfitAndLoss{
		Sections: []statements.Section{section(ledger.Revenue, cols, 500)}, GrossMargin: res, Result: res}}, nil
}

func (f *fake) Parties(_ context.Context, side statements.PartySide, r statements.Range) (statements.PartyReport, error) {
	if side != statements.CustomerRevenue && side != statements.SupplierCosts {
		return statements.PartyReport{}, appstatements.ErrUnknownPartySide
	}
	return statements.PartyReport{Side: side, Range: r, Total: 10000, Parties: []statements.PartyTotal{{PartyID: "c1", Name: "Jan Voorbeeld",
		Amount: 10000, Documents: []statements.PartyDocument{{Type: "invoice", ID: acc, Date: day(1, 5), Amount: 10000}}}}}, nil
}

func (f *fake) VATByCode(_ context.Context, r statements.Range) (statements.VATByCode, error) {
	return statements.VATByCode{Range: r, Owed: 2100, Rows: []statements.VATCodeRow{
		{Code: vat.Code{ID: acc, Name: "Hoog", Kind: vat.Sales, RateBasisPoints: 2100, Boxes: []string{"1a"}}, Base: 10000, Owed: 2100},
	}}, nil
}

func TestGetCashFlow(t *testing.T) {
	w := do(t, &fake{}, "/api/v1/cash-flow?from=2026-01-01&to=2026-03-31")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var resp genstatements.CashFlowResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	require.Len(t, resp.Data.Accounts, 1)
	assert.Equal(t, int64(11000), resp.Data.Accounts[0].Closing)
	assert.Equal(t, genstatements.CashCategoryCustomers, resp.Data.Accounts[0].Lines[0].Category)

	w = do(t, &fake{err: appstatements.ErrRangeInvalid}, "/api/v1/cash-flow?from=2026-03-01&to=2026-01-01")
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
}

func TestGetRevenueAndCosts(t *testing.T) {
	w := do(t, &fake{}, "/api/v1/revenue-and-costs?from=2026-01-01&to=2026-02-28&grain=month&compare=true")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var resp genstatements.RevenueAndCostsResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	assert.Len(t, resp.Data.Buckets, 2)
	assert.Len(t, resp.Data.Compare, 2)
	assert.Len(t, resp.Data.Sections[0].Totals, 4)

	w = do(t, &fake{}, "/api/v1/revenue-and-costs?from=2026-01-01&to=2026-02-28&grain=month")
	require.Equal(t, http.StatusOK, w.Code)
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	assert.Empty(t, resp.Data.Compare)
}

func TestGetPartyTotals(t *testing.T) {
	w := do(t, &fake{}, "/api/v1/party-totals?side=customers&from=2026-01-01&to=2026-12-31")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var resp genstatements.PartyTotalsResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	require.Len(t, resp.Data.Parties, 1)
	assert.Equal(t, "Jan Voorbeeld", resp.Data.Parties[0].Name)
	assert.Equal(t, "invoice", resp.Data.Parties[0].Documents[0].Type)
}

func TestGetVatByCode(t *testing.T) {
	w := do(t, &fake{}, "/api/v1/vat-by-code?from=2026-01-01&to=2026-03-31")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var resp genstatements.VatByCodeResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	require.Len(t, resp.Data.Rows, 1)
	assert.Equal(t, int64(2100), resp.Data.Rows[0].Owed)
	assert.Equal(t, []string{"1a"}, resp.Data.Rows[0].Boxes)
}

func TestFinancialExports(t *testing.T) {
	for _, path := range []string{
		"/api/v1/cash-flow/export?from=2026-01-01&to=2026-03-31",
		"/api/v1/revenue-and-costs/export?from=2026-01-01&to=2026-12-31&grain=month&compare=true",
		"/api/v1/party-totals/export?side=suppliers&from=2026-01-01&to=2026-12-31",
		"/api/v1/vat-by-code/export?from=2026-01-01&to=2026-03-31",
	} {
		w := do(t, &fake{}, path)
		require.Equal(t, http.StatusOK, w.Code, path)
		assert.True(t, bytes.HasPrefix(w.Body.Bytes(), []byte("%PDF")), path)
	}

	w := do(t, &fake{}, "/api/v1/cash-flow/export?from=2026-01-01&to=2026-03-31&format=csv&lang=en")
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), "Cash flow")
	assert.Contains(t, w.Body.String(), ",Customers,121.00,0.00,121.00")
	assert.Contains(t, w.Header().Get("Content-Disposition"), "cash-flow-2026-01-01-2026-03-31.csv")

	w = do(t, &fake{}, "/api/v1/revenue-and-costs/export?from=2026-01-01&to=2026-02-28&grain=month&compare=true&format=csv")
	body := w.Body.String()
	assert.Contains(t, body, "Omzet en kosten", "Dutch by default")
	assert.Contains(t, body, "01-2026,02-2026,Totaal,Vorig jaar")
	assert.Contains(t, body, "1100,Bank,5.00,5.00,10.00,10.00")

	w = do(t, &fake{}, "/api/v1/party-totals/export?side=customers&from=2026-01-01&to=2026-12-31&format=csv&lang=pt-BR")
	assert.Contains(t, w.Body.String(), "Receita por cliente")
	assert.Contains(t, w.Body.String(), "05-01-2026,Fatura,100.00")

	w = do(t, &fake{}, "/api/v1/vat-by-code/export?from=2026-01-01&to=2026-03-31&format=csv")
	assert.Contains(t, w.Body.String(), "\"21,00%\",Hoog (1a),100.00,21.00,0.00")
}
