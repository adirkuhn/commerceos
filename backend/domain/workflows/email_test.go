package workflows_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/workflows"
)

func TestEmail_OwnTextsElseStandard(t *testing.T) {
	w, err := workflows.New("t-1", workflows.Input{Name: "a", PaymentTermDays: 14,
		EmailSubjects: map[string]string{"nl": " Factuur {invoice_number} "},
		EmailBodies:   map[string]string{"nl": "Hallo {customer}, {amount} graag voor {due_date}.", "en": " "}}, now)

	require.NoError(t, err)
	assert.Equal(t, "Factuur {invoice_number}", w.EmailSubject("nl"))
	assert.Equal(t, "Hallo {customer}, {amount} graag voor {due_date}.", w.EmailBody("nl"))
	assert.Equal(t, workflows.StandardEmailBody("en"), w.EmailBody("en"))
	assert.Equal(t, workflows.StandardEmailSubject("pt-BR"), w.EmailSubject("pt-BR"))
	assert.Equal(t, workflows.StandardEmailSubject("en"), workflows.StandardEmailSubject("xx"))
}

func TestEmail_StandardTextsNameOnlyKnownValues(t *testing.T) {
	for _, lang := range workflows.Languages {
		assert.Empty(t, workflows.Unknown(workflows.StandardEmailSubject(lang)), lang)
		assert.Empty(t, workflows.Unknown(workflows.StandardEmailBody(lang)), lang)
	}
}

func TestEmail_Refused(t *testing.T) {
	cases := map[string]workflows.Input{
		"unknown value":    {Name: "a", EmailBodies: map[string]string{"en": "{reminder_count}"}},
		"two-line subject": {Name: "a", EmailSubjects: map[string]string{"en": "a\nb"}},
	}
	for name, in := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := workflows.New("t-1", in, now)
			assert.Error(t, err)
		})
	}
}
