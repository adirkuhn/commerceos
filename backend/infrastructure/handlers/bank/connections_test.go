package bank_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appbanking "github.com/adirkuhn/commerceos/application/banking"
	"github.com/adirkuhn/commerceos/domain/bankfeed"
	"github.com/adirkuhn/commerceos/domain/banking"
)

// The fake's connection side: off unless f.feedsOn.

func (f *fakeSvc) Availability(context.Context) (appbanking.Availability, error) {
	return appbanking.Availability{Enabled: f.feedsOn, EnableBanking: f.feedsOn, Revolut: f.feedsOn}, nil
}

// The fake's settings side.

func (f *fakeSvc) settingsView() *appbanking.SettingsView {
	v := &appbanking.SettingsView{Enabled: f.feedsOn, EnableBankingAppID: f.appID, RedirectURL: "https://app.example.com/bank/connections/callback",
		EnableBankingOffered: true, RevolutOffered: true, CleanupAfterDays: f.cleanup}
	if f.keyPEM != "" {
		at := day
		v.KeySetAt, v.KeyFingerprint = &at, "ab:cd"
	}
	return v
}

func (f *fakeSvc) ConnectionSettings(context.Context) (*appbanking.SettingsView, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.settingsView(), nil
}

func (f *fakeSvc) UpdateConnectionSettings(_ context.Context, enabled bool, appID string, cleanupDays int) (*appbanking.SettingsView, error) {
	if f.err != nil {
		return nil, f.err
	}
	if appID == "bad" {
		return nil, banking.ErrConnectionAppID
	}
	if cleanupDays < 1 {
		return nil, banking.ErrConnectionCleanupDays
	}
	f.feedsOn, f.appID, f.cleanup = enabled, appID, cleanupDays
	return f.settingsView(), nil
}

func (f *fakeSvc) SetEnableBankingKey(_ context.Context, key string) (*appbanking.SettingsView, error) {
	if f.err != nil {
		return nil, f.err
	}
	if key == "bad" {
		return nil, banking.ErrConnectionKeyInvalid
	}
	f.keyPEM = key
	return f.settingsView(), nil
}

func (f *fakeSvc) UpdateRevolutDrafts(_ context.Context, offered bool, accountID string) (*appbanking.SettingsView, error) {
	if accountID == "not-revolut" {
		return nil, banking.ErrBatchRevolutAccount
	}
	v := f.settingsView()
	v.RevolutDrafts, v.RevolutDraftsAccountID, v.RevolutDraftsOffered = offered, accountID, true
	return v, nil
}

func (f *fakeSvc) RemoveEnableBankingKey(context.Context) (*appbanking.SettingsView, error) {
	if f.err != nil {
		return nil, f.err
	}
	f.keyPEM = ""
	return f.settingsView(), nil
}

func (f *fakeSvc) CheckEnableBanking(context.Context) error {
	if f.err != nil {
		return f.err
	}
	if f.keyPEM == "" {
		return banking.ErrConnectionNotSetUp
	}
	return nil
}

func (f *fakeSvc) off() error {
	if !f.feedsOn {
		return banking.ErrConnectionsOff
	}
	return f.err
}

func (f *fakeSvc) ListConnections(context.Context) ([]banking.Connection, error) {
	if !f.feedsOn {
		return nil, nil
	}
	end := day.AddDate(0, 0, 180)
	return []banking.Connection{{ID: "conn-1", Provider: banking.FeedEnableBanking, BankName: "Example Bank", Country: "NL",
		SessionID: "secret-session", ValidUntil: &end, Accounts: []banking.LinkedAccount{{AccountID: "acc-1", ExternalID: "ext"}}}}, nil
}

func (f *fakeSvc) Banks(_ context.Context, country string) ([]bankfeed.Bank, error) {
	if err := f.off(); err != nil {
		return nil, err
	}
	return []bankfeed.Bank{{Name: "Example Bank", Country: country, MaxConsent: 180 * 24 * time.Hour}}, nil
}

func (f *fakeSvc) StartConsent(_ context.Context, country, bankName, _ string) (string, error) {
	if err := f.off(); err != nil {
		return "", err
	}
	return "https://bank.example.com/auth", nil
}

func (f *fakeSvc) CompleteConsent(_ context.Context, state, _ string) (*banking.Connection, error) {
	if err := f.off(); err != nil {
		return nil, err
	}
	if state != "good" {
		return nil, banking.ErrConnectionStateUnknown
	}
	return &banking.Connection{ID: "conn-1", Provider: banking.FeedEnableBanking, BankName: "Example Bank", SessionID: "s"}, nil
}

