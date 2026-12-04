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

	"github.com/adirkuhn/commerceos/domain/assets"
)

func (f *fake) Register(_ context.Context, from, to time.Time) (assets.Register, error) {
	a := assets.Asset{ID: "6f1c2a52-6b0c-4a63-9d1f-0c7f6b3d8a21", Name: "Delivery van", AssetAccountID: "x", DepreciationAccountID: "y",
		ExpenseAccountID: "z", PurchaseDate: time.Date(2026, 3, 15, 0, 0, 0, 0, time.UTC), Cost: 1000000, Residual: 100000,
		LifeMonths: 36, StartMonth: time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)}
	return assets.NewRegister([]assets.Asset{a}, from, to), f.err
}

func TestFixedAssetRegister_json(t *testing.T) {
	w := do(t, &fake{}, "/api/v1/fixed-asset-register?from=2026-01-01&to=2026-12-31")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"additions":1000000`)
	assert.Contains(t, w.Body.String(), `"depreciation":225000`)
	assert.Contains(t, w.Body.String(), `"book_value_end":775000`)
}

func TestFixedAssetRegister_exports(t *testing.T) {
	w := do(t, &fake{}, "/api/v1/fixed-asset-register/export?from=2026-01-01&to=2026-12-31&format=csv&lang=nl")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Header().Get("Content-Disposition"), "fixed-asset-register-2026-01-01-2026-12-31.csv")
	rd := csv.NewReader(strings.NewReader(w.Body.String()))
	rd.FieldsPerRecord = -1
	rows, err := rd.ReadAll()
	require.NoError(t, err)
	assert.Equal(t, "Activastaat", rows[0][0])
	assert.Equal(t, []string{"15-03-2026", "Delivery van", "0.00", "10000.00", "0.00", "2250.00", "0.00", "10000.00", "2250.00", "7750.00"}, rows[2])

	w = do(t, &fake{}, "/api/v1/fixed-asset-register/export?from=2026-01-01&to=2026-12-31")
	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "application/pdf", w.Header().Get("Content-Type"))
}
