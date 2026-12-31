package workflows_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/workflows"
)

func TestQuotes_StandardIsNotOnline(t *testing.T) {
	w, err := workflows.New("t-1", workflows.Input{Name: "a"}, now)
	require.NoError(t, err)

	assert.Equal(t, workflows.StandardQuoteSettings, w.Quotes)
	assert.False(t, w.Quotes.Signing)
	assert.Equal(t, 30, w.Quotes.LinkDays)
	assert.Equal(t, workflows.StandardQuoteSettings, workflows.Standard("t-1").Quotes)
}

func TestQuotes_Kept(t *testing.T) {
	wh := "wh-1"
	w, err := workflows.New("t-1", workflows.Input{Name: "a",
		Quotes:             &workflows.QuoteSettings{Signing: true, LinkDays: 14, ShopSignsFirst: true, AutoOrder: true, OrderWarehouseID: &wh},
		QuoteEmailSubjects: map[string]string{"nl": " Offerte {quote_number} "},
		QuoteEmailBodies:   map[string]string{"en": "See {link} for {amount}, valid until {valid_until}."},
	}, now)
	require.NoError(t, err)

	assert.Equal(t, workflows.QuoteSettings{Signing: true, LinkDays: 14, ShopSignsFirst: true, AutoOrder: true, OrderWarehouseID: &wh}, w.Quotes)
	assert.Equal(t, "Offerte {quote_number}", w.QuoteEmailSubject("nl"))
	assert.Equal(t, "Quote {quote_number} from {company}", w.QuoteEmailSubject("en"), "the standard subject")
	assert.Equal(t, "See {link} for {amount}, valid until {valid_until}.", w.QuoteEmailBody("en"))
	assert.Contains(t, w.QuoteEmailBody("pt-BR"), "orçamento {quote_number}")
}

func TestQuotes_Refused(t *testing.T) {
	empty := ""
	cases := map[string]struct {
		in   workflows.Input
		want error
	}{
		"link 0 days":       {workflows.Input{Name: "a", Quotes: &workflows.QuoteSettings{LinkDays: 0}}, workflows.ErrInvalidQuoteLinkDays},
		"link over a year":  {workflows.Input{Name: "a", Quotes: &workflows.QuoteSettings{LinkDays: 366}}, workflows.ErrInvalidQuoteLinkDays},
		"order, no stock":   {workflows.Input{Name: "a", Quotes: &workflows.QuoteSettings{LinkDays: 30, AutoOrder: true, OrderWarehouseID: &empty}}, workflows.ErrQuoteOrderWarehouse},
		"invoice-only name": {workflows.Input{Name: "a", QuoteEmailBodies: map[string]string{"en": "Pay by {due_date}"}}, workflows.ErrUnknownPlaceholder},
		"two-line subject":  {workflows.Input{Name: "a", QuoteEmailSubjects: map[string]string{"en": "a\nb"}}, workflows.ErrSubjectTooLong},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := workflows.New("t-1", tc.in, now)
			assert.ErrorIs(t, err, tc.want)
		})
	}
}

// #409: a workflow's own online quote text goes instead of the Message
// Center template, in the languages it wrote one.
func TestWorkflow_OwnQuoteEmail(t *testing.T) {
	w := workflows.Workflow{QuoteEmailSubjects: map[string]string{"nl": "Offerte"}, QuoteEmailBodies: map[string]string{"en": "Hi {link}"}}
	assert.True(t, w.OwnQuoteEmail("nl"))
	assert.True(t, w.OwnQuoteEmail("en"))
	assert.False(t, w.OwnQuoteEmail("pt-BR"))
	assert.False(t, workflows.Workflow{}.OwnQuoteEmail("en"))
}
