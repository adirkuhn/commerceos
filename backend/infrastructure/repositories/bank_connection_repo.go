package repositories

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

type bankConnectionModel struct {
	ID           string `gorm:"primaryKey;type:uuid;default:gen_random_uuid()"`
	TenantID     string `gorm:"type:uuid"`
	Provider     string
	BankName     string
	Country      string
	SessionID    string
	KeyEncrypted string
	// SigningKeyEncrypted is the sealed private key requests are signed
	// with; its public key is derived from it.
	SigningKeyEncrypted string
	StateHash           string
	ValidUntil          *time.Time
	LastSyncedAt        *time.Time
	LastErrorCode       string
	Failures            int
	NextAttemptAt       *time.Time
	ExpiryWarnedAt      *time.Time
	CreatedBy           *string `gorm:"type:uuid"`
	CreatedAt           time.Time
	UpdatedAt           time.Time
}

func (bankConnectionModel) TableName() string { return "bank_connections" }

type bankConnectionAccountModel struct {
	TenantID     string `gorm:"type:uuid"`
	ConnectionID string `gorm:"primaryKey;type:uuid"`
	AccountID    string `gorm:"type:uuid"`
	ExternalID   string `gorm:"primaryKey"`
	SyncedAt     *time.Time
	SyncFrom     *time.Time `gorm:"type:date"`
}

func (bankConnectionAccountModel) TableName() string { return "bank_connection_accounts" }

type bankConnectionOfferModel struct {
	TenantID     string `gorm:"type:uuid"`
	ConnectionID string `gorm:"primaryKey;type:uuid"`
	ExternalID   string `gorm:"primaryKey"`
	Name         string
	IBAN         string `gorm:"column:iban"`
	Currency     string
}

func (bankConnectionOfferModel) TableName() string { return "bank_connection_offers" }

var connectionUUID = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// BankConnectionRepo keeps live bank connections (banking.ConnectionRepository).
type BankConnectionRepo struct{}

func NewBankConnectionRepo() *BankConnectionRepo { return &BankConnectionRepo{} }

var _ banking.ConnectionRepository = (*BankConnectionRepo)(nil)

func (r *BankConnectionRepo) tx(ctx context.Context) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("bankConnectionRepo: operation called outside a transaction")
	}
	return tx.WithContext(ctx), nil
}

func connectionToModel(c *banking.Connection) bankConnectionModel {
	return bankConnectionModel{
		ID: c.ID, TenantID: c.TenantID, Provider: string(c.Provider), BankName: c.BankName, Country: c.Country,
		SessionID: c.SessionID, KeyEncrypted: c.KeyEncrypted, SigningKeyEncrypted: c.SigningKeyEncrypted, StateHash: c.StateHash, ValidUntil: utcPtr(c.ValidUntil),
		LastSyncedAt: utcPtr(c.LastSyncedAt), LastErrorCode: c.LastErrorCode, Failures: c.Failures,
		NextAttemptAt: utcPtr(c.NextAttemptAt), ExpiryWarnedAt: utcPtr(c.ExpiryWarnedAt), CreatedBy: c.CreatedBy,
		CreatedAt: c.CreatedAt.UTC(), UpdatedAt: c.UpdatedAt.UTC(),
	}
}

func connectionFromModel(m bankConnectionModel) banking.Connection {
	return banking.Connection{
		ID: m.ID, TenantID: m.TenantID, Provider: banking.FeedProvider(m.Provider), BankName: m.BankName, Country: m.Country,
		SessionID: m.SessionID, KeyEncrypted: m.KeyEncrypted, SigningKeyEncrypted: m.SigningKeyEncrypted, StateHash: m.StateHash, ValidUntil: utcPtr(m.ValidUntil),
		LastSyncedAt: utcPtr(m.LastSyncedAt), LastErrorCode: m.LastErrorCode, Failures: m.Failures,
		NextAttemptAt: utcPtr(m.NextAttemptAt), ExpiryWarnedAt: utcPtr(m.ExpiryWarnedAt), CreatedBy: m.CreatedBy,
		CreatedAt: m.CreatedAt.UTC(), UpdatedAt: m.UpdatedAt.UTC(),
	}
}

