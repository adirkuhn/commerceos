package integrations_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"

	integrationshandler "github.com/adirkuhn/commerceos/infrastructure/handlers/integrations"
)

// #367: these numbers become int32 (database INTEGER). Without bounds in
// the contract a large value wrapped around silently; now the validator
// refuses it before any handler runs.
func TestBolIntegerFieldsAreBoundedByTheContract(t *testing.T) {
	r := newContractRouter(t, &integrationshandler.Handler{})
	const (
		conn    = "/api/v1/integrations/connections/11111111-1111-4111-8111-111111111111"
		product = "22222222-2222-4222-8222-222222222222"
		sku     = "33333333-3333-4333-8333-333333333333"
	)
	override := func(bp any) map[string]any {
		return map[string]any{"ean_override": nil, "gpc_code": nil, "condition_category": nil, "fulfilment_method": nil,
			"commission_override_basis_points": bp, "reference_override": nil, "custom_price_minor_units": nil,
			"name_override": nil, "bundle_pricing_enabled": false, "bundle_tiers": []any{}}
	}
	cases := []struct {
		name, method, path string
		body               any
	}{
		{"commission above 100%", http.MethodPut, conn + "/bol-overrides/" + product, override(10001)},
		{"negative commission", http.MethodPut, conn + "/bol-overrides/" + product, override(-1)},
		{"commission beyond int32", http.MethodPut, conn + "/bol-overrides/" + product, override(4294967296)},
		{"preview commission above 100%", http.MethodPost, conn + "/bol-pricing/" + product + "/" + sku + "/preview",
			map[string]any{"draft": map[string]any{"bundle_pricing_enabled": false, "commission_override_basis_points": 10001}}},
		{"package weight beyond int32", http.MethodPut, conn + "/bol-product-content/" + product, map[string]any{"package_weight_g": 4294967296}},
		{"negative package width", http.MethodPut, conn + "/bol-product-content/" + product, map[string]any{"package_width_mm": -1}},
		{"items per package beyond int32", http.MethodPut, conn + "/bol-product-content/" + product, map[string]any{"items_per_package": 2147483648}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := doRequest(r, c.method, c.path, c.body)
			assert.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
		})
	}
}
