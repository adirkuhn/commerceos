package senders_test

import (
	"context"
	"sort"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	appsenders "github.com/adirkuhn/commerceos/application/senders"
	"github.com/adirkuhn/commerceos/domain/senders"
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
	byID map[string]*senders.Identity
	next int
}

func newRepo() *stubRepo { return &stubRepo{byID: map[string]*senders.Identity{}} }

func (r *stubRepo) List(context.Context) ([]senders.Identity, error) {
	var out []senders.Identity
	for _, i := range r.byID {
		out = append(out, *i)
	}
	sort.Slice(out, func(a, b int) bool { return out[a].TradingName < out[b].TradingName })
	return out, nil
}
func (r *stubRepo) Get(_ context.Context, id string) (*senders.Identity, error) {
	i, ok := r.byID[id]
	if !ok {
		return nil, senders.ErrNotFound
	}
	cp := *i
	return &cp, nil
}
func (r *stubRepo) Create(_ context.Context, i *senders.Identity) error {
	if r.taken(i) {
		return senders.ErrNameTaken
	}
	r.next++
	i.ID = string(rune('a' + r.next - 1))
	cp := *i
	r.byID[i.ID] = &cp
	return nil
}
func (r *stubRepo) Update(_ context.Context, i *senders.Identity) error {
	if r.taken(i) {
		return senders.ErrNameTaken
	}
	cp := *i
	r.byID[i.ID] = &cp
	return nil
}

// taken mirrors the unique index: trading names among identities in use.
func (r *stubRepo) taken(i *senders.Identity) bool {
	if i.ArchivedAt != nil {
		return false
	}
	for _, o := range r.byID {
		if o.ID != i.ID && o.ArchivedAt == nil && strings.EqualFold(o.TradingName, i.TradingName) {
			return true
		}
	}
	return false
}

func ctx() context.Context { return tenant.WithTenantID(context.Background(), "t-1") }

var png = []byte("\x89PNG\r\n\x1a\nimage")

func TestCreate_recordsNoDetails(t *testing.T) {
	repo, outbox := newRepo(), &eventrecordtest.Outbox{}
	svc := appsenders.NewService(mockDB(t, 1), repo, outbox)

	i, err := svc.Create(ctx(), senders.Input{TradingName: "Example Outlet", Email: "outlet@example.com", IBAN: "NL91ABNA0417164300",
		Logo: &senders.Logo{Data: png}})
	require.NoError(t, err)
	assert.Equal(t, "a", i.ID)
	assert.Equal(t, "t-1", i.TenantID)
	e, err := outbox.Only()
	require.NoError(t, err)
	assert.Equal(t, "settings.sender_identity.created", e.Subject)
	assert.Equal(t, map[string]any{"has_logo": true, "has_own_bank_account": true}, e.Data())
}

func TestCreate_refused(t *testing.T) {
	repo, outbox := newRepo(), &eventrecordtest.Outbox{}
	svc := appsenders.NewService(mockDB(t, 2), repo, outbox)

	_, err := svc.Create(ctx(), senders.Input{TradingName: " "})
	assert.ErrorIs(t, err, senders.ErrNameRequired)
	_, err = svc.Create(ctx(), senders.Input{TradingName: "Example Outlet"})
	require.NoError(t, err)
	_, err = svc.Create(ctx(), senders.Input{TradingName: "example outlet"})
	assert.ErrorIs(t, err, senders.ErrNameTaken)
	assert.Len(t, outbox.Events, 1)
}

func TestUpdate_namesTheChangedFieldsOnly(t *testing.T) {
	repo, outbox := newRepo(), &eventrecordtest.Outbox{}
	svc := appsenders.NewService(mockDB(t, 2), repo, outbox)
	i, err := svc.Create(ctx(), senders.Input{TradingName: "Example Outlet", Email: "outlet@example.com"})
	require.NoError(t, err)

	got, err := svc.Update(ctx(), i.ID, senders.Input{TradingName: "Example Market", Email: "outlet@example.com",
		Address: senders.Address{City: "Utrecht"}, IBAN: "NL91ABNA0417164300", Logo: &senders.Logo{Data: png}})
	require.NoError(t, err)
	assert.Equal(t, "Example Market", got.TradingName)
	assert.Equal(t, "Example Market", repo.byID[i.ID].TradingName)
	require.Len(t, outbox.Events, 2)
	assert.Equal(t, "settings.sender_identity.updated", outbox.Events[1].Subject)
	assert.Equal(t, map[string]any{"changed_fields": []any{"trading_name", "address", "bank_account", "logo"}}, outbox.Events[1].Data())
}

