package quotes_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/senders"
)

func TestSetQuoteSenderIdentity(t *testing.T) {
	out := sample()
	pick := "7b1e2c3d-4f5a-4b6c-8d7e-9f0a1b2c3d4e"
	out.SenderIdentityID = &pick
	s := &stubs{out: out}

	w := do(t, newRouter(t, s), http.MethodPut, "/api/v1/quotes/"+quoteID+"/sender-identity", `{"sender_identity_id":"`+pick+`"}`, true)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, quoteID, s.gotID)
	assert.Equal(t, &pick, s.gotPick)
	assert.Contains(t, w.Body.String(), `"sender_identity_id":"`+pick+`"`)

	w = do(t, newRouter(t, s), http.MethodPut, "/api/v1/quotes/"+quoteID+"/sender-identity", `{"sender_identity_id":null}`, true)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Nil(t, s.gotPick)
}

func TestSetQuoteSenderIdentity_refused(t *testing.T) {
	body := `{"sender_identity_id":"7b1e2c3d-4f5a-4b6c-8d7e-9f0a1b2c3d4e"}`
	for err, want := range map[error]int{senders.ErrFixed: http.StatusConflict, senders.ErrArchived: http.StatusUnprocessableEntity} {
		w := do(t, newRouter(t, &stubs{err: err}), http.MethodPut, "/api/v1/quotes/"+quoteID+"/sender-identity", body, true)
		assert.Equal(t, want, w.Code, err.Error())
	}
}
