package bank

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	openapi_types "github.com/oapi-codegen/runtime/types"

	genbank "github.com/adirkuhn/commerceos/api/bank"
	appbanking "github.com/adirkuhn/commerceos/application/banking"
	"github.com/adirkuhn/commerceos/domain/bankfeed"
	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

type connectionService interface {
	Availability(ctx context.Context) (appbanking.Availability, error)
	ListConnections(ctx context.Context) ([]banking.Connection, error)
	Banks(ctx context.Context, country string) ([]bankfeed.Bank, error)
	StartConsent(ctx context.Context, country, bankName, connectionID string) (string, error)
	CompleteConsent(ctx context.Context, state, code string) (*banking.Connection, error)
	ConnectKey(ctx context.Context, key string) (*banking.Connection, error)
	ReplaceKey(ctx context.Context, id, key string) (*banking.Connection, error)
	GenerateSigningKey(ctx context.Context, connectionID string) (*banking.Connection, error)
	RemoveSigningKey(ctx context.Context, id string) (*banking.Connection, error)
	SigningPublicKey(c banking.Connection) string
	Disconnect(ctx context.Context, id string) error
	UnlinkAccount(ctx context.Context, id, accountID string) error
	ChooseAccounts(ctx context.Context, id string, externalIDs []string, startAfterExisting bool) (*banking.Connection, error)
	SyncNow(ctx context.Context, id string) (*appbanking.SyncResult, error)

	ConnectionSettings(ctx context.Context) (*appbanking.SettingsView, error)
	UpdateConnectionSettings(ctx context.Context, enabled bool, appID string, cleanupDays int) (*appbanking.SettingsView, error)
	SetEnableBankingKey(ctx context.Context, keyPEM string) (*appbanking.SettingsView, error)
	RemoveEnableBankingKey(ctx context.Context) (*appbanking.SettingsView, error)
	UpdateRevolutDrafts(ctx context.Context, offered bool, accountID string) (*appbanking.SettingsView, error)
	CheckEnableBanking(ctx context.Context) error
}

// failConnection answers a connection error: 403 for a member, the
// rest as the other bank errors.
func failConnection(c *gin.Context, err error) {
	switch {
	case errors.Is(err, banking.ErrConnectionForbidden):
		middleware.FailErr(c, http.StatusForbidden, "FORBIDDEN", err)
	case errors.Is(err, banking.ErrConnectionNotFound):
		middleware.FailErr(c, http.StatusNotFound, "NOT_FOUND", err)
	default:
		fail(c, err)
	}
}

func (h *Handler) toConnection(c banking.Connection, now time.Time) genbank.BankConnection {
	accounts := make([]genbank.BankConnectionAccount, len(c.Accounts))
	for i, a := range c.Accounts {
		accounts[i] = genbank.BankConnectionAccount{AccountId: a.AccountID, SyncedAt: a.SyncedAt, SyncFrom: date(a.StartFrom)}
	}
	offers := make([]genbank.BankConnectionOffer, len(c.Offers))
	for i, o := range c.Offers {
		offers[i] = genbank.BankConnectionOffer{ExternalId: o.ExternalID, Name: o.Name, Iban: o.IBAN, Currency: o.Currency, Existing: toExisting(o.Existing)}
	}
	return genbank.BankConnection{
		Id: c.ID, Provider: genbank.BankConnectionProvider(c.Provider), BankName: c.BankName, Country: c.Country,
		Status: genbank.BankConnectionStatus(c.Status(now)), ValidUntil: c.ValidUntil, LastSyncedAt: c.LastSyncedAt,
		LastErrorCode: c.LastErrorCode, NextAttemptAt: c.NextAttemptAt, SigningPublicKey: h.conn.SigningPublicKey(c),
		Accounts: accounts, Offers: offers, CreatedAt: c.CreatedAt,
	}
}

