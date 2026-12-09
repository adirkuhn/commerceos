package orderbulk_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appdocuments "github.com/adirkuhn/commerceos/application/documents"
	"github.com/adirkuhn/commerceos/application/orderbulk"
	"github.com/adirkuhn/commerceos/domain/bulk"
	"github.com/adirkuhn/commerceos/domain/docsend"
	"github.com/adirkuhn/commerceos/domain/oms"
)

// docs is the orders' documents in memory: so-1 and so-2 exist, so-1
// without an address.
type docs struct{ sent, keys []string }

func (d *docs) DocumentEmail(_ context.Context, kind appdocuments.SendKind, id string) (*appdocuments.DocumentEmail, error) {
	if kind != appdocuments.SendOrder {
		panic("not an order")
	}
	switch id {
	case "so-1":
		return &appdocuments.DocumentEmail{Subject: "Order CO-1"}, nil
	case "so-2":
		return &appdocuments.DocumentEmail{To: []string{"jan@example.com"}, Subject: "Order CO-2", Body: "Thanks"}, nil
	}
	return nil, oms.ErrSalesOrderNotFound
}

func (d *docs) SendDocument(_ context.Context, _ appdocuments.SendKind, id string, in docsend.Request) (*docsend.Send, error) {
	if id != "so-1" && id != "so-2" {
		return nil, oms.ErrSalesOrderNotFound
	}
	d.sent = append(d.sent, id+":"+string(in.Method)+":"+in.Subject)
	d.keys = append(d.keys, in.IdempotencyKey)
	return &docsend.Send{DocumentID: id}, nil
}

func (d *docs) OrderPDF(_ context.Context, id string) (*appdocuments.File, error) {
	if id == "gone" {
		return nil, oms.ErrSalesOrderNotFound
	}
	return &appdocuments.File{Name: "order-" + id + ".pdf", Data: []byte("%PDF")}, nil
}

func codes(out []bulk.Outcome) map[string]string {
	m := map[string]string{}
	for _, o := range out {
		m[o.ID] = o.Code()
	}
	return m
}

func TestSend_ToTheBillingAddressLeavingOutWhoHasNone(t *testing.T) {
	d := &docs{}

	out, err := orderbulk.New(d).Send(context.Background(), []string{"so-1", "so-2", "gone"}, "")

	require.NoError(t, err)
	assert.Equal(t, map[string]string{"so-1": "BULK_NO_EMAIL", "so-2": "", "gone": "SALES_ORDER_NOT_FOUND"}, codes(out))
	assert.Equal(t, []string{"so-2:email:Order CO-2"}, d.sent)
}

func TestMarkSent(t *testing.T) {
	d := &docs{}

	out, err := orderbulk.New(d).MarkSent(context.Background(), []string{"so-1", "so-2"}, "run-1")

	require.NoError(t, err)
	assert.True(t, out[0].OK() && out[1].OK())
	assert.Equal(t, []string{"so-1:manual:", "so-2:manual:"}, d.sent)
	assert.Equal(t, []string{"run-1:so-1", "run-1:so-2"}, d.keys, "one run, one key per order")
}

func TestPDFs(t *testing.T) {
	svc := orderbulk.New(&docs{}).WithClock(func() time.Time { return time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC) })

	f, out, err := svc.PDFs(context.Background(), []string{"so-1", "gone"})
	require.NoError(t, err)
	assert.Equal(t, "orders-2026-12-02.zip", f.Name)
	assert.False(t, out[1].OK())

	f, _, err = svc.PDFs(context.Background(), []string{"gone"})
	require.NoError(t, err)
	assert.Nil(t, f)
	_, err = svc.Send(context.Background(), nil, "")
	assert.ErrorIs(t, err, bulk.ErrEmpty)
}
