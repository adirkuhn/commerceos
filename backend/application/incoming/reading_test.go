package incoming_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appincoming "github.com/adirkuhn/commerceos/application/incoming"
	appparties "github.com/adirkuhn/commerceos/application/parties"
	suppliersapp "github.com/adirkuhn/commerceos/application/suppliers"
	"github.com/adirkuhn/commerceos/domain/incoming"
	"github.com/adirkuhn/commerceos/domain/parties"
	suppliersDomain "github.com/adirkuhn/commerceos/domain/suppliers"
)

type memRecs struct {
	recs map[string]incoming.Recognition
}

func (m *memRecs) GetRecognition(_ context.Context, id string) (*incoming.Recognition, error) {
	r, ok := m.recs[id]
	if !ok {
		return nil, nil
	}
	return &r, nil
}

func (m *memRecs) SaveRecognition(_ context.Context, r *incoming.Recognition) error {
	m.recs[r.DocumentID] = *r
	return nil
}

type memMemory struct {
	learnt []incoming.MemoryEntry
	mem    incoming.SupplierMemory
}

func (m *memMemory) Remember(_ context.Context, e []incoming.MemoryEntry) error {
	m.learnt = append(m.learnt, e...)
	return nil
}

func (m *memMemory) Memory(context.Context, string, incoming.Kind) (incoming.SupplierMemory, error) {
	return m.mem, nil
}

type stubSuppliers struct {
	made []suppliersapp.CreateSupplierInput
}

func (s *stubSuppliers) FindByID(_ context.Context, id string) (*suppliersDomain.Supplier, error) {
	term := 30
	return &suppliersDomain.Supplier{ID: id, PaymentTermDays: &term}, nil
}

func (s *stubSuppliers) Execute(_ context.Context, in suppliersapp.CreateSupplierInput) (*suppliersDomain.Supplier, error) {
	s.made = append(s.made, in)
	return &suppliersDomain.Supplier{ID: "sup-new", Name: in.Name}, nil
}

type readingDeps struct {
	deps
	recs   *memRecs
	memory *memMemory
	sups   *stubSuppliers
}

func newReadingDeps() readingDeps {
	return readingDeps{deps: newDeps(), recs: &memRecs{recs: map[string]incoming.Recognition{}}, memory: &memMemory{}, sups: &stubSuppliers{}}
}

func (d readingDeps) svc(t *testing.T) *appincoming.Service {
	return d.deps.svc(t).WithReading(d.recs, d.memory, d.sups, d.sups)
}

func TestReading_AnUploadIsReadInTheBackground(t *testing.T) {
	d := newReadingDeps()

	doc, err := d.svc(t).Create(shopCtx(), incoming.PurchaseInvoice, "", []appincoming.Upload{{Name: "a.pdf", Data: pdf}})

	require.NoError(t, err)
	assert.Equal(t, incoming.ReadPending, d.recs.recs[doc.ID].Status)
	assert.NotContains(t, d.outbox.Subjects(), "incoming.document.read_requested", "a new document is read on its created event")
}

func TestReading_AnEmptyDraftIsNotRead(t *testing.T) {
	d := newReadingDeps()
	doc, err := d.svc(t).Create(shopCtx(), incoming.Receipt, "", nil)
	require.NoError(t, err)
	assert.NotContains(t, d.recs.recs, doc.ID)
	_, err = d.svc(t).ReadAgain(shopCtx(), doc.ID)
	assert.ErrorIs(t, err, incoming.ErrNothingToRead)
}

func TestReading_SavingMarksTheUsersFields(t *testing.T) {
	d := newReadingDeps()
	doc, err := d.svc(t).Create(shopCtx(), incoming.PurchaseInvoice, "", []appincoming.Upload{{Name: "a.pdf", Data: pdf}})
	require.NoError(t, err)

	in := appincoming.UpdateInput{Reference: "MINE", Currency: "EUR"}
	_, err = d.svc(t).Update(shopCtx(), doc.ID, in)
	require.NoError(t, err)

	rec := d.recs.recs[doc.ID]
	assert.True(t, rec.IsTouched(incoming.FieldReference))
	assert.False(t, rec.IsTouched(incoming.FieldSupplier))
}

func TestReading_ReadAgainKeepsTheUsersFields(t *testing.T) {
	d := newReadingDeps()
	doc, err := d.svc(t).Create(shopCtx(), incoming.PurchaseInvoice, "", []appincoming.Upload{{Name: "a.pdf", Data: pdf}})
	require.NoError(t, err)
	rec := d.recs.recs[doc.ID]
	rec.Status = incoming.ReadDone
	rec.Touch(incoming.FieldReference)
	d.recs.recs[doc.ID] = rec

	got, err := d.svc(t).ReadAgain(shopCtx(), doc.ID)

	require.NoError(t, err)
	assert.Equal(t, incoming.ReadPending, got.Status)
	assert.True(t, got.IsTouched(incoming.FieldReference))
}

