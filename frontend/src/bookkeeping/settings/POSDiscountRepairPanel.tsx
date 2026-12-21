import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import { apiErrorText } from '../../api/apiErrorText'
import { salesOrderPath } from '../../assistant/format'
import { primary, secondary } from '../../bank/ui'
import { useConfirm } from '../../components/common/useConfirm'
import { useMoneyFormat } from '../../format/amountVisibility'
import { spreadPOSDiscounts } from '../../oms/orderChecks/api'
import type { POSDiscountBatch, POSDiscountOrder } from '../../oms/orderChecks/types'

export const ORDERS_OFF_TOTAL_PATH = '/settings/bookkeeping/orders-off-total'

// Older till sales stored their discount without taking it off their
// lines. Check lists one batch and what the repair would do (nothing
// changes); Repair writes that batch, after the shop confirms. Invoiced or
// booked orders are only listed. Owner and admin only.
export function POSDiscountRepairPanel({ token }: { token: string }) {
  const { t } = useTranslation('settings')
  const money = useMoneyFormat()
  const { confirm, confirmDialog } = useConfirm()
  // cursor is where the batch shown starts; Repair writes that batch.
  const [cursor, setCursor] = useState<string | null>(null)
  const [batch, setBatch] = useState<POSDiscountBatch | null>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  const todo = batch && !batch.applied ? batch.orders.filter(o => o.status === 'repairable') : []

  async function run(from: string | null, apply: boolean) {
    setBusy(true)
    setError('')
    try {
      setBatch(await spreadPOSDiscounts(token, from, apply))
      setCursor(from)
    } catch (e) {
      setError(apiErrorText(e) ?? t('bookkeeping.posDiscounts.failed'))
    } finally {
      setBusy(false)
    }
  }

  async function repair() {
    const ok = await confirm({
      title: t('bookkeeping.posDiscounts.confirmTitle', { count: todo.length }),
      message: t('bookkeeping.posDiscounts.confirmMessage', { count: todo.length }),
      confirmLabel: t('bookkeeping.posDiscounts.repair', { count: todo.length }),
    })
    if (ok) await run(cursor, true)
  }

  function lines(o: POSDiscountOrder) {
    return (
      <ul className="space-y-0.5">
        {o.lines.map(l => (
          <li key={l.line_id}>
            {t('bookkeeping.posDiscounts.line', {
              name: l.name,
              before: money(l.total_before_minor_units, o.currency_code), after: money(l.total_after_minor_units, o.currency_code),
              taxBefore: money(l.total_tax_before_minor_units, o.currency_code), taxAfter: money(l.total_tax_after_minor_units, o.currency_code),
            })}
          </li>
        ))}
      </ul>
    )
  }

  const rows = batch ? [...batch.orders, ...batch.skipped] : []

  return (
    <section aria-labelledby="bk-pos-discounts-title" className="space-y-3" data-testid="pos-discount-repair">
      <h3 id="bk-pos-discounts-title" className="text-base font-semibold text-ink">{t('bookkeeping.posDiscounts.title')}</h3>
      <p className="text-xs text-ink-3">{t('bookkeeping.posDiscounts.hint')}</p>
      <p className="text-xs">
        <Link to={ORDERS_OFF_TOTAL_PATH} className="text-accent hover:underline">{t('bookkeeping.offTotal.link')}</Link>
      </p>
      <div className="flex gap-2">
        <button type="button" className={secondary} disabled={busy} onClick={() => run(null, false)}>
          {t('bookkeeping.posDiscounts.check')}
        </button>
        {todo.length > 0 && (
          <button type="button" className={primary} disabled={busy} onClick={repair}>
            {t('bookkeeping.posDiscounts.repair', { count: todo.length })}
          </button>
        )}
        {batch?.next_cursor && (
          <button type="button" className={secondary} disabled={busy} onClick={() => run(batch.next_cursor, false)}>
            {t('bookkeeping.posDiscounts.next')}
          </button>
        )}
      </div>
      {error && <p role="alert" className="text-xs text-danger">{error}</p>}
      {batch && (
        <p role="status" className="text-xs text-ink-3">
          {batch.applied
            ? t('bookkeeping.posDiscounts.applied', { count: batch.orders.length })
            : t('bookkeeping.posDiscounts.found', { count: batch.orders.length, checked: batch.processed })}
          {batch.skipped.length > 0 && ` ${t('bookkeeping.posDiscounts.skippedCount', { count: batch.skipped.length })}`}
        </p>
      )}
      {batch && batch.errors.length > 0 && (
        <ul role="alert" className="text-xs text-danger">{batch.errors.map(e => <li key={e}>{e}</li>)}</ul>
      )}
      {rows.length > 0 && (
        <div className="overflow-x-auto rounded-lg border border-line">
          <table className="w-full text-xs">
            <thead className="bg-sunken text-ink-4">
              <tr>
                <th className="px-2 py-1.5 text-left font-medium">{t('bookkeeping.posDiscounts.order')}</th>
                <th className="px-2 py-1.5 text-right font-medium">{t('bookkeeping.posDiscounts.total')}</th>
                <th className="px-2 py-1.5 text-right font-medium">{t('bookkeeping.posDiscounts.discount')}</th>
                <th className="px-2 py-1.5 text-right font-medium">{t('bookkeeping.posDiscounts.linesBefore')}</th>
                <th className="px-2 py-1.5 text-right font-medium">{t('bookkeeping.posDiscounts.linesAfter')}</th>
                <th className="px-2 py-1.5 text-left font-medium">{t('bookkeeping.posDiscounts.what')}</th>
              </tr>
            </thead>
            <tbody>
              {rows.map(o => (
                <tr key={o.order_id} className="border-t border-line align-top">
                  <td className="px-2 py-1.5">
                    <Link to={salesOrderPath(o.order_id)} className="text-accent hover:underline">{o.number || o.order_id}</Link>
                  </td>
                  <td className="px-2 py-1.5 text-right tabular-nums">{money(o.total_minor_units, o.currency_code)}</td>
                  <td className="px-2 py-1.5 text-right tabular-nums">{money(o.discount_total_minor_units, o.currency_code)}</td>
                  <td className="px-2 py-1.5 text-right tabular-nums">{money(o.lines_before_minor_units, o.currency_code)}</td>
                  <td className="px-2 py-1.5 text-right tabular-nums">{money(o.lines_after_minor_units, o.currency_code)}</td>
                  <td className="px-2 py-1.5">
                    <p className={o.status === 'repairable' || o.status === 'repaired' ? '' : 'text-ink-4'}>
                      {t(`bookkeeping.posDiscounts.status.${o.status}`)}
                    </p>
                    {(o.status === 'repairable' || o.status === 'repaired') && lines(o)}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {confirmDialog}
    </section>
  )
}
