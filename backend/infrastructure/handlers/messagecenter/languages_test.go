package messagecenter_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appmc "github.com/adirkuhn/commerceos/application/messagecenter"
	"github.com/adirkuhn/commerceos/domain/locale"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
)

// A template's words per language go in and come out (#297 part 4).
func TestCreateMessageTemplateHandler_passesTheLanguages(t *testing.T) {
	create := &stubCreateTemplate{out: &mcDomain.MessageTemplate{ID: "template-1", TextLanguage: locale.Dutch, Body: "<p>Hoi</p>",
		Translations: map[locale.Locale]mcDomain.TemplateText{locale.English: {Subject: "Hi", Body: "<p>Hi</p>"}, locale.Portuguese: {}},
		CreatedAt: time.Now(), UpdatedAt: time.Now()}}
	h := newHandler(nil, create, nil, nil, nil, nil, nil, nil)
	body := `{"name":"N","category":"purchase","channels":["email"],"body":"<p>Hoi</p>","text_language":"nl",
		"translations":{"en":{"subject":"Hi","body":"<p>Hi</p>","design":{"pages":[]}}}}`

	w := doRequest(newTestRouter(h), http.MethodPost, "/api/v1/message-templates", body)

	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, locale.Dutch, create.got.TextLanguage)
	require.Contains(t, create.got.Translations, locale.English)
	assert.Equal(t, "<p>Hi</p>", create.got.Translations[locale.English].Body)
	require.NotNil(t, create.got.Translations[locale.English].Design)
	assert.JSONEq(t, `{"pages":[]}`, string(*create.got.Translations[locale.English].Design))
	assert.Contains(t, w.Body.String(), `"text_language":"nl"`)
	assert.Contains(t, w.Body.String(), `"translations":{"en":{"body":"\u003cp\u003eHi\u003c/p\u003e","design":null,"subject":"Hi","text_body":""}}`,
		"a missing language is left out")
}

func TestUpdateMessageTemplateHandler_translationsLeftOutAreKept(t *testing.T) {
	update := &stubUpdateTemplate{out: &mcDomain.MessageTemplate{ID: "template-1"}}
	h := newHandler(nil, nil, update, nil, nil, nil, nil, nil)

	w := doRequest(newTestRouter(h), http.MethodPatch, "/api/v1/message-templates/template-1",
		`{"name":"U","category":"purchase","channels":["email"],"body":"hi","enabled":true}`)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Nil(t, update.got.Translations)

	w = doRequest(newTestRouter(h), http.MethodPatch, "/api/v1/message-templates/template-1",
		`{"name":"U","category":"purchase","channels":["email"],"body":"hi","enabled":true,"translations":{}}`)
	require.Equal(t, http.StatusOK, w.Code)
	require.NotNil(t, update.got.Translations)
	assert.Empty(t, *update.got.Translations, "an empty set: every other language missing")
}

func TestMessageTemplateHandlers_anUnknownLanguageIs422(t *testing.T) {
	h := newHandler(nil, &stubCreateTemplate{err: mcDomain.ErrTemplateLanguageInvalid}, nil, nil, nil, nil, nil, nil)
	w := doRequest(newTestRouter(h), http.MethodPost, "/api/v1/message-templates",
		`{"name":"N","category":"purchase","channels":["email"],"body":"x","translations":{"de":{"body":"x"}}}`)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Contains(t, w.Body.String(), "MESSAGE_TEMPLATE_LANGUAGE_INVALID")

	preview := &stubPreview{err: mcDomain.ErrTemplateLanguageInvalid}
	h = newHandler(nil, nil, nil, nil, nil, nil, nil, nil).WithTemplateTools(preview, &stubUploadImage{})
	w = doRequest(newTestRouter(h), http.MethodPost, "/api/v1/message-templates/preview", `{"trigger_subject":"storefront.order.placed","language":"de"}`)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Equal(t, locale.Locale("de"), preview.got.Language, "passed on for the use case to refuse")
}

func TestPreviewMessageTemplateHandler_inALanguage(t *testing.T) {
	preview := &stubPreview{out: &appmc.PreviewTemplate{}}
	h := newHandler(nil, nil, nil, nil, nil, nil, nil, nil).WithTemplateTools(preview, &stubUploadImage{})

	w := doRequest(newTestRouter(h), http.MethodPost, "/api/v1/message-templates/preview", `{"trigger_subject":"storefront.order.placed","language":"pt-BR"}`)

	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, locale.Portuguese, preview.got.Language)
}
