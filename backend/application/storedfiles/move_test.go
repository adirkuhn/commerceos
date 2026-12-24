package storedfiles_test

import (
	"context"
	"errors"
	"sort"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	appstoredfiles "github.com/adirkuhn/commerceos/application/storedfiles"
	"github.com/adirkuhn/commerceos/domain/storedfiles"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

const (
	tenantA = "11111111-1111-4111-8111-111111111111"
	public  = "https://media.example.com/"
)

// mockDB answers any number of tenant.WithTenant transactions.
func mockDB(t *testing.T) *gorm.DB {
	t.Helper()
	conn, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: conn}), &gorm.Config{})
	require.NoError(t, err)
	mock.MatchExpectationsInOrder(false)
	for range 200 {
		mock.ExpectBegin()
		mock.ExpectExec(`SELECT set_config`).WillReturnResult(sqlmock.NewResult(0, 0))
		mock.ExpectCommit()
	}
	return db
}

// steps is the order things happened in, across the fakes.
type steps []string

type fakeRows struct {
	log      *steps
	rows     map[storedfiles.Location][]storedfiles.Ref
	tenants  []string // the tenant each Replace ran as
	replaced map[string]string
	stale    map[string]bool // keys whose value changed since listed
	failKey  string
	refs     map[string]int64
}

