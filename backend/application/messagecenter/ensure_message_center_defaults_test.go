package messagecenter_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	appmc "github.com/adirkuhn/commerceos/application/messagecenter"
	"github.com/adirkuhn/commerceos/domain/locale"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

type stubSetupRepo struct {
	seeded   bool
	marked   int
	unseeded []string
	err      error
	// given are the default keys recorded for the tenant.
	given   []string
	missing []string
	gotKeys []string
}

func (s *stubSetupRepo) SeededDefaults(context.Context) ([]string, error) {
	return s.given, nil
}

func (s *stubSetupRepo) ClaimDefault(_ context.Context, key string, _ time.Time) (bool, error) {
	for _, k := range s.given {
		if k == key {
			return false, nil
		}
	}
	s.given = append(s.given, key)
	return true, nil
}

func (s *stubSetupRepo) ListTenantsMissingDefaults(_ context.Context, keys []string) ([]string, error) {
	s.gotKeys = keys
	return append(append([]string{}, s.unseeded...), s.missing...), s.err
}

func (s *stubSetupRepo) Claim(context.Context, time.Time) (bool, error) {
	if s.err != nil || s.seeded {
		return false, s.err
	}
	s.marked++
	s.seeded = true
	return true, nil
}
func (s *stubSetupRepo) ListUnseededTenants(context.Context) ([]string, error) {
	return s.unseeded, s.err
}

func TestEnsureMessageCenterDefaults_createsEveryDefaultTemplateAndRule(t *testing.T) {
	templates, rules, setup, outbox := &stubMessageTemplateRepo{}, &stubAutomationRuleRepo{}, &stubSetupRepo{}, &eventrecordtest.Outbox{}
	uc := appmc.NewEnsureMessageCenterDefaultsUseCase(newMockGormDB(t, 1), templates, rules, setup, outbox, dutchSettings())

	require.NoError(t, uc.Execute(tenant.AsTenant(context.Background(), "tenant-1")))

	defaults := mcDomain.DefaultTemplates(locale.Dutch)
	require.Len(t, templates.created, len(defaults))
	var withRule []mcDomain.DefaultTemplate
	for i, d := range defaults {
		assert.Equal(t, d.Template.Name, templates.created[i].Name)
		assert.Equal(t, d.Key, templates.created[i].DefaultKey)
		assert.True(t, templates.created[i].Enabled)
		if d.SentWith == "" {
			withRule = append(withRule, d)
		}
	}
	require.Len(t, rules.created, len(withRule), "the invoice emails come without a rule: the invoices send them (#409)")
	for i, d := range withRule {
		assert.Equal(t, d.TriggerSubject, rules.created[i].TriggerSubject)
		assert.Equal(t, "template-1", rules.created[i].TemplateID, "rule points at its template")
		assert.Equal(t, d.Rule.Enabled, rules.created[i].Enabled, d.Key)
		assert.Equal(t, "tenant-1", rules.created[i].TenantID)
	}
	assert.Equal(t, 1, setup.marked)
	assert.Len(t, outbox.Events, len(defaults)+len(withRule), "every template and rule raises its created event")
}

func shopBeforeInvoiceEmails() *stubSetupRepo {
	var given []string
	for _, k := range mcDomain.DefaultKeys() {
		if !mcDomain.IsSelfSentEmail(k) {
			given = append(given, k)
		}
	}
	return &stubSetupRepo{seeded: true, given: given}
}

// #409: a shop that had the Message Center before gets the document
// emails as templates once, without rules.
func TestEnsureMessageCenterDefaults_anExistingShopGetsTheInvoiceEmails(t *testing.T) {
	templates, rules := &stubMessageTemplateRepo{}, &stubAutomationRuleRepo{}
	uc := appmc.NewEnsureMessageCenterDefaultsUseCase(newMockGormDB(t, 1), templates, rules, shopBeforeInvoiceEmails(), &eventrecordtest.Outbox{}, dutchSettings())

	require.NoError(t, uc.Execute(tenant.AsTenant(context.Background(), "tenant-1")))

	require.Len(t, templates.created, 15, "the invoices', the quotes', the orders', the account emails, the supplier issues and the team notification")
	assert.Equal(t, "Factuur", templates.created[0].Name)
	assert.Equal(t, mcDomain.CategoryInvoices, templates.created[0].Category)
	assert.Equal(t, mcDomain.CategoryQuotes, templates.created[4].Category)
	assert.Equal(t, mcDomain.DefaultOrderDocument, templates.created[7].DefaultKey)
	assert.Equal(t, mcDomain.CategoryAccount, templates.created[8].Category)
	assert.Equal(t, "Inloglink", templates.created[8].Name)
	assert.Empty(t, rules.created)
}

