package incoming_test

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	genincoming "github.com/adirkuhn/commerceos/api/incoming"
	appincoming "github.com/adirkuhn/commerceos/application/incoming"
	"github.com/adirkuhn/commerceos/domain/incoming"
)

func TestGetIncomingDocument_SaysWhichMailItCameWith(t *testing.T) {
	f := newFake()
	d := f.docs["d1"]
	at := time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)
	d.Email = &incoming.Email{ID: "m1", From: "Jan Voorbeeld <jan@example.com>", Subject: "Invoice 17", ReceivedAt: &at}
	f.docs["d1"] = d

	w := do(router(f), http.MethodGet, "/api/v1/incoming-documents/d1", nil)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var body genincoming.IncomingDocumentResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	require.NotNil(t, body.Data.Email)
	assert.Equal(t, "Invoice 17", body.Data.Email.Subject)
	assert.Equal(t, at, *body.Data.Email.ReceivedAt)
	assert.NotContains(t, w.Body.String(), `"m1"`, "the mail's own id is not needed")
}

func TestGetIncomingDocument_UploadHasNoMail(t *testing.T) {
	w := do(router(newFake()), http.MethodGet, "/api/v1/incoming-documents/d1", nil)
	require.Equal(t, http.StatusOK, w.Code)
	assert.NotContains(t, w.Body.String(), `"email"`)
}

func TestIgnoreIncomingSender(t *testing.T) {
	f := newFake()
	w := do(router(f), http.MethodPost, "/api/v1/incoming-documents/d1/ignore-sender", nil)
	require.Equal(t, http.StatusNoContent, w.Code, w.Body.String())
	assert.Equal(t, []string{"d1"}, f.deleted)

	w = do(router(f), http.MethodPost, "/api/v1/incoming-documents/booked/ignore-sender", nil)
	assert.Equal(t, http.StatusConflict, w.Code)
	assert.Contains(t, w.Body.String(), "INCOMING_NOT_DRAFT")
	w = do(router(f), http.MethodPost, "/api/v1/incoming-documents/uploaded/ignore-sender", nil)
	assert.Equal(t, http.StatusConflict, w.Code)
	assert.Contains(t, w.Body.String(), "INCOMING_NOT_MAILED")
	w = do(router(f), http.MethodPost, "/api/v1/incoming-documents/nope/ignore-sender", nil)
	assert.Equal(t, http.StatusNotFound, w.Code)
	assert.Equal(t, []string{"d1"}, f.deleted)
}

func TestAttachment_DownloadsWithTheNameGiven(t *testing.T) {
	f := newFake()
	f.file = &appincoming.File{Name: "Paper Shop F-17.pdf", ContentType: "application/pdf", Data: []byte("%PDF")}
	w := do(router(f), http.MethodGet, "/api/v1/incoming-documents/d1/attachments/a1", nil)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, `inline; filename="Paper Shop F-17.pdf"`, w.Header().Get("Content-Disposition"))
}
