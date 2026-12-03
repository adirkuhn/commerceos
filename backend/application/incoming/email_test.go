package incoming_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appincoming "github.com/adirkuhn/commerceos/application/incoming"
	"github.com/adirkuhn/commerceos/domain/incoming"
)

type memEmails struct {
	byKey map[string]incoming.Email
}

func newMemEmails() *memEmails { return &memEmails{byKey: map[string]incoming.Email{}} }

func (m *memEmails) CreateEmail(_ context.Context, e *incoming.Email) error {
	if _, ok := m.byKey[e.Key]; ok {
		return incoming.ErrEmailAlreadyAdded
	}
	e.ID = fmt.Sprintf("mail-%d", len(m.byKey)+1)
	m.byKey[e.Key] = *e
	return nil
}

var mail = appincoming.EmailInput{Key: "k-1", From: "Jan Voorbeeld <jan@example.com>", Subject: "Invoice 17", ReceivedAt: today}

func TestAddFromEmail_EachFileIsADraftOfItsOwn(t *testing.T) {
	d, emails := newDeps(), newMemEmails()

	docs, err := d.svc(t).WithEmails(emails).AddFromEmail(shopCtx(), mail, []appincoming.Upload{
		{Name: "invoice-17.pdf", Data: pdf}, {Name: "inv.xml", Data: []byte(`<Invoice xmlns="urn:oasis:names:specification:ubl:schema:xsd:Invoice-2"></Invoice>`)},
	})

	require.NoError(t, err)
	require.Len(t, docs, 2)
	for _, doc := range docs {
		assert.Equal(t, incoming.PurchaseInvoice, doc.Kind)
		assert.Equal(t, incoming.Draft, doc.Status)
		require.NotNil(t, doc.Email)
		assert.Equal(t, "Invoice 17", doc.Email.Subject)
		assert.Len(t, doc.Attachments, 1)
	}
	assert.Len(t, emails.byKey, 1)
	assert.Len(t, d.outbox.Events, 3, "two documents and the mail")
	for _, e := range d.outbox.Events {
		p := fmt.Sprint(e.Payload)
		assert.NotContains(t, p, "example.com", "no sender in events")
		assert.NotContains(t, p, "Invoice 17", "no subject in events")
		assert.NotContains(t, p, "invoice-17", "no file names in events")
	}
}

func TestAddFromEmail_ASecondTimeKeepsNothing(t *testing.T) {
	d, emails := newDeps(), newMemEmails()
	svc := d.svc(t).WithEmails(emails)
	_, err := svc.AddFromEmail(shopCtx(), mail, []appincoming.Upload{{Name: "a.pdf", Data: pdf}})
	require.NoError(t, err)
	stored := len(d.files.files)

	_, err = d.svc(t).WithEmails(emails).AddFromEmail(shopCtx(), mail, []appincoming.Upload{{Name: "a.pdf", Data: pdf}})

	assert.ErrorIs(t, err, incoming.ErrEmailAlreadyAdded)
	assert.Len(t, d.repo.byID, 1)
	assert.Len(t, d.files.files, stored, "the second copy of the file is removed")
}

func TestAddFromEmail_RefusesWithoutFilesOrKeeper(t *testing.T) {
	d := newDeps()
	_, err := d.svc(t).AddFromEmail(shopCtx(), mail, []appincoming.Upload{{Name: "a.pdf", Data: pdf}})
	assert.ErrorIs(t, err, appincoming.ErrEmailsOff)

	_, err = d.svc(t).WithEmails(newMemEmails()).AddFromEmail(shopCtx(), mail, nil)
	assert.ErrorIs(t, err, incoming.ErrFileType)
}

func TestUsable(t *testing.T) {
	assert.True(t, appincoming.Usable(pdf))
	assert.False(t, appincoming.Usable([]byte("<html><body>x</body></html>")))
	assert.False(t, appincoming.Usable(nil))
}