func TestEnsureMessageCenterDefaults_runsOncePerTenant(t *testing.T) {
	templates, rules := &stubMessageTemplateRepo{}, &stubAutomationRuleRepo{}
	uc := appmc.NewEnsureMessageCenterDefaultsUseCase(newMockGormDB(t, 1), templates, rules, &stubSetupRepo{seeded: true, given: mcDomain.DefaultKeys()}, &eventrecordtest.Outbox{}, dutchSettings())

	require.NoError(t, uc.Execute(tenant.AsTenant(context.Background(), "tenant-1")))

	assert.Empty(t, templates.created, "deleted defaults don't come back")
	assert.Empty(t, rules.created)
}

func TestEnsureMessageCenterDefaults_skipsTriggersTheTenantAlreadyHandles(t *testing.T) {
	templates := &stubMessageTemplateRepo{}
	rules := &stubAutomationRuleRepo{all: []mcDomain.AutomationRule{{TriggerSubject: mcDomain.TriggerStockCloseToExpiry}}}
	uc := appmc.NewEnsureMessageCenterDefaultsUseCase(newMockGormDB(t, 1), templates, rules, &stubSetupRepo{}, &eventrecordtest.Outbox{}, dutchSettings())

	require.NoError(t, uc.Execute(tenant.AsTenant(context.Background(), "tenant-1")))

	assert.Len(t, templates.created, len(mcDomain.DefaultTemplates(locale.Dutch))-1)
	for _, r := range rules.created {
		assert.NotEqual(t, mcDomain.TriggerStockCloseToExpiry, r.TriggerSubject)
	}
}

func TestEnsureMessageCenterDefaults_errors(t *testing.T) {
	boom := errors.New("boom")
	uc := appmc.NewEnsureMessageCenterDefaultsUseCase(newMockGormDB(t, 0), &stubMessageTemplateRepo{}, &stubAutomationRuleRepo{}, &stubSetupRepo{}, &eventrecordtest.Outbox{}, &stubTenantSettings{err: boom})
	assert.ErrorIs(t, uc.Execute(tenant.AsTenant(context.Background(), "tenant-1")), boom)

	uc = appmc.NewEnsureMessageCenterDefaultsUseCase(newMockGormDB(t, 1), &stubMessageTemplateRepo{}, &stubAutomationRuleRepo{}, &stubSetupRepo{err: boom}, &eventrecordtest.Outbox{}, dutchSettings())
	assert.ErrorIs(t, uc.Execute(tenant.AsTenant(context.Background(), "tenant-1")), boom)
}

type recordingEnsurer struct {
	tenants []string
	failFor string
}

func (r *recordingEnsurer) Execute(ctx context.Context) error {
	id := tenant.IDFromContext(ctx)
	r.tenants = append(r.tenants, id)
	if id == r.failFor {
		return errors.New("boom")
	}
	return nil
}

func TestSeedMessageCenterDefaults_seedsEveryUnseededTenant(t *testing.T) {
	ensurer := &recordingEnsurer{failFor: "t-2"}
	uc := appmc.NewSeedMessageCenterDefaultsUseCase(newMockGormDB(t, 1), &stubSetupRepo{unseeded: []string{"t-1", "t-2", "t-3"}}, ensurer)

	err := uc.Execute(context.Background())

	assert.Equal(t, []string{"t-1", "t-2", "t-3"}, ensurer.tenants, "one failing tenant doesn't stop the others")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "t-2")
}

type listOnly struct{ out []mcDomain.MessageTemplate }

