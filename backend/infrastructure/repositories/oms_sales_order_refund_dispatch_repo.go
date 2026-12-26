package repositories

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

var (
	_ omsDomain.SalesOrderRefundDispatchRepository = (*SalesOrderRefundRepo)(nil)
	_ omsDomain.SalesOrderRefundRecheckRepository  = (*SalesOrderRefundRepo)(nil)
)

// ClaimNext: the row is locked with SKIP LOCKED, so a second worker
// taking a refund at the same moment skips it, and the lock's recheck sees
// a claim committed meanwhile. A refund whose order has another refund
// held is left for later: one order's refunds are sent one at a time.
func (r *SalesOrderRefundRepo) ClaimNext(ctx context.Context, now, until time.Time, token string) (*omsDomain.SalesOrderRefund, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []salesOrderRefundModel
	if err := tx.Raw(`UPDATE sales_order_refunds SET claim_token = ?, claimed_until = ?
		WHERE id = (
			SELECT c.id FROM sales_order_refunds c
			WHERE c.dispatch_state = ?
			  AND (c.claimed_until IS NULL OR c.claimed_until <= ?)
			  AND (c.not_before IS NULL OR c.not_before <= ?)
			  AND NOT EXISTS (SELECT 1 FROM sales_order_refunds o
				WHERE o.sales_order_id = c.sales_order_id AND o.id <> c.id AND o.claimed_until > ?)
			ORDER BY c.created_at, c.id
			LIMIT 1
			FOR UPDATE SKIP LOCKED)
		RETURNING *`, token, until, string(omsDomain.DispatchPending), now, now, now).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("salesOrderRefundRepo.ClaimNext: %w", err)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	out := rows[0].toDomain()
	return &out, nil
}

// ClaimRechecks: the rows are locked with SKIP LOCKED, so a second worker
// at the same moment skips them; the hold uses the send's claim columns
// (a refund held so is "being sent" for that short while). The partial
// index sales_order_refunds_recheck_due_idx serves the due ones.
func (r *SalesOrderRefundRepo) ClaimRechecks(ctx context.Context, now, until time.Time, token string, limit int) ([]omsDomain.SalesOrderRefund, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []salesOrderRefundModel
	if err := tx.Raw(`UPDATE sales_order_refunds SET claim_token = ?, claimed_until = ?
		WHERE id IN (
			SELECT c.id FROM sales_order_refunds c
			WHERE c.recheck_due_at IS NOT NULL AND c.rechecked_at IS NULL
			  AND c.recheck_due_at <= ?
			  AND c.dispatch_state = ? AND c.state = ?
			  AND (c.claimed_until IS NULL OR c.claimed_until <= ?)
			ORDER BY c.recheck_due_at, c.id
			LIMIT ?
			FOR UPDATE SKIP LOCKED)
		RETURNING *`, token, until, now, string(omsDomain.DispatchPaidAutomatically), string(omsDomain.RefundStatePaid), now, limit).
		Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("salesOrderRefundRepo.ClaimRechecks: %w", err)
	}
	out := make([]omsDomain.SalesOrderRefund, len(rows))
	for i, m := range rows {
		out[i] = m.toDomain()
	}
	sort.Slice(out, func(i, j int) bool { return out[i].RecheckDueAt.Before(*out[j].RecheckDueAt) })
	return out, nil
}

func (r *SalesOrderRefundRepo) DueForCheck(ctx context.Context, before time.Time, limit int) ([]omsDomain.SalesOrderRefund, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []salesOrderRefundModel
	if err := tx.Where("dispatch_state = ? AND state = ? AND attempts > 0 AND check_outcome IN ? AND (last_checked_at IS NULL OR last_checked_at < ?)",
		string(omsDomain.DispatchCheckByHand), string(omsDomain.RefundStateOpen),
		[]string{string(omsDomain.CheckUnclear), string(omsDomain.CheckUnreachable), string(omsDomain.CheckTooSoon)}, before).
		Order("last_checked_at NULLS FIRST, id").Limit(limit).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("salesOrderRefundRepo.DueForCheck: %w", err)
	}
	out := make([]omsDomain.SalesOrderRefund, len(rows))
	for i, m := range rows {
		out[i] = m.toDomain()
	}
	return out, nil
}

func (r *SalesOrderRefundRepo) SaveDispatch(ctx context.Context, refund omsDomain.SalesOrderRefund) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	m := toSalesOrderRefundModel(refund)
	res := ownTenant(ctx, tx.Model(&salesOrderRefundModel{})).Where("id = ?", refund.ID).Updates(map[string]any{
		"state": m.State, "paid_on": m.PaidOn, "reference": m.Reference,
		"route": m.Route, "dispatch_state": m.DispatchState, "attempts": m.Attempts, "retries": m.Retries,
		"last_error": m.LastError, "last_attempt_at": m.LastAttemptAt, "last_checked_at": m.LastCheckedAt,
		"check_outcome": m.CheckOutcome, "channel_refund_reference": m.ChannelRefundReference,
		"channel_amount_minor_units": m.ChannelAmountMinorUnits, "ignored_channel_refunds": m.IgnoredChannelRefunds,
		"claim_token": m.ClaimToken, "claimed_until": m.ClaimedUntil, "not_before": m.NotBefore, "dispatch_note": m.DispatchNote,
		"send_mode": m.SendMode, "recheck_due_at": m.RecheckDueAt, "rechecked_at": m.RecheckedAt,
	})
	var pgErr *pgconn.PgError
	if errors.As(res.Error, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "sales_order_refunds_channel_reference_key" {
		return omsDomain.ErrRefundReferenceLinked
	}
	if res.Error != nil {
		return fmt.Errorf("salesOrderRefundRepo.SaveDispatch: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return omsDomain.ErrSalesOrderRefundNotFound
	}
	return nil
}

func (r *SalesOrderRefundRepo) ReferenceLinked(ctx context.Context, route, reference, exceptRefundID string) (bool, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return false, err
	}
	var n int64
	if err := ownTenant(ctx, tx.Model(&salesOrderRefundModel{})).
		Where("route = ? AND channel_refund_reference = ? AND id <> ?", route, reference, exceptRefundID).
		Count(&n).Error; err != nil {
		return false, fmt.Errorf("salesOrderRefundRepo.ReferenceLinked: %w", err)
	}
	return n > 0, nil
}
