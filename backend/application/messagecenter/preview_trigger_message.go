package messagecenter

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/adirkuhn/commerceos/domain/locale"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
	"github.com/adirkuhn/commerceos/domain/messaging"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// PreviewState is whether an event's customer message would go, and why
// not.
type PreviewState string

const (
	PreviewReady PreviewState = "ready"
	// PreviewNoRule: no rule of the trigger fits the event.
	PreviewNoRule PreviewState = "no_rule"
	// PreviewRuleDisabled: the rule that fits is switched off.
	PreviewRuleDisabled PreviewState = "rule_disabled"
	// PreviewTemplateDisabled: its template is switched off.
	PreviewTemplateDisabled PreviewState = "template_disabled"
	// PreviewNoRecipient: the customer has no address for its channels.
	PreviewNoRecipient PreviewState = "no_recipient"
)

// TriggerMessagePreview is the message an event would send the customer:
// the rule and template it comes from, the channel and address it goes
// to, and its words as the shop's template writes them (Body is HTML for
// email, text for WhatsApp).
type TriggerMessagePreview struct {
	State        PreviewState
	RuleID       string
	TemplateID   string
	TemplateName string
	Channel      messaging.Channel
	Recipient    string
	Subject      string
	Body         string
	// Language is what the message is written in; Wanted the language it
	// is for (they differ when the template has no words in Wanted).
	Language, Wanted locale.Locale
}

// PreviewTriggerMessageUseCase renders, without sending, the customer
// message an event of subject would send: the first enabled rule that
// fits it (the engine's own data, conditions and audience), in its first
// channel the customer can be reached on -- email before WhatsApp when the
// template has both. Nothing is saved.
type PreviewTriggerMessageUseCase struct {
	engine *EvaluateAutomationRulesUseCase
}

func NewPreviewTriggerMessageUseCase(engine *EvaluateAutomationRulesUseCase) *PreviewTriggerMessageUseCase {
	return &PreviewTriggerMessageUseCase{engine: engine}
}

func (uc *PreviewTriggerMessageUseCase) Execute(ctx context.Context, subject string, payload map[string]any) (*TriggerMessagePreview, error) {
	trigger, ok := mcDomain.TriggerFor(subject)
	if !ok {
		return nil, fmt.Errorf("previewTriggerMessage: unknown trigger %q", subject)
	}
	// What the consumer gets: the payload through JSON.
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("previewTriggerMessage: %w", err)
	}
	var event map[string]any
	if err := json.Unmarshal(raw, &event); err != nil {
		return nil, fmt.Errorf("previewTriggerMessage: %w", err)
	}

	out := &TriggerMessagePreview{State: PreviewNoRule}
	e := uc.engine
	err = tenant.WithTenant(ctx, e.db, func(ctx context.Context) error {
		all, err := e.ruleRepo.ListByTenant(ctx)
		if err != nil {
			return err
		}
		data, message, err := e.messageData(ctx, trigger, event)
		if err != nil {
			return err
		}
		order, want := message.order, message.language()
		texts := &languageTexts{uc: e, m: message, byLang: map[locale.Locale]map[string]any{message.shop(): data}}
		out.Wanted = want
		rule, state := fittingRule(all, subject, data)
		if rule == nil {
			out.State = state
			return nil
		}
		template, err := e.templateRepo.FindByID(ctx, rule.TemplateID)
		if err != nil {
			return err
		}
		out.RuleID, out.TemplateID, out.TemplateName = rule.ID, template.ID, template.Name
		if !template.Enabled {
			out.State = PreviewTemplateDisabled
			return nil
		}
		resolver, ok := e.audiences[trigger.Audience.Kind]
		if !ok {
			return fmt.Errorf("no audience resolver for %q", trigger.Audience.Kind)
		}
		aud, err := resolver.resolve(ctx, trigger.Audience, order)
		if err != nil {
			return err
		}
		conns, err := e.connRepo.ListByTenant(ctx)
		if err != nil {
			return err
		}
		channels := previewChannels(template.Channels, rule.ChannelOverride)
		out.State = PreviewNoRecipient
		if len(channels) > 0 {
			out.Channel = channels[0]
		}
		for _, ch := range channels {
			if ch == messaging.ChannelWhatsApp && findWhatsAppConnection(conns) == nil {
				continue
			}
			addresses := channelAddresses(ch, aud.recipients, nil)
			if len(addresses) == 0 {
				continue
			}
			out.State, out.Channel, out.Recipient = PreviewReady, ch, addresses[0]
			subjectLine, body, used, err := texts.written(ctx, template, want, ch)
			if err != nil {
				return err
			}
			out.Body, out.Language = body, used
			if ch == messaging.ChannelEmail {
				out.Subject = subjectLine
			}
			return nil
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("previewTriggerMessage: %w", err)
	}
	return out, nil
}

// fittingRule is the first enabled rule of subject whose conditions fit
// data; without one, why: one that fits is off, or none fits.
func fittingRule(rules []mcDomain.AutomationRule, subject string, data map[string]any) (*mcDomain.AutomationRule, PreviewState) {
	state := PreviewNoRule
	for i := range rules {
		r := rules[i]
		if r.TriggerSubject != subject || !r.Matches(data) {
			continue
		}
		if r.Enabled {
			return &r, PreviewReady
		}
		state = PreviewRuleDisabled
	}
	return nil, state
}

// previewChannels are the channels a rule sends on, email first.
func previewChannels(channels []messaging.Channel, override *messaging.Channel) []messaging.Channel {
	if override != nil {
		return []messaging.Channel{*override}
	}
	var out []messaging.Channel
	for _, ch := range channels {
		if ch == messaging.ChannelEmail {
			out = append([]messaging.Channel{ch}, out...)
		} else {
			out = append(out, ch)
		}
	}
	return out
}