func (l listOnly) Execute(context.Context) ([]mcDomain.MessageTemplate, error) { return l.out, nil }

func TestListMessageTemplatesWithDefaults_seedsBeforeListing(t *testing.T) {
	ensurer := &recordingEnsurer{}
	uc := appmc.NewListMessageTemplatesWithDefaultsUseCase(ensurer, listOnly{out: []mcDomain.MessageTemplate{{ID: "a"}}})

	out, err := uc.Execute(tenant.AsTenant(context.Background(), "t-1"))

	require.NoError(t, err)
	assert.Equal(t, []string{"t-1"}, ensurer.tenants)
	assert.Len(t, out, 1)
}

func TestListMessageTemplatesWithDefaults_seedErrorStopsTheList(t *testing.T) {
	uc := appmc.NewListMessageTemplatesWithDefaultsUseCase(&recordingEnsurer{failFor: "t-1"}, listOnly{})

	_, err := uc.Execute(tenant.AsTenant(context.Background(), "t-1"))

	assert.Error(t, err)
}

func TestEnsureMessageCenterDefaults_withoutATenantDoesNothing(t *testing.T) {
	templates := &stubMessageTemplateRepo{}
	uc := appmc.NewEnsureMessageCenterDefaultsUseCase(newMockGormDB(t, 0), templates, &stubAutomationRuleRepo{}, &stubSetupRepo{}, &eventrecordtest.Outbox{}, dutchSettings())

	require.NoError(t, uc.Execute(tenant.WithSuperAdmin(context.Background())), "a cross-tenant super admin has no tenant to seed")
	assert.Empty(t, templates.created)
}

// A shop that had the defaults before the packing changes messages
// existed: everything but those three was given.
func shopBeforePackingMessages() *stubSetupRepo {
	var given []string
	for _, k := range mcDomain.DefaultKeys() {
		if _, isNew := packingMessageKeys[k]; !isNew {
			given = append(given, k)
		}
	}
	return &stubSetupRepo{seeded: true, given: given}
}

var packingMessageKeys = map[string]bool{
	mcDomain.DefaultItemRefunded: true, mcDomain.DefaultItemReplaced: true, mcDomain.DefaultItemsRefundedReplaced: true,
}

func TestEnsureMessageCenterDefaults_anExistingShopGetsTheNewDefaultsOnce(t *testing.T) {
	templates, rules, setup := &stubMessageTemplateRepo{}, &stubAutomationRuleRepo{}, shopBeforePackingMessages()
	uc := appmc.NewEnsureMessageCenterDefaultsUseCase(newMockGormDB(t, 2), templates, rules, setup, &eventrecordtest.Outbox{}, dutchSettings())
	ctx := tenant.AsTenant(context.Background(), "tenant-1")

	require.NoError(t, uc.Execute(ctx))
	require.NoError(t, uc.Execute(ctx))

	require.Len(t, templates.created, 3, "the three packing changes messages, once")
	for i, tmpl := range templates.created {
		assert.True(t, packingMessageKeys[tmpl.DefaultKey], tmpl.DefaultKey)
		assert.Equal(t, mcDomain.TriggerItemsChanged, rules.created[i].TriggerSubject)
	}
	assert.Equal(t, "Artikel terugbetaald", templates.created[0].Name, "in the shop's language")
}

func TestEnsureMessageCenterDefaults_aDeletedNewDefaultStaysDeleted(t *testing.T) {
	templates, rules, setup := &stubMessageTemplateRepo{}, &stubAutomationRuleRepo{}, shopBeforePackingMessages()
	uc := appmc.NewEnsureMessageCenterDefaultsUseCase(newMockGormDB(t, 2), templates, rules, setup, &eventrecordtest.Outbox{}, dutchSettings())
	ctx := tenant.AsTenant(context.Background(), "tenant-1")
	require.NoError(t, uc.Execute(ctx))
	templates.created, rules.created = nil, nil // the shop deletes them

	require.NoError(t, uc.Execute(ctx))

	assert.Empty(t, templates.created)
	assert.Empty(t, rules.created)
}

