package messagecenter

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/locale"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"gorm.io/gorm"
)

// EnsureMessageCenterDefaultsUseCase gives the tenant in ctx every default
// template with its rule (mcDomain.DefaultTemplates, in the tenant's
// language), all enabled, so the tenant only switches off what it doesn't
// want. Each default is given once per tenant (SetupRepository records
// its key): the first run gives them all, and a later one only defaults
// added since (e.g. the packing changes messages for a shop that had the
// others) -- one the tenant deleted never comes back and one it edited is
// never touched. A default is passed over (and recorded) when the tenant
// has a template from it already, or -- on the first run -- a rule of its
// own for its trigger.
type EnsureMessageCenterDefaultsUseCase struct {
	db           *gorm.DB
	templateRepo mcDomain.MessageTemplateRepository
	ruleRepo     mcDomain.AutomationRuleRepository
	setup        mcDomain.SetupRepository
	outbox       eventrecord.Enqueuer
	settings     tenantSettingsGetter
}

func NewEnsureMessageCenterDefaultsUseCase(db *gorm.DB, templateRepo mcDomain.MessageTemplateRepository, ruleRepo mcDomain.AutomationRuleRepository,
	setup mcDomain.SetupRepository, outbox eventrecord.Enqueuer, settings tenantSettingsGetter) *EnsureMessageCenterDefaultsUseCase {
	return &EnsureMessageCenterDefaultsUseCase{db: db, templateRepo: templateRepo, ruleRepo: ruleRepo, setup: setup, outbox: outbox, settings: settings}
}

func (uc *EnsureMessageCenterDefaultsUseCase) Execute(ctx context.Context) error {
	if tenant.IDFromContext(ctx) == "" {
		return nil
	}
	s, err := uc.settings.Execute(ctx)
	if err != nil {
		return fmt.Errorf("ensureMessageCenterDefaults: %w", err)
	}
	err = tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		now := time.Now()
		firstRun, err := uc.setup.Claim(ctx, now)
		if err != nil {
			return err
		}
		given, err := uc.setup.SeededDefaults(ctx)
		if err != nil {
			return err
		}
		if err := uc.fillTranslations(ctx, given, now); err != nil {
			return err
		}
		if err := uc.refreshTexts(ctx, given, now); err != nil {
			return err
		}
		todo := missingDefaults(mcDomain.DefaultTemplates(s.Language), given)
		if len(todo) == 0 {
			return nil
		}
		rules, err := uc.ruleRepo.ListByTenant(ctx)
		if err != nil {
			return err
		}
		handled := make(map[string]bool, len(rules))
		for _, r := range rules {
			handled[r.TriggerSubject] = true
		}
		templates, err := uc.templateRepo.ListByTenant(ctx)
		if err != nil {
			return err
		}
		has := make(map[string]bool, len(templates))
		for _, t := range templates {
			has[t.DefaultKey] = true
		}
		for _, d := range todo {
			claimed, err := uc.setup.ClaimDefault(ctx, d.Key, now)
			if err != nil {
				return err
			}
			if !claimed || has[d.Key] || (firstRun && handled[d.TriggerSubject]) {
				continue
			}
			if err := uc.create(ctx, d, now); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("ensureMessageCenterDefaults: %w", err)
	}
	return nil
}

