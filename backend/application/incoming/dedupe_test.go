package incoming_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	appincoming "github.com/adirkuhn/commerceos/application/incoming"
	"github.com/adirkuhn/commerceos/domain/dedupe"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/incoming"
	"github.com/adirkuhn/commerceos/domain/periods"
	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
)

// memDedupe is the dedupe side of memDocs: stored documents as dedupe
// reads them, the merge, the entries booked and the source ids kept.
type memDedupe struct {
	t      *testing.T
	files  *memFiles
	outbox *eventrecordtest.Outbox
	docs   *memDocs
	refs   []dedupe.Ref
	booked map[string]time.Time
	lock   periods.Lock
	merged [][2]string
	// apart are the pairs marked as not duplicates, by entity.
	apart map[string]dedupe.NotDuplicates
}

func (m *memDedupe) stored(d incoming.Document) incoming.Stored {
	s := incoming.Stored{Document: clone(d), Payments: len(d.Payments)}
	for _, p := range d.Payments {
		s.PaidMinor += p.AmountMinor
	}
	return s
}

func (m *memDedupe) DedupeCandidates(_ context.Context, files, suppliers []string) ([]incoming.Stored, error) {
	want := map[string]bool{}
	for _, f := range files {
		want["f:"+f] = true
	}
	for _, s := range suppliers {
		want["s:"+s] = true
	}
	var out []incoming.Stored
	for _, id := range m.docs.order {
		d, ok := m.docs.byID[id]
		if !ok {
			continue
		}
		hit := d.SupplierID != nil && want["s:"+*d.SupplierID]
		for _, a := range d.Attachments {
			hit = hit || want["f:"+a.SHA256]
		}
		if hit {
			out = append(out, m.stored(d))
		}
	}
	return out, nil
}

func (m *memDedupe) AllStored(_ context.Context) ([]incoming.Stored, error) {
	var out []incoming.Stored
	for _, id := range m.docs.order {
		if d, ok := m.docs.byID[id]; ok {
			out = append(out, m.stored(d))
		}
	}
	return out, nil
}

func (m *memDedupe) Merge(_ context.Context, keepID, dropID string) (incoming.Merged, error) {
	keep, drop := m.docs.byID[keepID], m.docs.byID[dropID]
	var out incoming.Merged
	have := map[string]bool{}
	for _, a := range keep.Attachments {
		have[a.SHA256] = true
	}
	for _, a := range drop.Attachments {
		if have[a.SHA256] {
			out.Removed = append(out.Removed, a)
			continue
		}
		a.DocumentID = keepID
		keep.Attachments = append(keep.Attachments, a)
		out.Files++
	}
	for _, p := range drop.Payments {
		p.DocumentID = keepID
		keep.Payments = append(keep.Payments, p)
	}
	m.docs.byID[keepID] = keep
	delete(m.docs.byID, dropID)
	m.merged = append(m.merged, [2]string{keepID, dropID})
	return out, nil
}

func (m *memDedupe) BookedOn(_ context.Context, sources []string) ([]time.Time, error) {
	var out []time.Time
	for _, s := range sources {
		if d, ok := m.booked[s]; ok {
			out = append(out, d)
		}
	}
	return out, nil
}

func (m *memDedupe) Lookup(context.Context, string, string, string, []string) (map[string]string, error) {
	return map[string]string{}, nil
}
func (m *memDedupe) Add(_ context.Context, refs []dedupe.Ref) error {
	m.refs = append(m.refs, refs...)
	return nil
}
func (m *memDedupe) Of(context.Context, string, string) ([]dedupe.Ref, error) { return m.refs, nil }
func (m *memDedupe) Lock(context.Context) (periods.Lock, error)               { return m.lock, nil }

func (m *memDedupe) MarkNotDuplicate(_ context.Context, entity string, p dedupe.Pair) error {
	if m.apart == nil {
		m.apart = map[string]dedupe.NotDuplicates{}
	}
	if m.apart[entity] == nil {
		m.apart[entity] = dedupe.NotDuplicates{}
	}
	m.apart[entity][p] = true
	return nil
}

