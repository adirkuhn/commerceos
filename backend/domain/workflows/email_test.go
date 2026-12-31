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

func TestPaidTexts_OwnElseStandard(t *testing.T) {
	w, err := workflows.New("t-1", workflows.Input{Name: "a", PaymentTermDays: 14,
		PaymentTexts:      map[string]string{"nl": "Graag {amount} betalen."},
		PaidPaymentTexts:  map[string]string{"nl": " Al betaald, dank je! "},
		EmailSubjects:     map[string]string{"nl": "Factuur {invoice_number}"},
		PaidEmailSubjects: map[string]string{"nl": "Betaalde factuur {invoice_number}"},
		PaidEmailBodies:   map[string]string{"nl": "Hallo {customer}, je factuur is betaald."}}, now)
	require.NoError(t, err)

	assert.Equal(t, "Graag {amount} betalen.", w.PaymentTextFor("nl", false))
	assert.Equal(t, "Al betaald, dank je!", w.PaymentTextFor("nl", true))
	assert.Equal(t, workflows.StandardPaidPaymentText("en"), w.PaymentTextFor("en", true))

	subject, body := w.EmailFor("nl", false)
	assert.Equal(t, "Factuur {invoice_number}", subject)
	assert.Equal(t, workflows.StandardEmailBody("nl"), body)
	subject, body = w.EmailFor("nl", true)
	assert.Equal(t, "Betaalde factuur {invoice_number}", subject)
	assert.Equal(t, "Hallo {customer}, je factuur is betaald.", body)
	subject, body = w.EmailFor("pt-BR", true)
	assert.Equal(t, workflows.StandardPaidEmailSubject("pt-BR"), subject)
	assert.Equal(t, workflows.StandardPaidEmailBody("pt-BR"), body)

	std := workflows.Standard("t-1")
	assert.Equal(t, workflows.StandardPaidPaymentText("nl"), std.PaymentTextFor("nl", true))
}

func TestPaidTexts_StandardOnesDoNotAskToPay(t *testing.T) {
	for _, lang := range workflows.Languages {
		for _, text := range []string{workflows.StandardPaidPaymentText(lang), workflows.StandardPaidEmailSubject(lang), workflows.StandardPaidEmailBody(lang)} {
			assert.NotEmpty(t, text, lang)
			assert.Empty(t, workflows.Unknown(text), lang)
			assert.NotContains(t, text, "{iban}", lang)
			assert.NotContains(t, text, "{due_date}", lang)
		}
	}
}

func TestPaidTexts_CheckedLikeTheOthers(t *testing.T) {
	cases := map[string]workflows.Input{
		"unknown value":    {Name: "a", PaidPaymentTexts: map[string]string{"en": "{reminder_count}"}},
		"two-line subject": {Name: "a", PaidEmailSubjects: map[string]string{"en": "a\nb"}},
		"unknown language": {Name: "a", PaidEmailBodies: map[string]string{"de": "x"}},
	}
	for name, in := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := workflows.New("t-1", in, now)
			assert.Error(t, err)
		})
	}
	_, err := workflows.New("t-1", workflows.Input{Name: "a", PaidPaymentTexts: map[string]string{"en": "Paid to {iban} by {due_date}, ref {payment_reference}."}}, now)
	assert.NoError(t, err, "the payment values stay allowed")
}

// #409: a workflow's own email text for a language goes instead of the
// Message Center's template; without one the template goes.
func TestWorkflow_OwnEmailFor(t *testing.T) {
	w := workflows.Workflow{EmailBodies: map[string]string{"nl": "Eigen tekst {invoice_number}"}, PaidEmailSubjects: map[string]string{"en": "Paid {order_number}"}}

	subject, body, ok := w.OwnEmailFor("nl", false)
	assert.True(t, ok)
	assert.Equal(t, workflows.StandardEmailSubject("nl"), subject, "the half not written is the standard one, as before")
	assert.Equal(t, "Eigen tekst {invoice_number}", body)

	subject, body, ok = w.OwnEmailFor("en", true)
	assert.True(t, ok)
	assert.Equal(t, "Paid {order_number}", subject)
	assert.Equal(t, workflows.StandardPaidEmailBody("en"), body)

	_, _, ok = w.OwnEmailFor("en", false)
	assert.False(t, ok, "nothing of its own: the Message Center's template")
	_, _, ok = w.OwnEmailFor("pt-BR", true)
	assert.False(t, ok)
}

func TestWorkflow_OwnReminderFor(t *testing.T) {
	w := workflows.Workflow{ReminderSubjects: map[string]string{"en": "Late {invoice_number}"}}
	subject, body, ok := w.OwnReminderFor("en")
	assert.True(t, ok)
	assert.Equal(t, "Late {invoice_number}", subject)
	assert.Equal(t, workflows.StandardReminderBody("en"), body)
	_, _, ok = w.OwnReminderFor("nl")
	assert.False(t, ok)
}

func TestPlaceholders_OfferTheOrderAndTheFirstName(t *testing.T) {
	assert.Empty(t, workflows.Unknown("Hi {customer_first_name}, order {order_number}"))
}
