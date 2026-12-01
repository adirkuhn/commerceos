package workflows_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/workflows"
)

var now = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

func TestNew(t *testing.T) {
	w, err := workflows.New("t-1", workflows.Input{Name: "  Wholesale ", PaymentTermDays: 30,
		PaymentTexts: map[string]string{"nl": " Betaal {amount} voor {due_date}. ", "en": "  "}}, now)

	require.NoError(t, err)
	assert.Equal(t, "Wholesale", w.Name)
	assert.Equal(t, 30, w.PaymentTermDays)
	assert.Equal(t, map[string]string{"nl": "Betaal {amount} voor {due_date}."}, w.PaymentTexts, "trimmed; an empty text is left out")
	assert.Equal(t, "Betaal {amount} voor {due_date}.", w.PaymentText("nl"))
	assert.Equal(t, workflows.StandardPaymentText("en"), w.PaymentText("en"), "a language without its own text prints the standard one")
}

func TestNew_Refused(t *testing.T) {
	cases := map[string]struct {
		in   workflows.Input
		want error
	}{
		"no name":        {workflows.Input{Name: " "}, workflows.ErrNameRequired},
		"long name":      {workflows.Input{Name: repeat("x", 81)}, workflows.ErrNameTooLong},
		"negative term":  {workflows.Input{Name: "a", PaymentTermDays: -1}, workflows.ErrInvalidPaymentTerm},
		"term too long":  {workflows.Input{Name: "a", PaymentTermDays: 366}, workflows.ErrInvalidPaymentTerm},
		"other language": {workflows.Input{Name: "a", PaymentTexts: map[string]string{"de": "x"}}, workflows.ErrInvalidLanguage},
		"long text":      {workflows.Input{Name: "a", PaymentTexts: map[string]string{"en": repeat("x", 1001)}}, workflows.ErrTextTooLong},
		"unknown value":  {workflows.Input{Name: "a", PaymentTexts: map[string]string{"en": "Pay {amont} now"}}, workflows.ErrUnknownPlaceholder},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := workflows.New("t-1", tc.in, now)
			assert.ErrorIs(t, err, tc.want)
		})
	}
}

func TestNew_UnknownPlaceholderNamed(t *testing.T) {
	_, err := workflows.New("t-1", workflows.Input{Name: "a", PaymentTexts: map[string]string{"en": "{amont} {x} {amont}"}}, now)
	assert.EqualError(t, err, "the text names a value that does not exist: {amont}, {x}")
}

func TestStandard(t *testing.T) {
	s := workflows.Standard("t-1")
	assert.True(t, s.IsDefault)
	assert.Empty(t, s.ID)
	assert.Equal(t, 14, s.PaymentTermDays)
	for _, lang := range workflows.Languages {
		assert.Empty(t, workflows.Unknown(s.PaymentText(lang)), lang)
		assert.Contains(t, s.PaymentText(lang), "{payment_reference}", lang)
	}
	assert.Equal(t, workflows.StandardPaymentText("en"), workflows.StandardPaymentText("fr"))
}

func TestFor(t *testing.T) {
	a := workflows.Workflow{ID: "a", Name: "A"}
	b := workflows.Workflow{ID: "b", Name: "B", IsDefault: true}
	c := workflows.Workflow{ID: "c", Name: "C"}
	all := []workflows.Workflow{a, b, c}
	id := func(s string) *string { return &s }

	assert.Equal(t, "c", workflows.For(all, "t-1", id("c"), id("a")).ID, "the invoice's own first")
	assert.Equal(t, "a", workflows.For(all, "t-1", nil, id("a")).ID, "then the customer's")
	assert.Equal(t, "b", workflows.For(all, "t-1", id("gone"), nil).ID, "then the default")
	assert.Equal(t, "Standard", workflows.For(nil, "t-1").Name, "else Standard")
}

func repeat(s string, n int) string { return strings.Repeat(s, n) }

func TestSetPaymentText(t *testing.T) {
	w, err := workflows.New("t-1", workflows.Input{Name: "Wholesale", PaymentTexts: map[string]string{"en": "Pay {amount}."}}, now)
	require.NoError(t, err)
	later := now.Add(time.Hour)

	require.NoError(t, w.SetPaymentText("nl", " Betaal {amount} vóór {due_date}. ", later))

	assert.Equal(t, "Betaal {amount} vóór {due_date}.", w.PaymentText("nl"))
	assert.Equal(t, "Pay {amount}.", w.PaymentText("en"), "other languages keep theirs")
	assert.Equal(t, later, w.UpdatedAt)
}

func TestSetPaymentText_backToStandard(t *testing.T) {
	w, err := workflows.New("t-1", workflows.Input{Name: "Wholesale", PaymentTexts: map[string]string{"en": "Pay {amount}.", "nl": "Betaal."}}, now)
	require.NoError(t, err)

	require.NoError(t, w.SetPaymentText("en", "  ", now))
	require.NoError(t, w.SetPaymentText("nl", workflows.StandardPaymentText("nl"), now))

	assert.Empty(t, w.PaymentTexts, "an empty or standard text follows the standard")
	assert.Equal(t, workflows.StandardPaymentText("en"), w.PaymentText("en"))
}

func TestSetPaymentText_Refused(t *testing.T) {
	w, err := workflows.New("t-1", workflows.Input{Name: "Wholesale"}, now)
	require.NoError(t, err)

	assert.ErrorIs(t, w.SetPaymentText("de", "x", now), workflows.ErrInvalidLanguage)
	assert.ErrorIs(t, w.SetPaymentText("en", repeat("x", 1001), now), workflows.ErrTextTooLong)
	err = w.SetPaymentText("en", "Pay {amont} by {due}", now)
	assert.ErrorIs(t, err, workflows.ErrUnknownPlaceholder)
	assert.Contains(t, err.Error(), "{amont}, {due}")
	assert.ErrorIs(t, w.SetPaymentText("en", "Reminder {reminder_count}", now), workflows.ErrUnknownPlaceholder, "a reminder's values are not a payment text's")
	assert.Empty(t, w.PaymentTexts)
}
