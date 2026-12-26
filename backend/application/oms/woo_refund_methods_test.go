package oms_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	appoms "github.com/adirkuhn/commerceos/application/oms"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

type stubWooRefundMethodRepo struct {
	saved   map[string]omsDomain.WooRefundMethod
	seen    []omsDomain.WooRefundMethodSeen
	listErr error
	seenErr error
	saveErr error
	saves   [][]omsDomain.WooRefundMethod
}

func (s *stubWooRefundMethodRepo) List(context.Context) ([]omsDomain.WooRefundMethod, error) {
	if s.listErr != nil {
		return nil, s.listErr
	}
	out := []omsDomain.WooRefundMethod{}
	for _, m := range s.saved {
		out = append(out, m)
	}
	return out, nil
}

func (s *stubWooRefundMethodRepo) Seen(context.Context) ([]omsDomain.WooRefundMethodSeen, error) {
	return s.seen, s.seenErr
}

func (s *stubWooRefundMethodRepo) Get(_ context.Context, pm string) (*omsDomain.WooRefundMethod, error) {
	m, ok := s.saved[omsDomain.WooRefundMethodKey(pm)]
	if !ok {
		return nil, nil
	}
	return &m, nil
}

func (s *stubWooRefundMethodRepo) Save(_ context.Context, methods []omsDomain.WooRefundMethod) error {
	if s.saveErr != nil {
		return s.saveErr
	}
	if s.saved == nil {
		s.saved = map[string]omsDomain.WooRefundMethod{}
	}
	for _, m := range methods {
		s.saved[m.PaymentMethod] = m
	}
	s.saves = append(s.saves, methods)
	return nil
}

func intp(v int) *int { return &v }

func TestWooRefundMethods_ListIsSavedAndSeenEveryOtherByHand(t *testing.T) {
	repo := &stubWooRefundMethodRepo{
		saved: map[string]omsDomain.WooRefundMethod{"stripe": {PaymentMethod: "stripe", Mode: omsDomain.WooRefundThroughGateway}},
		seen:  []omsDomain.WooRefundMethodSeen{{PaymentMethod: "bacs", Title: "Bank transfer", Orders: 3}, {PaymentMethod: "stripe", Title: "Card", Orders: 9}},
	}
	uc := appoms.NewWooRefundMethodsUseCase(newMockGormDBN(t, 1), repo, &eventrecordtest.Outbox{})

	got, err := uc.List(context.Background())

	require.NoError(t, err)
	require.Len(t, got, 2)
	assert.Equal(t, omsDomain.WooRefundMethodEntry{WooRefundMethod: omsDomain.WooRefundMethod{PaymentMethod: "bacs", Mode: omsDomain.WooRefundByHand}, Title: "Bank transfer", Orders: 3}, got[0])
	assert.Equal(t, omsDomain.WooRefundMethodEntry{WooRefundMethod: omsDomain.WooRefundMethod{PaymentMethod: "stripe", Mode: omsDomain.WooRefundThroughGateway}, Title: "Card", Orders: 9, Saved: true}, got[1])
}

func TestWooRefundMethods_ListErrors(t *testing.T) {
	for _, repo := range []*stubWooRefundMethodRepo{{listErr: errors.New("down")}, {seenErr: errors.New("down")}} {
		uc := appoms.NewWooRefundMethodsUseCase(newMockGormDBN(t, 1), repo, &eventrecordtest.Outbox{})
		_, err := uc.List(context.Background())
		assert.Error(t, err)
	}
}

