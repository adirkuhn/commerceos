package customfields_test

import (
	"context"
	"fmt"
	"sort"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	appcf "github.com/adirkuhn/commerceos/application/customfields"
	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	cf "github.com/adirkuhn/commerceos/domain/customfields"
	"github.com/adirkuhn/commerceos/domain/documents"
	"github.com/adirkuhn/commerceos/domain/errs"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

func mockDB(t *testing.T, n int) *gorm.DB {
	t.Helper()
	conn, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { conn.Close() })
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: conn}), &gorm.Config{})
	require.NoError(t, err)
	mock.MatchExpectationsInOrder(false)
	for i := 0; i < n; i++ {
		mock.ExpectBegin()
		mock.ExpectExec(`SELECT set_config`).WillReturnResult(sqlmock.NewResult(0, 0))
		mock.ExpectCommit()
	}
	return db
}

type stubRepo struct {
	defs   map[string]*cf.Definition
	values map[string]map[string]cf.Value // entity id → definition id → value
	states map[string]cf.EntityState
	next   int
}

func newRepo() *stubRepo {
	return &stubRepo{defs: map[string]*cf.Definition{}, values: map[string]map[string]cf.Value{}, states: map[string]cf.EntityState{}}
}

func (r *stubRepo) ListDefinitions(_ context.Context, e *cf.Entity) ([]cf.Definition, error) {
	var out []cf.Definition
	for _, d := range r.defs {
		if e == nil || d.Entity == *e {
			out = append(out, *d)
		}
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Position < out[b].Position })
	return out, nil
}
func (r *stubRepo) GetDefinition(_ context.Context, id string) (*cf.Definition, error) {
	d, ok := r.defs[id]
	if !ok {
		return nil, cf.ErrNotFound
	}
	cp := *d
	return &cp, nil
}
func (r *stubRepo) CreateDefinition(_ context.Context, d *cf.Definition) error {
	r.next++
	d.ID = fmt.Sprintf("d%d", r.next)
	cp := *d
	r.defs[d.ID] = &cp
	return nil
}
func (r *stubRepo) UpdateDefinition(_ context.Context, d *cf.Definition) error {
	cp := *d
	r.defs[d.ID] = &cp
	return nil
}
func (r *stubRepo) SavePositions(_ context.Context, defs []cf.Definition) error {
	for _, d := range defs {
		r.defs[d.ID].Position = d.Position
	}
	return nil
}
func (r *stubRepo) UsedOptions(_ context.Context, id string) ([]string, error) {
	var out []string
	for _, vals := range r.values {
		if v, ok := vals[id]; ok && v.Text != nil {
			out = append(out, *v.Text)
		}
	}
	return out, nil
}
func (r *stubRepo) HasValues(_ context.Context, id string) (bool, error) {
	for _, vals := range r.values {
		if _, ok := vals[id]; ok {
			return true, nil
		}
	}
	return false, nil
}
func (r *stubRepo) Values(_ context.Context, _ cf.Entity, id string) ([]cf.Value, error) {
	var out []cf.Value
	for _, v := range r.values[id] {
		out = append(out, v)
	}
	sort.Slice(out, func(a, b int) bool { return out[a].DefinitionID < out[b].DefinitionID })
	return out, nil
}
func (r *stubRepo) ValuesFor(ctx context.Context, e cf.Entity, ids []string) (map[string][]cf.Value, error) {
	out := map[string][]cf.Value{}
	for _, id := range ids {
		out[id], _ = r.Values(ctx, e, id)
	}
	return out, nil
}
func (r *stubRepo) SetValues(_ context.Context, id string, changed []string, values []cf.Value) error {
	if r.values[id] == nil {
		r.values[id] = map[string]cf.Value{}
	}
	for _, c := range changed {
		delete(r.values[id], c)
	}
	for _, v := range values {
		r.values[id][v.DefinitionID] = v
	}
	return nil
}
func (r *stubRepo) EntityState(_ context.Context, _ cf.Entity, id string) (cf.EntityState, error) {
	if s, ok := r.states[id]; ok {
		return s, nil
	}
	return cf.StateMissing, nil
}
func (r *stubRepo) SearchText(context.Context, cf.Entity, string, int) ([]string, error) {
	return nil, nil
}

