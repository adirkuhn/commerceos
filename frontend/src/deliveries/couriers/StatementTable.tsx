import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { EntityLink } from '../../entities/EntityLink'
import { payoutPath } from './PayoutList'
import clsx from 'clsx'
import { useMoneyFormat } from '../../format/amountVisibility'
import { useDateFormat } from '../../format/DateFormatProvider'
import { parseKm, payableIds, rateText } from '../statement'
import { apiErrorText } from '../../api/apiErrorText'
import type { StatementLine } from '../courierTypes'

const TH = 'px-3 py-2 text-left text-2xs font-semibold text-ink-4 caps-label-widest'

interface StatementTableProps {
  courierId: string
  lines: StatementLine[]
  currency: string
  selected: ReadonlySet<string>
  onSelect: (next: Set<string>) => void
  // Saves a delivery's km (null clears); rejects with the reason.
  onKm: (salesOrderId: string, km: number | null) => Promise<void>
}

// The courier's deliveries in the period: tick the unpaid ones to pay,
// type the km where the rate pays per km. A delivery on a payment links to
// it; orders and customers open their hover cards.
export function StatementTable({ courierId, lines, currency, selected, onSelect, onKm }: StatementTableProps) {
  const { t } = useTranslation('deliveries')
  const money = useMoneyFormat()
  const { formatDate } = useDateFormat()
  const payable = payableIds(lines)
  const allSelected = payable.length > 0 && payable.every(id => selected.has(id))

  const toggle = (id: string) => {
    const next = new Set(selected)
    if (next.has(id)) next.delete(id)
    else next.add(id)
    onSelect(next)
  }

  return (
    <table className="w-full text-xs">
      <thead className="border-b border-line">
        <tr>
          <th className="px-3 py-2 w-8 print:hidden">
            <input type="checkbox" aria-label={t('couriers.statement.selectAll')} checked={allSelected} disabled={payable.length === 0}
              onChange={() => onSelect(allSelected ? new Set() : new Set(payable))} />
          </th>
          <th className={TH}>{t('couriers.statement.col.day')}</th>
          <th className={TH}>{t('couriers.statement.col.order')}</th>
          <th className={TH}>{t('couriers.statement.col.recipient')}</th>
          <th className={TH}>{t('couriers.statement.col.method')}</th>
          <th className={`${TH} text-right`}>{t('couriers.statement.col.km')}</th>
          <th className={TH}>{t('couriers.statement.col.rate')}</th>
          <th className={`${TH} text-right`}>{t('couriers.statement.col.amount')}</th>
          <th className={TH}>{t('couriers.statement.col.status')}</th>
        </tr>
      </thead>
      <tbody>
        {lines.map(l => {
          const paid = Boolean(l.payout_id)
          return (
            <tr key={l.sales_order_id} className="border-b border-line/60" data-testid="statement-line">
              <td className="px-3 py-1.5 print:hidden">
                <input type="checkbox" aria-label={t('couriers.statement.select', { number: l.order_number })}
                  checked={selected.has(l.sales_order_id)} disabled={paid || l.needs_km} onChange={() => toggle(l.sales_order_id)} />
              </td>
              <td className="px-3 py-1.5 tabular-nums">{formatDate(l.delivery_date)}</td>
              <td className="px-3 py-1.5"><EntityLink type="order" id={l.sales_order_id} className="text-accent tabular-nums">#{l.order_number}</EntityLink></td>
              <td className="px-3 py-1.5 text-ink-2">
                {l.customer_id
                  ? <EntityLink type="customer" id={l.customer_id} className="text-accent">{l.recipient_name || l.customer_id}</EntityLink>
                  : l.recipient_name}
                {l.recipient_city && <span className="text-ink-4">{l.recipient_name ? ', ' : ''}{l.recipient_city}</span>}
              </td>
              <td className="px-3 py-1.5 text-ink-3">{l.shipping_method_title || l.shipping_method}</td>
              <td className="px-3 py-1.5 text-right">
                <KmInput line={l} disabled={paid} onKm={onKm} />
              </td>
              <td className="px-3 py-1.5 text-ink-3 tabular-nums">{rateText(l.rate, m => money(m, currency), 'km')}</td>
              <td className="px-3 py-1.5 text-right tabular-nums font-semibold">{money(l.amount_minor, currency)}</td>
              <td className="px-3 py-1.5">
                {paid && l.payout_id
                  ? <EntityLink type="payout" id={l.payout_id} to={payoutPath(courierId, l.payout_id)}
                    className="px-1.5 py-0.5 rounded-sm text-2xs font-semibold bg-success/10 text-success hover:underline">
                    {t('couriers.statement.onPayment')}
                  </EntityLink>
                  : <span className={clsx('px-1.5 py-0.5 rounded-sm text-2xs font-semibold', l.needs_km ? 'bg-warning/10 text-warning' : 'bg-fill text-ink-3')}>
                    {l.needs_km ? t('couriers.statement.needsKm') : t('couriers.statement.unpaid')}
                  </span>}
              </td>
            </tr>
          )
        })}
      </tbody>
    </table>
  )
}

// A delivery's km, saved when the field is left.
function KmInput({ line, disabled, onKm }: { line: StatementLine; disabled: boolean; onKm: StatementTableProps['onKm'] }) {
  const { t } = useTranslation('deliveries')
  const saved = line.distance_km != null ? String(line.distance_km) : ''
  const [text, setText] = useState(saved)
  const [error, setError] = useState('')

  async function commit() {
    if (text.trim() === saved) return
    const km = parseKm(text)
    if (km === undefined) {
      setError(t('couriers.statement.kmInvalid'))
      return
    }
    setError('')
    try {
      await onKm(line.sales_order_id, km)
    } catch (e) {
      setError(apiErrorText(e) ?? String(e))
    }
  }

  if (disabled) return <span className="tabular-nums">{saved}</span>
  return (
    <span className="inline-flex flex-col items-end">
      <input inputMode="decimal" aria-label={t('couriers.statement.kmFor', { number: line.order_number })} value={text}
        onChange={e => setText(e.target.value)} onBlur={commit} onKeyDown={e => { if (e.key === 'Enter') e.currentTarget.blur() }}
        className={clsx('w-16 px-1.5 py-0.5 text-right rounded border bg-surface tabular-nums', line.needs_km ? 'border-warning' : 'border-line')} />
      {error && <span role="alert" className="text-2xs text-danger">{error}</span>}
    </span>
  )
}