func TestWooRefundMethods_UpdateSetsOnlyTheGivenMethodsAndRecordsEach(t *testing.T) {
	repo := &stubWooRefundMethodRepo{
		saved: map[string]omsDomain.WooRefundMethod{
			"stripe": {PaymentMethod: "stripe", Mode: omsDomain.WooRefundThroughGateway},
			"other":  {PaymentMethod: "other", Mode: omsDomain.WooRefundRecordOnly},
		},
	}
	outbox := &eventrecordtest.Outbox{}
	uc := appoms.NewWooRefundMethodsUseCase(newMockGormDBN(t, 1), repo, outbox)
	ctx := tenant.WithTenantID(context.Background(), "tenant-1")

	got, err := uc.Update(ctx, []appoms.WooRefundMethodInput{
		{PaymentMethod: "Stripe", Mode: "gateway", MaxOrderAgeDays: intp(30), RecheckAfterHours: 48},
		{PaymentMethod: "bacs", Mode: "record"},
	})

	require.NoError(t, err)
	require.Len(t, repo.saves, 1)
	assert.Equal(t, []omsDomain.WooRefundMethod{
		{PaymentMethod: "stripe", Mode: omsDomain.WooRefundThroughGateway, MaxOrderAgeDays: intp(30), RecheckAfterHours: 48},
		{PaymentMethod: "bacs", Mode: omsDomain.WooRefundRecordOnly},
	}, repo.saves[0], "only the methods given, normalized")
	assert.Equal(t, omsDomain.WooRefundRecordOnly, repo.saved["other"].Mode, "the others stay as they are")
	assert.Len(t, got, 3)
	require.Equal(t, []string{"oms.woocommerce_refund_method.updated", "oms.woocommerce_refund_method.updated"}, outbox.Subjects())
	first := outbox.Events[0].Payload
	assert.Equal(t, "tenant-1", first["entity_id"])
	assert.Equal(t, "stripe", first["data"].(map[string]any)["payment_method"])
	assert.Equal(t, map[string]any{
		"max_order_age_days":  map[string]any{"before": nil, "after": float64(30)},
		"recheck_after_hours": map[string]any{"before": float64(0), "after": float64(48)},
	}, first["changes"])
	assert.Equal(t, map[string]any{"mode": map[string]any{"before": "by_hand", "after": "record"}},
		outbox.Events[1].Payload["changes"], "a method never set was by hand")
}

func TestWooRefundMethods_UpdateWithoutAChangeWritesNothing(t *testing.T) {
	repo := &stubWooRefundMethodRepo{saved: map[string]omsDomain.WooRefundMethod{"stripe": {PaymentMethod: "stripe", Mode: omsDomain.WooRefundThroughGateway}}}
	outbox := &eventrecordtest.Outbox{}
	uc := appoms.NewWooRefundMethodsUseCase(newMockGormDBN(t, 1), repo, outbox)

	_, err := uc.Update(context.Background(), []appoms.WooRefundMethodInput{{PaymentMethod: "stripe", Mode: "gateway"}})

	require.NoError(t, err)
	assert.Empty(t, repo.saves)
	assert.Empty(t, outbox.Events)
}

func TestWooRefundMethods_UpdateRefusesBeforeWriting(t *testing.T) {
	cases := []struct {
		name string
		in   []appoms.WooRefundMethodInput
		want error
	}{
		{"nothing given", nil, omsDomain.ErrWooRefundMethodsEmpty},
		{"unknown mode", []appoms.WooRefundMethodInput{{PaymentMethod: "x", Mode: "maybe"}}, omsDomain.ErrWooRefundModeUnknown},
		{"age", []appoms.WooRefundMethodInput{{PaymentMethod: "x", Mode: "gateway", MaxOrderAgeDays: intp(0)}}, omsDomain.ErrWooRefundMaxAgeInvalid},
		{"hours", []appoms.WooRefundMethodInput{{PaymentMethod: "x", Mode: "gateway", RecheckAfterHours: -1}}, omsDomain.ErrWooRefundRecheckInvalid},
		{"twice", []appoms.WooRefundMethodInput{{PaymentMethod: "x", Mode: "gateway"}, {PaymentMethod: " X", Mode: "record"}}, omsDomain.ErrWooRefundMethodGivenTwice},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			repo := &stubWooRefundMethodRepo{}
			uc := appoms.NewWooRefundMethodsUseCase(newMockGormDB(t), repo, &eventrecordtest.Outbox{})
			_, err := uc.Update(context.Background(), c.in)
			assert.ErrorIs(t, err, c.want)
			assert.Empty(t, repo.saves)
		})
	}
}

func TestWooRefundMethods_UpdateErrors(t *testing.T) {
	in := []appoms.WooRefundMethodInput{{PaymentMethod: "stripe", Mode: "gateway"}}
	for name, repo := range map[string]*stubWooRefundMethodRepo{
		"list": {listErr: errors.New("down")},
		"save": {saveErr: errors.New("down")},
		"seen": {seenErr: errors.New("down")},
	} {
		uc := appoms.NewWooRefundMethodsUseCase(newMockGormDBN(t, 1), repo, &eventrecordtest.Outbox{})
		_, err := uc.Update(context.Background(), in)
		assert.Error(t, err, name)
	}
	uc := appoms.NewWooRefundMethodsUseCase(newMockGormDBN(t, 1), &stubWooRefundMethodRepo{}, &eventrecordtest.Outbox{Err: errors.New("outbox down")})
	_, err := uc.Update(context.Background(), in)
	assert.Error(t, err, "not saved without its event")
}