func asRole(role tenant.Role) context.Context {
	return tenant.WithRole(tenant.WithTenantID(context.Background(), "t-1"), role)
}

var (
	owner = asRole(tenant.RoleCustomerOwner)
	staff = asRole(tenant.RoleCustomerUser)
)

func poNumber() cf.Input {
	return cf.Input{Entity: cf.Invoice, Key: "po_number", Labels: cf.Labels{"en": "PO number", "nl": "Inkoopnummer"}, Type: cf.Text, Required: true,
		ShowOnPDF: true}
}

func TestCreate_owner_only_and_placed_last(t *testing.T) {
	repo, outbox := newRepo(), &eventrecordtest.Outbox{}
	svc := appcf.NewService(mockDB(t, 2), repo, outbox)

	_, err := svc.Create(staff, poNumber())
	assert.ErrorIs(t, err, cf.ErrAdminOnly)

	a, err := svc.Create(owner, poNumber())
	require.NoError(t, err)
	in := poNumber()
	in.Key = "cost_centre"
	b, err := svc.Create(owner, in)
	require.NoError(t, err)
	assert.Equal(t, 0, a.Position)
	assert.Equal(t, 1, b.Position)

	require.Len(t, outbox.Events, 2)
	assert.Equal(t, "settings.custom_field.created", outbox.Events[0].Subject)
	assert.Equal(t, map[string]any{"entity": "invoice", "type": "text", "required": true, "show_on_pdf": true}, outbox.Events[0].Data())
}

func TestUpdate_keeps_type_once_filled_in(t *testing.T) {
	repo, outbox := newRepo(), &eventrecordtest.Outbox{}
	svc := appcf.NewService(mockDB(t, 4), repo, outbox)
	d, err := svc.Create(owner, poNumber())
	require.NoError(t, err)
	repo.states["inv-1"] = cf.StateOpen
	_, err = svc.SetValues(staff, cf.Invoice, "inv-1", map[string]string{d.ID: "PO-1"})
	require.NoError(t, err)

	in := poNumber()
	in.Type = cf.Number
	_, err = svc.Update(owner, d.ID, in)
	assert.ErrorIs(t, err, cf.ErrTypeFixed)

	in = poNumber()
	in.Labels = cf.Labels{"en": "Order number"}
	got, err := svc.Update(owner, d.ID, in)
	require.NoError(t, err)
	assert.Equal(t, "Order number", got.Label("en"))
}

func TestSetValues_validates_and_records_ids_only(t *testing.T) {
	repo, outbox := newRepo(), &eventrecordtest.Outbox{}
	svc := appcf.NewService(mockDB(t, 8), repo, outbox)
	po, err := svc.Create(owner, poNumber())
	require.NoError(t, err)
	qty, err := svc.Create(owner, cf.Input{Entity: cf.Invoice, Key: "pallets", Labels: cf.Labels{"en": "Pallets"}, Type: cf.Number})
	require.NoError(t, err)
	other, err := svc.Create(owner, cf.Input{Entity: cf.Customer, Key: "segment", Labels: cf.Labels{"en": "Segment"}, Type: cf.Text})
	require.NoError(t, err)
	outbox.Events = nil

	_, err = svc.SetValues(staff, cf.Invoice, "inv-1", map[string]string{po.ID: "x"})
	assert.ErrorIs(t, err, cf.ErrRecordMissing)

	repo.states["inv-1"] = cf.StateOpen
	_, err = svc.SetValues(staff, cf.Invoice, "inv-1", map[string]string{qty.ID: "many"})
	assert.ErrorIs(t, err, cf.ErrInvalidValue)
	_, err = svc.SetValues(staff, cf.Invoice, "inv-1", map[string]string{other.ID: "retail"})
	assert.ErrorIs(t, err, cf.ErrWrongEntity)

	vals, err := svc.SetValues(staff, cf.Invoice, "inv-1", map[string]string{po.ID: " PO-42 ", qty.ID: "3"})
	require.NoError(t, err)
	require.Len(t, vals, 2)
	ev, err := outbox.Only()
	require.NoError(t, err)
	assert.Equal(t, "settings.custom_field_values.changed", ev.Subject)
	assert.ElementsMatch(t, []any{po.ID, qty.ID}, ev.Data()["definition_ids"])
	assert.NotContains(t, fmt.Sprint(ev.Payload), "PO-42", "values stay out of events")

	vals, err = svc.SetValues(staff, cf.Invoice, "inv-1", map[string]string{qty.ID: ""})
	require.NoError(t, err)
	assert.Len(t, vals, 1, "empty clears the value")
}

