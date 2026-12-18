import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { Trans, useTranslation } from 'react-i18next'
import { apiErrorText } from '../api/apiErrorText'
import { Money } from '../format/amountVisibility'
import { useDateFormat } from '../format/DateFormatProvider'
import { PAYMENT_METHODS_PATH } from '../paymentmethods/paths'
import { invoiceOrderPayment, recordInvoiceOrderPayment } from './api'
import type { Invoice, OrderPayment } from './types'

// The payment of the order an issued invoice was made from: recorded by
// itself when the invoice is issued. When it was not, this says why --
// no account for the payment method, the account not in the books yet,
// amounts that differ -- and records it once it can be. Meanwhile the
// invoice gets no payment reminders: the customer paid at checkout.
export function OrderPaymentNotice({ token, invoice, onChange }: {
  token: string
  invoice: Invoice
  onChange: (inv: Invoice) => void
}) {
  const { t } = useTranslation('invoices')
  const { formatDate } = useDateFormat()
  const [payment, setPayment] = useState<OrderPayment | null>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  // Why the payment could not be read: said, as the notice it may hide.
  const [loadError, setLoadError] = useState('')

  useEffect(() => {
    let live = true
    invoiceOrderPayment(token, invoice.id)
      .then(p => { if (live) { setPayment(p); setLoadError('') } })
      .catch(e => { if (live) { setPayment(null); setLoadError(apiErrorText(e) ?? t('orderPayment.loadFailed')) } })
    return () => { live = false }
  }, [token, invoice.id, invoice.updated_at, t])

  if (loadError) {
    return (
      <section aria-label={t('orderPayment.title')} className="rounded-xl border border-danger/40 bg-danger/5 p-4 space-y-2 text-xs">
        <h2 className="font-semibold text-ink">{t('orderPayment.title')}</h2>
        <p role="alert" className="text-danger">{loadError}</p>
      </section>
    )
  }
  if (!payment || ['none', 'not_paid', 'recorded'].includes(payment.state)) return null

  async function record() {
    setBusy(true)
    setError('')
    try {
      onChange(await recordInvoiceOrderPayment(token, invoice.id))
    } catch (e) {
      setError(apiErrorText(e) ?? t('orderPayment.failed'))
    } finally {
      setBusy(false)
    }
  }

  const method = payment.method_name || payment.method
  return (
    <section aria-label={t('orderPayment.title')} className="rounded-xl border border-warning/40 bg-warning/5 p-4 space-y-2 text-xs text-ink-2">
      <h2 className="font-semibold text-ink">{t('orderPayment.title')}</h2>
      {payment.state === 'ready' && <>
        <p>{t('orderPayment.ready', { method, date: payment.paid_on ? formatDate(payment.paid_on) : '' })}</p>
        <button type="button" onClick={record} disabled={busy}
          className="px-3 py-1.5 rounded-lg bg-accent text-white font-semibold disabled:opacity-50">{t('orderPayment.record')}</button>
      </>}
      {payment.state === 'no_account' && !method && <p>{t('orderPayment.noMethod')}</p>}
      {payment.state === 'no_account' && method && <>
        <p>{t('orderPayment.noAccount', { method })}</p>
        <Link to={PAYMENT_METHODS_PATH} className="font-medium text-accent hover:underline">{t('orderPayment.settings')}</Link>
      </>}
      {payment.state === 'not_booked' && <p>{t('orderPayment.notBooked', { method })}</p>}
      {payment.state === 'amounts_differ' && (
        <p>
          <Trans t={t} i18nKey="orderPayment.differs" values={{ paid: '', amount: '' }}
            components={[<Money key="paid" minor={payment.order_total_minor} currency={invoice.currency} />,
              <Money key="amount" minor={payment.amount_minor} currency={invoice.currency} />]} />
        </p>
      )}
      <p className="text-ink-3">{t('orderPayment.noReminders')}</p>
      {error && <p role="alert" className="text-danger">{error}</p>}
    </section>
  )
}
