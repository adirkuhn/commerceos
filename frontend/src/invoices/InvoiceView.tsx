import { ArrowLeft } from 'lucide-react'
import { Link } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { Money } from '../format/amountVisibility'
import { useDateFormat } from '../format/DateFormatProvider'
import { formatRate } from '../bookkeeping/format'
import { formatQuantity } from './numbers'
import { InvoiceTotals } from './InvoiceTotals'
import { StatusBadge } from './StatusBadge'
import type { Invoice } from './types'

const DAY = 24 * 60 * 60 * 1000

// An issued invoice: fixed, shown as it was sent.
export function InvoiceView({ invoice, onClose }: { invoice: Invoice; onClose: () => void }) {
  const { t, i18n } = useTranslation('invoices')
  const { formatDate } = useDateFormat()
  const b = invoice.bill_to
  const overdueDays = invoice.overdue && invoice.due_date
    ? Math.floor((Date.now() - new Date(`${invoice.due_date}T00:00:00Z`).getTime()) / DAY)
    : 0

  return (
    <div className="flex flex-col h-full">
      <div className="flex items-center justify-between gap-3 px-6 py-4 border-b border-line bg-sunken shrink-0">
        <div>
          <button onClick={onClose} className="flex items-center gap-1 text-2xs font-medium text-ink-4 hover:text-ink-2 mb-1">
            <ArrowLeft size={11} /> {t('editor.back')}
          </button>
          <h1 className="text-xl font-semibold text-ink leading-tight flex items-center gap-2">
            {t('view.number', { number: invoice.number })} <StatusBadge invoice={invoice} />
          </h1>
          {overdueDays > 0 && <p className="text-xs text-danger mt-1">{t('view.overdueBy', { count: overdueDays })}</p>}
        </div>
      </div>
      <div className="flex-1 overflow-y-auto">
        <div className="max-w-3xl mx-auto p-6 space-y-6">
          <div className="grid gap-6 sm:grid-cols-2">
            <address className="not-italic text-sm text-ink-2 leading-relaxed">
              <span className="block text-2xs font-medium caps-label text-ink-4 mb-1">{t('editor.billTo')}</span>
              <span className="block font-medium text-ink">{b.name}</span>
              {b.attention && <span className="block">{b.attention}</span>}
              {b.address_1 && <span className="block">{b.address_1}</span>}
              {b.address_2 && <span className="block">{b.address_2}</span>}
              {(b.postcode || b.city) && <span className="block">{[b.postcode, b.city].filter(Boolean).join(' ')}</span>}
              {b.country && <span className="block">{b.country}</span>}
              {b.vat_number && <span className="block text-ink-3">{b.vat_number}</span>}
            </address>
            <dl className="grid grid-cols-2 gap-x-4 gap-y-1 text-sm self-start">
              <dt className="text-ink-4">{t('view.issued')}</dt>
              <dd className="text-ink">{invoice.issue_date && formatDate(invoice.issue_date)}</dd>
              <dt className="text-ink-4">{t('view.due')}</dt>
              <dd className={invoice.overdue ? 'text-danger' : 'text-ink'}>{invoice.due_date && formatDate(invoice.due_date)}</dd>
              {invoice.reference && <><dt className="text-ink-4">{t('view.reference')}</dt><dd className="text-ink">{invoice.reference}</dd></>}
              {invoice.sales_order_id && (
                <><dt className="text-ink-4">{t('view.order')}</dt>
                  <dd><Link to={`/sales-orders/${invoice.sales_order_id}`} className="text-accent hover:underline">{invoice.reference || t('view.order')}</Link></dd></>
              )}
            </dl>
          </div>

          <table className="w-full text-sm">
            <thead className="text-2xs text-ink-4 caps-label border-b border-line">
              <tr>
                <th className="text-left font-medium py-2">{t('editor.description')}</th>
                <th className="text-right font-medium py-2 w-20">{t('editor.quantity')}</th>
                <th className="text-right font-medium py-2 w-28">{t('editor.unitPrice')}</th>
                <th className="text-right font-medium py-2 w-16">{t('editor.vat')}</th>
                <th className="text-right font-medium py-2 w-28">{t('editor.amount')}</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-line/60">
              {invoice.lines.map(l => (
                <tr key={l.id}>
                  <td className="py-2 text-ink whitespace-pre-line">{l.description}</td>
                  <td className="py-2 text-right tabular-nums text-ink-2">{formatQuantity(l.quantity_milli, i18n.language)}</td>
                  <td className="py-2 text-right tabular-nums text-ink-2"><Money minor={l.unit_price_minor} currency={invoice.currency} /></td>
                  <td className="py-2 text-right tabular-nums text-ink-3">{formatRate(l.vat_rate_basis_points, i18n.language)}</td>
                  <td className="py-2 text-right tabular-nums text-ink"><Money minor={l.amount_minor} currency={invoice.currency} /></td>
                </tr>
              ))}
            </tbody>
          </table>

          <InvoiceTotals totals={invoice.totals} currency={invoice.currency} />
          {invoice.notes && <p className="text-sm text-ink-2 whitespace-pre-line border-t border-line pt-4">{invoice.notes}</p>}
        </div>
      </div>
    </div>
  )
}
