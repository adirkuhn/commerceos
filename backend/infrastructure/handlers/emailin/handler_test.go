package emailin_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	genemailin "github.com/adirkuhn/commerceos/api/emailin"
	"github.com/adirkuhn/commerceos/domain/emailin"
	emailinhandler "github.com/adirkuhn/commerceos/infrastructure/handlers/emailin"
)

type fakeSvc struct {
	ignored []emailin.IgnoredSender
	skipped []emailin.Skipped
	m       *emailin.Mailbox
	saved   emailin.Input
	tested  emailin.Input
	err     error
}

func (f *fakeSvc) Get(context.Context) (*emailin.Mailbox, error) {
	if f.err != nil {
		return nil, f.err
	}
	if f.m == nil {
		return nil, emailin.ErrNotFound
	}
	return f.m, nil
}
func (f *fakeSvc) Save(_ context.Context, in emailin.Input) (*emailin.Mailbox, error) {
	f.saved = in
	if f.err != nil {
		return nil, f.err
	}
	return &emailin.Mailbox{Enabled: in.Enabled, Host: in.Host, Port: in.Port, Security: in.Security, Username: in.Username,
		PasswordEncrypted: "enc", Folder: "INBOX", ProcessedFolder: in.ProcessedFolder}, nil
}
func (f *fakeSvc) Delete(context.Context) error { return f.err }
func (f *fakeSvc) Test(_ context.Context, in emailin.Input) error {
	f.tested = in
	return f.err
}

func (f *fakeSvc) IgnoredSenders(context.Context) ([]emailin.IgnoredSender, error) {
	return f.ignored, f.err
}
func (f *fakeSvc) IgnoreSender(_ context.Context, sender string) (*emailin.IgnoredSender, error) {
	if f.err != nil {
		return nil, f.err
	}
	norm, err := emailin.NormalizeSender(sender)
	if err != nil {
		return nil, err
	}
	s := emailin.IgnoredSender{ID: "s1", Sender: norm, CreatedAt: time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)}
	f.ignored = append(f.ignored, s)
	return &s, nil
}
func (f *fakeSvc) UnignoreSender(_ context.Context, id string) error {
	if id != "s1" {
		return emailin.ErrSenderNotFound
	}
	return f.err
}
func (f *fakeSvc) SkippedMails(context.Context) ([]emailin.Skipped, error) { return f.skipped, f.err }

func router(svc *fakeSvc) *gin.Engine {
	r := gin.New()
	genemailin.RegisterHandlers(r.Group("/api/v1"), emailinhandler.NewHandler(svc))
	return r
}

func do(r *gin.Engine, method, path string, body any) *httptest.ResponseRecorder {
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

var input = map[string]any{"enabled": true, "host": "imap.example.com", "port": 993, "security": "tls", "username": "docs@example.com", "password": "secret", "processed_folder": "Done"}

func TestSave_NeverReturnsThePassword(t *testing.T) {
	f := &fakeSvc{}
	w := do(router(f), http.MethodPut, "/api/v1/incoming-mailbox", input)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "secret", *f.saved.Password)
	assert.Equal(t, "Done", f.saved.ProcessedFolder)
	assert.NotContains(t, w.Body.String(), "secret")
	assert.NotContains(t, w.Body.String(), "enc")
	assert.Contains(t, w.Body.String(), `"has_password":true`)
}

func TestSave_LeavingThePasswordOutKeepsIt(t *testing.T) {
	f := &fakeSvc{}
	body := map[string]any{}
	for k, v := range input {
		body[k] = v
	}
	delete(body, "password")
	require.Equal(t, http.StatusOK, do(router(f), http.MethodPut, "/api/v1/incoming-mailbox", body).Code)
	assert.Nil(t, f.saved.Password)
}

func TestGet(t *testing.T) {
	at := time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)
	f := &fakeSvc{m: &emailin.Mailbox{Enabled: true, Host: "imap.example.com", Port: 993, Security: emailin.SecurityTLS,
		Username: "docs@example.com", PasswordEncrypted: "enc", Folder: "INBOX", Failures: 2, NextAttemptAt: &at, LastErrorCode: "EMAIL_IN_LOGIN_FAILED"}}

	w := do(router(f), http.MethodGet, "/api/v1/incoming-mailbox", nil)

	require.Equal(t, http.StatusOK, w.Code)
	var body genemailin.MailboxResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	assert.Equal(t, 2, body.Data.Failures)
	assert.Equal(t, "EMAIL_IN_LOGIN_FAILED", body.Data.LastErrorCode)
	assert.True(t, body.Data.HasPassword)

	assert.Equal(t, http.StatusNotFound, do(router(&fakeSvc{}), http.MethodGet, "/api/v1/incoming-mailbox", nil).Code)
}

