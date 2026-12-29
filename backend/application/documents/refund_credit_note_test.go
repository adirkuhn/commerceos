package documents_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appdocuments "github.com/adirkuhn/commerceos/application/documents"
	"github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

type stubRefunds map[string]*oms.SalesOrderRefund

func (s stubRefunds) FindByID(_ context.Context, id string) (*oms.SalesOrderRefund, error) {
	if r, ok := s[id]; ok {
		return r, nil
	}
	return nil, oms.ErrSalesOrderRefundNotFound
}

// #342: the refund message's credit note -- only once it is issued.
func TestRefundCreditNote(t *testing.T) {
	ctx := tenant.AsTenant(context.Background(), "tenant-1")
	refunds := stubRefunds{
		"r-issued": {ID: "r-issued", CreditNoteID: ptr("inv-1")},
		"r-draft":  {ID: "r-draft", CreditNoteID: ptr("inv-dft")},
		"r-ext":    {ID: "r-ext", CreditNoteID: ptr("ext-1")},
		"r-none":   {ID: "r-none"},
	}
	source := func() appdocuments.RefundCreditNote {
		return appdocuments.NewRefundCreditNote(mockDB(t), refunds, setup(t).svc)
	}

	docs, err := source().Documents(ctx, map[string]any{"refund_id": "r-issued"})
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"credit_note_number": "2026-0001"}, docs.Data)
	require.Len(t, docs.Attachments, 1)
	assert.Equal(t, "invoice-2026-0001.pdf", docs.Attachments[0].Filename)
	assert.Equal(t, "application/pdf", docs.Attachments[0].ContentType)
	assert.Equal(t, []byte("%PDF-test"), docs.Attachments[0].Data)

	for _, id := range []string{"r-draft", "r-ext", "r-none", "r-gone"} {
		docs, err := source().Documents(ctx, map[string]any{"refund_id": id})
		require.NoError(t, err, id)
		assert.Empty(t, docs.Attachments, id)
		assert.Empty(t, docs.Data, id)
	}
	docs, err = source().Documents(ctx, map[string]any{})
	require.NoError(t, err)
	assert.Empty(t, docs.Attachments, "no refund id: nothing")
}
