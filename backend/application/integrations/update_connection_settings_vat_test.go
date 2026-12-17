package integrations_test

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	appintegrations "github.com/adirkuhn/commerceos/application/integrations"
	"github.com/adirkuhn/commerceos/application/integrations/mocks"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
)

func vatKeysUseCase(t *testing.T, conn *integrationsDomain.Connection, outbox *eventrecordtest.Outbox) *appintegrations.UpdateConnectionSettingsUseCase {
	t.Helper()
	repo := &mocks.ConnectionRepo{
		FindByIDFn: func(_ context.Context, _ string) (*integrationsDomain.Connection, error) { return conn, nil },
		UpdateFn:   func(_ context.Context, _ *integrationsDomain.Connection) error { return nil },
	}
	return appintegrations.NewUpdateConnectionSettingsUseCase(newMockGormDB(t), repo, outbox)
}

func TestUpdateConnectionSettings_setsTheWooVATNumberMetaKeys(t *testing.T) {
	outbox := &eventrecordtest.Outbox{}
	uc := vatKeysUseCase(t, &integrationsDomain.Connection{ID: "conn-1"}, outbox)
	keys := []string{" _shop_vat_field ", "", "_billing_vat_number", "_shop_vat_field"}

	result, err := uc.Execute(context.Background(), appintegrations.UpdateConnectionSettingsInput{
		ID: "conn-1", DefaultCurrency: "EUR", WooVATNumberMetaKeys: &keys,
	})

	require.NoError(t, err)
	assert.Equal(t, []string{"_shop_vat_field", "_billing_vat_number"}, result.WooVATNumberMetaKeys, "trimmed, without blanks and repeats")
	event, err := outbox.Only()
	require.NoError(t, err)
	assert.Contains(t, event.Changes(), "woo_vat_number_meta_keys")
}

func TestUpdateConnectionSettings_anEmptyVATMetaKeyListGoesBackToTheDefaults(t *testing.T) {
	uc := vatKeysUseCase(t, &integrationsDomain.Connection{ID: "conn-1", WooVATNumberMetaKeys: []string{"_shop_vat_field"}}, &eventrecordtest.Outbox{})
	keys := []string{}

	result, err := uc.Execute(context.Background(), appintegrations.UpdateConnectionSettingsInput{
		ID: "conn-1", DefaultCurrency: "EUR", WooVATNumberMetaKeys: &keys,
	})

	require.NoError(t, err)
	assert.Nil(t, result.WooVATNumberMetaKeys)
	assert.Equal(t, integrationsDomain.DefaultWooVATNumberMetaKeys, result.VATNumberMetaKeys())
}

func TestUpdateConnectionSettings_omittedVATMetaKeysAreKept(t *testing.T) {
	uc := vatKeysUseCase(t, &integrationsDomain.Connection{ID: "conn-1", WooVATNumberMetaKeys: []string{"_shop_vat_field"}}, &eventrecordtest.Outbox{})

	result, err := uc.Execute(context.Background(), appintegrations.UpdateConnectionSettingsInput{ID: "conn-1", DefaultCurrency: "EUR"})

	require.NoError(t, err)
	assert.Equal(t, []string{"_shop_vat_field"}, result.WooVATNumberMetaKeys)
}

func TestUpdateConnectionSettings_rejectsTooManyOrTooLongVATMetaKeys(t *testing.T) {
	tooMany := make([]string, integrationsDomain.MaxWooVATNumberMetaKeys+1)
	for i := range tooMany {
		tooMany[i] = "key_" + strings.Repeat("x", i+1)
	}
	for name, keys := range map[string][]string{
		"too many": tooMany,
		"too long": {strings.Repeat("k", integrationsDomain.MaxWooMetaKeyLength+1)},
	} {
		t.Run(name, func(t *testing.T) {
			repo := &mocks.ConnectionRepo{UpdateFn: func(_ context.Context, _ *integrationsDomain.Connection) error {
				t.Fatal("must not persist invalid keys")
				return nil
			}}
			uc := appintegrations.NewUpdateConnectionSettingsUseCase(newMockGormDBNoTx(t), repo, &eventrecordtest.Outbox{})

			_, err := uc.Execute(context.Background(), appintegrations.UpdateConnectionSettingsInput{ID: "conn-1", DefaultCurrency: "EUR", WooVATNumberMetaKeys: &keys})

			require.ErrorIs(t, err, integrationsDomain.ErrInvalidWooVATNumberMetaKeys)
		})
	}
}