func TestEnsureMessageCenterDefaults_anEditedTemplateIsLeftAsItIs(t *testing.T) {
	edited := mcDomain.MessageTemplate{ID: "mine", DefaultKey: mcDomain.DefaultItemRefunded, Name: "Our own words", Subject: "Sorry!"}
	templates := &stubMessageTemplateRepo{all: []mcDomain.MessageTemplate{edited}}
	setup := shopBeforePackingMessages()
	uc := appmc.NewEnsureMessageCenterDefaultsUseCase(newMockGormDB(t, 1), templates, &stubAutomationRuleRepo{}, setup, &eventrecordtest.Outbox{}, dutchSettings())

	require.NoError(t, uc.Execute(tenant.AsTenant(context.Background(), "tenant-1")))

	assert.Empty(t, templates.updated, "never changed")
	require.Len(t, templates.created, 2, "the two it did not have yet")
	for _, tmpl := range templates.created {
		assert.NotEqual(t, mcDomain.DefaultItemRefunded, tmpl.DefaultKey)
	}
	assert.Contains(t, setup.given, mcDomain.DefaultItemRefunded, "recorded, so it is never offered again")
}

func TestSeedMessageCenterDefaults_alsoTopsUpShopsMissingNewDefaults(t *testing.T) {
	ensurer := &recordingEnsurer{}
	setup := &stubSetupRepo{unseeded: []string{"t-new"}, missing: []string{"t-old"}}
	uc := appmc.NewSeedMessageCenterDefaultsUseCase(newMockGormDB(t, 1), setup, ensurer)

	require.NoError(t, uc.Execute(context.Background()))

	assert.Equal(t, []string{"t-new", "t-old"}, ensurer.tenants)
	assert.ElementsMatch(t, append(append(mcDomain.DefaultKeys(), mcDomain.TranslationsFillKey), mcDomain.TextRefreshKeys...), setup.gotKeys)
}

// Once, a shop's built-in templates it never edited get the built-in
// words in the other languages; one it edited keeps every word and has
// the other languages missing (#297 part 4).
func TestEnsureMessageCenterDefaults_fillsTheOtherLanguagesOfUneditedBuiltIns(t *testing.T) {
	builtIn := func(key string, lang locale.Locale) mcDomain.MessageTemplate {
		d, ok := mcDomain.DefaultTemplateFor(key, lang)
		require.True(t, ok)
		tmpl := d.Template
		// As the migration left it: its words in the shop's language,
		// nothing translated.
		tmpl.ID, tmpl.Translations = "t-"+key, nil
		return tmpl
	}
	unedited := builtIn(mcDomain.DefaultOrderStatus, locale.Dutch)
	edited := builtIn(mcDomain.DefaultOrderShipped, locale.Dutch)
	edited.Subject = "Je pakket komt eraan!"
	designed := builtIn(mcDomain.DefaultRefundIssued, locale.Dutch)
	designed.Design = []byte(`{"pages":[]}`)
	// Seeded in English before the shop switched to Dutch.
	english := builtIn(mcDomain.DefaultItemRefunded, locale.English)
	english.TextLanguage = locale.Dutch
	own := mcDomain.MessageTemplate{ID: "t-own", Name: "Mine", Body: "<p>Hoi</p>", TextLanguage: locale.Dutch}

	templates := &stubMessageTemplateRepo{all: []mcDomain.MessageTemplate{unedited, edited, designed, english, own}}
	setup := &stubSetupRepo{seeded: true, given: mcDomain.DefaultKeys()}
	outbox := &eventrecordtest.Outbox{}
	uc := appmc.NewEnsureMessageCenterDefaultsUseCase(newMockGormDB(t, 2), templates, &stubAutomationRuleRepo{}, setup, outbox, dutchSettings())

	require.NoError(t, uc.Execute(tenant.AsTenant(context.Background(), "tenant-1")))

	require.Len(t, templates.updated, 2, "only the unedited built-ins")
	filled := templates.updated[0]
	assert.Equal(t, unedited.ID, filled.ID)
	assert.Equal(t, unedited.Text(), filled.Text(), "not a word of its own changed")
	assert.Equal(t, locale.Dutch, filled.TextLanguage)
	assert.Equal(t, mcDomain.DefaultTexts(mcDomain.DefaultOrderStatus)[locale.English], filled.Translations[locale.English])
	assert.Equal(t, mcDomain.DefaultTexts(mcDomain.DefaultOrderStatus)[locale.Portuguese], filled.Translations[locale.Portuguese])
	assert.Empty(t, filled.Missing(locale.Dutch))

	again := templates.updated[1]
	assert.Equal(t, english.ID, again.ID)
	assert.Equal(t, locale.English, again.TextLanguage, "its words are English: it says so now")
	assert.Contains(t, again.Translations, locale.Dutch)

	assert.Equal(t, []locale.Locale{locale.English, locale.Portuguese}, edited.Missing(locale.Dutch), "the edited one has the others missing")
	require.Len(t, outbox.Events, 2)
	assert.Equal(t, "messagecenter.message_template.updated", outbox.Events[0].Subject)

	templates.updated = nil
	require.NoError(t, uc.Execute(tenant.AsTenant(context.Background(), "tenant-1")))
	assert.Empty(t, templates.updated, "once per shop")
}