func TestSetValues_refuses_fixed_records_and_archived_fields(t *testing.T) {
	repo := newRepo()
	svc := appcf.NewService(mockDB(t, 4), repo, &eventrecordtest.Outbox{})
	po, err := svc.Create(owner, poNumber())
	require.NoError(t, err)

	repo.states["inv-1"] = cf.StateFixed
	_, err = svc.SetValues(staff, cf.Invoice, "inv-1", map[string]string{po.ID: "PO-1"})
	assert.ErrorIs(t, err, cf.ErrFixed)

	repo.states["inv-2"] = cf.StateOpen
	_, err = svc.Archive(owner, po.ID)
	require.NoError(t, err)
	_, err = svc.SetValues(staff, cf.Invoice, "inv-2", map[string]string{po.ID: "PO-1"})
	assert.ErrorIs(t, err, cf.ErrArchived)
}

func TestRequired_names_the_empty_fields(t *testing.T) {
	repo := newRepo()
	svc := appcf.NewService(mockDB(t, 2), repo, &eventrecordtest.Outbox{})
	_, err := svc.Create(owner, poNumber())
	require.NoError(t, err)
	repo.states["inv-1"] = cf.StateOpen

	err = appcf.NewRequired(repo).Check(owner, cf.Invoice, "inv-1", "nl")
	assert.ErrorIs(t, err, cf.ErrRequiredMissing)
	detail, ok := errs.DetailOf(err)
	assert.True(t, ok)
	assert.Equal(t, "Inkoopnummer", detail)

	assert.NoError(t, appcf.NewRequired(repo).Check(owner, cf.Customer, "c-1", "nl"), "no required fields on customers")
}

func TestPrinter_prints_fields_marked_for_the_pdf(t *testing.T) {
	repo := newRepo()
	svc := appcf.NewService(mockDB(t, 4), repo, &eventrecordtest.Outbox{})
	po, err := svc.Create(owner, poNumber())
	require.NoError(t, err)
	paid, err := svc.Create(owner, cf.Input{Entity: cf.Invoice, Key: "prepaid", Labels: cf.Labels{"en": "Prepaid", "nl": "Vooruitbetaald"},
		Type: cf.Boolean, ShowOnPDF: true})
	require.NoError(t, err)
	hidden, err := svc.Create(owner, cf.Input{Entity: cf.Invoice, Key: "internal", Labels: cf.Labels{"en": "Internal"}, Type: cf.Text})
	require.NoError(t, err)
	repo.states["inv-1"] = cf.StateOpen
	_, err = svc.SetValues(staff, cf.Invoice, "inv-1", map[string]string{po.ID: "PO-7", paid.ID: "true", hidden.ID: "secret"})
	require.NoError(t, err)

	got, err := appcf.NewPrinter(repo).Printed(owner, cf.Invoice, "inv-1", "nl")
	require.NoError(t, err)
	assert.Equal(t, []documents.Field{{Label: "Inkoopnummer", Value: "PO-7"}, {Label: "Vooruitbetaald", Value: "Ja"}}, got)
}

func TestReorder(t *testing.T) {
	repo := newRepo()
	svc := appcf.NewService(mockDB(t, 4), repo, &eventrecordtest.Outbox{})
	a, _ := svc.Create(owner, poNumber())
	in := poNumber()
	in.Key = "b"
	b, _ := svc.Create(owner, in)
	_, err := svc.Reorder(staff, cf.Invoice, []string{b.ID, a.ID})
	assert.ErrorIs(t, err, cf.ErrAdminOnly)
	out, err := svc.Reorder(owner, cf.Invoice, []string{b.ID, a.ID})
	require.NoError(t, err)
	assert.Equal(t, b.ID, out[0].ID)
	assert.Equal(t, 0, repo.defs[b.ID].Position)
}
