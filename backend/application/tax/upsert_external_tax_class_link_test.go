package tax_test

import (
	"context"
	"errors"
	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apptax "github.com/adirkuhn/commerceos/application/tax"
	taxDomain "github.com/adirkuhn/commerceos/domain/tax"
)

func TestUpsertExternalTaxClassLink_success(t *testing.T) {
	linkRepo := &stubExternalTaxClassLinkRepo{}
	uc := apptax.NewUpsertExternalTaxClassLinkUseCase(newMockGormDB(t, 1), linkRepo, newStubVATCodes(), &eventrecordtest.Outbox{})

	link, err := uc.Execute(context.Background(), apptax.UpsertExternalTaxClassLinkInput{
		Provider: "woocommerce", ExternalSlug: "reduced-rate", VATCodeID: "code-1",
	})

	require.NoError(t, err)
	assert.Equal(t, "woocommerce", link.Provider)
	assert.Equal(t, "reduced-rate", link.ExternalSlug)
	assert.Equal(t, "code-1", link.VATCodeID)
	require.Len(t, linkRepo.upserted, 1)
}

func TestUpsertExternalTaxClassLink_allowsEmptyExternalSlug(t *testing.T) {
	// "" represents WooCommerce's own Standard rate -- must not be
	// rejected as "missing".
	linkRepo := &stubExternalTaxClassLinkRepo{}
	uc := apptax.NewUpsertExternalTaxClassLinkUseCase(newMockGormDB(t, 1), linkRepo, newStubVATCodes(), &eventrecordtest.Outbox{})

	link, err := uc.Execute(context.Background(), apptax.UpsertExternalTaxClassLinkInput{
		Provider: "woocommerce", ExternalSlug: "", VATCodeID: "code-1",
	})

	require.NoError(t, err)
	assert.Equal(t, "", link.ExternalSlug)
}

func TestUpsertExternalTaxClassLink_rejectsEmptyProvider(t *testing.T) {
	uc := apptax.NewUpsertExternalTaxClassLinkUseCase(newMockGormDB(t, 0), &stubExternalTaxClassLinkRepo{}, newStubVATCodes(), &eventrecordtest.Outbox{})

	_, err := uc.Execute(context.Background(), apptax.UpsertExternalTaxClassLinkInput{
		Provider: "  ", ExternalSlug: "reduced-rate", VATCodeID: "code-1",
	})

	assert.ErrorIs(t, err, taxDomain.ErrProviderRequired)
}

func TestUpsertExternalTaxClassLink_onlyToASalesCode(t *testing.T) {
	for _, id := range []string{"missing", "purchase-1"} {
		uc := apptax.NewUpsertExternalTaxClassLinkUseCase(newMockGormDB(t, 1), &stubExternalTaxClassLinkRepo{}, newStubVATCodes(), &eventrecordtest.Outbox{})

		_, err := uc.Execute(context.Background(), apptax.UpsertExternalTaxClassLinkInput{
			Provider: "woocommerce", ExternalSlug: "reduced-rate", VATCodeID: id,
		})

		assert.ErrorIs(t, err, taxDomain.ErrUnknownVATCode, id)
	}
}

func TestUpsertExternalTaxClassLink_propagatesRepoError(t *testing.T) {
	linkRepo := &stubExternalTaxClassLinkRepo{upsertErr: errors.New("db down")}
	uc := apptax.NewUpsertExternalTaxClassLinkUseCase(newMockGormDB(t, 1), linkRepo, newStubVATCodes(), &eventrecordtest.Outbox{})

	_, err := uc.Execute(context.Background(), apptax.UpsertExternalTaxClassLinkInput{
		Provider: "woocommerce", ExternalSlug: "reduced-rate", VATCodeID: "code-1",
	})

	require.Error(t, err)
}