// withAccounts fills each connection's linked accounts.
func withAccounts(tx *gorm.DB, rows []bankConnectionModel) ([]banking.Connection, error) {
	out := make([]banking.Connection, len(rows))
	if len(rows) == 0 {
		return out, nil
	}
	ids := make([]string, len(rows))
	at := map[string]int{}
	for i, m := range rows {
		out[i] = connectionFromModel(m)
		ids[i] = m.ID
		at[m.ID] = i
	}
	var links []bankConnectionAccountModel
	if err := tx.Where("connection_id IN ?", ids).Order("external_id").Find(&links).Error; err != nil {
		return nil, fmt.Errorf("bankConnectionRepo accounts: %w", err)
	}
	for _, l := range links {
		i := at[l.ConnectionID]
		out[i].Accounts = append(out[i].Accounts, banking.LinkedAccount{AccountID: l.AccountID, ExternalID: l.ExternalID, SyncedAt: utcPtr(l.SyncedAt), StartFrom: datePtr(l.SyncFrom)})
	}
	var offers []bankConnectionOfferModel
	if err := tx.Where("connection_id IN ?", ids).Order("name, external_id").Find(&offers).Error; err != nil {
		return nil, fmt.Errorf("bankConnectionRepo offers: %w", err)
	}
	for _, o := range offers {
		i := at[o.ConnectionID]
		out[i].Offers = append(out[i].Offers, banking.OfferedAccount{ExternalID: o.ExternalID, Name: o.Name, IBAN: o.IBAN, Currency: o.Currency})
	}
	return out, nil
}

// SaveOffers replaces the accounts a connection offers to choose from.
func (r *BankConnectionRepo) SaveOffers(ctx context.Context, connectionID string, offers []banking.OfferedAccount) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	if err := tx.Where("connection_id = ?", connectionID).Delete(&bankConnectionOfferModel{}).Error; err != nil {
		return fmt.Errorf("bankConnectionRepo.SaveOffers: %w", err)
	}
	if len(offers) == 0 {
		return nil
	}
	var tenantID string
	if err := tx.Model(&bankConnectionModel{}).Where("id = ?", connectionID).Pluck("tenant_id", &tenantID).Error; err != nil {
		return fmt.Errorf("bankConnectionRepo.SaveOffers: %w", err)
	}
	if tenantID == "" {
		return banking.ErrConnectionNotFound
	}
	rows := make([]bankConnectionOfferModel, len(offers))
	for i, o := range offers {
		rows[i] = bankConnectionOfferModel{TenantID: tenantID, ConnectionID: connectionID, ExternalID: o.ExternalID,
			Name: clipText(o.Name, 200), IBAN: clipText(o.IBAN, 34), Currency: o.Currency}
	}
	if err := tx.Create(&rows).Error; err != nil {
		return fmt.Errorf("bankConnectionRepo.SaveOffers: %w", err)
	}
	return nil
}

func clipText(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

func (r *BankConnectionRepo) ListConnections(ctx context.Context) ([]banking.Connection, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []bankConnectionModel
	if err := tx.Order("created_at, id").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("bankConnectionRepo.ListConnections: %w", err)
	}
	return withAccounts(tx, rows)
}

func (r *BankConnectionRepo) one(ctx context.Context, where string, arg any, notFound error) (*banking.Connection, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []bankConnectionModel
	if err := tx.Where(where, arg).Limit(1).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("bankConnectionRepo.one: %w", err)
	}
	if len(rows) == 0 {
		return nil, notFound
	}
	out, err := withAccounts(tx, rows)
	if err != nil {
		return nil, err
	}
	return &out[0], nil
}

func (r *BankConnectionRepo) GetConnection(ctx context.Context, id string) (*banking.Connection, error) {
	if !connectionUUID.MatchString(id) {
		return nil, banking.ErrConnectionNotFound
	}
	return r.one(ctx, "id = ?", id, banking.ErrConnectionNotFound)
}

