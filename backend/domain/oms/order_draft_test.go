package oms_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/oms"
)

var draftNow = time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)

func TestNewOrderDraft(t *testing.T) {
	d, err := oms.NewOrderDraft("t-1", "user-1", json.RawMessage(`{"warehouse_id":""}`), draftNow)

	require.NoError(t, err)
	assert.Equal(t, "t-1", d.TenantID)
	assert.Equal(t, "user-1", d.CreatedBy)
	assert.Equal(t, draftNow, d.CreatedAt)
	assert.Equal(t, draftNow, d.UpdatedAt)
	assert.JSONEq(t, `{"warehouse_id":""}`, string(d.Content))
}

func TestNewOrderDraft_contentMustBeAnObject(t *testing.T) {
	for _, bad := range []string{``, `[]`, `"x"`, `null`, `{"a":`, `{"a":1} {}`} {
		_, err := oms.NewOrderDraft("t-1", "u", json.RawMessage(bad), draftNow)
		assert.ErrorIs(t, err, oms.ErrDraftContent, bad)
	}
}

func TestNewOrderDraft_contentHasALimit(t *testing.T) {
	big := `{"customer_note":"` + strings.Repeat("x", oms.MaxDraftBytes) + `"}`

	_, err := oms.NewOrderDraft("t-1", "u", json.RawMessage(big), draftNow)

	assert.ErrorIs(t, err, oms.ErrDraftTooLarge)
}

func TestOrderDraft_Revise(t *testing.T) {
	d, err := oms.NewOrderDraft("t-1", "u", json.RawMessage(`{}`), draftNow)
	require.NoError(t, err)

	require.NoError(t, d.Revise(json.RawMessage(`{"customer_note":"call first"}`), draftNow.Add(time.Minute)))
	assert.Equal(t, draftNow.Add(time.Minute), d.UpdatedAt)
	assert.Equal(t, draftNow, d.CreatedAt)

	assert.ErrorIs(t, d.Revise(json.RawMessage(`[]`), draftNow), oms.ErrDraftContent)
	assert.JSONEq(t, `{"customer_note":"call first"}`, string(d.Content), "a refused revision changes nothing")
}

func TestOrderDraft_Summary(t *testing.T) {
	cases := map[string]struct {
		content string
		want    oms.OrderDraftSummary
	}{
		"empty": {`{}`, oms.OrderDraftSummary{}},
		"company first": {`{"billing":{"company":"Example Shop B.V.","first_name":"Jan","last_name":"Voorbeeld"},
			"currency_code":"EUR","total_minor_units":12100,"line_items":[{},{}]}`,
			oms.OrderDraftSummary{CustomerName: "Example Shop B.V.", CurrencyCode: "EUR", TotalMinorUnits: 12100, LineCount: 2}},
		"person":                {`{"billing":{"first_name":"Jan","last_name":"Voorbeeld"}}`, oms.OrderDraftSummary{CustomerName: "Jan Voorbeeld"}},
		"email only":            {`{"billing":{"email":"jan@example.com"}}`, oms.OrderDraftSummary{CustomerName: "jan@example.com"}},
		"odd types are ignored": {`{"billing":"x","total_minor_units":"12","line_items":{}}`, oms.OrderDraftSummary{}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			d, err := oms.NewOrderDraft("t-1", "u", json.RawMessage(tc.content), draftNow)
			require.NoError(t, err)
			assert.Equal(t, tc.want, d.Summary())
		})
	}
}
