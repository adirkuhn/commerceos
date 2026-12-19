//go:build integration

package repositories_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bankingapp "github.com/adirkuhn/commerceos/application/banking"
	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	"github.com/adirkuhn/commerceos/domain/bankfile"
	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// #231: a CSV import that carries its column mapping saves it in the
// import's own transaction -- a file the mapping can't read leaves the
// account's mapping as it was.
func TestBankImport_MappingIsSavedWithTheImport(t *testing.T) {
	t.Parallel()
	_, superDSN := newIntegrationDBAndDSN(t)
	db := newAppRoleDB(t, superDSN)
	repo := repositories.NewBankingRepo(db)
	svc := bankingapp.NewService(db, repo, &eventrecordtest.Outbox{})
	tid, ctx := newTestTenant()

	var accountID string
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		accountID = bankAccount(t, ctx, repo, tid, banking.AccountInput{Name: "Till", Kind: banking.KindCash, Currency: "EUR", Active: true}).ID
		return nil
	}))
	mappingNow := func() *bankfile.CSVMapping {
		var m *bankfile.CSVMapping
		require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
			var err error
			m, err = repo.Mapping(ctx, accountID)
			return err
		}))
		return m
	}
	desc, amount := 1, 2
	m := bankfile.CSVMapping{Delimiter: ';', DecimalComma: true, DateFormat: "dd-mm-yyyy", SkipRows: 1, Date: 0, Description: &desc, Amount: &amount}

	_, err := svc.ImportWithMapping(ctx, bankingapp.Upload{Data: []byte("Datum;Omschrijving;Bedrag\nyesterday;Coffee;-3,00\n"), Name: "a.csv"}, accountID, &m)
	require.ErrorIs(t, err, banking.ErrRowUnreadable)
	assert.Nil(t, mappingNow(), "the failed import saved no mapping")

	got, err := svc.ImportWithMapping(ctx, bankingapp.Upload{Data: []byte("Datum;Omschrijving;Bedrag\n01-11-2026;Coffee;-3,00\n"), Name: "a.csv"}, accountID, &m)
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, 1, got[0].Added)
	saved := mappingNow()
	require.NotNil(t, saved)
	assert.Equal(t, m.Delimiter, saved.Delimiter)
	require.NotNil(t, saved.Amount)
	assert.Equal(t, amount, *saved.Amount)
}
