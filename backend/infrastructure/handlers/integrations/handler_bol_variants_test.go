package integrations_test

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appchannels "github.com/adirkuhn/commerceos/application/channels"
	channelsDomain "github.com/adirkuhn/commerceos/domain/channels"
	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
	integrationshandler "github.com/adirkuhn/commerceos/infrastructure/handlers/integrations"
)

type stubBolVariantOverrides struct {
	list  []channelsDomain.BolVariantOverride
	saved *channelsDomain.BolVariantOverride
	err   error
	in    appchannels.SaveBolVariantOverrideInput
}

func (s *stubBolVariantOverrides) List(context.Context, string, string) ([]channelsDomain.BolVariantOverride, error) {
	return s.list, s.err
}
func (s *stubBolVariantOverrides) Save(_ context.Context, in appchannels.SaveBolVariantOverrideInput) (*channelsDomain.BolVariantOverride, error) {
	s.in = in
	return s.saved, s.err
}

func bolVariantRouter(push *stubPushProductToBol, uc *stubBolVariantOverrides) *gin.Engine {
	h := newBolTestHandler(&stubConnectBol{}, push, &stubGetBolProductOverride{}, &stubUpsertBolProductOverride{}, &stubGetBolProductContent{}, &stubUpsertBolProductContent{}, &stubGetBolCommission{}, &stubListBolEconomicOperators{})
	h.WithBolVariantOverrides(uc)
	r := gin.New()
	integrationshandler.RegisterRoutes(r.Group("/api/v1"), h)
	return r
}

func TestBolVariantOverridesHandler_listAndSave(t *testing.T) {
	ean := "4006381333931"
	uc := &stubBolVariantOverrides{
		list:  []channelsDomain.BolVariantOverride{{VariantID: "var-1", ConnectionID: "conn-1", EANOverride: &ean}},
		saved: &channelsDomain.BolVariantOverride{VariantID: "var-1", ConnectionID: "conn-1", EANOverride: &ean},
	}
	r := bolVariantRouter(&stubPushProductToBol{}, uc)

	w := doRequest(r, http.MethodGet, "/api/v1/integrations/connections/conn-1/bol-overrides/prod-1/variants", nil)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"ean_override":"4006381333931"`)

	w = doRequest(r, http.MethodPut, "/api/v1/integrations/connections/conn-1/bol-overrides/prod-1/variants/var-1", map[string]any{
		"ean_override": ean, "custom_price_minor_units": 2499,
	})
	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "prod-1", uc.in.ProductID)
	assert.Equal(t, "var-1", uc.in.VariantID)
	assert.Equal(t, int64(2499), *uc.in.CustomPriceMinorUnits)
}

func TestBolVariantOverridesHandler_removedAndRefused(t *testing.T) {
	r := bolVariantRouter(&stubPushProductToBol{}, &stubBolVariantOverrides{})
	w := doRequest(r, http.MethodPut, "/api/v1/integrations/connections/conn-1/bol-overrides/prod-1/variants/var-1", map[string]any{})
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"data":null`)

	r = bolVariantRouter(&stubPushProductToBol{}, &stubBolVariantOverrides{err: pmsDomain.ErrVariantNotFound})
	w = doRequest(r, http.MethodPut, "/api/v1/integrations/connections/conn-1/bol-overrides/prod-1/variants/var-9", map[string]any{"name_override": "x"})
	assert.Equal(t, http.StatusNotFound, w.Code)
}

func TestPushProductToBolHandler_namesTheVariantsThatFailed(t *testing.T) {
	push := &stubPushProductToBol{err: fmt.Errorf("%w: %s", channelsDomain.ErrBolVariantsFailed, "CARNE-250: missing EAN")}
	r := bolVariantRouter(push, &stubBolVariantOverrides{})

	w := doRequest(r, http.MethodPost, "/api/v1/integrations/connections/conn-1/push-product-bol", map[string]string{"product_id": "prod-1"})

	require.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Contains(t, w.Body.String(), `"code":"BOL_VARIANTS_FAILED"`)
	assert.Contains(t, w.Body.String(), "CARNE-250: missing EAN")
}
