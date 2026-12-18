package workflows_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	appworkflows "github.com/adirkuhn/commerceos/application/workflows"
	"github.com/adirkuhn/commerceos/domain/workflows"
)

type stubRules struct {
	byID  map[string]*workflows.OrderRule
	order []string
}

func newRules() *stubRules { return &stubRules{byID: map[string]*workflows.OrderRule{}} }

func (r *stubRules) ListRules(_ context.Context, workflowID string) ([]workflows.OrderRule, error) {
	out := []workflows.OrderRule{}
	for _, id := range r.order {
		if w := r.byID[id]; w != nil && (workflowID == "" || w.WorkflowID == workflowID) {
			out = append(out, *w)
		}
	}
	return out, nil
}
func (r *stubRules) EnabledRules(ctx context.Context) ([]workflows.OrderRule, error) {
	all, _ := r.ListRules(ctx, "")
	out := []workflows.OrderRule{}
	for _, x := range all {
		if x.Enabled {
			out = append(out, x)
		}
	}
	return out, nil
}
func (r *stubRules) GetRule(_ context.Context, id string) (*workflows.OrderRule, error) {
	x, ok := r.byID[id]
	if !ok {
		return nil, workflows.ErrRuleNotFound
	}
	cp := *x
	return &cp, nil
}
func (r *stubRules) CreateRule(_ context.Context, x *workflows.OrderRule) error {
	x.ID = fmt.Sprintf("r-%d", len(r.order)+1)
	cp := *x
	r.byID[x.ID], r.order = &cp, append(r.order, x.ID)
	return nil
}
func (r *stubRules) UpdateRule(_ context.Context, x *workflows.OrderRule) error {
	cp := *x
	r.byID[x.ID] = &cp
	return nil
}
func (r *stubRules) DeleteRule(_ context.Context, id string) error {
	delete(r.byID, id)
	return nil
}

func ruleIn(name string) workflows.RuleInput {
	return workflows.RuleInput{Name: name, Enabled: true, Sources: []string{"pos"}, TriggerStatus: "completed", Action: "issue"}
}

func TestOrderRules_CreateUpdateDelete(t *testing.T) {
	repo, rules, outbox := newRepo(), newRules(), &eventrecordtest.Outbox{}
	now := time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)
	svc := appworkflows.NewService(mockDB(t, 8), repo, outbox).WithRules(rules).WithClock(func() time.Time { return now })
	list, err := svc.List(ctx())
	require.NoError(t, err)
	wf := list[0].ID

	r, err := svc.CreateRule(ctx(), wf, ruleIn("POS sales"))
	require.NoError(t, err)
	assert.Equal(t, wf, r.WorkflowID)
	assert.Equal(t, 3, r.ActiveFrom.Day())

	_, err = svc.CreateRule(ctx(), wf, ruleIn("pos SALES"))
	assert.ErrorIs(t, err, workflows.ErrRuleNameTaken)
	_, err = svc.CreateRule(ctx(), "nope", ruleIn("Other"))
	assert.ErrorIs(t, err, workflows.ErrNotFound)

	in := ruleIn("POS sales")
	in.Enabled = false
	got, err := svc.UpdateRule(ctx(), r.ID, in)
	require.NoError(t, err)
	assert.False(t, got.Enabled)

	listed, err := svc.Rules(ctx(), wf)
	require.NoError(t, err)
	require.Len(t, listed, 1)

	require.NoError(t, svc.DeleteRule(ctx(), r.ID))
	assert.ErrorIs(t, svc.DeleteRule(ctx(), r.ID), workflows.ErrRuleNotFound)
	assert.Equal(t, []string{"settings.invoice_workflow.created", "settings.order_invoice_rule.created",
		"settings.order_invoice_rule.updated", "settings.order_invoice_rule.deleted"}, outbox.Subjects())
}

func TestOrderRules_EventsRecordHoldZeroVAT(t *testing.T) {
	repo, rules, outbox := newRepo(), newRules(), &eventrecordtest.Outbox{}
	svc := appworkflows.NewService(mockDB(t, 4), repo, outbox).WithRules(rules)
	list, err := svc.List(ctx())
	require.NoError(t, err)

	in := ruleIn("POS sales")
	in.HoldZeroVAT = true
	r, err := svc.CreateRule(ctx(), list[0].ID, in)
	require.NoError(t, err)
	require.Len(t, outbox.Events, 2)
	assert.Equal(t, true, outbox.Events[1].Data()["hold_zero_vat"])

	in.HoldZeroVAT = false
	_, err = svc.UpdateRule(ctx(), r.ID, in)
	require.NoError(t, err)
	require.Len(t, outbox.Events, 3)
	assert.Equal(t, map[string][2]any{"hold_zero_vat": {true, false}}, outbox.Events[2].Changes(),
		"a rule changed only there shows that change")
}

func TestOrderRules_EventsRecordThePaymentPicks(t *testing.T) {
	repo, rules, outbox := newRepo(), newRules(), &eventrecordtest.Outbox{}
	svc := appworkflows.NewService(mockDB(t, 6), repo, outbox).WithRules(rules)
	list, err := svc.List(ctx())
	require.NoError(t, err)

	in := ruleIn("POS sales")
	in.PaymentKinds, in.PaymentAccounts = []string{"cash"}, []string{"fa-1"}
	r, err := svc.CreateRule(ctx(), list[0].ID, in)
	require.NoError(t, err)
	require.Len(t, outbox.Events, 2)
	data := outbox.Events[1].Data()
	assert.Equal(t, "cash", data["payment_kinds"])
	assert.Equal(t, "fa-1", data["payment_accounts"])
	assert.Equal(t, false, data["paid_at_checkout"])
	assert.Equal(t, "", data["payment_methods"])

	in.PaymentKinds, in.PaymentAccounts, in.PaidAtCheckout = []string{"card_online", "cash"}, nil, true
	_, err = svc.UpdateRule(ctx(), r.ID, in)
	require.NoError(t, err)
	require.Len(t, outbox.Events, 3)
	assert.Equal(t, map[string][2]any{
		"payment_kinds":    {"cash", "card_online,cash"},
		"payment_accounts": {"fa-1", ""},
		"paid_at_checkout": {false, true},
	}, outbox.Events[2].Changes(), "a rule changed only in how it picks payments shows that change")

	in.PaymentMethods = []string{"ideal"}
	_, err = svc.UpdateRule(ctx(), r.ID, in)
	require.NoError(t, err)
	in.PaymentMethods = []string{"paypal"}
	_, err = svc.UpdateRule(ctx(), r.ID, in)
	require.NoError(t, err)
	assert.Equal(t, map[string][2]any{"payment_methods": {"ideal", "paypal"}}, outbox.Events[4].Changes(),
		"another code, as many as before")
}