func TestUpdate_refused(t *testing.T) {
	repo, outbox := newRepo(), &eventrecordtest.Outbox{}
	svc := appsenders.NewService(mockDB(t, 3), repo, outbox)
	i, err := svc.Create(ctx(), senders.Input{TradingName: "Example Outlet"})
	require.NoError(t, err)

	_, err = svc.Update(ctx(), i.ID, senders.Input{TradingName: "Example Outlet", Email: "nope"})
	assert.ErrorIs(t, err, senders.ErrInvalidEmail)
	_, err = svc.Update(ctx(), "missing", senders.Input{TradingName: "Example Outlet"})
	assert.ErrorIs(t, err, senders.ErrNotFound)
	assert.Len(t, outbox.Events, 1)
}

func TestArchiveAndRestore(t *testing.T) {
	repo, outbox := newRepo(), &eventrecordtest.Outbox{}
	svc := appsenders.NewService(mockDB(t, 6), repo, outbox)
	i, err := svc.Create(ctx(), senders.Input{TradingName: "Example Outlet"})
	require.NoError(t, err)

	got, err := svc.Archive(ctx(), i.ID)
	require.NoError(t, err)
	assert.NotNil(t, got.ArchivedAt)
	_, err = svc.Archive(ctx(), i.ID)
	require.NoError(t, err, "archiving again is a no-op")

	_, err = svc.Create(ctx(), senders.Input{TradingName: "Example Outlet"})
	require.NoError(t, err, "an archived identity's name is free again")
	_, err = svc.Restore(ctx(), i.ID)
	assert.ErrorIs(t, err, senders.ErrNameTaken, "two identities in use cannot share a name")

	all, err := svc.List(ctx())
	require.NoError(t, err)
	assert.Len(t, all, 2)
	assert.Equal(t, []string{"settings.sender_identity.created", "settings.sender_identity.archived", "settings.sender_identity.created"}, outbox.Subjects())
}

func TestRestore_bringsItBack(t *testing.T) {
	repo, outbox := newRepo(), &eventrecordtest.Outbox{}
	svc := appsenders.NewService(mockDB(t, 4), repo, outbox)
	i, err := svc.Create(ctx(), senders.Input{TradingName: "Example Outlet"})
	require.NoError(t, err)
	_, err = svc.Archive(ctx(), i.ID)
	require.NoError(t, err)

	got, err := svc.Restore(ctx(), i.ID)
	require.NoError(t, err)
	assert.Nil(t, got.ArchivedAt)
	assert.Equal(t, "settings.sender_identity.restored", outbox.Events[2].Subject)
	got, err = svc.Get(ctx(), i.ID)
	require.NoError(t, err)
	assert.Nil(t, got.ArchivedAt)
}

func TestChecker(t *testing.T) {
	repo := newRepo()
	svc := appsenders.NewService(mockDB(t, 3), repo, &eventrecordtest.Outbox{})
	kept, err := svc.Create(ctx(), senders.Input{TradingName: "Example Outlet"})
	require.NoError(t, err)
	gone, err := svc.Create(ctx(), senders.Input{TradingName: "Example Market"})
	require.NoError(t, err)
	_, err = svc.Archive(ctx(), gone.ID)
	require.NoError(t, err)

	c := appsenders.NewChecker(repo)
	assert.NoError(t, c.Usable(ctx(), nil), "the company profile")
	empty := ""
	assert.NoError(t, c.Usable(ctx(), &empty))
	assert.NoError(t, c.Usable(ctx(), &kept.ID))
	assert.ErrorIs(t, c.Usable(ctx(), &gone.ID), senders.ErrArchived)
	missing := "missing"
	assert.ErrorIs(t, c.Usable(ctx(), &missing), senders.ErrNotFound)
}
