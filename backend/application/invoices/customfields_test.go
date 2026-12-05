package invoices_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/customfields"
	"github.com/adirkuhn/commerceos/domain/invoices"
)

// requiredStub refuses the records it names, as application/customfields.Required does.
type requiredStub struct {
	empty map[string]bool
	asked []string
}

func (r *requiredStub) Check(_ context.Context, e customfields.Entity, id, lang string) error {
	r.asked = append(r.asked, fmt.Sprintf("%s/%s/%s", e, id, lang))
	if r.empty[id] {
		return fmt.Errorf("%w: PO number", customfields.ErrRequiredMissing)
	}
	return nil
}

func TestIssue_waits_for_required_custom_fields(t *testing.T) {
	d := newDeps()
	req := &requiredStub{empty: map[string]bool{}}
	svc := d.senderService(t).WithCustomFields(req)
	inv := draftIn(t, svc, nil)

	req.empty[inv.ID] = true
	_, err := svc.Issue(shopCtx(), inv.ID)
	assert.ErrorIs(t, err, customfields.ErrRequiredMissing)
	assert.Equal(t, invoices.Draft, d.repo.byID[inv.ID].Status, "stays a draft")

	req.empty[inv.ID] = false
	got, err := svc.Issue(shopCtx(), inv.ID)
	require.NoError(t, err)
	assert.Equal(t, invoices.Issued, got.Status)
	assert.Equal(t, "invoice/"+inv.ID+"/"+inv.Language, req.asked[0], "checked in the invoice's language")
}