func (f *fakeSvc) ConnectKey(_ context.Context, key string) (*banking.Connection, error) {
	if err := f.off(); err != nil {
		return nil, err
	}
	return &banking.Connection{ID: "conn-2", Provider: banking.FeedRevolut, BankName: "Revolut Business", KeyEncrypted: "sealed-" + key}, nil
}

func (f *fakeSvc) ReplaceKey(ctx context.Context, _, key string) (*banking.Connection, error) {
	return f.ConnectKey(ctx, key)
}

const fakePublicKey = "-----BEGIN PUBLIC KEY-----\nMCowBQYDK2VwAyEAexample\n-----END PUBLIC KEY-----\n"

func (f *fakeSvc) GenerateSigningKey(_ context.Context, id string) (*banking.Connection, error) {
	if err := f.off(); err != nil {
		return nil, err
	}
	if id == "" {
		id = "conn-3"
	} else if id != "conn-2" {
		return nil, banking.ErrConnectionNotFound
	}
	return &banking.Connection{ID: id, Provider: banking.FeedRevolut, BankName: "Revolut Business", SigningKeyEncrypted: "sealed-private"}, nil
}

func (f *fakeSvc) RemoveSigningKey(_ context.Context, id string) (*banking.Connection, error) {
	if err := f.off(); err != nil {
		return nil, err
	}
	if id != "conn-2" {
		return nil, banking.ErrConnectionKeyRequired
	}
	return &banking.Connection{ID: id, Provider: banking.FeedRevolut, BankName: "Revolut Business", KeyEncrypted: "sealed"}, nil
}

func (f *fakeSvc) SigningPublicKey(c banking.Connection) string {
	if c.SigningKeyEncrypted == "" {
		return ""
	}
	return fakePublicKey
}

func (f *fakeSvc) Disconnect(_ context.Context, id string) error {
	if id != "conn-1" {
		return banking.ErrConnectionNotFound
	}
	return f.err
}

func (f *fakeSvc) UnlinkAccount(context.Context, string, string) error { return f.err }

var lastChosen []string

func (f *fakeSvc) ChooseAccounts(_ context.Context, id string, ids []string, _ bool) (*banking.Connection, error) {
	if id != "conn-1" {
		return nil, banking.ErrConnectionNotFound
	}
	for _, x := range ids {
		if x != "ext-1" {
			return nil, banking.ErrConnectionNotOffered
		}
	}
	lastChosen = ids
	return &banking.Connection{ID: id, Provider: banking.FeedEnableBanking, SessionID: "s", BankName: "Example Bank", Country: "NL",
		Accounts: []banking.LinkedAccount{{AccountID: "acc-1", ExternalID: "ext-1"}}}, nil
}

func (f *fakeSvc) SyncNow(context.Context, string) (*appbanking.SyncResult, error) {
	if err := f.off(); err != nil {
		return nil, err
	}
	return &appbanking.SyncResult{Added: 3, Skipped: 1}, nil
}

func errorCode(t *testing.T, body []byte) string {
	t.Helper()
	var out struct {
		Error struct{ Code string } `json:"error"`
	}
	require.NoError(t, json.Unmarshal(body, &out))
	return out.Error.Code
}

func TestConnections_OffSwitch(t *testing.T) {
	r := router(newFake())

	w := do(t, r, http.MethodGet, "/api/v1/bank-connections", "")
	require.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"data":{"availability":{"enabled":false,"enable_banking":false,"revolut":false},"connections":[]}}`, w.Body.String())

	for _, c := range []struct{ method, path, body string }{
		{http.MethodGet, "/api/v1/bank-connections/banks?country=NL", ""},
		{http.MethodPost, "/api/v1/bank-connections/consents", `{"country":"NL","bank":"Example Bank"}`},
		{http.MethodPost, "/api/v1/bank-connections/keys", `{"key":"k"}`},
		{http.MethodPost, "/api/v1/bank-connections/conn-1/sync", ""},
	} {
		w := do(t, r, c.method, c.path, c.body)
		assert.Equal(t, http.StatusUnprocessableEntity, w.Code, c.path)
		assert.Equal(t, "BANK_CONNECTIONS_OFF", errorCode(t, w.Body.Bytes()), c.path)
	}
}

func TestConnections_ListNeverShowsSecrets(t *testing.T) {
	f := newFake()
	f.feedsOn = true

	w := do(t, router(f), http.MethodGet, "/api/v1/bank-connections", "")

	require.Equal(t, http.StatusOK, w.Code)
	assert.NotContains(t, w.Body.String(), "secret-session")
	assert.NotContains(t, w.Body.String(), "ext\"", "the bank's own account id stays inside")
	var out struct {
		Data struct {
			Availability struct{ Enabled bool }
			Connections  []struct {
				ID       string `json:"id"`
				Status   string `json:"status"`
				Accounts []struct {
					AccountID string `json:"account_id"`
				} `json:"accounts"`
			} `json:"connections"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &out))
	assert.True(t, out.Data.Availability.Enabled)
	require.Len(t, out.Data.Connections, 1)
	assert.Equal(t, "linked", out.Data.Connections[0].Status)
	assert.Equal(t, "acc-1", out.Data.Connections[0].Accounts[0].AccountID)
}