func (m *memDedupe) NotDuplicates(_ context.Context, entity string) (dedupe.NotDuplicates, error) {
	return m.apart[entity], nil
}

func (d deps) dedupe(t *testing.T) *memDedupe {
	return &memDedupe{t: t, docs: d.repo, files: d.files, outbox: d.outbox, booked: map[string]time.Time{}}
}

// withDedupe is a service on m's documents that looks for documents
// stored twice; its database takes many transactions.
func withDedupe(m *memDedupe) *appincoming.Service {
	d := deps{repo: m.docs, files: m.files, outbox: m.outbox}
	return appincoming.NewService(mockDB(m.t, 60), d.repo, codes(), stubShop{s: settingsDomain.TenantSettings{DefaultCurrency: "EUR"}}, d.files, d.outbox).
		WithClock(func() time.Time { return today }).WithDedupe(appincoming.Dedupe{Store: m, Refs: m, Merger: m, Bookings: m, Locks: m, NotDuplicates: m})
}

// recorded is an event as recorded: its entity and data.
type recorded struct {
	EntityID string
	Data     map[string]any
}

func eventsOf(d deps, action events.ActionType) []recorded {
	var out []recorded
	for _, e := range d.outbox.Events {
		if e.Subject == action.Subject {
			id, _ := e.Payload["entity_id"].(string)
			data, _ := e.Payload["data"].(map[string]any)
			out = append(out, recorded{EntityID: id, Data: data})
		}
	}
	return out
}

func TestUpload_AFileStoredAlreadyIsNotStoredTwice(t *testing.T) {
	d := newDeps()
	svc := withDedupe(d.dedupe(t))
	first, stored, err := svc.Upload(shopCtx(), incoming.PurchaseInvoice, "", []appincoming.Upload{{Name: "f.pdf", Data: pdf}})
	require.NoError(t, err)
	assert.False(t, stored)

	again, stored, err := svc.Upload(shopCtx(), incoming.PurchaseInvoice, "", []appincoming.Upload{{Name: "copy.pdf", Data: pdf}})
	require.NoError(t, err)
	assert.True(t, stored)
	assert.Equal(t, first.ID, again.ID)
	assert.Len(t, d.repo.byID, 1)
	assert.Len(t, d.files.files, 1, "the copy was never kept")

	other, stored, err := svc.Upload(shopCtx(), incoming.PurchaseInvoice, "", []appincoming.Upload{{Name: "f.pdf", Data: pdf}, {Name: "g.pdf", Data: []byte("%PDF-1.4 other")}})
	require.NoError(t, err)
	assert.False(t, stored, "a new file with it: a document of its own")
	assert.NotEqual(t, first.ID, other.ID)
}

func TestAddFromEmail_AFileStoredAlreadyLinksTheMail(t *testing.T) {
	d, emails := newDeps(), newMemEmails()
	m := d.dedupe(t)
	svc := withDedupe(m).WithEmails(emails)
	up, _, err := svc.Upload(shopCtx(), incoming.PurchaseInvoice, "", []appincoming.Upload{{Name: "f.pdf", Data: pdf}})
	require.NoError(t, err)

	docs, err := svc.AddFromEmail(shopCtx(), mail, []appincoming.Upload{{Name: "invoice.pdf", Data: pdf}, {Name: "again.pdf", Data: pdf}})

	require.NoError(t, err)
	assert.Empty(t, docs, "nothing new")
	assert.Len(t, d.repo.byID, 1)
	assert.Len(t, d.files.files, 1, "the mailed copies were not kept")
	require.Len(t, m.refs, 1, "the mail is a source id of the document, once")
	assert.Equal(t, dedupe.Ref{Entity: incoming.RefEntity, EntityID: up.ID, Source: incoming.SourceEmail, ExternalID: "k-1:" + m.refs[0].ExternalID[len("k-1:"):]}, m.refs[0])
	linked := eventsOf(d, events.IncomingDocumentSourceLinked)
	require.Len(t, linked, 1)
	assert.Equal(t, up.ID, linked[0].EntityID)
}

