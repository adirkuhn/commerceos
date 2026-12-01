package invoices_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appinvoices "github.com/adirkuhn/commerceos/application/invoices"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/workflows"
)

type stubWorkflows []workflows.Workflow

func (s stubWorkflows) List(context.Context) ([]workflows.Workflow, error) { return s, nil }

var shopWorkflows = stubWorkflows{
	{ID: "wf-standard", Name: "Standard", PaymentTermDays: 21, IsDefault: true},
	{ID: "wf-trade", Name: "Trade", PaymentTermDays: 60},
}

func (d deps) withWorkflows(t *testing.T) *appinvoices.Service {
	return d.service(t).WithWorkflows(shopWorkflows)
}

func TestCreateDraft_TermFromTheDefaultWorkflow(t *testing.T) {
	d := newDeps()

	inv, err := d.withWorkflows(t).CreateDraft(shopCtx(), appinvoices.DraftInput{BillTo: &invoices.BillTo{Name: "Walk-in"}})

	require.NoError(t, err)
	assert.Nil(t, inv.WorkflowID, "the default, not pinned")
	assert.Equal(t, 21, inv.PaymentTermDays)
}

func TestCreateDraft_ChosenWorkflow(t *testing.T) {
	d := newDeps()

	inv, err := d.withWorkflows(t).CreateDraft(shopCtx(), appinvoices.DraftInput{BillTo: &invoices.BillTo{Name: "Walk-in"}, WorkflowID: str("wf-trade")})

	require.NoError(t, err)
	assert.Equal(t, str("wf-trade"), inv.WorkflowID)
	assert.Equal(t, 60, inv.PaymentTermDays)
}

func TestCreateDraft_CustomersWorkflowButTheirOwnTerm(t *testing.T) {
	d := newDeps()
	c := d.customers["cust-1"]
	c.Invoicing.WorkflowID = str("wf-trade")
	d.customers["cust-1"] = c

	inv, err := d.withWorkflows(t).CreateDraft(shopCtx(), appinvoices.DraftInput{CustomerID: str("cust-1")})
	require.NoError(t, err)
	assert.Equal(t, str("wf-trade"), inv.WorkflowID, "the customer's workflow")
	assert.Equal(t, 30, inv.PaymentTermDays, "the customer's own term still wins")

	c.Invoicing.PaymentTermDays = nil
	d.customers["cust-1"] = c
	inv, err = d.withWorkflows(t).CreateDraft(shopCtx(), appinvoices.DraftInput{CustomerID: str("cust-1")})
	require.NoError(t, err)
	assert.Equal(t, 60, inv.PaymentTermDays, "else the workflow's")
}

func TestCreateDraft_UnknownWorkflow(t *testing.T) {
	d := newDeps()

	_, err := d.withWorkflows(t).CreateDraft(shopCtx(), appinvoices.DraftInput{BillTo: &invoices.BillTo{Name: "Walk-in"}, WorkflowID: str("wf-other-shop")})

	assert.ErrorIs(t, err, workflows.ErrNotFound)
	assert.Empty(t, d.repo.byID)
}

func TestUpdateDraft_RecordsTheWorkflowChange(t *testing.T) {
	d := newDeps()
	inv, err := d.withWorkflows(t).CreateDraft(shopCtx(), appinvoices.DraftInput{BillTo: &invoices.BillTo{Name: "Walk-in"}})
	require.NoError(t, err)

	_, err = d.withWorkflows(t).UpdateDraft(shopCtx(), inv.ID, appinvoices.DraftInput{BillTo: &invoices.BillTo{Name: "Walk-in"}, WorkflowID: str("wf-trade")})

	require.NoError(t, err)
	last := d.outbox.Events[len(d.outbox.Events)-1]
	assert.Equal(t, [2]any{nil, "wf-trade"}, last.Changes()["workflow_id"])
	assert.Equal(t, [2]any{float64(21), float64(60)}, last.Changes()["payment_term_days"])
}
