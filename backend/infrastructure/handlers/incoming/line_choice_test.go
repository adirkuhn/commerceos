package incoming_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	genincoming "github.com/adirkuhn/commerceos/api/incoming"
	"github.com/adirkuhn/commerceos/domain/incoming"
)

func (f *fakeSvc) ChooseReadLines(_ context.Context, id string, useReading bool) (*incoming.Document, error) {
	switch id {
	case "booked":
		return nil, incoming.ErrNotDraft
	case "none":
		return nil, incoming.ErrNoLineChoice
	}
	f.choseReading = &useReading
	return f.doc(id)
}

func TestReading_ShowsTheLineChoice(t *testing.T) {
	f := newFake()
	f.choice = &incoming.LineChoice{
		Lines: []incoming.Line{
			{Description: "Paper", QuantityMilli: 2000, UnitPriceMinor: 1210, VATCodeID: ptr("p21"), VATRateBasisPoints: 2100},
			{Description: "Ink", QuantityMilli: 1000, UnitPriceMinor: 109, VATRateBasisPoints: 900},
		},
		PricesIncludeTax: true,
	}
	w := do(router(f), http.MethodGet, "/api/v1/incoming-documents/d1", nil)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var body genincoming.IncomingDocumentResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	c := body.Data.Reading.LineChoice
	require.NotNil(t, c)
	require.Len(t, c.Lines, 2)
	assert.Equal(t, "Paper", c.Lines[0].Description)
	assert.Equal(t, int64(2420), c.Lines[0].AmountMinor)
	assert.Equal(t, "p21", *c.Lines[0].VatCodeId)
	assert.True(t, c.PricesIncludeTax)
	assert.Equal(t, int64(2420+109), c.Totals.GrossMinor)
	assert.Equal(t, int64(420+9), c.Totals.VatMinor)
	assert.Len(t, c.Totals.ByRate, 2)
}

func TestReading_NoLineChoiceWhenNoneWaits(t *testing.T) {
	w := do(router(newFake()), http.MethodGet, "/api/v1/incoming-documents/d1", nil)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.NotContains(t, w.Body.String(), "line_choice")
}

func TestChooseReadLines(t *testing.T) {
	f := newFake()
	r := router(f)

	w := do(r, http.MethodPost, "/api/v1/incoming-documents/d1/read/lines", map[string]any{"use": "reading"})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"reading"`, "the document comes back with its reading")
	require.NotNil(t, f.choseReading)
	assert.True(t, *f.choseReading)

	w = do(r, http.MethodPost, "/api/v1/incoming-documents/d1/read/lines", map[string]any{"use": "mine"})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.False(t, *f.choseReading)

	assert.Equal(t, http.StatusUnprocessableEntity, do(r, http.MethodPost, "/api/v1/incoming-documents/d1/read/lines", map[string]any{"use": "both"}).Code)
	assert.Equal(t, http.StatusUnprocessableEntity, do(r, http.MethodPost, "/api/v1/incoming-documents/d1/read/lines", map[string]any{}).Code)
	w = do(r, http.MethodPost, "/api/v1/incoming-documents/none/read/lines", map[string]any{"use": "mine"})
	assert.Equal(t, http.StatusConflict, w.Code)
	assert.Contains(t, w.Body.String(), "INCOMING_NO_LINE_CHOICE")
	assert.Equal(t, http.StatusConflict, do(r, http.MethodPost, "/api/v1/incoming-documents/booked/read/lines", map[string]any{"use": "mine"}).Code)
}
