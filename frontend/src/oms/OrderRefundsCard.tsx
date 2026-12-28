import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ReceiptText } from 'lucide-react'
import { Money } from '../format/amountVisibility'
import { useDateFormat } from '../format/DateFormatProvider'
import { apiErrorText } from '../api/apiErrorText'
import { useCanWrite } from '../auth/useCanWrite'
import { actionRules } from '../auth/actionRules'
import { RefundActions } from './refunds/RefundActions'
import { EntityLink } from '../entities/EntityLink'
import { entityPath } from '../entities/entityTypes'
import { RefundDispatchDetails, RefundStateBadge } from './RefundDispatchStatus'
import type { MarkRefundPaidInput, SalesOrder, SalesOrderRefund } from './types'

// The payment states in which the customer paid the order (so what was
// paid back comes off what they paid).
const PAID_STATES = new Set(['paid', 'partially_refunded'])

/** What the customer is still owed back. */
export function openRefundMinor(refunds: SalesOrderRefund[]): number {
  return refunds.filter(r => r.state === 'open').reduce((sum, r) => sum + r.amount_minor_units, 0)
}

/** What the customer paid, less what was paid back; null when the order is not paid. */
export function netPaidMinor(order: Pick<SalesOrder, 'payment_status' | 'total_minor_units'>, refunds: SalesOrderRefund[]): number | null {
  if (!PAID_STATES.has(order.payment_status)) return null
  const paidBack = refunds.filter(r => r.state === 'paid').reduce((sum, r) => sum + r.amount_minor_units, 0)
  return order.total_minor_units - paidBack
}

// The order's refunds (#295), under its payments: each refunded item as a
// negative amount, open (still to pay back) or paid back on a day; what is
// left to pay back, with staff's actions on each (RefundActions: mark as
// paid, try again, check again, match, undo, refund not needed); how each
// is paid back (sent through its route, failed, to check by hand) with
// the route's last answer; and what the
// customer paid net of what was paid back. A refund recorded after the
// invoice was issued links its credit note, or offers "Make credit note"
// when none credits it (invoiceIssued: the order's invoice is issued).
// Nothing for an order without refunds.
export function OrderRefundsCard({ order, refunds, onMarkPaid, onChanged = () => undefined, invoiceIssued = false, onMakeCreditNote }: {
  order: SalesOrder
  refunds: SalesOrderRefund[]
  onMarkPaid: (refundId: string, input: MarkRefundPaidInput) => Promise<unknown>
  // A refund changed by another action (try again, match, undo, dismiss).
  onChanged?: () => unknown
  invoiceIssued?: boolean
  onMakeCreditNote?: (refundId: string) => Promise<unknown>
}) {
  const { t } = useTranslation('orders')
  const { formatDate, formatDateTime } = useDateFormat()
  const canCredit = useCanWrite(actionRules('salesOrders.makeRefundCreditNote'))
  const [crediting, setCrediting] = useState<string | null>(null)
  const [creditError, setCreditError] = useState('')

  async function makeCreditNote(r: SalesOrderRefund) {
    if (!onMakeCreditNote) return
    setCrediting(r.id)
    setCreditError('')
    try {
      await onMakeCreditNote(r.id)
    } catch (err) {
      setCreditError(apiErrorText(err) ?? t('refunds.creditFailed'))
    } finally {
      setCrediting(null)
    }
  }
  if (refunds.length === 0) return null
  const open = openRefundMinor(refunds)
  const net = netPaidMinor(order, refunds)

  return (
    <section aria-label={t('refunds.title')} className="rounded-xl border border-line p-4 space-y-2 text-xs">
      <h3 className="text-xs font-semibold text-ink">{t('refunds.title')}</h3>
      <ul className="divide-y divide-line/60">
        {refunds.map(r => (
          <li key={r.id} className="py-1.5 space-y-1">
            <div className="flex justify-between gap-3">
              <div className="min-w-0">
                <p className="text-ink truncate">{r.quantity > 1 ? `${r.quantity} × ${r.item_name}` : r.item_name}</p>
                <p className="text-2xs text-ink-4">
                  {r.state === 'paid' && r.paid_on
                    ? t('refunds.paidOn', { date: formatDate(r.paid_on) })
                    : t('refunds.refundedOn', { date: formatDateTime(r.created_at) })}
                  {r.reference && <> · <span className="font-mono">{r.reference}</span></>}
                </p>
                <RefundDispatchDetails refund={r} />
                <RefundLinks refund={r} />
              </div>
              <div className="text-right shrink-0">
                <Money minor={-r.amount_minor_units} currency={r.currency_code} className="font-medium text-ink" />
                {(r.goods_minor_units ?? r.amount_minor_units) > r.amount_minor_units && (
                  <p className="text-2xs text-ink-4" data-testid="refund-goods">
                    <Money minor={r.goods_minor_units ?? 0} currency={r.currency_code} /> {t('refunds.lessAdded')}
                  </p>
                )}
                <p><RefundStateBadge refund={r} /></p>
              </div>
            </div>
            <RefundActions refund={r} customerName={customerName(order)} onMarkPaid={onMarkPaid} onChanged={onChanged} />
            {onMakeCreditNote && canCredit && creditNoteOffered(r, invoiceIssued) && (
              <button type="button" onClick={() => { void makeCreditNote(r) }} disabled={crediting !== null}
                aria-label={t('refunds.makeCreditNoteFor', { item: r.item_name })}
                className="flex items-center gap-1 text-2xs font-semibold text-accent hover:underline disabled:opacity-50">
                <ReceiptText size={12} aria-hidden /> {crediting === r.id ? t('refunds.makingCreditNote') : t('refunds.makeCreditNote')}
              </button>
            )}
          </li>
        ))}
      </ul>
      {creditError && <p role="alert" className="text-2xs text-danger">{creditError}</p>}
      {open > 0 && (
        <p className="flex justify-between gap-3 font-semibold text-warning">
          <span>{t('refunds.toPay')}</span>
          <Money minor={open} currency={order.currency_code} />
        </p>
      )}
      {net !== null && (
        <p className="flex justify-between gap-3 text-ink-3">
          <span>{t('refunds.netPaid')}</span>
          <Money minor={net} currency={order.currency_code} className="text-ink" />
        </p>
      )}
    </section>
  )
}

