package layouts_test

import (
	"context"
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
	byID  map[string]*layouts.Layout
	order []string
	next  int
}

func newRepo() *stubRepo { return &stubRepo{byID: map[string]*layouts.Layout{}} }

func (r *stubRepo) List(context.Context) ([]layouts.Layout, error) {
	var out []layouts.Layout
	for _, id := range r.order {
		if l, ok := r.byID[id]; ok {
			out = append(out, *l)
		}
	}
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
	r.next++
	l.ID = string(rune('a' + r.next - 1))
	cp := *l
	r.byID[l.ID] = &cp
	r.order = append(r.order, l.ID)
	return nil
}
func (r *stubRepo) Update(_ context.Context, l *layouts.Layout) error {
	cp := *l
	cp.Defaults = r.byID[l.ID].Defaults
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
func (r *stubRepo) SetDefaults(_ context.Context, id string, kinds []layouts.Kind) error {
	if _, ok := r.byID[id]; !ok {
		return layouts.ErrNotFound
	}
	for _, l := range r.byID {
		var keep []layouts.Kind
		for _, k := range layouts.Kinds {
			given := false
			for _, g := range kinds {
				given = given || g == k
			}
			if (l.ID == id && given) || (l.ID != id && !given && l.IsDefaultFor(k)) {
				keep = append(keep, k)
			}
		}
		l.Defaults = keep
	}
	return nil
}

func ctx() context.Context { return tenant.WithTenantID(context.Background(), "t-1") }

func TestCreate_theFirstLayoutIsTheDefault(t *testing.T) {
	repo, outbox := newRepo(), &eventrecordtest.Outbox{}
	svc := applayouts.NewService(mockDB(t, 2), repo, outbox)

	first, err := svc.Create(ctx(), layouts.Presets()[0])
	require.NoError(t, err)
	second, err := svc.Create(ctx(), layouts.Presets()[1])
	require.NoError(t, err)

	assert.Equal(t, layouts.Kinds, first.Defaults, "the first is the default for every type")
	assert.Empty(t, second.Defaults)
	assert.Equal(t, layouts.Kinds, repo.byID[first.ID].Defaults)
	require.Len(t, outbox.Events, 2)
	assert.Equal(t, "settings.document_layout.created", outbox.Events[0].Subject)
	assert.Equal(t, map[string]any{"name": "Classic", "style": "classic", "default_for": "quote,order,invoice"}, outbox.Events[0].Data())
}

func TestCreate_invalidStoresNothing(t *testing.T) {
	repo := newRepo()
	in := layouts.Presets()[0]
	in.AccentColor = "red"

	_, err := applayouts.NewService(nil, repo, &eventrecordtest.Outbox{}).Create(ctx(), in)

	assert.ErrorIs(t, err, layouts.ErrInvalidColor)
	assert.Empty(t, repo.byID)
}

func TestUpdate_recordsWhatChanged(t *testing.T) {
	repo, outbox := newRepo(), &eventrecordtest.Outbox{}
	svc := applayouts.NewService(mockDB(t, 2), repo, outbox)
	l, err := svc.Create(ctx(), layouts.Presets()[0])
	require.NoError(t, err)
	in := layouts.Presets()[0]
	in.AccentColor = "#AA0000"

	got, err := svc.Update(ctx(), l.ID, in)

	require.NoError(t, err)
	assert.Equal(t, "#aa0000", got.AccentColor)
	assert.Equal(t, map[string][2]any{"accent_color": {"#1f2937", "#aa0000"}}, outbox.Events[1].Changes())
}

func TestUpdate_recordsPrintOptions(t *testing.T) {
	repo, outbox := newRepo(), &eventrecordtest.Outbox{}
	svc := applayouts.NewService(mockDB(t, 2), repo, outbox)
	l, err := svc.Create(ctx(), layouts.Presets()[0])
	require.NoError(t, err)
	in := layouts.Presets()[0]
	in.LogoSize, in.TextSize, in.HidePaymentText, in.ShowPaymentQR = layouts.LogoSmall, layouts.TextLarge, true, true
	in.HiddenDetails, in.HiddenFacts = []layouts.SenderDetail{layouts.DetailPhone, layouts.DetailEmail}, []layouts.Fact{layouts.FactReference}

	_, err = svc.Update(ctx(), l.ID, in)

	require.NoError(t, err)
	assert.Equal(t, map[string][2]any{
		"logo_size": {"medium", "small"}, "text_size": {"normal", "large"}, "hide_payment_text": {false, true}, "show_payment_qr": {false, true},
		"hidden_details": {"", "email,phone"}, "hidden_facts": {"", "reference"},
	}, outbox.Events[1].Changes())
}

func TestDelete_theDefaultStaysWhileOthersAreLeft(t *testing.T) {
	repo, outbox := newRepo(), &eventrecordtest.Outbox{}
	svc := applayouts.NewService(mockDB(t, 6), repo, outbox)
	first, err := svc.Create(ctx(), layouts.Presets()[0])
	require.NoError(t, err)
	second, err := svc.Create(ctx(), layouts.Presets()[1])
	require.NoError(t, err)

	assert.ErrorIs(t, svc.Delete(ctx(), first.ID), layouts.ErrLastLayout)
	require.NoError(t, svc.Delete(ctx(), second.ID))
	require.NoError(t, svc.Delete(ctx(), first.ID), "the only one left can go: documents print in the first preset")
	assert.ErrorIs(t, svc.Delete(ctx(), "zz"), layouts.ErrNotFound)
}

func TestSetDefaults_perType(t *testing.T) {
	repo, outbox := newRepo(), &eventrecordtest.Outbox{}
	svc := applayouts.NewService(mockDB(t, 4), repo, outbox)
	first, _ := svc.Create(ctx(), layouts.Presets()[0])
	second, _ := svc.Create(ctx(), layouts.Presets()[1])

	got, err := svc.SetDefaults(ctx(), second.ID, []layouts.Kind{layouts.KindInvoice, layouts.KindQuote})

	require.NoError(t, err)
	assert.Equal(t, []layouts.Kind{layouts.KindQuote, layouts.KindInvoice}, got.Defaults)
	assert.Equal(t, []layouts.Kind{layouts.KindOrder}, repo.byID[first.ID].Defaults, "the other types stay where they were")
	assert.Equal(t, "settings.document_layout.defaults_changed", outbox.Events[2].Subject)
	assert.Equal(t, map[string][2]any{"default_for": {"", "quote,invoice"}}, outbox.Events[2].Changes())

	_, err = svc.SetDefaults(ctx(), second.ID, []layouts.Kind{"receipt"})
	assert.ErrorIs(t, err, layouts.ErrInvalidKind)
	_, err = svc.SetDefaults(ctx(), "zz", nil)
	assert.ErrorIs(t, err, layouts.ErrNotFound)
}
