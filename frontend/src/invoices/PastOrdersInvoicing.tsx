import { useState } from 'react'
import { ArrowLeft } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import { apiErrorText } from '../api/apiErrorText'
import { bulkReason } from '../documents/BulkSummaryDialog'
import { EntityLink } from '../entities/EntityLink'
import { Money } from '../format/amountVisibility'
import { useDateFormat } from '../format/DateFormatProvider'
import { useQueryString } from '../routing/useQueryState'
import { invoicePastOrders, previewPastOrders } from './api'
import type { PastOrderCheck, PastOrderOutcome, PastOrdersPreview } from './types'

// The sales channels an order can come from (sales_order_origins).
export const PAST_ORDER_SOURCES = ['woocommerce', 'pos', 'bol', 'internal', 'manual', 'whatsapp'] as const

export const FILED_PERIOD = 'INVOICE_ORDER_IN_FILED_PERIOD'

/** Whether a checked order goes in a run: ready, or in a filed period when the shop includes those. */
export function runnable(o: PastOrderCheck, includeFiled: boolean): boolean {
  return o.ready || (includeFiled && o.error_code === FILED_PERIOD)
}

const input = 'px-2 py-1.5 rounded-lg border border-line bg-raised text-xs text-ink'
const TH = 'px-3 py-2 font-medium text-ink-4 caps-label text-left'