func TestAddFromEmail_TheSameFileTwiceInOneMailIsOneDocument(t *testing.T) {
	d, emails := newDeps(), newMemEmails()
	svc := withDedupe(d.dedupe(t)).WithEmails(emails)
	docs, err := svc.AddFromEmail(shopCtx(), mail, []appincoming.Upload{{Name: "a.pdf", Data: pdf}, {Name: "b.pdf", Data: pdf}})
	require.NoError(t, err)
	assert.Len(t, docs, 1)
	assert.Len(t, d.files.files, 1)
}

// bookedWith adds a booked purchase invoice of sup-1 with a file, paid
// amounts.
func bookedWith(t *testing.T, d deps, svc *appincoming.Service, file []byte, paid ...int64) *incoming.Document {
	t.Helper()
	doc, err := svc.Create(shopCtx(), incoming.PurchaseInvoice, "", []appincoming.Upload{{Name: "f.pdf", Data: file}})
	require.NoError(t, err)
	_, err = svc.Update(shopCtx(), doc.ID, filled())
	require.NoError(t, err)
	_, err = svc.Book(shopCtx(), doc.ID)
	require.NoError(t, err)
	for _, p := range paid {
		_, err = svc.RecordPayment(shopCtx(), doc.ID, appincoming.PaymentInput{PaidOn: today, AmountMinor: p})
		require.NoError(t, err)
	}
	got, err := svc.Get(shopCtx(), doc.ID)
	require.NoError(t, err)
	return got
}

func TestMerge_MovesPaymentsAndFilesAndPostsAgain(t *testing.T) {
	d := newDeps()
	m := d.dedupe(t)
	svc := withDedupe(m)
	keep := bookedWith(t, d, svc, pdf)
	drop := bookedWith(t, d, svc, []byte("%PDF-1.4 scan"), 2420)
	drop.Notes = "paid by card"
	require.NoError(t, d.repo.Update(shopCtx(), drop))

	got, err := svc.Merge(shopCtx(), keep.ID, drop.ID)

	require.NoError(t, err)
	assert.Equal(t, [][2]string{{keep.ID, drop.ID}}, m.merged)
	assert.Equal(t, "paid by card", got.Notes, "an empty field is filled")
	require.Len(t, got.Payments, 1)
	assert.Equal(t, incoming.StatePaid, got.Settlement(today).State)
	assert.Len(t, got.Attachments, 2)

	merged := eventsOf(d, events.IncomingDocumentMerged)
	require.Len(t, merged, 1)
	assert.Equal(t, keep.ID, merged[0].EntityID)
	assert.Equal(t, []any{"incoming_document:" + drop.ID, "incoming_document:" + keep.ID, "incoming_payment:" + drop.Payments[0].ID},
		merged[0].Data["repost"])
	deleted := eventsOf(d, events.IncomingDocumentDeleted)
	require.Len(t, deleted, 1)
	assert.Equal(t, keep.ID, deleted[0].Data["merged_into"])
}

func TestMerge_ASecondCopyOfAFileGoes(t *testing.T) {
	d := newDeps()
	m := d.dedupe(t)
	svc := withDedupe(m)
	keep := bookedWith(t, d, svc, pdf)
	drop, err := svc.Create(shopCtx(), incoming.PurchaseInvoice, "", []appincoming.Upload{{Name: "copy.pdf", Data: pdf}})
	require.NoError(t, err)

	got, err := svc.Merge(shopCtx(), keep.ID, drop.ID)
	require.NoError(t, err)
	assert.Len(t, got.Attachments, 1)
	assert.Contains(t, d.files.deleted, drop.Attachments[0].URL, "the copy's stored file is deleted")
}

