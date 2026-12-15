package customers_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	gencustomers "github.com/adirkuhn/commerceos/api/customers"
	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	"github.com/adirkuhn/commerceos/domain/parties"
	customerhandler "github.com/adirkuhn/commerceos/infrastructure/handlers/customers"
)

type stubDedupe struct {
	pairs []parties.Pair
	err   error
	kind  parties.Kind
	keep  string
	drop  string
}

func (s *stubDedupe) Duplicates(_ context.Context, kind parties.Kind) ([]parties.Pair, error) {
	s.kind = kind
	return s.pairs, s.err
}
func (s *stubDedupe) MergeCustomers(_ context.Context, keepID, dropID string) error {
	s.keep, s.drop = keepID, dropID
	return s.err
}

func dedupeRouter(d *stubDedupe) *gin.Engine {
	get := &stubGetCustomer{out: &customersDomain.Customer{ID: "keep-1", FirstName: "Jan"}}
	h := customerhandler.NewHandler(&stubListCustomers{}, &stubCreateCustomer{}, &stubUpdateCustomer{}, &stubDeleteCustomer{},
		&stubListCustomerWhatsAppMessages{}, get).WithDedupe(d)
	r := gin.New()
	gencustomers.RegisterHandlers(r.Group("/api/v1"), h)
	return r
}

func TestListCustomerDuplicates(t *testing.T) {
	d := &stubDedupe{pairs: []parties.Pair{{
		Keep: parties.Party{ID: "keep-1", Keys: parties.Keys{Name: "Jan", Email: "jan@voorbeeld.nl"}, CreatedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			Origins: []parties.Origin{{Source: parties.SourceBookkeepingImport, ConnectionID: "a"}, {Source: parties.SourceBookkeepingImport, ConnectionID: "b"}}},
		Drop:    parties.Party{ID: "drop-1", Keys: parties.Keys{Name: "J.", Email: "jan@voorbeeld.nl"}},
		Reasons: []parties.Reason{parties.ByEmail}, Strong: true,
	}}}
	w := doRequest(dedupeRouter(d), http.MethodGet, "/api/v1/customers/duplicates", nil)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, parties.Customer, d.kind)
	var body gencustomers.CustomerDuplicateListResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	require.Len(t, *body.Data, 1)
	p := (*body.Data)[0]
	assert.Equal(t, "keep-1", p.Keep.Id)
	assert.Equal(t, []string{"bookkeeping_import"}, p.Keep.Sources, "each source once")
	assert.Equal(t, []string{}, p.Drop.Sources)
	assert.Equal(t, []gencustomers.PartyReason{"email"}, p.Reasons)
	assert.True(t, p.Strong)
}

func TestMergeCustomers(t *testing.T) {
	d := &stubDedupe{}
	w := doRequest(dedupeRouter(d), http.MethodPost, "/api/v1/customers/keep-1/merge", map[string]any{"duplicate_id": "drop-1"})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "keep-1", d.keep)
	assert.Equal(t, "drop-1", d.drop)
	assert.Contains(t, w.Body.String(), `"id":"keep-1"`)
}

func TestMergeCustomers_errors(t *testing.T) {
	cases := []struct {
		err    error
		status int
		code   string
	}{
		{parties.ErrMergeLocked, http.StatusConflict, "PARTY_MERGE_LOCKED"},
		{parties.ErrMergeManual, http.StatusConflict, "PARTY_MERGE_MANUAL_BOOKINGS"},
		{parties.ErrMergeSame, http.StatusUnprocessableEntity, "PARTY_MERGE_SAME"},
		{customersDomain.ErrCustomerNotFound, http.StatusNotFound, "CUSTOMER_NOT_FOUND"},
	}
	for _, c := range cases {
		t.Run(c.code, func(t *testing.T) {
			w := doRequest(dedupeRouter(&stubDedupe{err: c.err}), http.MethodPost, "/api/v1/customers/keep-1/merge", map[string]any{"duplicate_id": "drop-1"})
			assert.Equal(t, c.status, w.Code)
			assert.Contains(t, w.Body.String(), c.code)
		})
	}
	w := doRequest(dedupeRouter(&stubDedupe{}), http.MethodPost, "/api/v1/customers/keep-1/merge", map[string]any{})
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code, "duplicate_id is required")
}
