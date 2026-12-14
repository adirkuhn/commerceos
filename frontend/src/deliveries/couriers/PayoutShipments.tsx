import { useTranslation } from 'react-i18next'
import { useMoneyFormat } from '../../format/amountVisibility'
import { useDateFormat } from '../../format/DateFormatProvider'
import { EntityLink } from '../../entities/EntityLink'
import { rateText } from '../statement'
import type { PayoutLine } from '../courierTypes'

const TH = 'px-3 py-2 text-left text-2xs font-semibold text-ink-4 caps-label-widest'
const TD = 'px-3 py-1.5'

// The shipments a payment pays: the order and its customer open their
// hover cards and pages; a guest order shows the recipient's name only.
export function PayoutShipments({ lines, currency }: { lines: PayoutLine[]; currency: string }) {
  const { t } = useTranslation('deliveries')
  const money = useMoneyFormat()
  const { formatDate } = useDateFormat()
  const col = (c: 'day' | 'order' | 'customer' | 'city' | 'method' | 'km' | 'rate' | 'amount') => t(`couriers.payout.col.${c}`)
  return (
    <table className="w-full text-xs">
      <thead className="border-b border-line">
        <tr>
          <th className={TH}>{col('day')}</th>
          <th className={TH}>{col('order')}</th>
          <th className={TH}>{col('customer')}</th>
          <th className={TH}>{col('city')}</th>
          <th className={TH}>{col('method')}</th>
          <th className={`${TH} text-right`}>{col('km')}</th>
          <th className={TH}>{col('rate')}</th>
          <th className={`${TH} text-right`}>{col('amount')}</th>
        </tr>
      </thead>
      <tbody>
        {lines.map(l => (
          <tr key={l.sales_order_id} className="border-b border-line/60 last:border-b-0" data-testid="payout-line">
            <td className={`${TD} tabular-nums`}>{formatDate(l.delivery_date)}</td>
            <td className={TD}><EntityLink type="order" id={l.sales_order_id} className="text-accent tabular-nums hover:underline">#{l.order_number}</EntityLink></td>
            <td className={`${TD} text-ink-2`}>
              {l.customer_id
                ? <EntityLink type="customer" id={l.customer_id} className="text-accent hover:underline">{l.recipient_name || l.customer_id}</EntityLink>
                : l.recipient_name}
            </td>
            <td className={`${TD} text-ink-3`}>{l.recipient_city}</td>
            <td className={`${TD} text-ink-3`}>{l.shipping_method_title || l.shipping_method}</td>
            <td className={`${TD} text-right tabular-nums`}>{l.distance_km ?? ''}</td>
            <td className={`${TD} text-ink-3 tabular-nums`}>{rateText(l.rate, m => money(m, currency), 'km')}</td>
            <td className={`${TD} text-right tabular-nums font-semibold`}>{money(l.amount_minor, currency)}</td>
          </tr>
        ))}
      </tbody>
    </table>
  )
}