func (r *BankConnectionRepo) ConnectionByState(ctx context.Context, stateHash string) (*banking.Connection, error) {
	if stateHash == "" {
		return nil, banking.ErrConnectionStateUnknown
	}
	return r.one(ctx, "state_hash = ?", stateHash, banking.ErrConnectionStateUnknown)
}

func (r *BankConnectionRepo) CreateConnection(ctx context.Context, c *banking.Connection) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	m := connectionToModel(c)
	if err := tx.Create(&m).Error; err != nil {
		return fmt.Errorf("bankConnectionRepo.CreateConnection: %w", err)
	}
	c.ID = m.ID
	return nil
}

func (r *BankConnectionRepo) SaveConnection(ctx context.Context, c *banking.Connection) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	m := connectionToModel(c)
	res := tx.Model(&bankConnectionModel{}).Where("id = ?", c.ID).Updates(map[string]any{
		"bank_name": m.BankName, "country": m.Country, "session_id": m.SessionID, "key_encrypted": m.KeyEncrypted,
		"signing_key_encrypted": m.SigningKeyEncrypted, "state_hash": m.StateHash, "valid_until": m.ValidUntil, "last_synced_at": m.LastSyncedAt,
		"last_error_code": m.LastErrorCode, "failures": m.Failures, "next_attempt_at": m.NextAttemptAt,
		"expiry_warned_at": m.ExpiryWarnedAt, "updated_at": m.UpdatedAt,
	})
	if res.Error != nil {
		return fmt.Errorf("bankConnectionRepo.SaveConnection: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return banking.ErrConnectionNotFound
	}
	return nil
}

func (r *BankConnectionRepo) DeleteConnection(ctx context.Context, id string) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	if !connectionUUID.MatchString(id) {
		return banking.ErrConnectionNotFound
	}
	res := tx.Where("id = ?", id).Delete(&bankConnectionModel{})
	if res.Error != nil {
		return fmt.Errorf("bankConnectionRepo.DeleteConnection: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return banking.ErrConnectionNotFound
	}
	return nil
}

func (r *BankConnectionRepo) LinkAccount(ctx context.Context, connectionID string, a banking.LinkedAccount) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	var tenantID string
	if err := tx.Model(&bankConnectionModel{}).Where("id = ?", connectionID).Pluck("tenant_id", &tenantID).Error; err != nil {
		return fmt.Errorf("bankConnectionRepo.LinkAccount: %w", err)
	}
	if tenantID == "" {
		return banking.ErrConnectionNotFound
	}
	// Checked first: a refused insert would abort the caller's transaction.
	var taken int64
	if err := tx.Model(&bankConnectionAccountModel{}).Where("account_id = ? OR (connection_id = ? AND external_id = ?)", a.AccountID, connectionID, a.ExternalID).
		Count(&taken).Error; err != nil {
		return fmt.Errorf("bankConnectionRepo.LinkAccount: %w", err)
	}
	if taken > 0 {
		return banking.ErrConnectionAccountTaken
	}
	m := bankConnectionAccountModel{TenantID: tenantID, ConnectionID: connectionID, AccountID: a.AccountID, ExternalID: a.ExternalID, SyncedAt: utcPtr(a.SyncedAt), SyncFrom: datePtr(a.StartFrom)}
	if err := tx.Create(&m).Error; err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return banking.ErrConnectionAccountTaken
		}
		return fmt.Errorf("bankConnectionRepo.LinkAccount: %w", err)
	}
	return nil
}

func (r *BankConnectionRepo) UnlinkAccount(ctx context.Context, connectionID, accountID string) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	if !connectionUUID.MatchString(accountID) {
		return banking.ErrNotFound
	}
	res := tx.Where("connection_id = ? AND account_id = ?", connectionID, accountID).Delete(&bankConnectionAccountModel{})
	if res.Error != nil {
		return fmt.Errorf("bankConnectionRepo.UnlinkAccount: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return banking.ErrNotFound
	}
	return nil
}

