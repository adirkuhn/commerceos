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

type stubCandidates struct {
	list []invoices.ReminderCandidate
	err  error
}

func (s stubCandidates) ReminderCandidates(context.Context) ([]invoices.ReminderCandidate, error) {
	return s.list, s.err
}

type stubReminder struct {
	asked   []string
	failing string
	notDue  string
}

func (s *stubReminder) SendDueReminder(ctx context.Context, id string) (*invoices.Reminder, error) {
	s.asked = append(s.asked, tenant.IDFromContext(ctx)+"/"+id)
	switch id {
	case s.failing:
		return nil, errors.New("boom")
	case s.notDue:
		return nil, nil
	}
	return &invoices.Reminder{InvoiceID: id, Number: 1}, nil
}

func TestRunInvoiceReminders(t *testing.T) {
	cands := stubCandidates{list: []invoices.ReminderCandidate{{TenantID: "t-1", InvoiceID: "a"}, {TenantID: "t-2", InvoiceID: "b"}, {TenantID: "t-2", InvoiceID: "c"}}}
	sender := &stubReminder{failing: "a", notDue: "b"}

	require.NoError(t, appscheduler.NewRunInvoiceRemindersUseCase(cands, sender).Run(context.Background()))

	assert.Equal(t, []string{"t-1/a", "t-2/b", "t-2/c"}, sender.asked, "each as its own shop; one failing does not stop the rest")
}

func TestRunInvoiceReminders_failsWhenItCannotLook(t *testing.T) {
	err := appscheduler.NewRunInvoiceRemindersUseCase(stubCandidates{err: errors.New("db down")}, &stubReminder{}).Run(context.Background())
	assert.Error(t, err)
}
