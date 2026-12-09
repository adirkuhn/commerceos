package bookkeeping_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appbookkeeping "github.com/adirkuhn/commerceos/application/bookkeeping"
	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/vat"
)

type stubUsage struct {
	since time.Time
	limit int
	out   appbookkeeping.LineUsage
}

func (s *stubUsage) MostUsed(_ context.Context, since time.Time, limit int) (appbookkeeping.LineUsage, error) {
	s.since, s.limit = since, limit
	return s.out, nil
}

func TestLineUsage_TheLastYearsTopThree(t *testing.T) {
	reader := &stubUsage{out: appbookkeeping.LineUsage{VATCodeIDs: []string{"v9", "v21"}, CategoryIDs: []string{""}}}
	now := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	uc := appbookkeeping.NewLineUsageUseCase(newMockGormDB(t), reader).WithClock(func() time.Time { return now })

	got, err := uc.Execute(shopCtx())

	require.NoError(t, err)
	assert.Equal(t, reader.out, got)
	assert.Equal(t, now.AddDate(-1, 0, 0), reader.since)
	assert.Equal(t, 3, reader.limit)
}

func TestCreateVATCode_AddsTheShopsOwnSalesCodeLast(t *testing.T) {
	repo := &stubVATRepo{codes: []vat.Code{{ID: "a", Name: "21% VAT", Position: 2}}}
	outbox := &eventrecordtest.Outbox{}
	uc := appbookkeeping.NewCreateVATCodeUseCase(newMockGormDB(t), repo, outbox)

	got, err := uc.Execute(shopCtx(), "13% VAT", 1300)

	require.NoError(t, err)
	require.Len(t, repo.created, 1)
	assert.Equal(t, "13% VAT", got.Name)
	assert.Equal(t, vat.Sales, got.Kind)
	assert.Equal(t, 3, got.Position)
	e, err := outbox.Only()
	require.NoError(t, err)
	assert.Equal(t, events.VATCodeCreated.Subject, e.Subject)
	assert.Equal(t, map[string]any{"rate_basis_points": float64(1300)}, e.Data())
}

func TestCreateVATCode_Refused(t *testing.T) {
	repo := &stubVATRepo{}
	uc := appbookkeeping.NewCreateVATCodeUseCase(newMockGormDB(t), repo, &eventrecordtest.Outbox{})

	_, err := uc.Execute(shopCtx(), "", 900)

	assert.ErrorIs(t, err, vat.ErrNameRequired)
	assert.Empty(t, repo.created)
}