func TestErrors(t *testing.T) {
	cases := map[error]int{
		emailin.ErrForbidden:    http.StatusForbidden,
		emailin.ErrHostRequired: http.StatusUnprocessableEntity,
		emailin.ErrNotFound:     http.StatusNotFound,
		fmt.Errorf("boom"):      http.StatusInternalServerError,
	}
	for err, want := range cases {
		assert.Equal(t, want, do(router(&fakeSvc{err: err}), http.MethodPut, "/api/v1/incoming-mailbox", input).Code, err.Error())
	}
	assert.Equal(t, http.StatusNoContent, do(router(&fakeSvc{}), http.MethodDelete, "/api/v1/incoming-mailbox", nil).Code)
}

func TestTest_GivesTheServersReason(t *testing.T) {
	f := &fakeSvc{err: fmt.Errorf("testMailbox: %w", fmt.Errorf("%w: NO [AUTHENTICATIONFAILED] Invalid credentials", emailin.ErrLoginFailed))}

	w := do(router(f), http.MethodPost, "/api/v1/incoming-mailbox/test", input)

	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Contains(t, w.Body.String(), `"code":"EMAIL_IN_LOGIN_FAILED"`)
	assert.Contains(t, w.Body.String(), "Invalid credentials")

	ok := &fakeSvc{}
	assert.Equal(t, http.StatusNoContent, do(router(ok), http.MethodPost, "/api/v1/incoming-mailbox/test", input).Code)
	assert.Equal(t, "imap.example.com", ok.tested.Host)
}

func TestIgnoredSenders(t *testing.T) {
	f := &fakeSvc{}
	w := do(router(f), http.MethodPost, "/api/v1/incoming-mailbox/ignored-senders", map[string]any{"sender": "@Ads.example"})
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	var one genemailin.IgnoredSenderResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &one))
	assert.Equal(t, "ads.example", one.Data.Sender)
	assert.True(t, one.Data.Domain)

	w = do(router(f), http.MethodGet, "/api/v1/incoming-mailbox/ignored-senders", nil)
	require.Equal(t, http.StatusOK, w.Code)
	var list genemailin.IgnoredSenderListResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &list))
	require.Len(t, list.Data, 1)

	w = do(router(f), http.MethodPost, "/api/v1/incoming-mailbox/ignored-senders", map[string]any{"sender": "nonsense"})
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Contains(t, w.Body.String(), `"code":"EMAIL_IN_INVALID_SENDER"`)

	assert.Equal(t, http.StatusNoContent, do(router(f), http.MethodDelete, "/api/v1/incoming-mailbox/ignored-senders/s1", nil).Code)
	assert.Equal(t, http.StatusNotFound, do(router(f), http.MethodDelete, "/api/v1/incoming-mailbox/ignored-senders/s9", nil).Code)
	assert.Equal(t, http.StatusForbidden, do(router(&fakeSvc{err: emailin.ErrForbidden}), http.MethodGet, "/api/v1/incoming-mailbox/ignored-senders", nil).Code)
}

func TestSkippedMails(t *testing.T) {
	at := time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)
	f := &fakeSvc{skipped: []emailin.Skipped{{From: "Accounts <no-reply@accounts.example.org>", Subject: "Security alert", Reason: emailin.SkipNotABill, CreatedAt: at}}}

	w := do(router(f), http.MethodGet, "/api/v1/incoming-mailbox/skipped-mails", nil)

	require.Equal(t, http.StatusOK, w.Code)
	var body genemailin.SkippedMailListResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	require.Len(t, body.Data, 1)
	assert.Equal(t, genemailin.SkipReasonNotABill, body.Data[0].Reason)
	assert.Equal(t, at, body.Data[0].SkippedAt)
	assert.Nil(t, body.Data[0].ReceivedAt)
}
