package layouts_test

import (
	"context"
	"sort"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	applayouts "github.com/adirkuhn/commerceos/application/layouts"
	"github.com/adirkuhn/commerceos/domain/layouts"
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
	byID map[string]*layouts.Layout
	next int
}

func newRepo() *stubRepo { return &stubRepo{byID: map[string]*layouts.Layout{}} }

func (r *stubRepo) List(context.Context) ([]layouts.Layout, error) {
	var out []layouts.Layout
	for _, l := range r.byID {
		out = append(out, *l)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}
func (r *stubRepo) Get(_ context.Context, id string) (*layouts.Layout, error) {
	l, ok := r.byID[id]
	if !ok {
		return nil, layouts.ErrNotFound
	}
	cp := *l
	return &cp, nil
}
func (r *stubRepo) Create(_ context.Context, l *layouts.Layout) error {
	for _, o := range r.byID {
		if o.Kind == l.Kind && o.Name == l.Name {
			return layouts.ErrNameTaken
		}
	}
	r.next++
	l.ID = string(rune('a' + r.next - 1))
	cp := *l
	r.byID[l.ID] = &cp
	return nil
}
func (r *stubRepo) Update(_ context.Context, l *layouts.Layout) error {
	cp := *l
	r.byID[l.ID] = &cp
	return nil
}
func (r *stubRepo) Delete(_ context.Context, id string) error {
	if _, ok := r.byID[id]; !ok {
		return layouts.ErrNotFound
	}
	delete(r.byID, id)
	return nil
}
func (r *stubRepo) MakeDefault(_ context.Context, id string) error {
	l, ok := r.byID[id]
	if !ok {
		return layouts.ErrNotFound
	}
	for _, o := range r.byID {
		if o.Kind == l.Kind {
			o.IsDefault = o.ID == id
		}
	}
	return nil
}

func ctx() context.Context { return tenant.WithTenantID(context.Background(), "t-1") }

func TestCreate_theFirstOfAKindIsItsDefault(t *testing.T) {
	repo, outbox := newRepo(), &eventrecordtest.Outbox{}
	svc := applayouts.NewService(mockDB(t, 3), repo, outbox)

	first, err := svc.Create(ctx(), layouts.KindQuote, "Main", layouts.Presets()[1])
	require.NoError(t, err)
	second, err := svc.Create(ctx(), layouts.KindQuote, "Short", layouts.Presets()[2])
	require.NoError(t, err)
	invoice, err := svc.Create(ctx(), layouts.KindInvoice, "Main", layouts.Presets()[0])
	require.NoError(t, err)

	assert.True(t, first.IsDefault)
	assert.False(t, second.IsDefault, "a type keeps its default")
	assert.True(t, invoice.IsDefault, "each type has its own default")
	require.Len(t, outbox.Events, 3)
	assert.Equal(t, "settings.document_layout.created", outbox.Events[0].Subject)
	assert.Equal(t, map[string]any{"kind": "quote", "name": "Main", "style": "modern", "is_default": true}, outbox.Events[0].Data())
}

func TestCreate_refused(t *testing.T) {
	repo := newRepo()
	in := layouts.Presets()[0]
	in.AccentColor = "red"
	svc := applayouts.NewService(mockDB(t, 3), repo, &eventrecordtest.Outbox{})

	_, err := svc.Create(ctx(), layouts.KindInvoice, "Main", in)
	assert.ErrorIs(t, err, layouts.ErrInvalidColor)
	_, err = svc.Create(ctx(), "credit_note", "Main", layouts.Presets()[0])
	assert.ErrorIs(t, err, layouts.ErrInvalidKind)
	_, err = svc.Create(ctx(), layouts.KindInvoice, " ", layouts.Presets()[0])
	assert.ErrorIs(t, err, layouts.ErrNameRequired)
	assert.Empty(t, repo.byID)
}

func TestUpdate_recordsChanges(t *testing.T) {
	repo, outbox := newRepo(), &eventrecordtest.Outbox{}
	svc := applayouts.NewService(mockDB(t, 2), repo, outbox)
	l, err := svc.Create(ctx(), layouts.KindInvoice, "Main", layouts.Presets()[0])
	require.NoError(t, err)
	in := layouts.Presets()[0]
	in.LogoSize, in.TextSize, in.HidePaymentText, in.ShowPaymentQR = layouts.LogoSmall, layouts.TextLarge, true, true
	in.HiddenDetails, in.HiddenFacts = []layouts.SenderDetail{layouts.DetailPhone, layouts.DetailEmail}, []layouts.Fact{layouts.FactReference}

	got, err := svc.Update(ctx(), l.ID, "Plain", in)

	require.NoError(t, err)
	assert.Equal(t, "Plain", got.Name)
	assert.Equal(t, l.CreatedAt, got.CreatedAt)
	assert.True(t, got.IsDefault, "still the default")
	assert.Equal(t, map[string][2]any{
		"name": {"Main", "Plain"}, "logo_size": {"medium", "small"}, "text_size": {"normal", "large"}, "hide_payment_text": {false, true},
		"show_payment_qr": {false, true}, "hidden_details": {"", "email,phone"}, "hidden_facts": {"", "reference"},
	}, outbox.Events[1].Changes())
}

func TestUpdate_missing(t *testing.T) {
	svc := applayouts.NewService(mockDB(t, 1), newRepo(), &eventrecordtest.Outbox{})
	_, err := svc.Update(ctx(), "x", "Main", layouts.Presets()[0])
	assert.ErrorIs(t, err, layouts.ErrNotFound)
}

func TestMakeDefault(t *testing.T) {
	repo, outbox := newRepo(), &eventrecordtest.Outbox{}
	svc := applayouts.NewService(mockDB(t, 3), repo, outbox)
	first, _ := svc.Create(ctx(), layouts.KindOrder, "Main", layouts.Presets()[0])
	second, _ := svc.Create(ctx(), layouts.KindOrder, "Short", layouts.Presets()[2])

	require.NoError(t, svc.MakeDefault(ctx(), second.ID))

	assert.False(t, repo.byID[first.ID].IsDefault)
	assert.True(t, repo.byID[second.ID].IsDefault)
	assert.Equal(t, "settings.document_layout.made_default", outbox.Events[2].Subject)
	assert.Equal(t, map[string]any{"kind": "order"}, outbox.Events[2].Data())
}

func TestDelete(t *testing.T) {
	repo, outbox := newRepo(), &eventrecordtest.Outbox{}
	svc := applayouts.NewService(mockDB(t, 6), repo, outbox)
	main, _ := svc.Create(ctx(), layouts.KindOrder, "Main", layouts.Presets()[0])
	other, _ := svc.Create(ctx(), layouts.KindOrder, "Short", layouts.Presets()[2])

	assert.ErrorIs(t, svc.Delete(ctx(), main.ID), layouts.ErrDefaultInUse, "the default goes last")
	require.NoError(t, svc.Delete(ctx(), other.ID))
	require.NoError(t, svc.Delete(ctx(), main.ID), "the last one may go: back to the standard layout")

	assert.Empty(t, repo.byID)
	last := outbox.Events[len(outbox.Events)-1]
	assert.Equal(t, "settings.document_layout.deleted", last.Subject)
	assert.Equal(t, map[string]any{"kind": "order", "name": "Main"}, last.Data())
	assert.ErrorIs(t, svc.Delete(ctx(), main.ID), layouts.ErrNotFound)
}
