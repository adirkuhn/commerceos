//go:build integration

package repositories_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Migration 20261219150000 turns Settle on for rules that email the
// invoice without it (#205), so a paid order's emailed invoice never asks
// to be paid again. Each rule changed gets its updated event; other rules
// are left as they were.
func TestMigrationOrderRuleEmailNeedsSettle_Integration(t *testing.T) {
	t.Parallel()
	db, dsn := newIntegrationDBAndDSN(t)
	tid, _ := newTestTenant()
	mig := newMigrator(t, dsn)
	mig.DownTo(20261219145959)

	exec := func(q string, args ...any) { require.NoError(t, db.Exec(q, args...).Error, q) }
	exec(`SELECT set_config('app.current_tenant', 'bypass_rls', false)`)
	var wf string
	require.NoError(t, db.Raw(`INSERT INTO invoice_workflows (tenant_id, name, payment_term_days, is_default) VALUES (?, 'Standard', 14, TRUE) RETURNING id`,
		tid).Scan(&wf).Error)
	rule := func(name string, action string, email, settle bool) string {
		var id string
		require.NoError(t, db.Raw(`INSERT INTO order_invoice_rules (tenant_id, workflow_id, name, trigger_status, action, send_email, settle)
			VALUES (?, ?, ?, 'shipped', ?, ?, ?) RETURNING id`, tid, wf, name, action, email, settle).Scan(&id).Error)
		return id
	}
	unsettled := rule("Email only", "issue", true, false)
	settled := rule("Email and settle", "issue", true, true)
	quiet := rule("Issue only", "issue", false, false)
	draft := rule("Draft", "draft", false, false)

	mig.UpTo(20261219150000)
	exec(`SELECT set_config('app.current_tenant', 'bypass_rls', false)`)

	settle := func(id string) (on bool) {
		require.NoError(t, db.Raw(`SELECT settle FROM order_invoice_rules WHERE id = ?`, id).Row().Scan(&on))
		return on
	}
	assert.True(t, settle(unsettled), "emails, so it records the payment now")
	assert.True(t, settle(settled))
	assert.False(t, settle(quiet), "no email: left as it was")
	assert.False(t, settle(draft))

	var payloads []string
	require.NoError(t, db.Raw(`SELECT payload::text FROM outbox_messages WHERE subject = 'settings.order_invoice_rule.updated' AND payload->>'tenant_id' = ?`,
		tid).Scan(&payloads).Error)
	require.Len(t, payloads, 1, "one event, for the rule changed")
	var e struct {
		Event    string `json:"event"`
		EventID  string `json:"event_id"`
		TenantID string `json:"tenant_id"`
		EntityID string `json:"entity_id"`
		Actor    struct {
			Type string `json:"type"`
		} `json:"actor"`
		Changes map[string]struct{ Before, After any } `json:"changes"`
		Data    map[string]any                         `json:"data"`
	}
	require.NoError(t, json.Unmarshal([]byte(payloads[0]), &e))
	assert.Equal(t, "settings.order_invoice_rule.updated", e.Event)
	assert.NotEmpty(t, e.EventID)
	assert.Equal(t, tid, e.TenantID)
	assert.Equal(t, unsettled, e.EntityID)
	assert.Equal(t, "system", e.Actor.Type)
	assert.Equal(t, map[string]struct{ Before, After any }{"settle": {false, true}}, e.Changes)
	assert.Equal(t, "email_needs_settle", e.Data["reason"])
	var eventID string
	require.NoError(t, db.Raw(`SELECT event_id::text FROM outbox_messages WHERE payload->>'entity_id' = ?`, unsettled).Row().Scan(&eventID))
	assert.Equal(t, e.EventID, eventID, "the payload names its own outbox row")

	mig.DownTo(20261219145959)
	exec(`SELECT set_config('app.current_tenant', 'bypass_rls', false)`)
	assert.True(t, settle(unsettled), "add-only: going down keeps Settle on (the previous image reads it as any rule with Settle)")
}
