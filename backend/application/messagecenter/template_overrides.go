package messagecenter

import (
	"context"
	"fmt"

	"github.com/adirkuhn/commerceos/domain/locale"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
	"github.com/adirkuhn/commerceos/domain/workflows"
)

// workflowLister reads the shop's workflows (application/workflows).
type workflowLister interface {
	List(ctx context.Context) ([]workflows.Workflow, error)
}

// WorkflowOverride is a workflow whose own text goes instead of a document
// email's template, in Languages (#409).
type WorkflowOverride struct {
	WorkflowID   string
	WorkflowName string
	Languages    []locale.Locale
}

// TemplateOverridesUseCase tells which workflows send a document email
// with a text of their own instead of the Message Center's template, so
// the template shows it.
type TemplateOverridesUseCase struct {
	workflows workflowLister
}

func NewTemplateOverridesUseCase(w workflowLister) *TemplateOverridesUseCase {
	return &TemplateOverridesUseCase{workflows: w}
}

// ownTexts are the workflow's texts that go instead of document email
// key's template: a subject and a message by language. None for the
// emails a workflow writes no text for (a credit note, a quote to read, a
// signed quote, an order confirmation) or any other template.
func ownTexts(w workflows.Workflow, key string) []map[string]string {
	switch key {
	case mcDomain.DefaultInvoiceDue:
		return []map[string]string{w.EmailSubjects, w.EmailBodies}
	case mcDomain.DefaultInvoicePaid:
		return []map[string]string{w.PaidEmailSubjects, w.PaidEmailBodies}
	case mcDomain.DefaultInvoiceReminder:
		return []map[string]string{w.ReminderSubjects, w.ReminderBodies}
	case mcDomain.DefaultQuoteOnline:
		return []map[string]string{w.QuoteEmailSubjects, w.QuoteEmailBodies}
	}
	return nil
}

// For is every workflow with a text of its own for template key, with the
// languages it has one in.
func (uc *TemplateOverridesUseCase) For(ctx context.Context, key string) ([]WorkflowOverride, error) {
	if ownTexts(workflows.Workflow{}, key) == nil { // no workflow writes a text for it
		return nil, nil
	}
	all, err := uc.workflows.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("templateOverrides: %w", err)
	}
	var out []WorkflowOverride
	for _, w := range all {
		texts := ownTexts(w, key)
		var langs []locale.Locale
		for _, l := range mcDomain.Languages {
			for _, t := range texts {
				if t[string(l)] != "" {
					langs = append(langs, l)
					break
				}
			}
		}
		if len(langs) > 0 {
			out = append(out, WorkflowOverride{WorkflowID: w.ID, WorkflowName: w.Name, Languages: langs})
		}
	}
	return out, nil
}
