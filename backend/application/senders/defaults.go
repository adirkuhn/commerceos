package senders

import (
	"context"

	"github.com/adirkuhn/commerceos/domain/customers"
	"github.com/adirkuhn/commerceos/domain/workflows"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

type (
	customerFinder interface {
		FindByID(ctx context.Context, id string) (*customers.Customer, error)
	}
	workflowLister interface {
		List(ctx context.Context) ([]workflows.Workflow, error)
	}
)

// Defaults is the sender identity a document without its own goes out
// as: its workflow's -- the customer's workflow, else the shop's default.
// It reads in the caller's transaction.
type Defaults struct {
	customers customerFinder
	workflows workflowLister
}

func NewDefaults(c customerFinder, w workflowLister) Defaults {
	return Defaults{customers: c, workflows: w}
}

// ForCustomer is the sender identity of the workflow a document for the
// customer follows (nil customerID: the shop's default workflow); nil is
// the company profile.
func (d Defaults) ForCustomer(ctx context.Context, customerID *string) (*string, error) {
	var chosen *string
	if customerID != nil && *customerID != "" {
		c, err := d.customers.FindByID(ctx, *customerID)
		if err != nil {
			return nil, err
		}
		chosen = c.Invoicing.WorkflowID
	}
	all, err := d.workflows.List(ctx)
	if err != nil {
		return nil, err
	}
	return workflows.For(all, tenant.IDFromContext(ctx), chosen).SenderIdentityID, nil
}
