package messagecenter_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appmc "github.com/adirkuhn/commerceos/application/messagecenter"
	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
	"github.com/adirkuhn/commerceos/domain/messaging"
)

func previewPayload(kind string) map[string]any {
	return map[string]any{"entity_id": "order-1", "data": map[string]any{
		"message_key": "session-1", "change_kind": kind, "currency_code": "EUR", "staff_note": "<i>hi</i>",
		"refunded_items": []map[string]any{{"name": "Jam", "quantity": 1, "amount_minor_units": 499}}, "refund_total_minor_units": 499,
		"replaced_items": []map[string]any{}, "extra_items": []map[string]any{},
	}}
}

func previewUseCase(t *testing.T, d evalDeps) *appmc.PreviewTriggerMessageUseCase {
	return appmc.NewPreviewTriggerMessageUseCase(newEvalUseCase(t, d))
}

func TestPreviewTriggerMessage_rendersTheShopsTemplateForTheCustomer(t *testing.T) {
	d := itemsChangedDeps(t, "", nil, &fakeEmailClient{})
	d.ruleRepo.all = d.ruleRepo.bySubject
	email := d.emailClient

	got, err := previewUseCase(t, d).Execute(tenantCtx(), mcDomain.TriggerItemsChanged, previewPayload(mcDomain.ChangeKindRefund))

	require.NoError(t, err)
	assert.Equal(t, appmc.PreviewReady, got.State)
	assert.Equal(t, messaging.ChannelEmail, got.Channel)
	assert.Equal(t, "ana@x.nl", got.Recipient)
	assert.Equal(t, "Item refunded", got.TemplateName)
	assert.Equal(t, "Order #1001: an item is not available", got.Subject)
	assert.Contains(t, got.Body, "&lt;i&gt;hi&lt;/i&gt;")
	assert.Empty(t, email.sent, "a preview sends nothing")
}

func TestPreviewTriggerMessage_saysWhyNothingWouldGo(t *testing.T) {
	cases := map[string]struct {
		change func(d *evalDeps)
		want   appmc.PreviewState
	}{
		"no rule fits": {func(d *evalDeps) { d.ruleRepo.all = nil }, appmc.PreviewNoRule},
		"rule off": {func(d *evalDeps) {
			for i := range d.ruleRepo.all {
				d.ruleRepo.all[i].Enabled = false
			}
		}, appmc.PreviewRuleDisabled},
		"template off": {func(d *evalDeps) {
			for id, tmpl := range d.templateRepo.byID {
				tmpl.Enabled = false
				d.templateRepo.byID[id] = tmpl
			}
		}, appmc.PreviewTemplateDisabled},
		"no email address": {func(d *evalDeps) {
			d.customers = &fakeCustomerRepo{byID: map[string]customersDomain.Customer{"cust-1": {ID: "cust-1"}}}
		}, appmc.PreviewNoRecipient},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			d := itemsChangedDeps(t, "", nil, &fakeEmailClient{})
			d.ruleRepo.all = append([]mcDomain.AutomationRule{}, d.ruleRepo.bySubject...)
			c.change(&d)

			got, err := previewUseCase(t, d).Execute(tenantCtx(), mcDomain.TriggerItemsChanged, previewPayload(mcDomain.ChangeKindRefund))

			require.NoError(t, err)
			assert.Equal(t, c.want, got.State)
		})
	}
}