// #335: once, a shop's packing changes templates it never edited get the
// words that take the items added with a price off the refund -- in
// every language; edited words are kept.
func TestEnsureMessageCenterDefaults_refreshesUneditedPackingChangesWords(t *testing.T) {
	b, err := os.ReadFile("../../domain/messagecenter/testdata/items_changed_before_335.json")
	require.NoError(t, err)
	var before map[string]map[locale.Locale]mcDomain.TemplateText
	require.NoError(t, json.Unmarshal(b, &before))
	old := func(id, key string, lang locale.Locale) mcDomain.MessageTemplate {
		tmpl := mcDomain.MessageTemplate{ID: id, DefaultKey: key, TextLanguage: lang, Translations: map[locale.Locale]mcDomain.TemplateText{}}
		tmpl.SetText(before[key][lang])
		for l, text := range before[key] {
			if l != lang {
				tmpl.Translations[l] = text
			}
		}
		return tmpl
	}
	untouched := old("t-refunded", mcDomain.DefaultItemRefunded, locale.Dutch)
	partly := old("t-both", mcDomain.DefaultItemsRefundedReplaced, locale.Dutch)
	partly.Subject = "Mijn eigen onderwerp"
	templates := &stubMessageTemplateRepo{all: []mcDomain.MessageTemplate{untouched, partly}}
	setup := &stubSetupRepo{seeded: true, given: append(mcDomain.DefaultKeys(), mcDomain.TranslationsFillKey)}
	outbox := &eventrecordtest.Outbox{}
	uc := appmc.NewEnsureMessageCenterDefaultsUseCase(newMockGormDB(t, 2), templates, &stubAutomationRuleRepo{}, setup, outbox, dutchSettings())

	require.NoError(t, uc.Execute(tenant.AsTenant(context.Background(), "tenant-1")))

	require.Len(t, templates.updated, 2)
	now := mcDomain.DefaultTexts(mcDomain.DefaultItemRefunded)
	assert.Equal(t, now[locale.Dutch], templates.updated[0].Text())
	assert.Equal(t, now[locale.English], templates.updated[0].Translations[locale.English])
	assert.Equal(t, now[locale.Portuguese], templates.updated[0].Translations[locale.Portuguese])

	kept := templates.updated[1]
	assert.Equal(t, "Mijn eigen onderwerp", kept.Subject, "its own edited words are kept")
	assert.Equal(t, partly.Body, kept.Body)
	assert.Equal(t, mcDomain.DefaultTexts(mcDomain.DefaultItemsRefundedReplaced)[locale.English], kept.Translations[locale.English], "the untouched languages still get the new words")
	assert.Equal(t, before[mcDomain.DefaultItemsRefundedReplaced][locale.English], partly.Translations[locale.English], "the template read is not changed in place")
	require.Len(t, outbox.Events, 2)
	assert.Equal(t, "messagecenter.message_template.updated", outbox.Events[0].Subject)

	templates.updated = nil
	require.NoError(t, uc.Execute(tenant.AsTenant(context.Background(), "tenant-1")))
	assert.Empty(t, templates.updated, "once per shop")
}
