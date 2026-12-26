import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { CheckCircle2, ClipboardCheck, Link2, RefreshCw, RotateCcw, Search, Send, XCircle } from 'lucide-react'
import { useAuth } from '../../auth/AuthContext'
import { useCanWrite } from '../../auth/useCanWrite'
import { actionRules } from '../../auth/actionRules'
import { useConfirm } from '../../components/common/useConfirm'
import { useMoneyFormat } from '../../format/amountVisibility'
import { apiErrorText } from '../../api/apiErrorText'
import * as api from '../api'
import { refundDispatchState } from '../RefundDispatchStatus'
import { MarkRefundPaidDialog, RefundReasonDialog } from './MarkRefundPaidDialog'
import { MatchRefundDialog } from './MatchRefundDialog'
import { notifyRefundsChanged, refundRouteLabel } from './refundRoutes'
import type { MarkRefundPaidInput, SalesOrderRefund, SalesOrderRefundCheck, SalesOrderRefundSendMode } from '../types'

type Open = { kind: 'markPaid' } | { kind: 'match'; check?: SalesOrderRefundCheck } | { kind: 'undo' } | { kind: 'dismiss' }

const action = 'flex items-center gap-1 text-2xs font-semibold text-accent hover:underline disabled:opacity-50'

// What staff can do with a refund still to pay back (#295 part 2), on the
// order's Refunds card and on Refunds to pay: mark it paid (date and
// optional reference), try again (a failed one, or one its route
// confirmed it has no refund for; the confirmation names the amount and
// the customer), check its route again and match it to a refund there
// (check by hand), undo "paid by hand" and dismiss it ("Refund not
// needed"), each with a reason; and send a WooCommerce refund waiting by
// hand to the shop (send_modes): through the payment gateway, or recorded
// there only while staff pay the customer. Every action needs the
// oms.line_item.refund rule; none waits for money to move -- "Try again"
// and sending only queue it for the refund_dispatch job, which reads the
// channel first.
export function RefundActions({ refund, customerName, onMarkPaid, onChanged }: {
  refund: SalesOrderRefund
  customerName?: string
  // Marks it paid; default: the API, then onChanged.
  onMarkPaid?: (refundId: string, input: MarkRefundPaidInput) => Promise<unknown>
  // A refund changed: read it again.
  onChanged: () => unknown
}) {
  const { t } = useTranslation('orders')
  const { token } = useAuth()
  const money = useMoneyFormat()
  const { confirm, confirmDialog } = useConfirm()
  const canMark = useCanWrite(actionRules('salesOrders.markRefundPaid'))
  const canTry = useCanWrite(actionRules('salesOrders.tryAgainRefund'))
  const canSend = useCanWrite(actionRules('salesOrders.sendRefund'))
  const canCheck = useCanWrite(actionRules('salesOrders.checkRefund'))
  const canMatch = useCanWrite(actionRules('salesOrders.matchRefund'))
  const canUndo = useCanWrite(actionRules('salesOrders.undoRefundPaid'))
  const canDismiss = useCanWrite(actionRules('salesOrders.dismissRefund'))
  const [open, setOpen] = useState<Open | null>(null)
  const [busy, setBusy] = useState('')
  const [error, setError] = useState('')
  const [note, setNote] = useState('')

  const tok = token ?? ''
  const state = refundDispatchState(refund)
  const isOpen = refund.state === 'open'
  const route = refundRouteLabel(refund.route ?? '')
  const amount = money(refund.amount_minor_units, refund.currency_code)
  const checkable = isOpen && state === 'check_by_hand' && !!refund.route && !refund.being_sent
  const item = refund.item_name

  function changed() {
    notifyRefundsChanged()
    return onChanged()
  }

  async function run(name: string, fn: () => Promise<unknown>) {
    setBusy(name)
    setError('')
    setNote('')
    try {
      await fn()
    } catch (err) {
      setError(apiErrorText(err) ?? t('refunds.actions.failed'))
    } finally {
      setBusy('')
    }
  }

  async function tryAgain(confirmDifferent: string[] = []) {
    const ok = await confirm({
      title: t('refunds.actions.tryAgainTitle', { amount, customer: customerName || t('refunds.actions.theCustomer') }),
      message: t('refunds.actions.tryAgainMessage', { route }),
      confirmLabel: t('refunds.actions.tryAgainConfirm'),
    })
    if (!ok) return
    await run('try', async () => {
      await api.tryAgainSalesOrderRefund(tok, refund.sales_order_id, refund.id, confirmDifferent)
      await changed()
    })
  }

  async function send(mode: SalesOrderRefundSendMode) {
    const customer = customerName || t('refunds.actions.theCustomer')
    const ok = await confirm(mode === 'gateway'
      ? {
          title: t('refunds.actions.sendGatewayTitle', { amount, customer, route }),
          message: t('refunds.actions.sendGatewayMessage', { route }),
          confirmLabel: t('refunds.actions.sendGatewayConfirm'),
        }
      : {
          title: t('refunds.actions.sendRecordTitle', { amount, route }),
          message: t('refunds.actions.sendRecordMessage', { route, customer }),
          confirmLabel: t('refunds.actions.sendRecordConfirm', { route }),
        })
    if (!ok) return
    await run('send', async () => {
      await api.sendSalesOrderRefund(tok, refund.sales_order_id, refund.id, mode)
      await changed()
      setNote(t('refunds.actions.sent', { route }))
    })
  }

  async function checkAgain() {
    await run('check', async () => {
      const check = await api.checkSalesOrderRefund(tok, refund.sales_order_id, refund.id)
      if (check.refund.state === 'open' && check.candidates.length > 0) {
        setOpen({ kind: 'match', check })
      } else {
        const outcome = check.refund.state !== 'open' ? 'matched' : check.refund.check_outcome === 'none_found' ? 'none_found' : 'unclear'
        setNote(t(`refunds.actions.checked.${outcome}`, { route }))
      }
      await changed()
    })
  }

  const buttons = [
    isOpen && !refund.being_sent && canMark && (
      <button key="mark" type="button" onClick={() => setOpen({ kind: 'markPaid' })} aria-label={t('refunds.markPaidFor', { item })} className={action}>
        <CheckCircle2 size={12} aria-hidden /> {t('refunds.markPaid')}
      </button>
    ),
    isOpen && refund.can_try_again && refund.check_outcome !== 'candidate' && !refund.being_sent && canTry && (
      <button key="try" type="button" onClick={() => { void tryAgain() }} disabled={busy !== ''} aria-label={t('refunds.actions.tryAgainFor', { item })} className={action}>
        <RefreshCw size={12} aria-hidden /> {t('refunds.actions.tryAgain')}
      </button>
    ),
    ...(isOpen && !refund.being_sent && canSend ? (refund.send_modes ?? []) : []).map(mode => mode === 'gateway'
      ? (
          <button key="send-gateway" type="button" onClick={() => { void send(mode) }} disabled={busy !== ''} aria-label={t('refunds.actions.sendGatewayFor', { item, route })} className={action}>
            <Send size={12} aria-hidden /> {t('refunds.actions.sendGateway')}
          </button>
        )
      : (
          <button key="send-record" type="button" onClick={() => { void send(mode) }} disabled={busy !== ''} aria-label={t('refunds.actions.sendRecordFor', { item, route })} className={action}>
            <ClipboardCheck size={12} aria-hidden /> {t('refunds.actions.sendRecord', { route })}
          </button>
        )),
    checkable && canCheck && (
      <button key="check" type="button" onClick={() => { void checkAgain() }} disabled={busy !== ''} aria-label={t('refunds.actions.checkAgainFor', { item, route })} className={action}>
        <Search size={12} aria-hidden /> {busy === 'check' ? t('refunds.actions.checking') : t('refunds.actions.checkAgain')}
      </button>
    ),
    checkable && canMatch && (
      <button key="match" type="button" onClick={() => setOpen({ kind: 'match' })} disabled={busy !== ''} aria-label={t('refunds.actions.matchFor', { item, route })} className={action}>
        <Link2 size={12} aria-hidden /> {t('refunds.actions.match')}
      </button>
    ),
    state === 'paid_by_hand' && canUndo && (
      <button key="undo" type="button" onClick={() => setOpen({ kind: 'undo' })} aria-label={t('refunds.actions.undoFor', { item })} className={action}>
        <RotateCcw size={12} aria-hidden /> {t('refunds.actions.undo')}
      </button>
    ),
    isOpen && !refund.being_sent && canDismiss && (
      <button key="dismiss" type="button" onClick={() => setOpen({ kind: 'dismiss' })} aria-label={t('refunds.actions.dismissFor', { item })} className={action}>
        <XCircle size={12} aria-hidden /> {t('refunds.actions.dismiss')}
      </button>
    ),
  ].filter(Boolean)

  if (buttons.length === 0 && !error && !note) return null
  return (
    <div className="space-y-1">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1">{buttons}</div>
      {error && <p role="alert" className="text-2xs text-danger">{error}</p>}
      {note && <p role="status" className="text-2xs text-ink-3">{note}</p>}
      {open?.kind === 'markPaid' && (
        <MarkRefundPaidDialog refund={refund} onClose={() => setOpen(null)} onSubmit={async input => {
          if (onMarkPaid) await onMarkPaid(refund.id, input)
          else await api.markSalesOrderRefundPaid(tok, refund.sales_order_id, refund.id, input)
          setOpen(null)
          notifyRefundsChanged()
          if (!onMarkPaid) await onChanged()
        }} />
      )}
      {open?.kind === 'match' && (
        <MatchRefundDialog refund={refund} check={open.check} onClose={() => setOpen(null)}
          onCheck={() => api.checkSalesOrderRefund(tok, refund.sales_order_id, refund.id)}
          onMatch={async (reference, accept) => {
            await api.matchSalesOrderRefund(tok, refund.sales_order_id, refund.id, reference, accept)
            setOpen(null)
            await changed()
          }}
          onTryAgain={async different => { setOpen(null); await tryAgain(different) }} />
      )}
      {open?.kind === 'undo' && (
        <RefundReasonDialog title={t('refunds.actions.undoTitle')} intro={t('refunds.actions.undoIntro', { item })}
          confirmLabel={t('refunds.actions.undoConfirm')} onClose={() => setOpen(null)} onSubmit={async reason => {
            await api.undoSalesOrderRefundPaid(tok, refund.sales_order_id, refund.id, reason)
            setOpen(null)
            await changed()
          }} />
      )}
      {open?.kind === 'dismiss' && (
        <RefundReasonDialog title={t('refunds.actions.dismissTitle')} intro={t('refunds.actions.dismissIntro', { item, amount })}
          confirmLabel={t('refunds.actions.dismissConfirm')} onClose={() => setOpen(null)} onSubmit={async reason => {
            await api.dismissSalesOrderRefund(tok, refund.sales_order_id, refund.id, reason)
            setOpen(null)
            await changed()
          }} />
      )}
      {confirmDialog}
    </div>
  )
}