func TestConnections_ConnectFlow(t *testing.T) {
	f := newFake()
	f.feedsOn = true
	r := router(f)

	w := do(t, r, http.MethodGet, "/api/v1/bank-connections/banks?country=NL", "")
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"max_consent_days":180`)

	w = do(t, r, http.MethodPost, "/api/v1/bank-connections/consents", `{"country":"NL","bank":"Example Bank"}`)
	require.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"data":{"url":"https://bank.example.com/auth"}}`, w.Body.String())

	w = do(t, r, http.MethodPost, "/api/v1/bank-connections/consents/complete", `{"state":"bad","code":"c"}`)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Equal(t, "BANK_CONNECTION_STATE_UNKNOWN", errorCode(t, w.Body.Bytes()))

	w = do(t, r, http.MethodPost, "/api/v1/bank-connections/consents/complete", `{"state":"good","code":"c"}`)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"status":"no_accounts"`)

	w = do(t, r, http.MethodPost, "/api/v1/bank-connections/keys", `{"key":"read-only"}`)
	require.Equal(t, http.StatusCreated, w.Code)
	assert.NotContains(t, w.Body.String(), "read-only")

	w = do(t, r, http.MethodPost, "/api/v1/bank-connections/conn-1/sync", "")
	require.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"data":{"added":3,"skipped":1,"adopted":0}}`, w.Body.String())

	assert.Equal(t, http.StatusNoContent, do(t, r, http.MethodDelete, "/api/v1/bank-connections/conn-1", "").Code)
	assert.Equal(t, http.StatusNotFound, do(t, r, http.MethodDelete, "/api/v1/bank-connections/nope", "").Code)
	assert.Equal(t, http.StatusNoContent, do(t, r, http.MethodDelete, "/api/v1/bank-connections/conn-1/accounts/acc-1", "").Code)

	w = do(t, r, http.MethodPost, "/api/v1/bank-connections/conn-1/accounts", `{"external_ids":["ext-1"]}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, []string{"ext-1"}, lastChosen)
	assert.Contains(t, w.Body.String(), `"offers":[]`)
	w = do(t, r, http.MethodPost, "/api/v1/bank-connections/conn-1/accounts", `{"external_ids":["other"]}`)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Equal(t, "BANK_CONNECTION_NOT_OFFERED", errorCode(t, w.Body.Bytes()))
}

func TestConnections_SigningKeyFlow(t *testing.T) {
	f := newFake()
	f.feedsOn = true
	r := router(f)

	w := do(t, r, http.MethodPost, "/api/v1/bank-connections/signing-keys", "")
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	var out struct {
		Data struct {
			ID               string `json:"id"`
			Status           string `json:"status"`
			SigningPublicKey string `json:"signing_public_key"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &out))
	assert.Equal(t, "conn-3", out.Data.ID)
	assert.Equal(t, "pending", out.Data.Status, "it waits for the API key")
	assert.Equal(t, fakePublicKey, out.Data.SigningPublicKey)
	assert.NotContains(t, w.Body.String(), "sealed-private")

	w = do(t, r, http.MethodPut, "/api/v1/bank-connections/conn-2/signing-key", "")
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), "BEGIN PUBLIC KEY")
	assert.Equal(t, http.StatusNotFound, do(t, r, http.MethodPut, "/api/v1/bank-connections/nope/signing-key", "").Code)

	w = do(t, r, http.MethodDelete, "/api/v1/bank-connections/conn-2/signing-key", "")
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"signing_public_key":""`)
	w = do(t, r, http.MethodDelete, "/api/v1/bank-connections/conn-3/signing-key", "")
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Equal(t, "BANK_CONNECTION_KEY_REQUIRED", errorCode(t, w.Body.Bytes()))

	f.err = banking.ErrConnectionForbidden
	assert.Equal(t, http.StatusForbidden, do(t, r, http.MethodPost, "/api/v1/bank-connections/signing-keys", "").Code)
}

func TestConnections_SayWhyRevolutRefusedTheKey(t *testing.T) {
	f := newFake()
	f.feedsOn = true
	for _, e := range []error{banking.ErrConnectionKeyRejected, banking.ErrConnectionPermission, banking.ErrConnectionSignature,
		banking.ErrConnectionIPNotAllowed, banking.ErrConnectionClock} {
		f.err = e
		w := do(t, router(f), http.MethodPost, "/api/v1/bank-connections/keys", `{"key":"k"}`)
		assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
		assert.Equal(t, e.(interface{ Code() string }).Code(), errorCode(t, w.Body.Bytes()))
	}
}

func TestConnections_MembersAreRefused(t *testing.T) {
	f := newFake()
	f.feedsOn = true
	f.err = banking.ErrConnectionForbidden

	w := do(t, router(f), http.MethodPost, "/api/v1/bank-connections/keys", `{"key":"k"}`)

	assert.Equal(t, http.StatusForbidden, w.Code)
	assert.Equal(t, "BANK_CONNECTION_FORBIDDEN", errorCode(t, w.Body.Bytes()))
}

func TestConnectionSettings_SetUpFromTheScreen(t *testing.T) {
	f := newFake()
	r := router(f)

	w := do(t, r, http.MethodGet, "/api/v1/bank-connection-settings", "")
	require.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"data":{"enabled":false,"enable_banking_app_id":"","key_set_at":null,"key_fingerprint":"",
		"redirect_url":"https://app.example.com/bank/connections/callback","enable_banking_offered":true,"revolut_offered":true,"cleanup_after_days":30,
		"revolut_drafts":false,"revolut_drafts_account_id":"","revolut_drafts_offered":false}}`, w.Body.String())

	w = do(t, r, http.MethodPost, "/api/v1/bank-connection-settings/check", "")
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Equal(t, "BANK_CONNECTION_NOT_SET_UP", errorCode(t, w.Body.Bytes()))

	w = do(t, r, http.MethodPut, "/api/v1/bank-connection-settings", `{"enabled":true,"enable_banking_app_id":"app-1","cleanup_after_days":14}`)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"enabled":true`)
	assert.Contains(t, w.Body.String(), `"cleanup_after_days":14`)

	w = do(t, r, http.MethodPut, "/api/v1/bank-connection-settings/key", `{"key":"-----BEGIN PRIVATE KEY-----"}`)
	require.Equal(t, http.StatusOK, w.Code)
	assert.NotContains(t, w.Body.String(), "BEGIN", "the key is never returned")
	assert.Contains(t, w.Body.String(), `"key_fingerprint":"ab:cd"`)

	assert.Equal(t, http.StatusNoContent, do(t, r, http.MethodPost, "/api/v1/bank-connection-settings/check", "").Code)

	w = do(t, r, http.MethodDelete, "/api/v1/bank-connection-settings/key", "")
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"key_set_at":null`)
}

