//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/locale"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// The Sent list keeps the language a message went in (#297 part 4); one
// the previous release saves has none.
func TestSentEmailRepo_Integration_keepsTheLanguage(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	tenantID, ctx := newTestTenant()
	repo := repositories.NewSentEmailRepo(db)
	in := func(fn func(ctx context.Context) error) { require.NoError(t, tenant.WithTenant(ctx, db, fn)) }

	e := mcDomain.SentEmail{TenantID: tenantID, Source: mcDomain.SentEmailSourceAutomation, Recipient: "ana@example.com", Subject: "Bestelling",
		Status: mcDomain.SentEmailSent, Language: locale.Dutch, CreatedAt: time.Now()}
	in(func(ctx context.Context) error { return repo.Create(ctx, &e) })
	require.NoError(t, db.Exec(`INSERT INTO sent_emails (tenant_id, source, channel, recipient, subject, html_body, status, reason, created_at)
		VALUES (?, 'automation', 'email', 'old@example.com', 'Old', '', 'sent', '', now())`, tenantID).Error)

	var got *mcDomain.SentEmail
	var all []mcDomain.SentEmail
	in(func(ctx context.Context) error {
		var err error
		if got, err = repo.FindByID(ctx, e.ID); err != nil {
			return err
		}
		all, _, err = repo.List(ctx, mcDomain.SentEmailFilter{})
		return err
	})
	assert.Equal(t, locale.Dutch, got.Language)
	langs := map[string]locale.Locale{}
	for _, m := range all {
		langs[m.Subject] = m.Language
	}
	assert.Equal(t, map[string]locale.Locale{"Bestelling": locale.Dutch, "Old": ""}, langs)
}

// Products are named in a language only where the shop translated them.
func TestProductNameTranslationsRepo_Integration_NamesIn(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	_, ctx := newTestTenant()
	skuID, _ := seedProductSKUWarehouse(t, db, ctx)
	repo := repositories.NewProductNameTranslationsRepo(db)

	var en, nl map[string]string
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		sku, err := repositories.NewSKURepo(db).FindByID(ctx, skuID)
		if err != nil {
			return err
		}
		variant, err := repositories.NewVariantRepo(db).FindByID(ctx, sku.VariantID)
		if err != nil {
			return err
		}
		if err := repositories.NewProductRepo(db).SetTranslations(ctx, variant.ProductID,
			map[locale.Locale]pmsDomain.ProductTexts{locale.English: {Name: "Cheese bread"}, locale.Dutch: {Description: "Alleen een tekst"}}); err != nil {
			return err
		}
		if en, err = repo.NamesIn(ctx, []string{skuID, "00000000-0000-0000-0000-000000000000"}, locale.English); err != nil {
			return err
		}
		nl, err = repo.NamesIn(ctx, []string{skuID}, locale.Dutch)
		return err
	}))
	assert.Equal(t, map[string]string{skuID: "Cheese bread"}, en)
	assert.Empty(t, nl, "a translation without a name keeps the order's name")
}
