package scheduler_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/scheduler"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

type stubDueSends struct {
	list []invoices.SendDue
	at   time.Time
}

func (s *stubDueSends) DueSends(_ context.Context, now time.Time) ([]invoices.SendDue, error) {
	s.at = now
	return s.list, nil
}

type stubPlanned struct {
	sent []string
	fail string
}

func (s *stubPlanned) SendPlanned(ctx context.Context, invoiceID, sendID string) error {
	s.sent = append(s.sent, tenant.IDFromContext(ctx)+"/"+invoiceID+"/"+sendID)
	if sendID == s.fail {
		return errors.New("mail server")
	}
	return nil
}

func TestRunInvoiceScheduledSends_sendsEachAsItsShop(t *testing.T) {
	now := time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)
	due := &stubDueSends{list: []invoices.SendDue{{TenantID: "t-1", InvoiceID: "i-1", SendID: "s-1"}, {TenantID: "t-2", InvoiceID: "i-2", SendID: "s-2"}}}
	sender := &stubPlanned{fail: "s-1"}

	require.NoError(t, scheduler.NewRunInvoiceScheduledSendsUseCase(due, sender, func() time.Time { return now }).Run(context.Background()))

	assert.Equal(t, now, due.at)
	assert.Equal(t, []string{"t-1/i-1/s-1", "t-2/i-2/s-2"}, sender.sent, "one failing does not stop the rest")
}