func toExisting(e *banking.ExistingAccount) *genbank.BankOfferExisting {
	if e == nil || e.Span.First == nil || e.Span.Last == nil {
		return nil
	}
	out := &genbank.BankOfferExisting{AccountId: e.AccountID, AccountName: e.AccountName, Transactions: e.Span.Count,
		FirstBooking: openapi_types.Date{Time: *e.Span.First}, LastBooking: openapi_types.Date{Time: *e.Span.Last},
		StartAfter: openapi_types.Date{Time: e.StartAfter}}
	if e.Overlap != nil {
		out.OverlapFrom, out.OverlapTo = date(&e.Overlap.From), date(&e.Overlap.To)
	}
	return out
}

func (h *Handler) connection(c *gin.Context, status int, conn *banking.Connection, err error) {
	if err != nil {
		failConnection(c, err)
		return
	}
	c.JSON(status, genbank.BankConnectionResponse{Data: h.toConnection(*conn, time.Now().UTC())})
}

func (h *Handler) ListBankConnections(c *gin.Context) {
	list, err := h.conn.ListConnections(c.Request.Context())
	if err != nil {
		failConnection(c, err)
		return
	}
	now := time.Now().UTC()
	out := make([]genbank.BankConnection, len(list))
	for i, conn := range list {
		out[i] = h.toConnection(conn, now)
	}
	a, err := h.conn.Availability(c.Request.Context())
	if err != nil {
		failConnection(c, err)
		return
	}
	c.JSON(http.StatusOK, genbank.BankConnectionListResponse{Data: genbank.BankConnectionList{
		Availability: genbank.BankConnectionAvailability{Enabled: a.Enabled, EnableBanking: a.EnableBanking, Revolut: a.Revolut},
		Connections:  out,
	}})
}

func (h *Handler) ListConnectableBanks(c *gin.Context, params genbank.ListConnectableBanksParams) {
	banks, err := h.conn.Banks(c.Request.Context(), params.Country)
	if err != nil {
		failConnection(c, err)
		return
	}
	out := make([]genbank.ConnectableBank, len(banks))
	for i, b := range banks {
		out[i] = genbank.ConnectableBank{Name: b.Name, Country: b.Country, Logo: b.Logo, MaxConsentDays: int(b.MaxConsent / (24 * time.Hour))}
	}
	c.JSON(http.StatusOK, genbank.ConnectableBankListResponse{Data: out})
}

func (h *Handler) StartBankConsent(c *gin.Context) {
	var body genbank.BankConsentInput
	if !bind(c, &body) {
		return
	}
	url, err := h.conn.StartConsent(c.Request.Context(), body.Country, body.Bank, deref(body.ConnectionId))
	if err != nil {
		failConnection(c, err)
		return
	}
	var out genbank.BankConsentStartResponse
	out.Data.Url = url
	c.JSON(http.StatusOK, out)
}

func (h *Handler) CompleteBankConsent(c *gin.Context) {
	var body genbank.BankConsentCompleteInput
	if !bind(c, &body) {
		return
	}
	conn, err := h.conn.CompleteConsent(c.Request.Context(), body.State, body.Code)
	h.connection(c, http.StatusOK, conn, err)
}

func (h *Handler) ConnectBankKey(c *gin.Context) {
	var body genbank.BankKeyInput
	if !bind(c, &body) {
		return
	}
	conn, err := h.conn.ConnectKey(c.Request.Context(), body.Key)
	h.connection(c, http.StatusCreated, conn, err)
}

func (h *Handler) ReplaceBankKey(c *gin.Context, id string) {
	var body genbank.BankKeyInput
	if !bind(c, &body) {
		return
	}
	conn, err := h.conn.ReplaceKey(c.Request.Context(), id, body.Key)
	h.connection(c, http.StatusOK, conn, err)
}

func (h *Handler) GenerateBankSigningKey(c *gin.Context) {
	conn, err := h.conn.GenerateSigningKey(c.Request.Context(), "")
	h.connection(c, http.StatusCreated, conn, err)
}

