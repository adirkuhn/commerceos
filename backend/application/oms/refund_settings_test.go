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

type stubAutoRefundSettingsRepo struct {
	saved  omsDomain.AutoRefundSettings
	getErr error
	setErr error
	sets   []string
}

func (s *stubAutoRefundSettingsRepo) Get(context.Context) (omsDomain.AutoRefundSettings, error) {
	out := omsDomain.AutoRefundSettings{}
	for k, v := range s.saved {
		out[k] = v
	}
	return out, s.getErr
}

func (s *stubAutoRefundSettingsRepo) Set(_ context.Context, route string, on bool) error {
	if s.setErr != nil {
		return s.setErr
	}
	if s.saved == nil {
		s.saved = omsDomain.AutoRefundSettings{}
	}
	s.saved[route] = on
	s.sets = append(s.sets, route)
	return nil
}

func TestAutoRefundSettings_GetListsEveryRouteWithItsDefault(t *testing.T) {
	uc := appoms.NewAutoRefundSettingsUseCase(newMockGormDBN(t, 1), &stubAutoRefundSettingsRepo{}, &eventrecordtest.Outbox{})

	got, err := uc.Get(context.Background())

	require.NoError(t, err)
	assert.Equal(t, []omsDomain.AutoRefundRouteSetting{
		{Route: "woocommerce", Automatic: false, DefaultAutomatic: false},
		{Route: "stripe", Automatic: true, DefaultAutomatic: true},
		{Route: "revolut", Automatic: true, DefaultAutomatic: true},
	}, got)
}

func TestAutoRefundSettings_GetError(t *testing.T) {
	uc := appoms.NewAutoRefundSettingsUseCase(newMockGormDBN(t, 1), &stubAutoRefundSettingsRepo{getErr: errors.New("down")}, &eventrecordtest.Outbox{})
	_, err := uc.Get(context.Background())
	assert.Error(t, err)
}

func TestAutoRefundSettings_UpdateSwitchesOnlyTheGivenRoutesAndRecordsIt(t *testing.T) {
	repo := &stubAutoRefundSettingsRepo{saved: omsDomain.AutoRefundSettings{"stripe": false}}
	outbox := &eventrecordtest.Outbox{}
	uc := appoms.NewAutoRefundSettingsUseCase(newMockGormDBN(t, 1), repo, outbox)
	ctx := tenant.WithTenantID(context.Background(), "tenant-1")

	got, err := uc.Update(ctx, map[string]bool{"woocommerce": true, "revolut": true})

	require.NoError(t, err)
	assert.Equal(t, []string{"revolut", "woocommerce"}, repo.sets, "only the routes given are written")
	assert.Equal(t, []omsDomain.AutoRefundRouteSetting{
		{Route: "woocommerce", Automatic: true, DefaultAutomatic: false},
		{Route: "stripe", Automatic: false, DefaultAutomatic: true},
		{Route: "revolut", Automatic: true, DefaultAutomatic: true},
	}, got, "stripe keeps the shop's earlier choice")
	require.Equal(t, []string{"oms.sales_order_refund_settings.updated"}, outbox.Subjects())
	assert.Equal(t, "tenant-1", outbox.Events[0].Payload["entity_id"])
	assert.Equal(t, map[string]any{"automatic.woocommerce": map[string]any{"before": false, "after": true}},
		outbox.Events[0].Payload["changes"], "revolut was on already (its default): no change recorded for it")
}

func TestAutoRefundSettings_UpdateWithoutAChangeRecordsNoEvent(t *testing.T) {
	outbox := &eventrecordtest.Outbox{}
	uc := appoms.NewAutoRefundSettingsUseCase(newMockGormDBN(t, 1), &stubAutoRefundSettingsRepo{}, outbox)

	_, err := uc.Update(context.Background(), map[string]bool{"stripe": true})

	require.NoError(t, err)
	assert.Empty(t, outbox.Events)
}

func TestAutoRefundSettings_UpdateRefusesAnUnknownRouteBeforeWriting(t *testing.T) {
	repo := &stubAutoRefundSettingsRepo{}
	uc := appoms.NewAutoRefundSettingsUseCase(newMockGormDB(t), repo, &eventrecordtest.Outbox{})

	_, err := uc.Update(context.Background(), map[string]bool{"bol": true})
	assert.ErrorIs(t, err, omsDomain.ErrRefundRouteUnknown)
	_, err = uc.Update(context.Background(), map[string]bool{})
	assert.ErrorIs(t, err, omsDomain.ErrRefundSettingsEmpty)
	assert.Empty(t, repo.sets)
}

func TestAutoRefundSettings_UpdateErrors(t *testing.T) {
	uc := appoms.NewAutoRefundSettingsUseCase(newMockGormDBN(t, 1), &stubAutoRefundSettingsRepo{getErr: errors.New("down")}, &eventrecordtest.Outbox{})
	_, err := uc.Update(context.Background(), map[string]bool{"stripe": false})
	assert.Error(t, err)

	uc = appoms.NewAutoRefundSettingsUseCase(newMockGormDBN(t, 1), &stubAutoRefundSettingsRepo{setErr: errors.New("down")}, &eventrecordtest.Outbox{})
	_, err = uc.Update(context.Background(), map[string]bool{"stripe": false})
	assert.Error(t, err)

	uc = appoms.NewAutoRefundSettingsUseCase(newMockGormDBN(t, 1), &stubAutoRefundSettingsRepo{}, &eventrecordtest.Outbox{Err: errors.New("outbox down")})
	_, err = uc.Update(context.Background(), map[string]bool{"stripe": false})
	assert.Error(t, err, "the switch is not saved without its event")
}

type stubRefundsToPayRepo struct {
	got  omsDomain.RefundsToPayFilter
	page omsDomain.RefundsToPayPage
	err  error
}

func (s *stubRefundsToPayRepo) ListToPay(_ context.Context, f omsDomain.RefundsToPayFilter) (omsDomain.RefundsToPayPage, error) {
	s.got = f
	return s.page, s.err
}

func TestListRefundsToPay_normalizesTheFilter(t *testing.T) {
	repo := &stubRefundsToPayRepo{page: omsDomain.RefundsToPayPage{Total: 1, Refunds: []omsDomain.RefundToPay{{OrderNumber: "1001"}}}}
	uc := appoms.NewListRefundsToPayUseCase(newMockGormDBN(t, 1), repo)

	got, err := uc.Execute(context.Background(), omsDomain.RefundsToPayFilter{PerPage: 9999})

	require.NoError(t, err)
	assert.Equal(t, int64(1), got.Total)
	assert.Equal(t, 1, repo.got.Page)
	assert.Equal(t, omsDomain.MaxRefundsToPayPerPage, repo.got.PerPage)
}

func TestListRefundsToPay_errors(t *testing.T) {
	uc := appoms.NewListRefundsToPayUseCase(newMockGormDB(t), &stubRefundsToPayRepo{})
	_, err := uc.Execute(context.Background(), omsDomain.RefundsToPayFilter{States: []omsDomain.DispatchState{omsDomain.DispatchPaidByHand}})
	assert.ErrorIs(t, err, omsDomain.ErrRefundsToPayStateInvalid)

	uc = appoms.NewListRefundsToPayUseCase(newMockGormDBN(t, 1), &stubRefundsToPayRepo{err: errors.New("down")})
	_, err = uc.Execute(context.Background(), omsDomain.RefundsToPayFilter{})
	assert.Error(t, err)
}
