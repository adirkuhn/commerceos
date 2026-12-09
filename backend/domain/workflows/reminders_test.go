package workflows_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/workflows"
)

func TestReminders_OffByDefault(t *testing.T) {
	w, err := workflows.New("t-1", workflows.Input{Name: "a", PaymentTermDays: 14}, now)

	require.NoError(t, err)
	assert.Equal(t, workflows.StandardReminders, w.Reminders, "left out: the standard schedule, switched off")
	assert.False(t, w.Reminders.On)
	assert.False(t, workflows.Standard("t-1").Reminders.On)
}

func TestReminders_AsTyped(t *testing.T) {
	r := workflows.Reminders{On: true, ReminderSchedule: invoices.ReminderSchedule{FirstAfterDays: 3, RepeatDays: 10, Max: 2}}
	w, err := workflows.New("t-1", workflows.Input{Name: "a", Reminders: &r,
		ReminderSubjects: map[string]string{"nl": " Herinnering {invoice_number} "},
		ReminderBodies:   map[string]string{"nl": "Al {days_overdue} dagen, herinnering {reminder_count}: {unpaid}.", "en": " "}}, now)

	require.NoError(t, err)
	assert.Equal(t, r, w.Reminders)
	assert.Equal(t, "Herinnering {invoice_number}", w.ReminderSubject("nl"))
	assert.Equal(t, "Al {days_overdue} dagen, herinnering {reminder_count}: {unpaid}.", w.ReminderBody("nl"))
	assert.Equal(t, workflows.StandardReminderBody("en"), w.ReminderBody("en"), "an empty text prints the standard one")
	assert.Equal(t, workflows.StandardReminderSubject("pt-BR"), w.ReminderSubject("pt-BR"))
}

func TestReminders_Refused(t *testing.T) {
	sched := func(first, repeat, max int) *workflows.Reminders {
		return &workflows.Reminders{On: true, ReminderSchedule: invoices.ReminderSchedule{FirstAfterDays: first, RepeatDays: repeat, Max: max}}
	}
	cases := map[string]struct {
		in   workflows.Input
		want error
	}{
		"first 0":                             {workflows.Input{Name: "a", Reminders: sched(0, 7, 3)}, workflows.ErrInvalidReminders},
		"first too late":                      {workflows.Input{Name: "a", Reminders: sched(366, 7, 3)}, workflows.ErrInvalidReminders},
		"repeat 0":                            {workflows.Input{Name: "a", Reminders: sched(7, 0, 3)}, workflows.ErrInvalidReminders},
		"repeat too long":                     {workflows.Input{Name: "a", Reminders: sched(7, 366, 3)}, workflows.ErrInvalidReminders},
		"none":                                {workflows.Input{Name: "a", Reminders: sched(7, 7, 0)}, workflows.ErrInvalidReminders},
		"too many":                            {workflows.Input{Name: "a", Reminders: sched(7, 7, 11)}, workflows.ErrInvalidReminders},
		"long subject":                        {workflows.Input{Name: "a", ReminderSubjects: map[string]string{"en": repeat("x", 201)}}, workflows.ErrSubjectTooLong},
		"subject newline":                     {workflows.Input{Name: "a", ReminderSubjects: map[string]string{"en": "a\nb"}}, workflows.ErrSubjectTooLong},
		"long body":                           {workflows.Input{Name: "a", ReminderBodies: map[string]string{"en": repeat("x", 1001)}}, workflows.ErrTextTooLong},
		"body language":                       {workflows.Input{Name: "a", ReminderBodies: map[string]string{"de": "x"}}, workflows.ErrInvalidLanguage},
		"unknown in body":                     {workflows.Input{Name: "a", ReminderBodies: map[string]string{"en": "{amont}"}}, workflows.ErrUnknownPlaceholder},
		"reminder values in the payment text": {workflows.Input{Name: "a", PaymentTexts: map[string]string{"en": "{reminder_count}"}}, workflows.ErrUnknownPlaceholder},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := workflows.New("t-1", tc.in, now)
			assert.ErrorIs(t, err, tc.want)
		})
	}
}

func TestStandardReminderTexts(t *testing.T) {
	for _, lang := range workflows.Languages {
		assert.Empty(t, workflows.UnknownReminder(workflows.StandardReminderSubject(lang)), lang)
		assert.Empty(t, workflows.UnknownReminder(workflows.StandardReminderBody(lang)), lang)
		assert.Contains(t, workflows.StandardReminderBody(lang), "{payment_reference}", lang)
		assert.Contains(t, workflows.StandardReminderSubject(lang), "{invoice_number}", lang)
	}
	assert.Equal(t, workflows.StandardReminderBody("en"), workflows.StandardReminderBody("fr"))
}

func TestUnknownReminder(t *testing.T) {
	assert.Empty(t, workflows.UnknownReminder("{amount} {reminder_count} {days_overdue}"))
	assert.Equal(t, []string{"nope"}, workflows.UnknownReminder("{nope}"))
	assert.Equal(t, []string{"reminder_count", "days_overdue"}, workflows.Unknown("{reminder_count} {days_overdue}"))
}
