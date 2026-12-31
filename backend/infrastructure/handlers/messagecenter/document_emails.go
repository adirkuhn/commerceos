package messagecenter

import (
	"context"
	"log"

	genmc "github.com/adirkuhn/commerceos/api/messagecenter"
	appmc "github.com/adirkuhn/commerceos/application/messagecenter"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
)

// templateOverridesUC tells which workflows' own texts go instead of a
// document email's template (#409).
type templateOverridesUC interface {
	For(ctx context.Context, key string) ([]appmc.WorkflowOverride, error)
}

// WithTemplateOverrides shows on the invoice templates which workflows
// send a text of their own instead.
func (h *Handler) WithTemplateOverrides(o templateOverridesUC) *Handler {
	h.overrides = o
	return h
}

// documentEmailFields marks a template the invoices send themselves: what
// sends it and the trigger it previews with.
func documentEmailFields(t mcDomain.MessageTemplate, out *genmc.MessageTemplate) {
	trigger, ok := mcDomain.DocumentTriggerFor(t.DefaultKey)
	if !ok {
		return
	}
	sentWith, subject := genmc.MessageTemplateSentWith(mcDomain.SentWithInvoices), genmc.TriggerSubject(trigger)
	out.SentWith, out.PreviewTrigger = &sentWith, &subject
}

// withOverrides adds the workflows that override each invoice template.
// Best-effort: workflows that cannot be read leave it out, the templates
// still show.
func (h *Handler) withOverrides(ctx context.Context, out []genmc.MessageTemplate) {
	if h.overrides == nil {
		return
	}
	for i := range out {
		if out[i].SentWith == nil {
			continue
		}
		list, err := h.overrides.For(ctx, out[i].DefaultKey)
		if err != nil {
			log.Printf("message center: template overrides: %v", err)
			return
		}
		overrides := make([]genmc.TemplateOverride, len(list))
		for j, o := range list {
			langs := make([]genmc.TemplateLanguage, len(o.Languages))
			for k, l := range o.Languages {
				langs[k] = genmc.TemplateLanguage(l)
			}
			overrides[j] = genmc.TemplateOverride{WorkflowId: o.WorkflowID, WorkflowName: o.WorkflowName, Languages: langs}
		}
		out[i].OverriddenBy = &overrides
	}
}