func TestMerge_Refusals(t *testing.T) {
	d := newDeps()
	m := d.dedupe(t)
	svc := withDedupe(m)
	paid := bookedWith(t, d, svc, pdf, 2420)
	paidToo := bookedWith(t, d, svc, []byte("%PDF-1.4 b"), 2420)
	_, err := svc.Merge(shopCtx(), paid.ID, paidToo.ID)
	assert.ErrorIs(t, err, incoming.ErrMergeOverpaid, "the same payment on both: never paid twice silently")

	draftOne, err := svc.Create(shopCtx(), incoming.PurchaseInvoice, "", nil)
	require.NoError(t, err)
	_, err = svc.Merge(shopCtx(), draftOne.ID, paid.ID)
	assert.ErrorIs(t, err, incoming.ErrMergePaymentsOnDraft)

	_, err = svc.Merge(shopCtx(), paid.ID, paid.ID)
	assert.ErrorIs(t, err, incoming.ErrMergeSame)

	filed := today
	m.lock = periods.Lock{VATTo: &filed}
	m.booked["incoming_payment:"+paidToo.Payments[0].ID] = today
	plain := bookedWith(t, d, svc, []byte("%PDF-1.4 c"))
	_, err = svc.Merge(shopCtx(), plain.ID, paidToo.ID)
	assert.ErrorIs(t, err, incoming.ErrMergeLocked)
	assert.Empty(t, m.merged)
	assert.Empty(t, eventsOf(d, events.IncomingDocumentMerged))
}

func TestSuspectedDuplicates(t *testing.T) {
	d := newDeps()
	svc := withDedupe(d.dedupe(t))
	a := bookedWith(t, d, svc, pdf)
	b, err := svc.Create(shopCtx(), incoming.PurchaseInvoice, "", []appincoming.Upload{{Name: "copy.pdf", Data: pdf}})
	require.NoError(t, err)
	pairs, err := svc.SuspectedDuplicates(shopCtx())
	require.NoError(t, err)
	require.Len(t, pairs, 1)
	assert.Equal(t, a.ID, pairs[0].Keep.ID, "the booked one is kept")
	assert.Equal(t, b.ID, pairs[0].Drop.ID)
	assert.True(t, pairs[0].Strong)
}

// beforeTheBooks: the books start on 2026-01-01, VAT is filed up to
// 2026-09-30; doc is booked, dated on, and nothing of it is journaled.
func beforeTheBooks(t *testing.T, d deps, m *memDedupe, doc *incoming.Document, on time.Time) {
	t.Helper()
	from := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	filed := time.Date(2026, 9, 30, 0, 0, 0, 0, time.UTC)
	m.lock = periods.Lock{BooksFrom: &from, VATTo: &filed}
	doc.DocumentDate = &on
	require.NoError(t, d.repo.Update(shopCtx(), doc))
}

var (
	in2024     = time.Date(2024, 6, 1, 0, 0, 0, 0, time.UTC)
	inFiledVAT = time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
)

func TestMerge_BeforeTheBooksStart(t *testing.T) {
	d := newDeps()
	m := d.dedupe(t)
	svc := withDedupe(m)
	keep := bookedWith(t, d, svc, pdf)
	drop := bookedWith(t, d, svc, []byte("%PDF-1.4 old"))
	beforeTheBooks(t, d, m, drop, in2024)
	_, err := svc.Merge(shopCtx(), keep.ID, drop.ID)
	require.NoError(t, err, "never in these books: it can go")
	assert.Equal(t, [][2]string{{keep.ID, drop.ID}}, m.merged)

	filed := bookedWith(t, d, svc, []byte("%PDF-1.4 filed"))
	beforeTheBooks(t, d, m, filed, inFiledVAT)
	_, err = svc.Merge(shopCtx(), keep.ID, filed.ID)
	assert.ErrorIs(t, err, incoming.ErrMergeLocked, "in a filed VAT period")

	paid := bookedWith(t, d, svc, []byte("%PDF-1.4 paid"), 2420)
	beforeTheBooks(t, d, m, paid, in2024)
	m.booked["incoming_payment:"+paid.Payments[0].ID] = time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)
	_, err = svc.Merge(shopCtx(), keep.ID, paid.ID)
	assert.ErrorIs(t, err, incoming.ErrMergeLocked, "its payment is in the books")
}

