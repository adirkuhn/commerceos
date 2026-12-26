package messagecenter_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	appmc "github.com/adirkuhn/commerceos/application/messagecenter"
	"github.com/adirkuhn/commerceos/domain/locale"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
	"github.com/adirkuhn/commerceos/domain/messaging"
)

var emailOnly = []messaging.Channel{messaging.ChannelEmail}

func TestCreateMessageTemplate_keepsItsWordsPerLanguage(t *testing.T) {
	repo := &stubMessageTemplateRepo{}
	uc := appmc.NewCreateMessageTemplateUseCase(newMockGormDB(t, 1), repo, &eventrecordtest.Outbox{}).WithShopLanguage(dutchSettings())

	got, err := uc.Execute(context.Background(), appmc.CreateMessageTemplateInput{
		Name: "Shipped", Category: mcDomain.CategoryOrderStatus, Channels: emailOnly, Subject: "Verzonden", Body: "<p>Hoi</p>",
		Translations: map[locale.Locale]appmc.TranslationInput{
			locale.English:    {Subject: "Shipped", Body: "<p>Hi</p>"},
			locale.Portuguese: {}, // missing
		},
	})

	require.NoError(t, err)
	assert.Equal(t, locale.Dutch, got.TextLanguage, "the shop's language by default")
	assert.Equal(t, map[locale.Locale]mcDomain.TemplateText{locale.English: {Subject: "Shipped", Body: "<p>Hi</p>"}}, got.Translations)
	assert.Equal(t, []locale.Locale{locale.Portuguese}, got.Missing(locale.Dutch))
}

func TestCreateMessageTemplate_refusesAnUnknownLanguageOrAnEmptyBody(t *testing.T) {
	uc := appmc.NewCreateMessageTemplateUseCase(newMockGormDB(t, 0), &stubMessageTemplateRepo{}, &eventrecordtest.Outbox{})
	base := appmc.CreateMessageTemplateInput{Name: "S", Category: mcDomain.CategoryOrderStatus, Channels: emailOnly, Body: "<p>x</p>"}

	in := base
	in.TextLanguage = "de"
	_, err := uc.Execute(context.Background(), in)
	assert.ErrorIs(t, err, mcDomain.ErrTemplateLanguageInvalid)

	in = base
	in.Translations = map[locale.Locale]appmc.TranslationInput{locale.Dutch: {Subject: "Alleen een onderwerp"}}
	_, err = uc.Execute(context.Background(), in)
	assert.ErrorIs(t, err, mcDomain.ErrTemplateBodyRequired)
}

func TestUpdateMessageTemplate_replacesTheOtherLanguagesKeepingTheirDesign(t *testing.T) {
	design := []byte(`{"pages":["nl"]}`)
	repo := templateRepoWith(mcDomain.MessageTemplate{ID: "t-1", Name: "S", Category: mcDomain.CategoryOrderStatus, Channels: emailOnly,
		Subject: "Pedido", Body: "<p>Olá</p>", TextLanguage: locale.Portuguese, Enabled: true,
		Translations: map[locale.Locale]mcDomain.TemplateText{
			locale.Dutch:   {Subject: "Bestelling", Body: "<p>Hoi</p>", Design: design},
			locale.English: {Subject: "Order", Body: "<p>Hi</p>"},
		}})
	outbox := &eventrecordtest.Outbox{}
	uc := appmc.NewUpdateMessageTemplateUseCase(newMockGormDB(t, 1), repo, outbox)

	tr := map[locale.Locale]appmc.TranslationInput{locale.Dutch: {Subject: "Bestelling!", Body: "<p>Hoi</p>"}}
	got, err := uc.Execute(context.Background(), appmc.UpdateMessageTemplateInput{ID: "t-1", Name: "S", Category: mcDomain.CategoryOrderStatus,
		Channels: emailOnly, Subject: "Pedido", Body: "<p>Olá</p>", Enabled: true, Translations: &tr})

	require.NoError(t, err)
	assert.Equal(t, locale.Portuguese, got.TextLanguage)
	assert.Equal(t, map[locale.Locale]mcDomain.TemplateText{locale.Dutch: {Subject: "Bestelling!", Body: "<p>Hoi</p>", Design: design}}, got.Translations,
		"English left out is missing now; Dutch keeps its design while its body is the same")
	changes := onlyEvent(t, outbox).Changes()
	assert.Contains(t, changes, "translations")
	assert.Contains(t, changes, "languages")
}

func TestUpdateMessageTemplate_withoutTranslationsKeepsThem(t *testing.T) {
	tr := map[locale.Locale]mcDomain.TemplateText{locale.English: {Subject: "Order", Body: "<p>Hi</p>"}}
	repo := templateRepoWith(mcDomain.MessageTemplate{ID: "t-1", Name: "S", Category: mcDomain.CategoryOrderStatus, Channels: emailOnly,
		Body: "<p>Olá</p>", TextLanguage: locale.Portuguese, Translations: tr})
	uc := appmc.NewUpdateMessageTemplateUseCase(newMockGormDB(t, 1), repo, &eventrecordtest.Outbox{})

	got, err := uc.Execute(context.Background(), appmc.UpdateMessageTemplateInput{ID: "t-1", Name: "S2", Category: mcDomain.CategoryOrderStatus,
		Channels: emailOnly, Body: "<p>Olá</p>"})

	require.NoError(t, err)
	assert.Equal(t, tr, got.Translations)
}

// Reset puts every language back to the built-in words, the shop's as the
// template's own.
func TestResetMessageTemplate_restoresEveryLanguage(t *testing.T) {
	repo := templateRepoWith(mcDomain.MessageTemplate{ID: "t-1", Name: "S", Category: mcDomain.CategoryOrderStatus, Channels: emailOnly,
		Subject: "Mijn eigen", Body: "<p>Eigen</p>", TextLanguage: locale.Dutch, DefaultKey: mcDomain.DefaultOrderStatus})
	uc := appmc.NewResetMessageTemplateUseCase(newMockGormDB(t, 1), repo, &eventrecordtest.Outbox{}, dutchSettings())

	got, err := uc.Execute(context.Background(), "t-1")

	require.NoError(t, err)
	builtIn := mcDomain.DefaultTexts(mcDomain.DefaultOrderStatus)
	assert.Equal(t, builtIn[locale.Dutch], got.Text())
	assert.Equal(t, builtIn[locale.English], got.Translations[locale.English])
	assert.Equal(t, builtIn[locale.Portuguese], got.Translations[locale.Portuguese])
	assert.Empty(t, got.Missing(locale.Dutch))
}
