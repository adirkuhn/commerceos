//go:build integration

package repositories_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appinvoices "github.com/adirkuhn/commerceos/application/invoices"
	"github.com/adirkuhn/commerceos/domain/invoices"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

// pausingInvoices deletes the invoice payment, then holds the removal's
// transaction open -- its locks taken -- until release is closed; pid is
// the removal's backend.
type pausingInvoices struct {
	*appinvoices.Service
	t       *testing.T
	pid     chan int
	release chan struct{}
}

func (p pausingInvoices) DeletePaymentInTx(ctx context.Context, invoiceID, paymentID string) error {
	if err := p.Service.DeletePaymentInTx(ctx, invoiceID, paymentID); err != nil {
		return err
	}
	var pid int
	require.NoError(p.t, tx(ctx).Raw(`SELECT pg_backend_pid()`).Scan(&pid).Error)
	p.pid <- pid
	<-p.release
	return nil
}

// TestOrderPaymentLockOrder_Integration_SettleWaitsForARemoval: removing
// the order's payment and settling its invoice from the order at the same
// time queue on the order's row (locked before the invoice's, #282). The
// settle reads the order only after the removal committed, so it is
// refused (the order is no longer paid) instead of recording the payment
// the removal took away -- and neither ends in a deadlock (40P01).
func TestOrderPaymentLockOrder_Integration_SettleWaitsForARemoval(t *testing.T) {
	t.Parallel()
	p := newPaidOrder(t)
	pause := pausingInvoices{Service: p.invSvc, t: t, pid: make(chan int, 1), release: make(chan struct{})}

	removed := make(chan error, 1)
	go func() {
		_, err := p.removal(pause, nil).RemoveFromOrder(p.s.ctx, p.orderID, omsDomain.SystemUserID)
		removed <- err
	}()
	var removalPID int
	select {
	case removalPID = <-pause.pid:
	case err := <-removed:
		t.Fatalf("removal ended before deleting the payment: %v", err)
	}

	settled := make(chan error, 1)
	go func() {
		_, err := p.invSvc.SettleFromOrder(p.s.ctx, p.invoiceID)
		settled <- err
	}()

	// The settle waits on a lock the removal holds.
	waiting := func() bool {
		var n int64
		require.NoError(t, p.s.db.Raw(`SELECT COUNT(*) FROM pg_stat_activity WHERE ? = ANY(pg_blocking_pids(pid))`, removalPID).Scan(&n).Error)
		return n > 0
	}
	deadline := time.Now().Add(10 * time.Second)
	for !waiting() {
		select {
		case err := <-settled:
			close(pause.release)
			<-removed
			t.Fatalf("settle ended while the removal held the order, without waiting for it: %v", err)
		default:
		}
		require.True(t, time.Now().Before(deadline), "settle never waited for the removal")
		time.Sleep(20 * time.Millisecond)
	}
	close(pause.release)

	require.NoError(t, <-removed, "the removal")
	err := <-settled
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		require.NotEqual(t, "40P01", pgErr.Code, "deadlock")
	}
	assert.ErrorIs(t, err, invoices.ErrOrderNotPaid, "the settle sees the order the removal left")

	st := p.state(t)
	assert.Equal(t, string(omsDomain.SalesOrderStatusAwaitingPayment), st.Status)
	assert.Nil(t, st.DatePaid)
	assert.Zero(t, st.Parts)
	assert.Zero(t, st.Payments, "no payment recorded back on the invoice")
	assert.Zero(t, st.Refs)
}