// fillTranslations gives, once per shop, every built-in template it never
// edited the built-in words in the other languages (#297 part 4). One it
// edited keeps its words, the others missing -- the editor offers to start
// them from the built-in text. A template made from now on comes with all
// languages already.
func (uc *EnsureMessageCenterDefaultsUseCase) fillTranslations(ctx context.Context, given []string, now time.Time) error {
	if slices.Contains(given, mcDomain.TranslationsFillKey) {
		return nil
	}
	claimed, err := uc.setup.ClaimDefault(ctx, mcDomain.TranslationsFillKey, now)
	if err != nil || !claimed {
		return err
	}
	templates, err := uc.templateRepo.ListByTenant(ctx)
	if err != nil {
		return err
	}
	for i := range templates {
		t := &templates[i]
		own, unedited := t.IsUnedited()
		if !unedited || len(t.Translations) > 0 {
			continue
		}
		before := *t
		t.TextLanguage, t.Translations = own, map[locale.Locale]mcDomain.TemplateText{}
		for l, text := range mcDomain.DefaultTexts(t.DefaultKey) {
			if l != own {
				t.Translations[l] = text
			}
		}
		t.UpdatedAt = now
		if err := uc.templateRepo.Update(ctx, t); err != nil {
			return err
		}
		if err := eventrecord.Record(ctx, uc.outbox, events.MessageTemplateUpdated, t.ID, eventrecord.NewChanges().
			Set("text_language", string(before.TextLanguage), string(t.TextLanguage)).
			Set("languages", languagesWithWords(before), languagesWithWords(*t)).
			Set("translations", translationsDigest(before.Translations), translationsDigest(t.Translations)).
			Set("translations_filled", "", t.DefaultKey)); err != nil {
			return err
		}
	}
	return nil
}

// refreshTexts gives, once per shop and refresh (mcDomain.TextRefreshKeys),
// the templates whose words it never edited -- in any language -- the
// current built-in words: the packing changes that take the items added
// with a price off the refund (#335), the refunds that name the item and
// what is left (#342). Edited words are kept.
func (uc *EnsureMessageCenterDefaultsUseCase) refreshTexts(ctx context.Context, given []string, now time.Time) error {
	claimedAny := false
	for _, key := range mcDomain.TextRefreshKeys {
		if slices.Contains(given, key) {
			continue
		}
		claimed, err := uc.setup.ClaimDefault(ctx, key, now)
		if err != nil {
			return err
		}
		claimedAny = claimedAny || claimed
	}
	if !claimedAny {
		return nil
	}
	templates, err := uc.templateRepo.ListByTenant(ctx)
	if err != nil {
		return err
	}
	for i := range templates {
		t := &templates[i]
		before := *t
		changed := false
		if text, ok := mcDomain.RefreshedDefaultText(t.DefaultKey, t.Text()); ok {
			t.SetText(text)
			changed = true
		}
		if len(t.Translations) > 0 {
			t.Translations = maps.Clone(t.Translations)
		}
		for l, own := range t.Translations {
			if text, ok := mcDomain.RefreshedDefaultText(t.DefaultKey, own); ok {
				t.Translations[l], changed = text, true
			}
		}
		if !changed {
			continue
		}
		t.UpdatedAt = now
		if err := uc.templateRepo.Update(ctx, t); err != nil {
			return err
		}
		if err := eventrecord.Record(ctx, uc.outbox, events.MessageTemplateUpdated, t.ID, eventrecord.NewChanges().
			Set("body", before.Body, t.Body).Set("text_body", before.TextBody, t.TextBody).
			Set("translations", translationsDigest(before.Translations), translationsDigest(t.Translations)).
			Set("refreshed_texts", "", t.DefaultKey)); err != nil {
			return err
		}
	}
	return nil
}

// missingDefaults are the defaults not given yet.
func missingDefaults(defaults []mcDomain.DefaultTemplate, given []string) []mcDomain.DefaultTemplate {
	done := make(map[string]bool, len(given))
	for _, k := range given {
		done[k] = true
	}
	var out []mcDomain.DefaultTemplate
	for _, d := range defaults {
		if !done[d.Key] {
			out = append(out, d)
		}
	}
	return out
}

