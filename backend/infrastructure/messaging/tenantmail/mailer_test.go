package tenantmail_test

import (
	"context"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	"github.com/adirkuhn/commerceos/domain/messaging"
	"github.com/adirkuhn/commerceos/infrastructure/messaging/smtp"
	"github.com/adirkuhn/commerceos/infrastructure/messaging/tenantmail"
	"github.com/adirkuhn/commerceos/internal/crypto"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

const secret = "0123456789abcdef0123456789abcdef"

func mockDB(t *testing.T, n int) *gorm.DB {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	mock.MatchExpectationsInOrder(false)
	for i := 0; i < n; i++ {
		mock.ExpectBegin()
		mock.ExpectExec(`SELECT set_config`).WillReturnResult(sqlmock.NewResult(0, 0))
		mock.ExpectCommit()
	}
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
	require.NoError(t, err)
	return db
}

type conns []integrationsDomain.Connection

func (c conns) ListByTenant(context.Context) ([]integrationsDomain.Connection, error) { return c, nil }

func ctx() context.Context { return tenant.AsTenant(context.Background(), "11111111-1111-1111-1111-111111111111") }

func TestSenderAddress_theShopsEmailConnection(t *testing.T) {
	enc, err := crypto.Encrypt(secret, "pw")
	require.NoError(t, err)
	from := "Shop <hello@shop.example.com>"
	m := tenantmail.New(mockDB(t, 1), conns{{Provider: integrationsDomain.ProviderEmail, StoreURL: "smtp.example.com", ConsumerSecretEncrypted: enc, EmailFrom: &from}},
		secret, smtp.NewClientFactory(), smtp.NewClient(smtp.Config{From: "platform@example.com"}))

	got, err := m.SenderAddress(ctx())
	require.NoError(t, err)
	assert.Equal(t, from, got)
}

func TestSenderAddress_thePlatformsWithoutOne(t *testing.T) {
	m := tenantmail.New(mockDB(t, 1), conns{}, secret, smtp.NewClientFactory(), smtp.NewClient(smtp.Config{From: "platform@example.com"}))

	got, err := m.SenderAddress(ctx())
	require.NoError(t, err)
	assert.Equal(t, "platform@example.com", got)
}

type quiet struct{}

func (quiet) Send(context.Context, messaging.Message) error { return nil }

func TestSenderAddress_aClientThatCannotSay(t *testing.T) {
	m := tenantmail.New(mockDB(t, 1), conns{}, secret, smtp.NewClientFactory(), quiet{})

	got, err := m.SenderAddress(ctx())
	require.NoError(t, err)
	assert.Empty(t, got)
}