/**
 * Whether "Make credit note" is offered for a refund (#295): none credits
 * it, and it is not in the invoice -- recorded after the invoice was
 * issued (credit_note_due), or not on the issued invoice at all (a refund
 * read in from before refunds were recorded).
 */
export function creditNoteOffered(r: SalesOrderRefund, invoiceIssued: boolean): boolean {
  if (r.credit_note_id) return false
  return !!r.credit_note_due || (!r.invoice_id && invoiceIssued)
}

// Where a refund is recorded (#295): the invoice made net of it (or, once
// issued, the credit note that credits it) and, once paid back, the
// negative payment on the invoice -- or that it has none, when that
// payment was removed.
function RefundLinks({ refund }: { refund: SalesOrderRefund }) {
  const { t } = useTranslation('orders')
  if (!refund.invoice_id) return null
  const link = 'text-accent hover:underline'
  return (
    <p className="text-2xs text-ink-4">
      <EntityLink type="invoice" id={refund.invoice_id} className={link}>{t('refunds.invoice')}</EntityLink>
      {refund.credit_note_id
        ? <> · <EntityLink type="invoice" id={refund.credit_note_id} className={link}>{t('refunds.creditNote')}</EntityLink></>
        : refund.credit_note_due && <> · <span>{t('refunds.noCreditNote')}</span></>}
      {refund.invoice_payment_id
        ? <> · <EntityLink type="invoice" id={refund.invoice_id} to={`${entityPath('invoice', refund.invoice_id)}#payment-${refund.invoice_payment_id}`}
            className={link}>{t('refunds.payment')}</EntityLink></>
        : refund.state === 'paid' && <> · <span>{t('refunds.noPayment')}</span></>}
    </p>
  )
}

// The customer a confirmation names: the billing name, or company.
function customerName(order: SalesOrder): string {
  const b = order.billing
  if (!b) return ''
  return [b.first_name, b.last_name].filter(Boolean).join(' ') || b.company || ''
}