// Invoicing past paid orders in bulk (/invoices/from-orders, #326): the
// orders of a date range without an invoice, checked first (nothing is
// written), then invoiced at once -- each issued with its checkout payment
// recorded on the payment method's account, never emailed. The range and
// channel are in the URL, so the page reloads as it was.
export function PastOrdersInvoicing({ token }: { token: string }) {
  const { t } = useTranslation(['invoices', 'paymentmethods'])
  const { formatDate } = useDateFormat()
  const [from, setFrom] = useQueryString('from')
  const [to, setTo] = useQueryString('to')
  const [source, setSource] = useQueryString('source')
  const [method, setMethod] = useQueryString('method')
  const [preview, setPreview] = useState<PastOrdersPreview | null>(null)
  const [includeFiled, setIncludeFiled] = useState(false)
  const [outcomes, setOutcomes] = useState<PastOrderOutcome[] | null>(null)
  // The run's order numbers, kept once its check is cleared.
  const [numbers, setNumbers] = useState<Record<string, string>>({})
  const [busy, setBusy] = useState<'check' | 'run' | null>(null)
  const [error, setError] = useState('')

  const check = async () => {
    setBusy('check')
    setError('')
    setOutcomes(null)
    try {
      setPreview(await previewPastOrders(token, {
        from: from ?? '', to: to ?? '',
        ...(source ? { sources: [source] } : {}),
        ...(method?.trim() ? { payment_methods: [method.trim()] } : {}),
      }))
    } catch (e) {
      setError(apiErrorText(e) ?? t('pastOrders.checkFailed'))
    } finally {
      setBusy(null)
    }
  }

  const toRun = preview?.orders.filter(o => runnable(o, includeFiled)) ?? []
  const filed = preview?.orders.filter(o => o.error_code === FILED_PERIOD).length ?? 0

  const run = async () => {
    setBusy('run')
    setError('')
    try {
      setOutcomes(await invoicePastOrders(token, toRun.map(o => o.sales_order_id), includeFiled))
      setNumbers(Object.fromEntries(toRun.map(o => [o.sales_order_id, o.number])))
      setPreview(null)
    } catch (e) {
      setError(apiErrorText(e) ?? t('pastOrders.runFailed'))
    } finally {
      setBusy(null)
    }
  }

  const numberOf = (id: string) => numbers[id] || undefined
  const done = outcomes?.filter(o => o.ok) ?? []
  const failed = outcomes?.filter(o => !o.ok) ?? []

  return (
    <div className="flex flex-col h-full overflow-auto">
      <div className="px-5 py-4 border-b border-line space-y-1">
        <Link to="/invoices" className="inline-flex items-center gap-1 text-xs text-ink-3 hover:text-ink"><ArrowLeft size={12} aria-hidden /> {t('list.title')}</Link>
        <h1 className="text-base font-semibold text-ink">{t('pastOrders.title')}</h1>
        <p className="text-xs text-ink-3 max-w-2xl">{t('pastOrders.help')}</p>
      </div>
      <form className="px-5 py-3 flex flex-wrap items-end gap-3 border-b border-line"
        onSubmit={e => { e.preventDefault(); void check() }}>
        <label className="flex flex-col gap-1 text-xs text-ink-3">{t('pastOrders.from')}
          <input type="date" required className={input} value={from ?? ''} onChange={e => { setFrom(e.target.value); setPreview(null) }} />
        </label>
        <label className="flex flex-col gap-1 text-xs text-ink-3">{t('pastOrders.to')}
          <input type="date" required className={input} value={to ?? ''} onChange={e => { setTo(e.target.value); setPreview(null) }} />
        </label>
        <label className="flex flex-col gap-1 text-xs text-ink-3">{t('pastOrders.source')}
          <select className={input} value={source ?? ''} onChange={e => { setSource(e.target.value); setPreview(null) }}>
            <option value="">{t('pastOrders.allSources')}</option>
            {PAST_ORDER_SOURCES.map(s => <option key={s} value={s}>{t(`paymentmethods:channel.${s}`)}</option>)}
          </select>
        </label>
        <label className="flex flex-col gap-1 text-xs text-ink-3">{t('pastOrders.method')}
          <input className={input} value={method ?? ''} placeholder={t('pastOrders.allMethods')} maxLength={100}
            onChange={e => { setMethod(e.target.value); setPreview(null) }} />
        </label>
        <button type="submit" disabled={busy !== null || !from || !to}
          className="px-3 py-1.5 rounded-lg border border-line bg-raised text-xs font-medium text-ink-2 hover:bg-hover disabled:opacity-50">
          {busy === 'check' ? t('pastOrders.checking') : t('pastOrders.check')}
        </button>
      </form>
      {error && <p role="alert" className="px-5 py-2 text-xs text-danger">{error}</p>}
      {preview && (
        <div className="px-5 py-3 space-y-3">
          <p className="text-xs text-ink-2">{t('pastOrders.found', { count: preview.orders.length, ready: preview.orders.filter(o => o.ready).length })}</p>
          {preview.more && <p className="text-xs text-warning">{t('pastOrders.more')}</p>}
          {filed > 0 && (
            <label className="flex items-start gap-2 text-xs text-ink-2 max-w-2xl">
              <input type="checkbox" checked={includeFiled} onChange={e => setIncludeFiled(e.target.checked)} />
              <span>{t('pastOrders.includeFiled', { count: filed })}</span>
            </label>
          )}
          {preview.orders.length > 0 && (
            <table className="w-full text-xs">
              <thead className="border-b border-line">
                <tr>
                  <th className={TH}>{t('pastOrders.order')}</th>
                  <th className={TH}>{t('pastOrders.date')}</th>
                  <th className={TH}>{t('pastOrders.source')}</th>
                  <th className={TH}>{t('pastOrders.method')}</th>
                  <th className={`${TH} text-right`}>{t('pastOrders.total')}</th>
                  <th className={TH}>{t('pastOrders.state')}</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-line/60">
                {preview.orders.map(o => (
                  <tr key={o.sales_order_id}>
                    <td className="px-3 py-2"><EntityLink type="order" id={o.sales_order_id}>{o.number || o.sales_order_id}</EntityLink></td>
                    <td className="px-3 py-2 text-ink-3">{formatDate(o.occurred_at)}</td>
                    <td className="px-3 py-2 text-ink-3">{o.source ? t(`paymentmethods:channel.${o.source}`, { defaultValue: o.source }) : '—'}</td>
                    <td className="px-3 py-2 text-ink-3">{o.payment_method || '—'}</td>
                    <td className="px-3 py-2 text-right"><Money minor={o.total_minor_units} currency={o.currency} /></td>
                    <td className="px-3 py-2">
                      {runnable(o, includeFiled)
                        ? <span className="text-success">{t('pastOrders.ready')}</span>
                        : <span className="text-ink-3">{bulkReason(o.error_code)}</span>}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
          <button type="button" onClick={() => void run()} disabled={busy !== null || toRun.length === 0}
            className="px-3 py-1.5 rounded-lg bg-accent-solid text-white text-xs font-medium hover:bg-accent-solid-hover disabled:opacity-50">
            {busy === 'run' ? t('pastOrders.running') : t('pastOrders.run', { count: toRun.length })}
          </button>
        </div>
      )}
      {outcomes && (
        <div className="px-5 py-3 space-y-2" role="status">
          <p className="text-xs font-medium text-ink">{t('pastOrders.done', { count: done.length })}</p>
          {failed.length > 0 && (
            <>
              <p className="text-xs text-ink-3">{t('pastOrders.notDone', { count: failed.length })}</p>
              <ul className="divide-y divide-line/60 rounded-lg border border-line max-w-2xl">
                {failed.map(o => (
                  <li key={o.sales_order_id} className="px-3 py-2 text-xs">
                    <EntityLink type="order" id={o.sales_order_id}>{numberOf(o.sales_order_id) ?? o.sales_order_id}</EntityLink>
                    {' — '}<span className="text-ink-3">{bulkReason(o.error_code)}</span>
                    {o.invoice_id && <> · <EntityLink type="invoice" id={o.invoice_id}>{t('pastOrders.openInvoice')}</EntityLink></>}
                  </li>
                ))}
              </ul>
            </>
          )}
          <Link to="/invoices" className="inline-block text-xs text-accent hover:underline">{t('pastOrders.toInvoices')}</Link>
        </div>
      )}
    </div>
  )
}
