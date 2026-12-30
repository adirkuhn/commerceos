package messagecenter_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appmc "github.com/adirkuhn/commerceos/application/messagecenter"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
)

type stubLook struct {
	l        mcDomain.EmailLook
	gotIn    appmc.EmailLookUpdate
	gotBytes []byte
	err      error
}

func (s *stubLook) Get(context.Context) (mcDomain.EmailLook, error) { return s.l, s.err }
func (s *stubLook) Update(_ context.Context, in appmc.EmailLookUpdate) (mcDomain.EmailLook, error) {
	s.gotIn = in
	if s.err != nil {
		return mcDomain.EmailLook{}, s.err
	}
	s.l.Color = in.Color
	if in.RemoveLogo {
		s.l.LogoURL = ""
	}
	return s.l, nil
}
func (s *stubLook) UploadLogo(_ context.Context, file io.Reader) (mcDomain.EmailLook, error) {
	s.gotBytes, _ = io.ReadAll(file)
	if s.err != nil {
		return mcDomain.EmailLook{}, s.err
	}
	s.l.LogoURL = "https://cdn.example/logo.png"
	return s.l, nil
}

func uploadLogo(t *testing.T, h http.Handler, data []byte) *httptest.ResponseRecorder {
	t.Helper()
	field := "file"
	if data == nil {
		field = ""
	}
	body, ctype := multipartImage(t, field, data)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/email-look/logo", body)
	req.Header.Set("Content-Type", ctype)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

// #387: the shop's colour and logo for its built-in emails.
func TestEmailLookHandler(t *testing.T) {
	s := &stubLook{}
	r := newTestRouter(sentHandler(nil, nil, nil).WithEmailLook(s))

	w := doRequest(r, http.MethodGet, "/api/v1/email-look", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.JSONEq(t, `{"color":"","logo_url":"","brand_color":"#1f2937","brand_text_color":"#ffffff"}`, dataOf(t, w.Body.Bytes()))

	w = doRequest(r, http.MethodPut, "/api/v1/email-look", `{"color":"#ffd60a","remove_logo":false}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.JSONEq(t, `{"color":"#ffd60a","logo_url":"","brand_color":"#ffd60a","brand_text_color":"#111111"}`, dataOf(t, w.Body.Bytes()))

	w = uploadLogo(t, r, []byte("PNGDATA"))
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, []byte("PNGDATA"), s.gotBytes)
	assert.Contains(t, dataOf(t, w.Body.Bytes()), `"logo_url":"https://cdn.example/logo.png"`)

	w = doRequest(r, http.MethodPut, "/api/v1/email-look", `{"color":"#ffd60a","remove_logo":true}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.True(t, s.gotIn.RemoveLogo)

	w = doRequest(r, http.MethodPut, "/api/v1/email-look", `{"color":"#ffd60a","remove_logo":false,"logo_url":"https://evil.example/x.png"}`)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code, "a client never sets the logo's address")
	w = doRequest(r, http.MethodPut, "/api/v1/email-look", `{"remove_logo":false}`)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code, "leaving the colour out never clears it")
	w = doRequest(r, http.MethodPut, "/api/v1/email-look", `{"color":""}`)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code, "leaving the logo choice out never takes it away")
}

func TestEmailLookHandler_errors(t *testing.T) {
	for err, code := range map[error]string{
		mcDomain.ErrBrandColorInvalid: "EMAIL_LOOK_COLOR_INVALID", mcDomain.ErrLogoTypeUnsupported: "EMAIL_LOOK_LOGO_TYPE_UNSUPPORTED",
		mcDomain.ErrLogoTooLarge: "EMAIL_LOOK_LOGO_TOO_LARGE",
	} {
		r := newTestRouter(sentHandler(nil, nil, nil).WithEmailLook(&stubLook{err: err}))
		w := doRequest(r, http.MethodPut, "/api/v1/email-look", `{"color":"red","remove_logo":false}`)
		assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
		assert.Contains(t, w.Body.String(), `"code":"`+code+`"`)
		w = uploadLogo(t, r, []byte("x"))
		assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	}
	r := newTestRouter(sentHandler(nil, nil, nil).WithEmailLook(&stubLook{}))
	w := uploadLogo(t, r, nil)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Contains(t, w.Body.String(), `"code":"FILE_REQUIRED"`)

	r = newTestRouter(sentHandler(nil, nil, nil).WithEmailLook(&stubLook{err: errors.New("db down")}))
	w = doRequest(r, http.MethodGet, "/api/v1/email-look", "")
	assert.Equal(t, http.StatusInternalServerError, w.Code)
}

// The email look settings preview a colour before it is saved.
func TestPreviewMessageTemplateHandler_passesTheColourBeingTried(t *testing.T) {
	preview := &stubPreview{out: &appmc.PreviewTemplate{HTML: "<p>x</p>"}}
	h := newHandler(nil, nil, nil, nil, nil, nil, nil, nil).WithTemplateTools(preview, &stubUploadImage{})
	w := doRequest(newTestRouter(h), http.MethodPost, "/api/v1/message-templates/preview",
		`{"trigger_subject":"shipping.shipment.stage_reached","body":"x","brand_color":"#ffd60a"}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "#ffd60a", preview.got.BrandColor)

	preview.err = mcDomain.ErrBrandColorInvalid
	w = doRequest(newTestRouter(h), http.MethodPost, "/api/v1/message-templates/preview",
		`{"trigger_subject":"shipping.shipment.stage_reached","body":"x","brand_color":"red"}`)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Contains(t, w.Body.String(), `"code":"EMAIL_LOOK_COLOR_INVALID"`)
}