func TestConnectionSettings_Refused(t *testing.T) {
	r := router(newFake())

	w := do(t, r, http.MethodPut, "/api/v1/bank-connection-settings", `{"enabled":true,"enable_banking_app_id":"bad","cleanup_after_days":30}`)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Equal(t, "BANK_CONNECTION_INVALID_APP_ID", errorCode(t, w.Body.Bytes()))

	w = do(t, r, http.MethodPut, "/api/v1/bank-connection-settings/key", `{"key":"bad"}`)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Equal(t, "BANK_CONNECTION_INVALID_KEY", errorCode(t, w.Body.Bytes()))

	f := newFake()
	f.err = banking.ErrConnectionForbidden
	w = do(t, router(f), http.MethodGet, "/api/v1/bank-connection-settings", "")
	assert.Equal(t, http.StatusForbidden, w.Code)
}

func TestSetRevolutDrafts(t *testing.T) {
	r := router(newFake())
	w := do(t, r, http.MethodPut, "/api/v1/bank-connection-settings/revolut-drafts", `{"offered":true,"account_id":"acc-1"}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"revolut_drafts":true`)
	assert.Contains(t, w.Body.String(), `"revolut_drafts_account_id":"acc-1"`)
	assert.Contains(t, w.Body.String(), `"revolut_drafts_offered":true`)

	w = do(t, r, http.MethodPut, "/api/v1/bank-connection-settings/revolut-drafts", `{"offered":true,"account_id":"not-revolut"}`)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Contains(t, w.Body.String(), "BANK_BATCH_REVOLUT_ACCOUNT")
}
