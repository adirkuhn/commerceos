import { useTranslation } from 'react-i18next'
import { Money } from '../format/amountVisibility'
import { useDateFormat } from '../format/DateFormatProvider'
import { EntityLink } from '../entities/EntityLink'
import { entityPath } from '../entities/entityTypes'
import type { Invoice } from './types'

const link = 'text-accent hover:underline'

// On a credit note (#295): the order refunds it credits, each linked to
// the refund and its order, and whether the customer was paid it back --
// that payment is on the credited invoice, linked from here. Nothing on a
// credit note made by hand for no refund.
export function CreditNoteRefunds({ invoice }: { invoice: Invoice }) {
  const { t } = useTranslation('invoices')
  const { formatDate } = useDateFormat()
  const refunds = invoice.credited_refunds ?? []
  if (!invoice.credits_invoice_id || refunds.length === 0) return null
  const credited = invoice.credits_invoice_id
  return (
    <section aria-label={t('creditNoteRefunds.title')} className="rounded-lg bg-sunken px-3 py-2 text-xs space-y-1">
      <h2 className="font-semibold text-ink">{t('creditNoteRefunds.title')}</h2>
      <ul className="divide-y divide-line/60">
        {refunds.map(r => {
          const item = r.quantity > 1 ? `${r.quantity} × ${r.item_name}` : r.item_name
          return (
            <li key={r.id} className="flex justify-between gap-3 py-1">
              <span className="min-w-0">
                <EntityLink type="refund" id={r.id} className={link}>{t('payments.refundOf', { item })}</EntityLink>
                {' · '}
                <EntityLink type="order" id={r.sales_order_id} className={link}>{t('payments.refundOrder', { number: r.order_number })}</EntityLink>
                <span className="block text-2xs text-ink-4">
                  {r.paid_on
                    ? <>
                        {t('creditNoteRefunds.paidOn', { date: formatDate(r.paid_on) })}
                        {r.invoice_payment_id && <> · <EntityLink type="invoice" id={credited}
                          to={`${entityPath('invoice', credited)}#payment-${r.invoice_payment_id}`} className={link}>{t('creditNoteRefunds.payment')}</EntityLink></>}
                      </>
                    : t('creditNoteRefunds.open')}
                </span>
              </span>
              <Money minor={-r.amount_minor} currency={r.currency} className="shrink-0 text-ink" />
            </li>
          )
        })}
      </ul>
    </section>
  )
}
