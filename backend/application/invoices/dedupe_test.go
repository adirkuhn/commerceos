package invoices_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appinvoices "github.com/adirkuhn/commerceos/application/invoices"
	"github.com/adirkuhn/commerceos/domain/dedupe"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/periods"
)

// memDedupe is the dedupe side of memInvoices: stored invoices as dedupe
// reads them, the merge and the entries booked.
type memDedupe struct {
	repo   *memInvoices
	booked map[string]time.Time
	lock   periods.Lock
	asked  [][]string
	merged [][2]string
}

func (m *memDedupe) stored(inv invoices.Invoice) invoices.Stored {
	inv = m.repo.read(inv)
	s := invoices.Stored{Invoice: inv, Payments: len(inv.Payments)}
	for _, p := range inv.Payments {
		s.PaidMinor += p.AmountMinor
	}
	return s
}

func (m *memDedupe) DedupeCandidates(_ context.Context, keys []string) ([]invoices.Stored, error) {
	m.asked = append(m.asked, keys)
	want := map[string]bool{}
	for _, k := range keys {
		want[k] = true
	}
	var out []invoices.Stored
	for _, inv := range m.repo.byID {
		if want[invoices.NumberKey(inv.Number)] {
			out = append(out, m.stored(inv))
		}
	}
	return out, nil
}

func (m *memDedupe) AllStored(context.Context) ([]invoices.Stored, error) {
	var out []invoices.Stored
	for _, inv := range m.repo.byID {
		out = append(out, m.stored(inv))
	}
	return out, nil
}