func (r *BankConnectionRepo) MarkSynced(ctx context.Context, connectionID, accountID string, at time.Time) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	if err := tx.Model(&bankConnectionAccountModel{}).Where("connection_id = ? AND account_id = ?", connectionID, accountID).
		Update("synced_at", at.UTC()).Error; err != nil {
		return fmt.Errorf("bankConnectionRepo.MarkSynced: %w", err)
	}
	return nil
}

func (r *BankConnectionRepo) ListAll(ctx context.Context) ([]banking.Connection, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []bankConnectionModel
	if err := tx.Order("tenant_id, created_at, id").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("bankConnectionRepo.ListAll: %w", err)
	}
	return withAccounts(tx, rows)
}

type bankConnectionSettingsModel struct {
	TenantID                  string `gorm:"primaryKey;type:uuid"`
	Enabled                   bool
	EnablebankingAppID        string     `gorm:"column:enablebanking_app_id"`
	EnablebankingKeyEncrypted string     `gorm:"column:enablebanking_key_encrypted"`
	EnablebankingKeySetAt     *time.Time `gorm:"column:enablebanking_key_set_at"`
	CleanupAfterDays          int
	RevolutDrafts             bool
	RevolutDraftsAccountID    *string `gorm:"type:uuid"`
	UpdatedAt                 time.Time
}

func (bankConnectionSettingsModel) TableName() string { return "bank_connection_settings" }

var _ banking.ConnectionSettingsRepository = (*BankConnectionRepo)(nil)

// GetSettings returns the shop's connection settings; switched off when it
// never saved any.
func (r *BankConnectionRepo) GetSettings(ctx context.Context) (*banking.ConnectionSettings, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	id := tenant.IDFromContext(ctx)
	var rows []bankConnectionSettingsModel
	if err := tx.Where("tenant_id = ?", id).Limit(1).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("bankConnectionRepo settings: %w", err)
	}
	if len(rows) == 0 {
		return banking.DefaultConnectionSettings(id), nil
	}
	m := rows[0]
	return &banking.ConnectionSettings{
		TenantID: m.TenantID, Enabled: m.Enabled, EnableBankingAppID: m.EnablebankingAppID,
		EnableBankingKeyEncrypted: m.EnablebankingKeyEncrypted, EnableBankingKeySetAt: utcPtr(m.EnablebankingKeySetAt),
		CleanupAfterDays: m.CleanupAfterDays, RevolutDrafts: m.RevolutDrafts, RevolutDraftsAccountID: deref(m.RevolutDraftsAccountID),
		UpdatedAt: m.UpdatedAt.UTC(),
	}, nil
}

// SaveSettings writes the shop's connection settings.
func (r *BankConnectionRepo) SaveSettings(ctx context.Context, s *banking.ConnectionSettings) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	if s.TenantID == "" {
		s.TenantID = tenant.IDFromContext(ctx)
	}
	if s.UpdatedAt.IsZero() {
		s.UpdatedAt = time.Now().UTC()
	}
	m := bankConnectionSettingsModel{
		TenantID: s.TenantID, Enabled: s.Enabled, EnablebankingAppID: s.EnableBankingAppID,
		EnablebankingKeyEncrypted: s.EnableBankingKeyEncrypted, EnablebankingKeySetAt: utcPtr(s.EnableBankingKeySetAt),
		CleanupAfterDays: s.CleanupAfterDays, RevolutDrafts: s.RevolutDrafts, UpdatedAt: s.UpdatedAt.UTC(),
	}
	if s.RevolutDraftsAccountID != "" {
		m.RevolutDraftsAccountID = &s.RevolutDraftsAccountID
	}
	if err := tx.Save(&m).Error; err != nil {
		return fmt.Errorf("bankConnectionRepo save settings: %w", err)
	}
	return nil
}

// datePtr is the calendar day of t at midnight UTC; nil stays nil.
func datePtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	y, m, d := t.Date()
	v := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	return &v
}