func TestUnbook_ReversesTheEntryWhileTheMonthIsOpen(t *testing.T) {
	d := newDeps()
	m := d.dedupe(t)
	svc := withDedupe(m)
	filedTo := time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC)
	m.lock = periods.Lock{VATTo: &filedTo}
	doc := bookedWith(t, d, svc, pdf)
	m.booked["incoming_document:"+doc.ID] = today

	got, err := svc.Unbook(shopCtx(), doc.ID)
	require.NoError(t, err)
	assert.Equal(t, incoming.Draft, got.Status)
	var unbooked []eventrecordtest.Event
	for _, e := range d.outbox.Events {
		if e.Subject == events.IncomingDocumentReopened.Subject {
			unbooked = append(unbooked, e)
		}
	}
	require.Len(t, unbooked, 1)
	assert.Equal(t, map[string][2]any{"status": {"booked", "draft"}}, unbooked[0].Changes())
	require.NoError(t, svc.Delete(shopCtx(), doc.ID), "a draft again: it can go")
}

func TestUnbook_RefusedInALockedMonth(t *testing.T) {
	d := newDeps()
	m := d.dedupe(t)
	svc := withDedupe(m)

	filed := bookedWith(t, d, svc, pdf)
	beforeTheBooks(t, d, m, filed, inFiledVAT)
	m.booked["incoming_document:"+filed.ID] = inFiledVAT
	_, err := svc.Unbook(shopCtx(), filed.ID)
	assert.ErrorIs(t, err, incoming.ErrUnbookLocked, "in a filed VAT period")

	got, err := svc.Get(shopCtx(), filed.ID)
	require.NoError(t, err)
	assert.Equal(t, incoming.Booked, got.Status, "nothing changed")
	assert.Empty(t, eventsOf(d, events.IncomingDocumentReopened))
}

func TestUnbook_BeforeTheBooksStart(t *testing.T) {
	d := newDeps()
	m := d.dedupe(t)
	svc := withDedupe(m)

	old := bookedWith(t, d, svc, pdf)
	beforeTheBooks(t, d, m, old, in2024)
	_, err := svc.Unbook(shopCtx(), old.ID)
	require.NoError(t, err, "never in these books: it can be unbooked")
	require.NoError(t, svc.Delete(shopCtx(), old.ID))

	posted := bookedWith(t, d, svc, []byte("%PDF-1.4 posted"))
	beforeTheBooks(t, d, m, posted, in2024)
	m.booked["incoming_document:"+posted.ID] = time.Date(2026, 5, 2, 0, 0, 0, 0, time.UTC)
	_, err = svc.Unbook(shopCtx(), posted.ID)
	assert.ErrorIs(t, err, incoming.ErrUnbookLocked, "its entry is in a filed period")
}

func TestUnbook_RefusedWithPaymentsAssetsOrBatch(t *testing.T) {
	d := newDeps()
	m := d.dedupe(t)
	svc := withDedupe(m)

	paid := bookedWith(t, d, svc, pdf, 2420)
	_, err := svc.Unbook(shopCtx(), paid.ID)
	assert.ErrorIs(t, err, incoming.ErrHasPayments)

	doc := bookedWith(t, d, svc, []byte("%PDF-1.4 asset"))
	d.repo.held = map[string]error{doc.ID: incoming.ErrUnbookHasAssets}
	_, err = svc.Unbook(shopCtx(), doc.ID)
	assert.ErrorIs(t, err, incoming.ErrUnbookHasAssets)
	d.repo.held[doc.ID] = incoming.ErrUnbookInBatch
	_, err = svc.Unbook(shopCtx(), doc.ID)
	assert.ErrorIs(t, err, incoming.ErrUnbookInBatch)
}

func TestDelete_OnlyDrafts(t *testing.T) {
	d := newDeps()
	m := d.dedupe(t)
	svc := withDedupe(m)
	old := bookedWith(t, d, svc, pdf)
	beforeTheBooks(t, d, m, old, in2024)
	assert.ErrorIs(t, svc.Delete(shopCtx(), old.ID), incoming.ErrNotDraft, "unbook it first")
}