func TestReading_BookingTeachesTheSupplierMemory(t *testing.T) {
	d := newReadingDeps()
	doc, err := d.svc(t).Create(shopCtx(), incoming.PurchaseInvoice, "", nil)
	require.NoError(t, err)
	_, err = d.svc(t).Update(shopCtx(), doc.ID, filled())
	require.NoError(t, err)

	_, err = d.svc(t).Book(shopCtx(), doc.ID)

	require.NoError(t, err)
	require.NotEmpty(t, d.memory.learnt)
	assert.Equal(t, "sup-1", d.memory.learnt[0].SupplierID)
	assert.Equal(t, "acc-office", *d.memory.learnt[0].LedgerAccountID)
}

func TestReading_SupplierFromWhatWasRead(t *testing.T) {
	d := newReadingDeps()
	doc, err := d.svc(t).Create(shopCtx(), incoming.PurchaseInvoice, "", []appincoming.Upload{{Name: "a.pdf", Data: pdf}})
	require.NoError(t, err)
	rec := d.recs.recs[doc.ID]
	rec.Status = incoming.ReadDone
	rec.Supplier = incoming.ReadSupplier{Name: "Beispiel GmbH", IBAN: "NL91ABNA0417164300", VATNumber: "NL123456782B01", Country: "nl"}
	d.recs.recs[doc.ID] = rec

	got, err := d.svc(t).SupplierFromReading(shopCtx(), doc.ID)

	require.NoError(t, err)
	require.Len(t, d.sups.made, 1)
	assert.Equal(t, "Beispiel GmbH", d.sups.made[0].Name)
	assert.Equal(t, "NL91ABNA0417164300", d.sups.made[0].Details.IBAN)
	assert.Equal(t, "NL", d.sups.made[0].Country)
	require.NotNil(t, got.SupplierID)
	assert.Equal(t, "sup-new", *got.SupplierID)
	assert.Equal(t, incoming.MarkRead, d.recs.recs[doc.ID].Marks[incoming.FieldSupplier])
}

// The supplier the reading names is here already (the bookkeeping import
// brought it in, with the same VAT number): the draft gets that one, no
// second supplier is made.
func TestReading_SupplierFromWhatWasReadUsesTheOneHereAlready(t *testing.T) {
	d := newReadingDeps()
	doc, err := d.svc(t).Create(shopCtx(), incoming.PurchaseInvoice, "", []appincoming.Upload{{Name: "a.pdf", Data: pdf}})
	require.NoError(t, err)
	rec := d.recs.recs[doc.ID]
	rec.Status = incoming.ReadDone
	rec.Supplier = incoming.ReadSupplier{Name: "Beispiel GmbH", VATNumber: "nl 1234.5678.2b01"}
	d.recs.recs[doc.ID] = rec
	finder := appparties.Finder{Kind: parties.Supplier, Store: &partyStore{stored: []parties.Party{
		{ID: "sup-here", Keys: parties.Keys{Name: "Beispiel", VATNumber: "NL123456782B01"}}}}}

	got, err := d.svc(t).WithSupplierMatching(finder).SupplierFromReading(shopCtx(), doc.ID)

	require.NoError(t, err)
	assert.Empty(t, d.sups.made, "no second supplier")
	require.NotNil(t, got.SupplierID)
	assert.Equal(t, "sup-here", *got.SupplierID)
}

type partyStore struct{ stored []parties.Party }

func (s *partyStore) ByKeys(context.Context, parties.Kind, []string, []string, []string, []string) ([]parties.Party, error) {
	return s.stored, nil
}
func (s *partyStore) All(context.Context, parties.Kind) ([]parties.Party, error) {
	return s.stored, nil
}
func (s *partyStore) Bookings(context.Context, parties.Kind, string) ([]parties.Booking, error) {
	return nil, nil
}

func TestReading_NoSupplierWithoutAName(t *testing.T) {
	d := newReadingDeps()
	doc, err := d.svc(t).Create(shopCtx(), incoming.PurchaseInvoice, "", []appincoming.Upload{{Name: "a.pdf", Data: pdf}})
	require.NoError(t, err)
	_, err = d.svc(t).SupplierFromReading(shopCtx(), doc.ID)
	assert.ErrorIs(t, err, incoming.ErrNoSupplierRead)
	assert.Empty(t, d.sups.made)
}

func TestReading_Hints(t *testing.T) {
	d := newReadingDeps()
	d.memory.mem = incoming.SupplierMemory{Usual: &incoming.Remembered{LedgerAccountID: str("acc-1")}}
	h, err := d.svc(t).Hints(shopCtx(), "sup-1", incoming.Receipt)
	require.NoError(t, err)
	assert.Equal(t, 30, *h.PaymentTermDays)
	assert.Equal(t, "acc-1", *h.Memory.Usual.LedgerAccountID)
	_, err = d.svc(t).Hints(shopCtx(), "sup-1", incoming.General)
	assert.ErrorIs(t, err, incoming.ErrInvalidKind)
}
