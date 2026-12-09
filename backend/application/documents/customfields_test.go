package documents_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appdocuments "github.com/adirkuhn/commerceos/application/documents"
	"github.com/adirkuhn/commerceos/domain/customfields"
	"github.com/adirkuhn/commerceos/domain/documents"
)

// printedFields is a stub of application/customfields' printer: what each
// record prints, by kind and id; it records the language asked.
type printedFields struct {
	by   map[string][]documents.Field
	lang string
}

func (p *printedFields) Printed(_ context.Context, e customfields.Entity, id, lang string) ([]documents.Field, error) {
	p.lang = lang
	return p.by[string(e)+"/"+id], nil
}

func TestPDFs_printTheirCustomFields(t *testing.T) {
	day := time.Date(2026, 11, 27, 0, 0, 0, 0, time.UTC)
	fields := &printedFields{by: map[string][]documents.Field{
		"invoice/inv-s": {{Label: "PO number", Value: "PO-7"}},
		"quote/q-final": {{Label: "Region", Value: "North"}},
	}}
	f := senderFixture(t, stubInvoices{"inv-s": issuedAs(nil, nil)}, func(d *appdocuments.Deps) {
		d.Fields = fields
		d.Quotes = stubQuotes{"q-final": {ID: "q-final", Number: 8, QuoteDate: day}}
	})

	_, err := f.svc.InvoicePDF(context.Background(), "inv-s")
	require.NoError(t, err)
	assert.Equal(t, []documents.Field{{Label: "PO number", Value: "PO-7"}}, f.r.doc.Fields)
	assert.Equal(t, "en", fields.lang, "in the invoice's language")

	_, err = f.svc.QuotePDF(context.Background(), "q-final")
	require.NoError(t, err)
	assert.Equal(t, []documents.Field{{Label: "Region", Value: "North"}}, f.r.doc.Fields)
}