func (f *fakeRows) list(loc storedfiles.Location, after string, limit int, private bool) []storedfiles.Ref {
	var out []storedfiles.Ref
	for _, r := range f.rows[loc] {
		if v, ok := f.replaced[r.Key]; ok {
			r.Value = v
		}
		if storedfiles.IsPrivate(r.Value) != private || r.Key <= after {
			continue
		}
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

func (f *fakeRows) ListPublic(_ context.Context, loc storedfiles.Location, after string, limit int) ([]storedfiles.Ref, error) {
	return f.list(loc, after, limit, false), nil
}

func (f *fakeRows) ListPrivate(_ context.Context, loc storedfiles.Location, after string, limit int) ([]storedfiles.Ref, error) {
	return f.list(loc, after, limit, true), nil
}

func (f *fakeRows) Replace(ctx context.Context, ref storedfiles.Ref, value string) (bool, error) {
	f.tenants = append(f.tenants, tenant.IDFromContext(ctx))
	if ref.Key == f.failKey {
		return false, errors.New("db down")
	}
	if f.stale[ref.Key] {
		return false, nil
	}
	*f.log = append(*f.log, "replace "+ref.Key)
	f.replaced[ref.Key] = value
	return true, nil
}

func (f *fakeRows) CountReferences(_ context.Context, value string) (int64, error) {
	return f.refs[value], nil
}

type fakeMover struct {
	log     *steps
	copyErr map[string]error
}

func (m *fakeMover) PrivateRef(tenantID, url string) (string, error) {
	key, ok := strings.CutPrefix(url, public)
	if !ok || !strings.HasPrefix(key, tenantID+"/") {
		return "", storedfiles.ErrNotMovable
	}
	return storedfiles.PrivatePrefix + key, nil
}

func (m *fakeMover) CopyToPrivate(_ context.Context, tenantID, url string) (string, error) {
	ref, err := m.PrivateRef(tenantID, url)
	if err != nil {
		return "", err
	}
	if err := m.copyErr[url]; err != nil {
		return "", err
	}
	*m.log = append(*m.log, "copy "+url)
	return ref, nil
}

func (m *fakeMover) ArchivePublic(_ context.Context, ref string) error {
	*m.log = append(*m.log, "archive "+ref)
	return nil
}

func (m *fakeMover) PublicURL(ref string) string {
	return public + strings.TrimPrefix(ref, storedfiles.PrivatePrefix)
}

type setup struct {
	log    *steps
	rows   *fakeRows
	mover  *fakeMover
	outbox *eventrecordtest.Outbox
	uc     *appstoredfiles.MoveUseCase
}

func newSetup(t *testing.T, rows map[storedfiles.Location][]storedfiles.Ref) setup {
	log := &steps{}
	s := setup{
		log:    log,
		rows:   &fakeRows{log: log, rows: rows, replaced: map[string]string{}, stale: map[string]bool{}, refs: map[string]int64{}},
		mover:  &fakeMover{log: log, copyErr: map[string]error{}},
		outbox: &eventrecordtest.Outbox{},
	}
	s.uc = appstoredfiles.NewMoveUseCase(mockDB(t), s.rows, s.mover, s.outbox)
	return s
}

func doc(key, file string) storedfiles.Ref {
	return storedfiles.Ref{Location: storedfiles.PurchaseOrderDocument, TenantID: tenantA, Key: key, OwnerID: key, Value: public + tenantA + "/" + file}
}

func TestMove_dryRunCopiesAndChangesNothing(t *testing.T) {
	s := newSetup(t, map[storedfiles.Location][]storedfiles.Ref{
		storedfiles.PurchaseOrderDocument: {doc("a", "a.pdf"), {Location: storedfiles.PurchaseOrderDocument, TenantID: tenantA, Key: "b", Value: "https://elsewhere.example.com/x.pdf"}},
	})

	r, err := s.uc.Execute(context.Background(), appstoredfiles.Options{BatchSize: 10})

	require.NoError(t, err)
	assert.Empty(t, *s.log)
	assert.Empty(t, s.outbox.Events)
	c := r.Counts[storedfiles.PurchaseOrderDocument]
	assert.Equal(t, 2, c.Found)
	assert.Equal(t, 1, c.Movable)
	assert.Equal(t, 1, c.NotMovable)
	assert.Zero(t, c.Moved)
}

func TestMove_applyCopiesThenUpdatesEachRowAsItsTenant(t *testing.T) {
	rows := map[storedfiles.Location][]storedfiles.Ref{storedfiles.PurchaseOrderDocument: {}}
	for _, k := range []string{"a", "b", "c", "d", "e"} {
		rows[storedfiles.PurchaseOrderDocument] = append(rows[storedfiles.PurchaseOrderDocument], doc(k, k+".pdf"))
	}
	s := newSetup(t, rows)

	r, err := s.uc.Execute(context.Background(), appstoredfiles.Options{Apply: true, BatchSize: 2})

	require.NoError(t, err)
	assert.Equal(t, 5, r.Counts[storedfiles.PurchaseOrderDocument].Moved)
	assert.Equal(t, steps{
		"copy " + public + tenantA + "/a.pdf", "replace a", "copy " + public + tenantA + "/b.pdf", "replace b",
		"copy " + public + tenantA + "/c.pdf", "replace c", "copy " + public + tenantA + "/d.pdf", "replace d",
		"copy " + public + tenantA + "/e.pdf", "replace e",
	}, *s.log, "copied before the row points at it; never archived without -archive-public")
	assert.Equal(t, "private:"+tenantA+"/a.pdf", s.rows.replaced["a"])
	assert.Equal(t, []string{tenantA, tenantA, tenantA, tenantA, tenantA}, s.rows.tenants)
	require.Len(t, s.outbox.Events, 5)
	assert.Equal(t, "procurement.purchase_order_document.made_private", s.outbox.Events[0].Subject)
	assert.NotContains(t, s.outbox.Events[0].Payload, "url")
}

func TestMove_runningAgainFindsNothing(t *testing.T) {
	s := newSetup(t, map[storedfiles.Location][]storedfiles.Ref{storedfiles.PurchaseOrderDocument: {doc("a", "a.pdf")}})
	_, err := s.uc.Execute(context.Background(), appstoredfiles.Options{Apply: true, BatchSize: 10})
	require.NoError(t, err)
	*s.log = nil

	r, err := s.uc.Execute(context.Background(), appstoredfiles.Options{Apply: true, BatchSize: 10})

	require.NoError(t, err)
	assert.Zero(t, r.Counts[storedfiles.PurchaseOrderDocument].Found)
	assert.Empty(t, *s.log)
}

func TestMove_aFailedCopyLeavesTheRowAlone(t *testing.T) {
	s := newSetup(t, map[storedfiles.Location][]storedfiles.Ref{storedfiles.PurchaseOrderDocument: {doc("a", "a.pdf"), doc("b", "b.pdf")}})
	s.mover.copyErr[public+tenantA+"/a.pdf"] = errors.New("no such key")

	r, err := s.uc.Execute(context.Background(), appstoredfiles.Options{Apply: true, ArchivePublic: true, BatchSize: 10})

	require.NoError(t, err)
	c := r.Counts[storedfiles.PurchaseOrderDocument]
	assert.Equal(t, 1, c.Failed)
	assert.Equal(t, 1, c.Moved)
	assert.NotContains(t, s.rows.replaced, "a")
	assert.NotContains(t, *s.log, "archive private:"+tenantA+"/a.pdf")
}

func TestMove_archivesThePublicCopyOnlyAfterTheRowUpdateCommitted(t *testing.T) {
	s := newSetup(t, map[storedfiles.Location][]storedfiles.Ref{storedfiles.PurchaseOrderDocument: {doc("a", "a.pdf"), doc("b", "b.pdf"), doc("c", "c.pdf")}})
	s.rows.failKey = "b"
	s.rows.stale["c"] = true

	r, err := s.uc.Execute(context.Background(), appstoredfiles.Options{Apply: true, ArchivePublic: true, BatchSize: 10})

	require.NoError(t, err)
	c := r.Counts[storedfiles.PurchaseOrderDocument]
	assert.Equal(t, 1, c.Moved)
	assert.Equal(t, 1, c.Failed)
	assert.Equal(t, 1, c.Changed)
	assert.Equal(t, 1, c.PublicArchived)
	log := *s.log
	require.Contains(t, log, "archive private:"+tenantA+"/a.pdf")
	assert.Less(t, indexOf(log, "replace a"), indexOf(log, "archive private:"+tenantA+"/a.pdf"))
	assert.NotContains(t, log, "archive private:"+tenantA+"/b.pdf", "its row still points at the public copy")
	assert.NotContains(t, log, "archive private:"+tenantA+"/c.pdf")
}

func TestMove_archivePublicOnALaterRunAndNeverWhileAnotherRowStillUsesIt(t *testing.T) {
	s := newSetup(t, map[storedfiles.Location][]storedfiles.Ref{storedfiles.PurchaseOrderDocument: {doc("a", "a.pdf"), doc("b", "b.pdf")}})
	_, err := s.uc.Execute(context.Background(), appstoredfiles.Options{Apply: true, BatchSize: 10})
	require.NoError(t, err)
	assert.NotContains(t, strings.Join(*s.log, "\n"), "archive")
	s.rows.refs[public+tenantA+"/b.pdf"] = 1 // another row (another table) still links the public copy

	r, err := s.uc.Execute(context.Background(), appstoredfiles.Options{Apply: true, ArchivePublic: true, BatchSize: 1})

	require.NoError(t, err)
	c := r.Counts[storedfiles.PurchaseOrderDocument]
	assert.Equal(t, 1, c.PublicArchived)
	assert.Equal(t, 1, c.PublicKept)
	assert.Contains(t, *s.log, "archive private:"+tenantA+"/a.pdf")
	assert.NotContains(t, *s.log, "archive private:"+tenantA+"/b.pdf")
}

func TestMove_archivePublicNeedsApply(t *testing.T) {
	s := newSetup(t, map[storedfiles.Location][]storedfiles.Ref{storedfiles.PurchaseOrderDocument: {doc("a", "a.pdf")}})
	s.rows.replaced["a"] = "private:" + tenantA + "/a.pdf"

	_, err := s.uc.Execute(context.Background(), appstoredfiles.Options{ArchivePublic: true, BatchSize: 10})

	require.NoError(t, err)
	assert.Empty(t, *s.log)
}

func TestMove_eachLocationRecordsItsOwnEvent(t *testing.T) {
	ref := func(loc storedfiles.Location, key string) storedfiles.Ref {
		return storedfiles.Ref{Location: loc, TenantID: tenantA, Key: key, OwnerID: "owner-" + key, RowID: "row-" + key, Value: public + tenantA + "/" + key}
	}
	s := newSetup(t, map[storedfiles.Location][]storedfiles.Ref{
		storedfiles.IncomingAttachment:      {ref(storedfiles.IncomingAttachment, "1")},
		storedfiles.IncomingThumbnail:       {ref(storedfiles.IncomingThumbnail, "2")},
		storedfiles.ExternalInvoiceOriginal: {ref(storedfiles.ExternalInvoiceOriginal, "3")},
		storedfiles.PurchaseOrderDocument:   {ref(storedfiles.PurchaseOrderDocument, "4")},
		storedfiles.ReceivingInvoice:        {ref(storedfiles.ReceivingInvoice, "5")},
		storedfiles.PayoutFile:              {ref(storedfiles.PayoutFile, "6")},
		storedfiles.DiscardPhoto:            {ref(storedfiles.DiscardPhoto, "7")},
	})

	_, err := s.uc.Execute(context.Background(), appstoredfiles.Options{Apply: true, BatchSize: 10})

	require.NoError(t, err)
	assert.ElementsMatch(t, []string{
		"incoming.attachment.made_private", "invoices.invoice.original_made_private",
		"procurement.purchase_order_document.made_private", "procurement.receiving_record.invoice_made_private",
		"deliveries.payout.file_made_private", "inventory.discard_record.photo_made_private",
	}, s.outbox.Subjects(), "a thumbnail is a picture made from a file, no entity of its own")
	for _, e := range s.outbox.Events {
		assert.Equal(t, tenantA, e.Payload["tenant_id"], e.Subject)
		switch e.Subject {
		case "incoming.attachment.made_private":
			assert.Equal(t, "row-1", e.Payload["entity_id"])
			assert.Equal(t, "owner-1", e.Data()["document_id"])
		case "deliveries.payout.file_made_private":
			assert.Equal(t, "owner-6", e.Payload["entity_id"])
			assert.Equal(t, "row-6", e.Data()["file_id"])
		}
	}
}

func indexOf(s steps, v string) int {
	for i, x := range s {
		if x == v {
			return i
		}
	}
	return -1
}
