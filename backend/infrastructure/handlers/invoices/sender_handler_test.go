package invoices_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/senders"
)

func TestSetInvoiceSenderIdentity(t *testing.T) {
	inv := issued()
	pick := "7b1e2c3d-4f5a-4b6c-8d7e-9f0a1b2c3d4e"
	inv.SenderIdentityID = &pick
	s := &stubService{inv: inv}

	w := serve(s, http.MethodPut, "/api/v1/invoices/inv-1/sender-identity", map[string]any{"sender_identity_id": pick})

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "inv-1", s.gotID)
	require.NotNil(t, s.gotLayout)
	assert.Equal(t, pick, *s.gotLayout)
	assert.Contains(t, w.Body.String(), `"sender_identity_id":"`+pick+`"`)

	w = serve(s, http.MethodPut, "/api/v1/invoices/inv-1/sender-identity", map[string]any{"sender_identity_id": nil})
	require.Equal(t, http.StatusOK, w.Code)
	assert.Nil(t, s.gotLayout, "back to its workflow's")
}

func TestSetInvoiceSenderIdentity_refused(t *testing.T) {
	for err, want := range map[error]int{
		senders.ErrFixed:    http.StatusConflict,
		senders.ErrArchived: http.StatusUnprocessableEntity,
		senders.ErrNotFound: http.StatusUnprocessableEntity,
	} {
		s := &stubService{inv: issued(), err: err}
		w := serve(s, http.MethodPut, "/api/v1/invoices/inv-1/sender-identity", map[string]any{"sender_identity_id": "7b1e2c3d-4f5a-4b6c-8d7e-9f0a1b2c3d4e"})
		assert.Equal(t, want, w.Code, err.Error())
	}
}
