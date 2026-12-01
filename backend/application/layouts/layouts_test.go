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
	byKind map[layouts.Kind]*layouts.Layout
	next   int
}

func newRepo() *stubRepo { return &stubRepo{byKind: map[layouts.Kind]*layouts.Layout{}} }

func (r *stubRepo) List(context.Context) ([]layouts.Layout, error) {
	var out []layouts.Layout
	for _, k := range layouts.Kinds {
		if l, ok := r.byKind[k]; ok {
			out = append(out, *l)
		}
	}
	return out, nil
}
func (r *stubRepo) ByKind(_ context.Context, k layouts.Kind) (*layouts.Layout, error) {
	l, ok := r.byKind[k]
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
	r.byKind[l.Kind] = &cp
	return nil
}
func (r *stubRepo) Update(_ context.Context, l *layouts.Layout) error {
	cp := *l
	r.byKind[l.Kind] = &cp
	return nil
}
func (r *stubRepo) Delete(_ context.Context, k layouts.Kind) error {
	if _, ok := r.byKind[k]; !ok {
		return layouts.ErrNotFound
	}
	delete(r.byKind, k)
	return nil
}

func ctx() context.Context { return tenant.WithTenantID(context.Background(), "t-1") }

func TestSave_createsTheKindsLayoutOnce(t *testing.T) {
	repo, outbox := newRepo(), &eventrecordtest.Outbox{}
	svc := applayouts.NewService(mockDB(t, 4), repo, outbox)

	quote, err := svc.Save(ctx(), layouts.KindQuote, layouts.Presets()[1])
	require.NoError(t, err)
	assert.Equal(t, layouts.KindQuote, quote.Kind)
	assert.Equal(t, layouts.StyleModern, quote.Style)
	in := layouts.Presets()[1]
	in.AccentColor = "#AA0000"
	again, err := svc.Save(ctx(), layouts.KindQuote, in)
	require.NoError(t, err)
	invoice, err := svc.Save(ctx(), layouts.KindInvoice, layouts.Presets()[0])
	require.NoError(t, err)

	assert.Equal(t, quote.ID, again.ID, "saved over, not added")
	assert.Equal(t, quote.CreatedAt, again.CreatedAt)
	assert.NotEqual(t, quote.ID, invoice.ID)
	all, _ := svc.List(ctx())
	assert.Len(t, all, 2)
	require.Len(t, outbox.Events, 3)
	assert.Equal(t, "settings.document_layout.created", outbox.Events[0].Subject)
	assert.Equal(t, map[string]any{"kind": "quote", "style": "modern"}, outbox.Events[0].Data())
	assert.Equal(t, "settings.document_layout.updated", outbox.Events[1].Subject)
	assert.Equal(t, map[string][2]any{"accent_color": {"#0f766e", "#aa0000"}}, outbox.Events[1].Changes())
}

func TestSave_refused(t *testing.T) {
	repo := newRepo()
	in := layouts.Presets()[0]
	in.AccentColor = "red"
	svc := applayouts.NewService(mockDB(t, 2), repo, &eventrecordtest.Outbox{})

	_, err := svc.Save(ctx(), layouts.KindInvoice, in)
	assert.ErrorIs(t, err, layouts.ErrInvalidColor)
	_, err = svc.Save(ctx(), "credit_note", layouts.Presets()[0])
	assert.ErrorIs(t, err, layouts.ErrInvalidKind)
	assert.Empty(t, repo.byKind)
}

func TestSave_recordsPrintOptions(t *testing.T) {
	repo, outbox := newRepo(), &eventrecordtest.Outbox{}
	svc := applayouts.NewService(mockDB(t, 2), repo, outbox)
	_, err := svc.Save(ctx(), layouts.KindInvoice, layouts.Presets()[0])
	require.NoError(t, err)
	in := layouts.Presets()[0]
	in.LogoSize, in.TextSize, in.HidePaymentText, in.ShowPaymentQR = layouts.LogoSmall, layouts.TextLarge, true, true
	in.HiddenDetails, in.HiddenFacts = []layouts.SenderDetail{layouts.DetailPhone, layouts.DetailEmail}, []layouts.Fact{layouts.FactReference}

	_, err = svc.Save(ctx(), layouts.KindInvoice, in)

	require.NoError(t, err)
	assert.Equal(t, map[string][2]any{
		"logo_size": {"medium", "small"}, "text_size": {"normal", "large"}, "hide_payment_text": {false, true}, "show_payment_qr": {false, true},
		"hidden_details": {"", "email,phone"}, "hidden_facts": {"", "reference"},
	}, outbox.Events[1].Changes())
}

func TestReset_backToStandard(t *testing.T) {
	repo, outbox := newRepo(), &eventrecordtest.Outbox{}
	svc := applayouts.NewService(mockDB(t, 3), repo, outbox)
	_, err := svc.Save(ctx(), layouts.KindOrder, layouts.Presets()[2])
	require.NoError(t, err)

	require.NoError(t, svc.Reset(ctx(), layouts.KindOrder))

	assert.Empty(t, repo.byKind)
	assert.Equal(t, "settings.document_layout.deleted", outbox.Events[1].Subject)
	assert.Equal(t, map[string]any{"kind": "order"}, outbox.Events[1].Data())
	assert.ErrorIs(t, svc.Reset(ctx(), layouts.KindOrder), layouts.ErrNotFound, "already standard")
	assert.ErrorIs(t, svc.Reset(ctx(), "receipt"), layouts.ErrInvalidKind)
}
