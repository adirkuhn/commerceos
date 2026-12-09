package statements_test

import (
	"context"
	"encoding/csv"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/stockbooks"
)

func (f *fake) Valuation(_ context.Context, asOf time.Time) (stockbooks.Valuation, error) {
	c := int64(250)
	booked := int64(900)
	return stockbooks.Value(asOf, []stockbooks.Row{
		{SKUID: "6f1c2a52-6b0c-4a63-9d1f-0c7f6b3d8a11", SKUCode: "CS-1", Name: "Carne Seca", Quantity: 4, UnitCost: &c},
		{SKUID: "6f1c2a52-6b0c-4a63-9d1f-0c7f6b3d8a12", SKUCode: "CS-2", Name: "Farofa", Quantity: 2},
	}, &booked), f.err
}

func TestStockValuation_json(t *testing.T) {
	w := do(t, &fake{}, "/api/v1/stock-valuation?date=2026-06-30")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"total":1000`)
	assert.Contains(t, w.Body.String(), `"booked":900`)
	assert.Contains(t, w.Body.String(), `"difference":100`)
	assert.Contains(t, w.Body.String(), `"unvalued":1`)
}

func TestStockValuation_exports(t *testing.T) {
	w := do(t, &fake{}, "/api/v1/stock-valuation/export?date=2026-06-30&format=csv&lang=en")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Header().Get("Content-Disposition"), "stock-valuation-2026-06-30.csv")
	rd := csv.NewReader(strings.NewReader(w.Body.String()))
	rd.FieldsPerRecord = -1
	rows, err := rd.ReadAll()
	require.NoError(t, err)
	assert.Equal(t, []string{"Stock valuation", "As of 30-06-2026"}, rows[0][:2])
	assert.Equal(t, []string{"CS-1", "Carne Seca (4)", "2.50", "10.00"}, rows[2])
	assert.Equal(t, []string{"CS-2", "Farofa (2) - Without a cost price"}, rows[3])

	w = do(t, &fake{}, "/api/v1/stock-valuation/export?date=2026-06-30")
	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "application/pdf", w.Header().Get("Content-Type"))
}
