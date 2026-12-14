package workflows_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	appworkflows "github.com/adirkuhn/commerceos/application/workflows"
	"github.com/adirkuhn/commerceos/domain/workflows"
)

type stubRuleSettings struct {
	s       workflows.RuleSettings
	saveErr error
}

func (r *stubRuleSettings) RuleSettings(context.Context) (workflows.RuleSettings, error) {
	return r.s, nil
}
func (r *stubRuleSettings) SaveRuleSettings(_ context.Context, s workflows.RuleSettings) error {
	if r.saveErr != nil {
		return r.saveErr
	}
	r.s = s
	return nil
}
func (r *stubRuleSettings) PaymentBookingFor(context.Context, string) (*workflows.PaymentBooking, error) {
	return nil, workflows.ErrRuleNoPaymentAccount
}

func TestRuleSettings_SaveAndRead(t *testing.T) {
	store, outbox := &stubRuleSettings{s: workflows.RuleSettings{PaymentAccounts: []workflows.PaymentAccount{}}}, &eventrecordtest.Outbox{}
	svc := appworkflows.NewService(mockDB(t, 4), newRepo(), outbox).WithRuleSettings(store)

	saved, err := svc.SaveRuleSettings(ctx(), " Kassaverkoop ", []workflows.PaymentAccount{{PaymentMethod: "Revolut", AccountID: "fa-1"}})

	require.NoError(t, err)
	assert.Equal(t, "Kassaverkoop", saved.WalkInName)
	got, err := svc.RuleSettings(ctx())
	require.NoError(t, err)
	assert.Equal(t, saved, got)
	e, err := outbox.Only()
	require.NoError(t, err)
	assert.Equal(t, "settings.order_rule_settings.updated", e.Subject)
}

func TestRuleSettings_Refused(t *testing.T) {
	store := &stubRuleSettings{}
	svc := appworkflows.NewService(mockDB(t, 4), newRepo(), &eventrecordtest.Outbox{}).WithRuleSettings(store)

	_, err := svc.SaveRuleSettings(ctx(), "", []workflows.PaymentAccount{{PaymentMethod: "cash", AccountID: ""}})
	assert.ErrorIs(t, err, workflows.ErrRulePaymentAccountRequired)

	store.saveErr = workflows.ErrRulePaymentAccountNotFound
	_, err = svc.SaveRuleSettings(ctx(), "", []workflows.PaymentAccount{{PaymentMethod: "cash", AccountID: "gone"}})
	assert.ErrorIs(t, err, workflows.ErrRulePaymentAccountNotFound)
}
