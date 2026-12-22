import i18next from 'i18next'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Undo2 } from 'lucide-react'
import type { PaymentRemoval, SalesOrder } from './types'
import { getSalesOrderPaymentRemoval } from './api'
import { apiErrorText } from '../api/apiErrorText'
import { useConfirm } from '../components/common/useConfirm'

// refusalText is why the payment can't be removed, in the reader's
// language (errors.json), else the server's sentence.
export function refusalText(check: PaymentRemoval): string {
  if (check.allowed) return ''
  return i18next.exists(`errors:${check.code}`) ? i18next.t(`errors:${check.code}` as 'errors:INTERNAL') : check.message
}

// RemovePaymentButton is the order's "Remove payment", the reverse of Mark
// as paid (#282), next to its payment info. It asks the server first
// whether the payment can go: when not, it shows disabled with the reason.
// The confirmation says when the invoice's payment goes with it.
export function RemovePaymentButton({ token, order, onRemove, onError }: {
  token: string
  order: Pick<SalesOrder, 'id' | 'status' | 'date_paid' | 'payment_status'>
  onRemove: () => Promise<unknown>
  onError: (message: string) => void
}) {
  const { t } = useTranslation('orders')
  const { confirm, confirmDialog } = useConfirm()
  const [check, setCheck] = useState<PaymentRemoval | null>(null)
  const [busy, setBusy] = useState(false)
  const paid = order.payment_status === 'paid'

  useEffect(() => {
    setCheck(null)
    if (!token || !paid) return
    let live = true
    getSalesOrderPaymentRemoval(token, order.id).then(
      c => { if (live) setCheck(c) },
      () => { /* no check: the action is not offered */ },
    )
    return () => { live = false }
  }, [token, order.id, order.status, order.date_paid, paid])

  if (!paid || !check) return null
  const reason = refusalText(check)

  async function click() {
    if (!check) return
    const ok = await confirm({
      title: t('detail.removePaymentTitle'),
      message: check.invoice_number
        ? t('detail.removePaymentMessageInvoice', { number: check.invoice_number })
        : t('detail.removePaymentMessage'),
      confirmLabel: t('detail.removePaymentConfirm'),
      destructive: true,
    })
    if (!ok) return
    setBusy(true)
    onError('')
    try {
      await onRemove()
    } catch (err) {
      onError(apiErrorText(err) ?? t('detail.removePaymentFailed'))
    } finally {
      setBusy(false)
    }
  }

  return (
    <span title={reason || undefined} className="inline-flex">
      {confirmDialog}
      <button type="button" onClick={click} disabled={!check.allowed || busy}
        aria-describedby={reason ? `remove-payment-reason-${order.id}` : undefined}
        className="flex items-center gap-1.5 h-7 px-2.5 whitespace-nowrap rounded-md border border-line bg-raised text-2xs font-semibold text-ink-2 hover:bg-hover hover:text-danger disabled:opacity-50 disabled:hover:text-ink-2 disabled:hover:bg-raised transition-colors">
        <Undo2 size={12} /> {t('detail.removePayment')}
      </button>
      {reason && <span id={`remove-payment-reason-${order.id}`} className="sr-only">{reason}</span>}
    </span>
  )
}
