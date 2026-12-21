import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import { apiErrorText } from '../../api/apiErrorText'
import { salesOrderPath } from '../../assistant/format'
import { secondary } from '../../bank/ui'
import { useAuth } from '../../auth/AuthContext'
import { useDateFormat } from '../../format/DateFormatProvider'
import { useMoneyFormat } from '../../format/amountVisibility'
import { listOrdersOffTotal } from '../../oms/orderChecks/api'
import type { OffTotalCheck, OrdersOffTotalPage as Page } from '../../oms/orderChecks/types'

const PAGE_SIZE = 50

// Settings > Bookkeeping > Orders that don't add up: the orders whose
// lines differ from their total, or from their VAT, by more than two
// cents, a page at a time -- so nobody needs SQL to find them. Orders
// known to stay that way are left out by the server.
export function OrdersOffTotalPage() {
  const { t } = useTranslation('settings')
  const { token } = useAuth()
  const money = useMoneyFormat()
  const { formatDate } = useDateFormat()
  const [check, setCheck] = useState<OffTotalCheck>('total')
  // cursors[i] is where page i starts; the last is the page shown.
  const [cursors, setCursors] = useState<(string | null)[]>([null])
  const [page, setPage] = useState<Page | null>(null)
  const [error, setError] = useState('')
  const cursor = cursors[cursors.length - 1]

  useEffect(() => {
    let live = true
    setPage(null)
    setError('')
    listOrdersOffTotal(token ?? '', check, cursor, PAGE_SIZE)
      .then(p => { if (live) setPage(p) })
      .catch(e => { if (live) setError(apiErrorText(e) ?? t('bookkeeping.offTotal.failed')) })
    return () => { live = false }
  }, [token, check, cursor, t])

  function pick(c: OffTotalCheck) {
    setCheck(c)
    setCursors([null])
  }

  const off = (a: number, b: number) => a - b

  return (
    <div className="max-w-5xl space-y-4" data-testid="orders-off-total">
      <div>
        <Link to="/settings/bookkeeping" className="text-xs text-accent hover:underline">{t('bookkeeping.offTotal.back')}</Link>
        <h2 className="mt-1 text-lg font-semibold text-ink">{t('bookkeeping.offTotal.title')}</h2>
        <p className="mt-1 text-sm text-ink-3">{t('bookkeeping.offTotal.intro')}</p>
      </div>
      <div role="radiogroup" aria-label={t('bookkeeping.offTotal.checkLabel')} className="flex gap-2">
        {(['total', 'vat'] as const).map(c => (
          <button key={c} type="button" role="radio" aria-checked={check === c}
            className={`${secondary} ${check === c ? 'border-accent text-accent' : ''}`} onClick={() => pick(c)}>
            {t(`bookkeeping.offTotal.check.${c}`)}
          </button>
        ))}
      </div>
      {error && <p role="alert" className="text-sm text-danger">{error}</p>}
      {!page && !error && <p className="text-sm text-ink-4">{t('bookkeeping.offTotal.loading')}</p>}
      {page && page.orders.length === 0 && <p role="status" className="text-sm text-ink-3">{t('bookkeeping.offTotal.none')}</p>}
      {page && page.orders.length > 0 && (
        <div className="overflow-x-auto rounded-lg border border-line">
          <table className="w-full text-xs">
            <thead className="bg-sunken text-ink-4">
              <tr>
                <th className="px-2 py-1.5 text-left font-medium">{t('bookkeeping.offTotal.order')}</th>
                <th className="px-2 py-1.5 text-left font-medium">{t('bookkeeping.offTotal.origin')}</th>
                <th className="px-2 py-1.5 text-left font-medium">{t('bookkeeping.offTotal.date')}</th>
                <th className="px-2 py-1.5 text-right font-medium">{t('bookkeeping.offTotal.total')}</th>
                <th className="px-2 py-1.5 text-right font-medium">{t('bookkeeping.offTotal.lines')}</th>
                <th className="px-2 py-1.5 text-right font-medium">{t('bookkeeping.offTotal.difference')}</th>
                <th className="px-2 py-1.5 text-right font-medium">{t('bookkeeping.offTotal.vat')}</th>
                <th className="px-2 py-1.5 text-right font-medium">{t('bookkeeping.offTotal.linesVat')}</th>
                <th className="px-2 py-1.5 text-right font-medium">{t('bookkeeping.offTotal.vatDifference')}</th>
              </tr>
            </thead>
            <tbody>
              {page.orders.map(o => (
                <tr key={o.id} className="border-t border-line">
                  <td className="px-2 py-1.5">
                    <Link to={salesOrderPath(o.id)} className="text-accent hover:underline">{o.number || o.id}</Link>
                  </td>
                  <td className="px-2 py-1.5 text-ink-3">{o.origin ? t(`bookkeeping.offTotal.origins.${o.origin}`, { defaultValue: o.origin }) : ''}</td>
                  <td className="px-2 py-1.5 whitespace-nowrap text-ink-3">{formatDate(o.occurred_at)}</td>
                  <td className="px-2 py-1.5 text-right tabular-nums">{money(o.total_minor_units, o.currency_code)}</td>
                  <td className="px-2 py-1.5 text-right tabular-nums">{money(o.lines_total_minor_units, o.currency_code)}</td>
                  <td className="px-2 py-1.5 text-right tabular-nums">{money(off(o.total_minor_units, o.lines_total_minor_units), o.currency_code)}</td>
                  <td className="px-2 py-1.5 text-right tabular-nums">{money(o.tax_total_minor_units, o.currency_code)}</td>
                  <td className="px-2 py-1.5 text-right tabular-nums">{money(o.lines_tax_minor_units, o.currency_code)}</td>
                  <td className="px-2 py-1.5 text-right tabular-nums">{money(off(o.tax_total_minor_units, o.lines_tax_minor_units), o.currency_code)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {page && (cursors.length > 1 || page.next_cursor) && (
        <div className="flex gap-2">
          <button type="button" className={secondary} disabled={cursors.length <= 1} onClick={() => setCursors(cs => cs.slice(0, -1))}>
            {t('bookkeeping.offTotal.previous')}
          </button>
          <button type="button" className={secondary} disabled={!page.next_cursor} onClick={() => setCursors(cs => [...cs, page.next_cursor])}>
            {t('bookkeeping.offTotal.nextPage')}
          </button>
        </div>
      )}
    </div>
  )
}