func (h *Handler) ReplaceBankSigningKey(c *gin.Context, id string) {
	conn, err := h.conn.GenerateSigningKey(c.Request.Context(), id)
	h.connection(c, http.StatusOK, conn, err)
}

func (h *Handler) RemoveBankSigningKey(c *gin.Context, id string) {
	conn, err := h.conn.RemoveSigningKey(c.Request.Context(), id)
	h.connection(c, http.StatusOK, conn, err)
}

func (h *Handler) DeleteBankConnection(c *gin.Context, id string) {
	if err := h.conn.Disconnect(c.Request.Context(), id); err != nil {
		failConnection(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handler) UnlinkBankConnectionAccount(c *gin.Context, id string, accountID string) {
	if err := h.conn.UnlinkAccount(c.Request.Context(), id, accountID); err != nil {
		failConnection(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handler) ChooseBankConnectionAccounts(c *gin.Context, id string) {
	var body genbank.BankConnectionChoiceInput
	if !bind(c, &body) {
		return
	}
	conn, err := h.conn.ChooseAccounts(c.Request.Context(), id, body.ExternalIds, deref(body.StartAfterExisting))
	h.connection(c, http.StatusOK, conn, err)
}

func (h *Handler) SyncBankConnection(c *gin.Context, id string) {
	res, err := h.conn.SyncNow(c.Request.Context(), id)
	if err != nil {
		failConnection(c, err)
		return
	}
	var out genbank.BankSyncResponse
	out.Data.Added, out.Data.Skipped, out.Data.Adopted = res.Added, res.Skipped, res.Adopted
	c.JSON(http.StatusOK, out)
}

func (h *Handler) settings(c *gin.Context, v *appbanking.SettingsView, err error) {
	if err != nil {
		failConnection(c, err)
		return
	}
	c.JSON(http.StatusOK, genbank.BankConnectionSettingsResponse{Data: genbank.BankConnectionSettings{
		Enabled: v.Enabled, EnableBankingAppId: v.EnableBankingAppID, KeySetAt: v.KeySetAt, KeyFingerprint: v.KeyFingerprint,
		RedirectUrl: v.RedirectURL, EnableBankingOffered: v.EnableBankingOffered, RevolutOffered: v.RevolutOffered,
		CleanupAfterDays: v.CleanupAfterDays, RevolutDrafts: v.RevolutDrafts, RevolutDraftsAccountId: v.RevolutDraftsAccountID,
		RevolutDraftsOffered: v.RevolutDraftsOffered,
	}})
}

func (h *Handler) GetBankConnectionSettings(c *gin.Context) {
	v, err := h.conn.ConnectionSettings(c.Request.Context())
	h.settings(c, v, err)
}

func (h *Handler) UpdateBankConnectionSettings(c *gin.Context) {
	var body genbank.BankConnectionSettingsInput
	if !bind(c, &body) {
		return
	}
	v, err := h.conn.UpdateConnectionSettings(c.Request.Context(), body.Enabled, body.EnableBankingAppId, body.CleanupAfterDays)
	h.settings(c, v, err)
}

func (h *Handler) SetEnableBankingKey(c *gin.Context) {
	var body genbank.EnableBankingKeyInput
	if !bind(c, &body) {
		return
	}
	v, err := h.conn.SetEnableBankingKey(c.Request.Context(), body.Key)
	h.settings(c, v, err)
}

func (h *Handler) SetRevolutDrafts(c *gin.Context) {
	var body genbank.RevolutDraftsInput
	if !bind(c, &body) {
		return
	}
	v, err := h.conn.UpdateRevolutDrafts(c.Request.Context(), body.Offered, body.AccountId)
	h.settings(c, v, err)
}

func (h *Handler) RemoveEnableBankingKey(c *gin.Context) {
	v, err := h.conn.RemoveEnableBankingKey(c.Request.Context())
	h.settings(c, v, err)
}

func (h *Handler) CheckEnableBanking(c *gin.Context) {
	if err := h.conn.CheckEnableBanking(c.Request.Context()); err != nil {
		failConnection(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}
