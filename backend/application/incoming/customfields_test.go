package incoming_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appincoming "github.com/adirkuhn/commerceos/application/incoming"
	"github.com/adirkuhn/commerceos/domain/customfields"
	"github.com/adirkuhn/commerceos/domain/incoming"
)

type requiredStub struct{ empty bool }

func (r *requiredStub) Check(_ context.Context, e customfields.Entity, _, _ string) error {
	if r.empty && e == customfields.IncomingDocument {
		return fmt.Errorf("%w: Cost centre", customfields.ErrRequiredMissing)
	}
	return nil
}

func TestBook_waits_for_required_custom_fields(t *testing.T) {
	d := newDeps()
	doc, err := d.svc(t).Create(shopCtx(), incoming.PurchaseInvoice, "", []appincoming.Upload{{Name: "a.pdf", Data: pdf}})
	require.NoError(t, err)
	_, err = d.svc(t).Update(shopCtx(), doc.ID, filled())
	require.NoError(t, err)

	req := &requiredStub{empty: true}
	_, err = d.svc(t).WithCustomFields(req).Book(shopCtx(), doc.ID)
	assert.ErrorIs(t, err, customfields.ErrRequiredMissing)

	req.empty = false
	got, err := d.svc(t).WithCustomFields(req).Book(shopCtx(), doc.ID)
	require.NoError(t, err)
	assert.Equal(t, incoming.Booked, got.Status)
}
