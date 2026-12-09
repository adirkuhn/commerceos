package tax_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	apptax "github.com/adirkuhn/commerceos/application/tax"
	taxDomain "github.com/adirkuhn/commerceos/domain/tax"
)

func onlyEvent(t *testing.T, o *eventrecordtest.Outbox) eventrecordtest.Event {
	t.Helper()
	e, err := o.Only()
	require.NoError(t, err)
	return e
}

func TestUpsertExternalTaxClassLink_RecordsSet(t *testing.T) {
	outbox := &eventrecordtest.Outbox{}
	uc := apptax.NewUpsertExternalTaxClassLinkUseCase(newMockGormDB(t, 1), &stubExternalTaxClassLinkRepo{},
		newStubVATCodes(), outbox)

	_, err := uc.Execute(context.Background(), apptax.UpsertExternalTaxClassLinkInput{Provider: "woocommerce", ExternalSlug: "reduced-rate", VATCodeID: "code-1"})

	require.NoError(t, err)
	e := onlyEvent(t, outbox)
	assert.Equal(t, "tax.external_tax_class_link.set", e.Subject)
	assert.Equal(t, "link-1", e.Payload["entity_id"])
	assert.Equal(t, map[string]any{"provider": "woocommerce", "external_slug": "reduced-rate", "vat_code_id": "code-1"}, e.Data())
}

func TestDeleteExternalTaxClassLink_RecordsDeleted(t *testing.T) {
	outbox := &eventrecordtest.Outbox{}
	repo := &stubExternalTaxClassLinkRepo{findResult: &taxDomain.ExternalTaxClassLink{ID: "link-1", Provider: "woocommerce", ExternalSlug: "reduced-rate", VATCodeID: "code-1"}}
	uc := apptax.NewDeleteExternalTaxClassLinkUseCase(newMockGormDB(t, 1), repo, outbox)

	require.NoError(t, uc.Execute(context.Background(), "link-1"))

	e := onlyEvent(t, outbox)
	assert.Equal(t, "tax.external_tax_class_link.deleted", e.Subject)
	assert.Equal(t, map[string]any{"provider": "woocommerce", "external_slug": "reduced-rate", "vat_code_id": "code-1"}, e.Data())
}

func TestTaxUseCases_FailWhenTheEventCantBeRecorded(t *testing.T) {
	boom := errors.New("outbox down")
	failing := &eventrecordtest.Outbox{Err: boom}
	ctx := context.Background()
	_, err := apptax.NewUpsertExternalTaxClassLinkUseCase(newMockGormDB(t, 1), &stubExternalTaxClassLinkRepo{}, newStubVATCodes(), failing).
		Execute(ctx, apptax.UpsertExternalTaxClassLinkInput{Provider: "woocommerce", VATCodeID: "code-1"})
	assert.ErrorIs(t, err, boom, "set link")
	assert.ErrorIs(t, apptax.NewDeleteExternalTaxClassLinkUseCase(newMockGormDB(t, 1),
		&stubExternalTaxClassLinkRepo{findResult: &taxDomain.ExternalTaxClassLink{ID: "link-1"}}, failing).Execute(ctx, "link-1"), boom, "delete link")
}
