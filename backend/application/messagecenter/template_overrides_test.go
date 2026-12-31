package messagecenter_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appmc "github.com/adirkuhn/commerceos/application/messagecenter"
	"github.com/adirkuhn/commerceos/domain/locale"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
	"github.com/adirkuhn/commerceos/domain/workflows"
)

type listedWorkflows struct {
	all []workflows.Workflow
	err error
}

func (l listedWorkflows) List(context.Context) ([]workflows.Workflow, error) { return l.all, l.err }

// #409: the Message Center shows where a workflow's own text goes instead
// of the template, and in which languages.
func TestTemplateOverrides_TheWorkflowsWithTextsOfTheirOwn(t *testing.T) {
	uc := appmc.NewTemplateOverridesUseCase(listedWorkflows{all: []workflows.Workflow{
		{ID: "wf-b2b", Name: "B2B", EmailBodies: map[string]string{"nl": "Eigen", "en": ""}, EmailSubjects: map[string]string{"pt-BR": "Própria"}},
		{ID: "wf-shop", Name: "Shop", PaidEmailBodies: map[string]string{"en": "Paid"}, ReminderSubjects: map[string]string{"nl": "Late"}},
		{ID: "wf-std", Name: "Standard"},
	}})

	due, err := uc.For(context.Background(), mcDomain.DefaultInvoiceDue)
	require.NoError(t, err)
	assert.Equal(t, []appmc.WorkflowOverride{{WorkflowID: "wf-b2b", WorkflowName: "B2B", Languages: []locale.Locale{locale.Dutch, locale.Portuguese}}}, due)

	paid, _ := uc.For(context.Background(), mcDomain.DefaultInvoicePaid)
	assert.Equal(t, []appmc.WorkflowOverride{{WorkflowID: "wf-shop", WorkflowName: "Shop", Languages: []locale.Locale{locale.English}}}, paid)

	reminder, _ := uc.For(context.Background(), mcDomain.DefaultInvoiceReminder)
	assert.Equal(t, "wf-shop", reminder[0].WorkflowID)

	credit, _ := uc.For(context.Background(), mcDomain.DefaultCreditNote)
	assert.Empty(t, credit, "a workflow has no credit note texts")

	other, _ := uc.For(context.Background(), mcDomain.DefaultOrderStatus)
	assert.Empty(t, other, "only document emails")
}

func TestTemplateOverrides_Error(t *testing.T) {
	boom := errors.New("boom")
	_, err := appmc.NewTemplateOverridesUseCase(listedWorkflows{err: boom}).For(context.Background(), mcDomain.DefaultInvoiceDue)
	assert.ErrorIs(t, err, boom)
}
