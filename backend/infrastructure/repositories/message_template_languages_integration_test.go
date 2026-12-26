//go:build integration

package repositories_test

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/domain/locale"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
	"github.com/adirkuhn/commerceos/domain/messaging"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

func findTemplate(t *testing.T, db *gorm.DB, ctx context.Context, id string) *mcDomain.MessageTemplate {
	t.Helper()
	var found *mcDomain.MessageTemplate
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		var err error
		found, err = repositories.NewMessageTemplateRepo(db).FindByID(ctx, id)
		return err
	}))
	return found
}

// A template's words per language round-trip: its own language and the
// other languages' subject, body, WhatsApp text and design.
func TestMessageTemplateRepo_Integration_Languages(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	_, ctx := newTestTenant()
	repo := repositories.NewMessageTemplateRepo(db)

	tpl := mcDomain.MessageTemplate{
		Name: "Order shipped", Category: mcDomain.CategoryTracking, Channels: []messaging.Channel{messaging.ChannelEmail, messaging.ChannelWhatsApp},
		Subject: "Pedido enviado", Body: "<p>Olá</p>", TextBody: "Olá", TextLanguage: locale.Portuguese, Enabled: true,
		Translations: map[locale.Locale]mcDomain.TemplateText{
			locale.Dutch: {Subject: "Verzonden", Body: "<p>Hallo</p>", TextBody: "Hallo", Design: []byte(`{"pages":[]}`)},
		},
		CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		tpl.TenantID = tenant.IDFromContext(ctx)
		return repo.Create(ctx, &tpl)
	}))

	found := findTemplate(t, db, ctx, tpl.ID)
	assert.Equal(t, locale.Portuguese, found.TextLanguage)
	require.Contains(t, found.Translations, locale.Dutch)
	assert.Equal(t, "Verzonden", found.Translations[locale.Dutch].Subject)
	assert.JSONEq(t, `{"pages":[]}`, string(found.Translations[locale.Dutch].Design))

	found.Translations[locale.English] = mcDomain.TemplateText{Subject: "Shipped", Body: "<p>Hello</p>"}
	delete(found.Translations, locale.Dutch)
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error { return repo.Update(ctx, found) }))

	again := findTemplate(t, db, ctx, tpl.ID)
	assert.Equal(t, map[locale.Locale]mcDomain.TemplateText{locale.English: {Subject: "Shipped", Body: "<p>Hello</p>"}}, again.Translations)
	assert.Equal(t, "<p>Olá</p>", again.Body)
}

// What the previous release does while this one runs: it inserts a
// template without the new columns (read as the shop's language, nothing
// translated) and updates only the template's own words (translations
// stay).
// Not parallel: the migration test's backfill fills every NULL.
func TestMessageTemplateRepo_Integration_ThePreviousReleaseStillWorks(t *testing.T) {
	db := newIntegrationDB(t)
	tenantID, ctx := newTestTenant()

	var oldID string
	require.NoError(t, db.Raw(`INSERT INTO message_templates (tenant_id, name, category, channels, subject, body, text_body, enabled, created_at, updated_at)
		VALUES (?, 'Old', 'purchase', '["email"]', 'Oud', '<p>Oud</p>', '', true, now(), now()) RETURNING id`, tenantID).Scan(&oldID).Error)
	old := findTemplate(t, db, ctx, oldID)
	assert.Equal(t, locale.Locale(""), old.TextLanguage)
	assert.Empty(t, old.Translations)
	assert.Equal(t, locale.Dutch, old.LanguageOf(locale.Dutch))

	old.TextLanguage = locale.Dutch
	old.Translations = map[locale.Locale]mcDomain.TemplateText{locale.English: {Subject: "Old", Body: "<p>Old</p>"}}
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		return repositories.NewMessageTemplateRepo(db).Update(ctx, old)
	}))
	// The previous release's update: its own columns only.
	require.NoError(t, db.Exec(`UPDATE message_templates SET subject = 'Nieuw', body = '<p>Nieuw</p>', updated_at = now() WHERE id = ?`, oldID).Error)

	got := findTemplate(t, db, ctx, oldID)
	assert.Equal(t, "<p>Nieuw</p>", got.Body)
	assert.Equal(t, locale.Dutch, got.TextLanguage)
	assert.Equal(t, "<p>Old</p>", got.Translations[locale.English].Body)
}

// The migration makes each template's present words its words in the
// shop's language: not a word changes, nothing is translated yet; a shop
// that never saved settings is English. Running it again changes nothing.
// Not parallel: its backfill fills every template without a language.
func TestMigrationMessageTemplateLanguages_Integration_presentWordsAreTheShopsLanguage(t *testing.T) {
	db := newIntegrationDB(t)
	dutchShop, dutchCtx := newTestTenant()
	newShop, newCtx := newTestTenant()
	require.NoError(t, db.Exec(`INSERT INTO tenant_settings (tenant_id, default_currency, language) VALUES (?, 'EUR', 'nl')`, dutchShop).Error)

	insertOld := func(tenantID string) string {
		var id string
		require.NoError(t, db.Raw(`INSERT INTO message_templates (tenant_id, name, category, channels, subject, body, text_body, default_key, enabled, created_at, updated_at)
			VALUES (?, 'Bestelling', 'purchase', '["email","whatsapp"]', 'Bestelling {{order_number}}', '<p>Hallo {{customer_name}}</p>', 'Hallo', 'order_confirmation', true, now(), now())
			RETURNING id`, tenantID).Scan(&id).Error)
		return id
	}
	dutch, fresh := insertOld(dutchShop), insertOld(newShop)

	raw, err := os.ReadFile("../db/migrations/20261230200000_message_template_languages.sql")
	require.NoError(t, err)
	up := strings.SplitN(string(raw), "-- +goose Down", 2)[0]
	start := strings.Index(up, "UPDATE message_templates m")
	require.GreaterOrEqual(t, start, 0)
	backfill := up[start:]
	require.NoError(t, db.Exec(backfill).Error)
	require.NoError(t, db.Exec(backfill).Error)

	got := findTemplate(t, db, dutchCtx, dutch)
	assert.Equal(t, locale.Dutch, got.TextLanguage)
	assert.Equal(t, "Bestelling {{order_number}}", got.Subject)
	assert.Equal(t, "<p>Hallo {{customer_name}}</p>", got.Body)
	assert.Equal(t, "Hallo", got.TextBody)
	assert.Empty(t, got.Translations)
	assert.Equal(t, locale.English, findTemplate(t, db, newCtx, fresh).TextLanguage)
}