func (m *memDedupe) Merge(_ context.Context, keepID, dropID string) (invoices.Merged, error) {
	m.merged = append(m.merged, [2]string{keepID, dropID})
	out := invoices.Merged{Payments: len(m.repo.payments[dropID])}
	for _, p := range m.repo.payments[dropID] {
		p.InvoiceID = keepID
		m.repo.payments[keepID] = append(m.repo.payments[keepID], p)
	}
	delete(m.repo.payments, dropID)
	delete(m.repo.byID, dropID)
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

func (m *memDedupe) Lock(context.Context) (periods.Lock, error) { return m.lock, nil }

func dedupeService(t *testing.T, d deps) (*appinvoices.Service, *memDedupe) {
	m := &memDedupe{repo: d.repo, booked: map[string]time.Time{}}
	return d.service(t).WithDedupe(appinvoices.Dedupe{Store: m, Merger: m, Bookings: m, Locks: m}), m
}

// external records an invoice made elsewhere: 30.25 (2 x 12.50 at 21%).
func external(t *testing.T, d deps, number string) *invoices.Invoice {
	t.Helper()
	inv, err := d.service(t).RecordExternal(shopCtx(), appinvoices.ExternalInput{Number: number, Date: today.AddDate(0, 0, -3),
		Draft: appinvoices.DraftInput{CustomerID: str("cust-1"), Lines: []appinvoices.LineInput{
			{Description: "Coffee beans", QuantityMilli: 2000, UnitPriceMinor: 1250, VATCodeID: str("sales_high")}}}}, nil)
	require.NoError(t, err)
	return inv
}

func TestFindExisting_ByNumberAndTotal(t *testing.T) {
	d := newDeps()
	own := issuedInvoice(t, d)
	svc, m := dedupeService(t, d)
	got, err := svc.FindExisting(shopCtx(), []invoices.Candidate{
		{Number: own.Number, Currency: "EUR", Gross: 3025, HasTotal: true, Source: invoices.SourceBookkeepingImport, ExternalID: "1"},
		{Number: own.Number, Currency: "EUR", Gross: 3025, HasTotal: true, Source: invoices.SourceBookkeepingImport, ExternalID: "2"},
		{Number: "elsewhere-9", Currency: "EUR", Gross: 3025, HasTotal: true},
	})
	require.NoError(t, err)
	assert.Equal(t, []dedupe.Match{{Index: 0, ID: own.ID}}, got, "linked once; the second is proposed")
	require.Len(t, m.asked, 1, "one read for the batch")
	assert.ElementsMatch(t, []string{invoices.NumberKey(own.Number), "ELSEWHERE9"}, m.asked[0])
}

func TestMerge_ExternalIntoOwn(t *testing.T) {
	d := newDeps()
	own := issuedInvoice(t, d)
	ext := external(t, d, "X-1")
	_, err := d.service(t).RecordPayment(shopCtx(), ext.ID, appinvoices.PaymentInput{PaidOn: today, AmountMinor: 3025})
	require.NoError(t, err)
	svc, m := dedupeService(t, d)
	d.outbox.Events = nil

	got, err := svc.Merge(shopCtx(), own.ID, ext.ID)
	require.NoError(t, err)
	assert.Equal(t, [][2]string{{own.ID, ext.ID}}, m.merged)
	assert.Equal(t, invoices.StatePaid, got.Settlement(today).State, "the payment moved onto the kept invoice")
	assert.Equal(t, own.Number, got.Number, "the kept invoice keeps its number")
	assert.Equal(t, []string{events.InvoiceExternalDeleted.Subject, events.InvoiceMerged.Subject}, d.outbox.Subjects())
	data := d.outbox.Events[1].Payload["data"].(map[string]any)
	pay := got.Payments[0].ID
	assert.Equal(t, []any{"sales_invoice:" + ext.ID, "sales_invoice:" + own.ID, "invoice_payment:" + pay}, data["repost"])
}

func TestMerge_DraftIntoIssuedLeavesTheIssuedAlone(t *testing.T) {
	d := newDeps()
	own := issuedInvoice(t, d)
	draft, err := d.service(t).CreateDraft(shopCtx(), appinvoices.DraftInput{CustomerID: str("cust-1"), Reference: "PO-7", Lines: []appinvoices.LineInput{coffee()}})
	require.NoError(t, err)
	svc, _ := dedupeService(t, d)
	d.outbox.Events = nil
	got, err := svc.Merge(shopCtx(), own.ID, draft.ID)
	require.NoError(t, err)
	assert.Equal(t, "", got.Reference, "an issued invoice is not edited")
	assert.Equal(t, []string{events.InvoiceDeleted.Subject, events.InvoiceMerged.Subject}, d.outbox.Subjects())
}

func TestMerge_Refusals(t *testing.T) {
	t.Run("an invoice issued here is never removed", func(t *testing.T) {
		d := newDeps()
		a, b := issuedInvoice(t, d), issuedInvoice(t, d)
		svc, m := dedupeService(t, d)
		_, err := svc.Merge(shopCtx(), a.ID, b.ID)
		assert.ErrorIs(t, err, invoices.ErrMergeIssued)
		assert.Empty(t, m.merged)
	})
	t.Run("a locked entry", func(t *testing.T) {
		d := newDeps()
		own, ext := issuedInvoice(t, d), external(t, d, "X-2")
		svc, m := dedupeService(t, d)
		closed := today.AddDate(0, 0, -1)
		m.lock = periods.Lock{YearsTo: &closed}
		_, err := svc.Merge(shopCtx(), own.ID, ext.ID)
		assert.ErrorIs(t, err, invoices.ErrMergeLocked)
		assert.Empty(t, m.merged)
	})
	t.Run("paid twice", func(t *testing.T) {
		d := newDeps()
		own, ext := issuedInvoice(t, d), external(t, d, "X-3")
		for _, id := range []string{own.ID, ext.ID} {
			_, err := d.service(t).RecordPayment(shopCtx(), id, appinvoices.PaymentInput{PaidOn: today, AmountMinor: 3025})
			require.NoError(t, err)
		}
		svc, _ := dedupeService(t, d)
		_, err := svc.Merge(shopCtx(), own.ID, ext.ID)
		assert.ErrorIs(t, err, invoices.ErrMergeOverpaid)
	})
	t.Run("itself", func(t *testing.T) {
		svc, _ := dedupeService(t, newDeps())
		_, err := svc.Merge(shopCtx(), "a", "a")
		assert.ErrorIs(t, err, invoices.ErrMergeSame)
	})
	t.Run("off", func(t *testing.T) {
		_, err := newDeps().service(t).Merge(shopCtx(), "a", "b")
		assert.ErrorIs(t, err, appinvoices.ErrDedupeOff)
	})
}

func TestSuspectedDuplicatesAndLinkSource(t *testing.T) {
	d := newDeps()
	own := issuedInvoice(t, d)
	ext := external(t, d, own.Number)
	svc, _ := dedupeService(t, d)
	pairs, err := svc.SuspectedDuplicates(shopCtx())
	require.NoError(t, err)
	require.Len(t, pairs, 1)
	assert.Equal(t, own.ID, pairs[0].Keep.ID)
	assert.Equal(t, ext.ID, pairs[0].Drop.ID)
	assert.True(t, pairs[0].Strong)

	d.outbox.Events = nil
	svc, _ = dedupeService(t, d)
	require.NoError(t, svc.LinkSource(shopCtx(), own.ID, invoices.SourceBookkeepingImport))
	assert.Equal(t, []string{events.InvoiceSourceLinked.Subject}, d.outbox.Subjects())

	none, err := newDeps().service(t).SuspectedDuplicates(shopCtx())
	require.NoError(t, err)
	assert.Empty(t, none)
}
