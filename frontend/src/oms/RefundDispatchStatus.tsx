import clsx from 'clsx'
import { useTranslation } from 'react-i18next'
import { refundRouteLabel } from './refunds/refundRoutes'
import type { SalesOrderRefund, SalesOrderRefundDispatchState } from './types'

const TONE: Record<SalesOrderRefundDispatchState, string> = {
  pending: 'bg-accent/10 text-accent',
  paid_automatically: 'bg-success/10 text-success',
  paid_by_hand: 'bg-success/10 text-success',
  by_hand: 'bg-warning/10 text-warning',
  check_by_hand: 'bg-warning/10 text-warning',
  failed: 'bg-danger/10 text-danger',
  not_needed: 'bg-ink/5 text-ink-3',
}

/**
 * Where paying a refund back stands (#295 part 2). A refund from a
 * backend without dispatch states shows open / paid as before.
 */
export function refundDispatchState(r: SalesOrderRefund): SalesOrderRefundDispatchState | null {
  return r.dispatch_state ?? null
}

// The refund's state badge: how it is paid back (sending, paid
// automatically, failed, check by hand…), or open / paid back for a
// refund without a dispatch state.
export function RefundStateBadge({ refund }: { refund: SalesOrderRefund }) {
  const { t } = useTranslation('orders')
  const state = refundDispatchState(refund)
  const badge = 'px-1.5 py-0.5 rounded-sm text-2xs font-semibold'
  if (!state) {
    return (
      <span className={clsx(badge, refund.state === 'open' ? 'bg-warning/10 text-warning' : 'bg-success/10 text-success')}>
        {t(refund.state === 'open' ? 'refunds.stateOpen' : 'refunds.statePaid')}
      </span>
    )
  }
  return <span className={clsx(badge, TONE[state])}>{t(`refunds.dispatch.${state}`)}</span>
}

// The route it goes through, that it is being sent right now, the
// route's last answer when it refused or was unclear, and why one waits by
// hand (the shop's setting, or recorded in the channel only).
export function RefundDispatchDetails({ refund }: { refund: SalesOrderRefund }) {
  const { t } = useTranslation('orders')
  const state = refundDispatchState(refund)
  const showError = !!refund.last_error && (state === 'failed' || state === 'check_by_hand' || state === 'pending')
  const showWhy = !!refund.last_error && state === 'by_hand'
  if (!refund.being_sent && !showError && !showWhy && !refund.route && !refund.dispatch_note) return null
  return (
    <>
      {(refund.route || refund.being_sent) && (
        <p className="text-2xs text-ink-4">
          {refund.route && t('refunds.dispatch.via', { route: refundRouteLabel(refund.route) })}
          {refund.route && refund.being_sent && ' · '}
          {refund.being_sent && t('refunds.dispatch.beingSent')}
        </p>
      )}
      {showError && (
        <p className="text-2xs text-danger break-words">{t('refunds.dispatch.lastError', { error: refund.last_error })}</p>
      )}
      {showWhy && (
        <p className="text-2xs text-ink-3 break-words">{t('refunds.dispatch.byHandWhy', { reason: refund.last_error })}</p>
      )}
      {!!refund.dispatch_note && (
        <p className="text-2xs text-ink-4 break-words">{t('refunds.dispatch.note', { note: refund.dispatch_note })}</p>
      )}
    </>
  )
}
