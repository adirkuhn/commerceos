package senders_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appsenders "github.com/adirkuhn/commerceos/application/senders"
	"github.com/adirkuhn/commerceos/domain/customers"
	"github.com/adirkuhn/commerceos/domain/workflows"
)

type customerStub map[string]*customers.Customer

func (c customerStub) FindByID(_ context.Context, id string) (*customers.Customer, error) {
	if cu, ok := c[id]; ok {
		return cu, nil
	}
	return nil, customers.ErrCustomerNotFound
}

type workflowStub []workflows.Workflow

func (w workflowStub) List(context.Context) ([]workflows.Workflow, error) { return w, nil }

func TestDefaults_ForCustomer(t *testing.T) {
	outlet, market, wholesale := "s1", "s2", "w2"
	wf := workflowStub{
		{ID: "w1", IsDefault: true, SenderIdentityID: &outlet},
		{ID: "w2", SenderIdentityID: &market},
	}
	cs := customerStub{
		"c-wholesale": {ID: "c-wholesale", Invoicing: customers.Invoicing{WorkflowID: &wholesale}},
		"c-plain":     {ID: "c-plain"},
	}
	d := appsenders.NewDefaults(cs, wf)

	got, err := d.ForCustomer(ctx(), nil)
	require.NoError(t, err)
	assert.Equal(t, &outlet, got, "the default workflow's")

	got, err = d.ForCustomer(ctx(), strPtr("c-wholesale"))
	require.NoError(t, err)
	assert.Equal(t, &market, got, "the customer's workflow's")

	got, err = d.ForCustomer(ctx(), strPtr("c-plain"))
	require.NoError(t, err)
	assert.Equal(t, &outlet, got)

	_, err = d.ForCustomer(ctx(), strPtr("missing"))
	assert.ErrorIs(t, err, customers.ErrCustomerNotFound)

	none, err := appsenders.NewDefaults(cs, workflowStub{}).ForCustomer(ctx(), nil)
	require.NoError(t, err)
	assert.Nil(t, none, "the standard workflow sends as the company")
}

func strPtr(s string) *string { return &s }
