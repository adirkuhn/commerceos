package incoming_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appincoming "github.com/adirkuhn/commerceos/application/incoming"
	"github.com/adirkuhn/commerceos/domain/emailin"
	"github.com/adirkuhn/commerceos/domain/incoming"
)

type memIgnored struct{ got []emailin.IgnoredSender }

func (m *memIgnored) AddIgnored(_ context.Context, s *emailin.IgnoredSender) error {
	s.ID = fmt.Sprintf("ign-%d", len(m.got)+1)
	m.got = append(m.got, *s)
	return nil
}

func mailedDraft(t *testing.T, d deps) *incoming.Document {
	t.Helper()
	docs, err := d.svc(t).WithEmails(newMemEmails()).AddFromEmail(shopCtx(), mail, []appincoming.Upload{{Name: "email.pdf", Data: pdf}})
	require.NoError(t, err)
	require.Len(t, docs, 1)
	return &docs[0]
}

func TestIgnoreSender_DeletesTheDraftAndListsTheSender(t *testing.T) {
	d, ignored := newDeps(), &memIgnored{}
	doc := mailedDraft(t, d)
	d.outbox.Events = nil

	require.NoError(t, d.svc(t).WithIgnoredSenders(ignored).IgnoreSender(shopCtx(), doc.ID))

	assert.Empty(t, d.repo.byID, "the draft is gone")
	assert.Empty(t, d.files.files, "and its file")
	require.Len(t, ignored.got, 1)
	assert.Equal(t, "jan@example.com", ignored.got[0].Sender)
	assert.Equal(t, []string{"incoming.document.deleted", "incoming.sender.ignored"}, d.outbox.Subjects())
	assert.NotContains(t, fmt.Sprint(d.outbox.Events[1].Payload), "example.com", "never the address")
}

func TestIgnoreSender_RefusesABookedDocumentAndKeepsEverything(t *testing.T) {
	d, ignored := newDeps(), &memIgnored{}
	doc := mailedDraft(t, d)
	_, err := d.svc(t).Update(shopCtx(), doc.ID, filled())
	require.NoError(t, err)
	_, err = d.svc(t).Book(shopCtx(), doc.ID)
	require.NoError(t, err)

	err = d.svc(t).WithIgnoredSenders(ignored).IgnoreSender(shopCtx(), doc.ID)

	assert.ErrorIs(t, err, incoming.ErrNotDraft)
	assert.Len(t, d.repo.byID, 1, "nothing is deleted")
	assert.Empty(t, ignored.got, "and no sender listed")
}

func TestIgnoreSender_OnlyAMailedDocument(t *testing.T) {
	d, ignored := newDeps(), &memIgnored{}
	doc, err := d.svc(t).Create(shopCtx(), incoming.Receipt, "", []appincoming.Upload{{Name: "a.pdf", Data: pdf}})
	require.NoError(t, err)

	assert.ErrorIs(t, d.svc(t).WithIgnoredSenders(ignored).IgnoreSender(shopCtx(), doc.ID), incoming.ErrNotMailed)
	assert.Len(t, d.repo.byID, 1)
}

func TestAttachment_DownloadsAsSupplierAndReference(t *testing.T) {
	d := newDeps()
	doc, err := d.svc(t).Create(shopCtx(), incoming.PurchaseInvoice, "", []appincoming.Upload{{Name: "1_3_0000_copy_main.pdf", Data: pdf}})
	require.NoError(t, err)
	att := doc.Attachments[0].ID

	f, err := d.svc(t).Attachment(shopCtx(), doc.ID, att)
	require.NoError(t, err)
	assert.Equal(t, "1_3_0000_copy_main.pdf", f.Name, "not recognised yet: the original name")

	_, err = d.svc(t).Update(shopCtx(), doc.ID, filled())
	require.NoError(t, err)
	stored := d.repo.byID[doc.ID]
	stored.SupplierName = "Paper Shop"
	d.repo.byID[doc.ID] = stored
	f, err = d.svc(t).Attachment(shopCtx(), doc.ID, att)
	require.NoError(t, err)
	assert.Equal(t, "Paper Shop F-2026-17.pdf", f.Name)
	got, err := d.svc(t).Get(shopCtx(), doc.ID)
	require.NoError(t, err)
	assert.Equal(t, "1_3_0000_copy_main.pdf", got.Attachments[0].FileName, "the stored name stays")
}
