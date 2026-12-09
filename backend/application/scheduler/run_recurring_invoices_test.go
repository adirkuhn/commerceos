package scheduler_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appscheduler "github.com/adirkuhn/commerceos/application/scheduler"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

type stubRecurring struct {
	due     []invoices.Recurring
	failing string
	tenants []string
}

func (s *stubRecurring) DueRecurring(context.Context) ([]invoices.Recurring, error) { return s.due, nil }
func (s *stubRecurring) MakeRecurring(ctx context.Context, id string) ([]invoices.Invoice, *invoices.Recurring, error) {
	s.tenants = append(s.tenants, tenant.IDFromContext(ctx))
	if id == s.failing {
		return nil, nil, errors.New("boom")
	}
	for _, r := range s.due {
		if r.ID == id {
			return []invoices.Invoice{{ID: id + "-inv"}}, &r, nil
		}
	}
	return nil, nil, nil
}

type stubSender struct{ sent []string }

func (s *stubSender) SendInvoiceByItself(_ context.Context, id string) error {
	s.sent = append(s.sent, id)
	return nil
}

func TestRunRecurringInvoices(t *testing.T) {
	rec := &stubRecurring{failing: "r-2", due: []invoices.Recurring{
		{ID: "r-1", TenantID: "t-1", AutoSend: true}, {ID: "r-2", TenantID: "t-2", AutoSend: true}, {ID: "r-3", TenantID: "t-3"},
	}}
	sender := &stubSender{}

	require.NoError(t, appscheduler.NewRunRecurringInvoicesUseCase(rec, sender).Run(context.Background()))

	assert.Equal(t, []string{"t-1", "t-2", "t-3"}, rec.tenants, "each in its own shop, one failing does not stop the rest")
	assert.Equal(t, []string{"r-1-inv"}, sender.sent, "only what is set to send by itself")
}