func (uc *EnsureMessageCenterDefaultsUseCase) create(ctx context.Context, d mcDomain.DefaultTemplate, now time.Time) error {
	tmpl := d.Template
	tmpl.TenantID, tmpl.CreatedAt, tmpl.UpdatedAt = tenant.IDFromContext(ctx), now, now
	if err := uc.templateRepo.Create(ctx, &tmpl); err != nil {
		return err
	}
	if err := eventrecord.Record(ctx, uc.outbox, events.MessageTemplateCreated, tmpl.ID, eventrecord.Data{
		"name": tmpl.Name, "category": string(tmpl.Category), "channels": tmpl.Channels, "default_key": tmpl.DefaultKey,
	}); err != nil {
		return err
	}
	if d.SentWith != "" {
		return nil // sent by the documents themselves (#409): no rule
	}
	rule := d.Rule
	rule.TenantID, rule.TemplateID, rule.CreatedAt, rule.UpdatedAt = tmpl.TenantID, tmpl.ID, now, now
	if err := uc.ruleRepo.Create(ctx, &rule); err != nil {
		return err
	}
	return eventrecord.Record(ctx, uc.outbox, events.AutomationRuleCreated, rule.ID, eventrecord.Data{
		"name": rule.Name, "trigger_subject": rule.TriggerSubject, "template_id": rule.TemplateID,
	})
}

// defaultsEnsurer is EnsureMessageCenterDefaultsUseCase narrowed to point
// of use.
type defaultsEnsurer interface {
	Execute(ctx context.Context) error
}

// SeedMessageCenterDefaultsUseCase gives every tenant the defaults it
// hasn't had yet -- run when the scheduler starts, so existing tenants get
// them (and defaults added since) without opening the Message Center. A
// failing tenant doesn't stop the others.
type SeedMessageCenterDefaultsUseCase struct {
	db      *gorm.DB
	setup   mcDomain.SetupRepository
	ensurer defaultsEnsurer
}

func NewSeedMessageCenterDefaultsUseCase(db *gorm.DB, setup mcDomain.SetupRepository, ensurer defaultsEnsurer) *SeedMessageCenterDefaultsUseCase {
	return &SeedMessageCenterDefaultsUseCase{db: db, setup: setup, ensurer: ensurer}
}

func (uc *SeedMessageCenterDefaultsUseCase) Execute(ctx context.Context) error {
	var tenants []string
	err := tenant.WithTenant(tenant.WithSuperAdmin(ctx), uc.db, func(ctx context.Context) error {
		var err error
		tenants, err = uc.setup.ListTenantsMissingDefaults(ctx, append(append(mcDomain.DefaultKeys(), mcDomain.TranslationsFillKey), mcDomain.TextRefreshKeys...))
		return err
	})
	if err != nil {
		return fmt.Errorf("seedMessageCenterDefaults: %w", err)
	}
	var failures []error
	for _, id := range tenants {
		if err := uc.ensurer.Execute(tenant.AsTenant(ctx, id)); err != nil {
			failures = append(failures, fmt.Errorf("tenant %s: %w", id, err))
		}
	}
	if len(failures) > 0 {
		return fmt.Errorf("seedMessageCenterDefaults: %w", errors.Join(failures...))
	}
	return nil
}

// templateLister is ListMessageTemplatesUseCase narrowed to point of use.
type templateLister interface {
	Execute(ctx context.Context) ([]mcDomain.MessageTemplate, error)
}

// ListMessageTemplatesWithDefaultsUseCase lists the tenant's templates
// after making sure it got the defaults -- how a brand-new tenant gets
// them the first time it opens the Message Center.
type ListMessageTemplatesWithDefaultsUseCase struct {
	ensurer defaultsEnsurer
	list    templateLister
}

func NewListMessageTemplatesWithDefaultsUseCase(ensurer defaultsEnsurer, list templateLister) *ListMessageTemplatesWithDefaultsUseCase {
	return &ListMessageTemplatesWithDefaultsUseCase{ensurer: ensurer, list: list}
}

func (uc *ListMessageTemplatesWithDefaultsUseCase) Execute(ctx context.Context) ([]mcDomain.MessageTemplate, error) {
	if err := uc.ensurer.Execute(ctx); err != nil {
		return nil, fmt.Errorf("listMessageTemplates: %w", err)
	}
	return uc.list.Execute(ctx)
}
