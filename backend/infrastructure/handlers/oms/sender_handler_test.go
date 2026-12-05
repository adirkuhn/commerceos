package oms_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/senders"
)

type stubSender struct {
	gotID   string
	gotPick *string
	err     error
}

var testSender = &stubSender{}

func (s *stubSender) Execute(_ context.Context, id string, identityID *string) error {
	s.gotID, s.gotPick = id, identityID
	return s.err
}

func TestSetSalesOrderSenderIdentity(t *testing.T) {
	*testSender = stubSender{}
	t.Cleanup(func() { *testSender = stubSender{} })

	w := draftsRouterDo(t, http.MethodPut, "/api/v1/sales-orders/so-1/sender-identity", `{"sender_identity_id":"7b1e2c3d-4f5a-4b6c-8d7e-9f0a1b2c3d4e"}`)

	require.Equal(t, http.StatusNoContent, w.Code, w.Body.String())
	assert.Equal(t, "so-1", testSender.gotID)
	require.NotNil(t, testSender.gotPick)
	assert.Equal(t, "7b1e2c3d-4f5a-4b6c-8d7e-9f0a1b2c3d4e", *testSender.gotPick)

	w = draftsRouterDo(t, http.MethodPut, "/api/v1/sales-orders/so-1/sender-identity", `{"sender_identity_id":null}`)
	require.Equal(t, http.StatusNoContent, w.Code)
	assert.Nil(t, testSender.gotPick)

	testSender.err = senders.ErrArchived
	w = draftsRouterDo(t, http.MethodPut, "/api/v1/sales-orders/so-1/sender-identity", `{"sender_identity_id":null}`)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Contains(t, w.Body.String(), "SENDER_IDENTITY_ARCHIVED")
}
