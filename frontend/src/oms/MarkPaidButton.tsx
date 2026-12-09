import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { CheckCircle2 } from 'lucide-react'
import type { SalesOrder } from './types'
import { apiErrorText } from '../api/apiErrorText'

const WAITING_FOR_PAYMENT = ['pending', 'on-hold', 'awaiting_payment']

/** Mirrors the backend's SalesOrder.CanMarkPaid: waiting for its payment, no paid date yet. */
export function canMarkPaid(order: Pick<SalesOrder, 'status' | 'date_paid'>): boolean {
  return WAITING_FOR_PAYMENT.includes(order.status) && !order.date_paid
}

export function MarkPaidButton({ order, onMarkPaid, onError }: {
  order: SalesOrder
  onMarkPaid: () => Promise<unknown>
  onError: (message: string) => void
}) {
  const { t } = useTranslation('orders')
  const [busy, setBusy] = useState(false)
  if (!canMarkPaid(order)) return null
  async function click() {
    setBusy(true)
    onError('')
    try {
      await onMarkPaid()
    } catch (err) {
      onError(apiErrorText(err) ?? t('detail.failedUpdateStatus'))
    } finally {
      setBusy(false)
    }
  }
  return (
    <button type="button" onClick={click} disabled={busy}
      className="flex items-center gap-1.5 h-8 px-3 whitespace-nowrap rounded-md border border-line bg-raised text-xs font-semibold text-ink-2 hover:bg-hover hover:text-ink disabled:opacity-50 transition-colors">
      <CheckCircle2 size={13} /> {t('detail.markPaid')}
    </button>
  )
}
