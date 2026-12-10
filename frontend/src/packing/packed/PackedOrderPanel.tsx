import { useEffect } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import { ExternalLink, Home, Tag, TriangleAlert } from 'lucide-react'
import type { PackedOrder } from '../../oms/types'
import { orderNumber } from '../orderDisplay'
import { customerName } from '../../oms/salesOrderDisplay'
import { useDateFormat } from '../../format/DateFormatProvider'
import { useSalesOrderDetail } from '../../oms/hooks/useSalesOrderDetail'
import { useShippingLabel } from '../useShippingLabel'
import { ShippingLabelFlow } from '../ShippingLabelFlow'
import { ownDeliveryText } from '../../deliveries/localDelivery'
import { packedLabelText } from './packedLabel'

const BUTTON = 'px-3 py-1.5 rounded-lg text-xs font-semibold'

interface Props {
  token: string
  entry: PackedOrder
  nameFor: (userId: string) => string
  onError: (message: string) => void
  // A label was made: the list reads again.
  onLabelMade: () => void
}

// One packed order on the Packed tab: when and by whom, its label (print
// it, or make one through the usual label flow), and its items.
export function PackedOrderPanel({ token, entry, nameFor, onError, onLabelMade }: Props) {
  const { t, i18n } = useTranslation(['packing', 'common'])
  const dates = useDateFormat()
  const o = entry.sales_order
  const label = useShippingLabel({ token, activeOrder: o, beforeCreate: async () => true, onError })
  const { detail } = useSalesOrderDetail(token, o.id)
  const items = (detail?.line_items ?? []).filter(li => li.quantity > 0)

  useEffect(() => {
    if (label.createdShipmentId) onLabelMade()
  }, [label.createdShipmentId, onLabelMade])

  return (
    <div className="flex-1 overflow-y-auto p-6">
      <div className="max-w-xl space-y-5">
        <div className="flex items-start justify-between gap-3">
          <div>
            <h2 className="text-base font-semibold text-ink tabular-nums">#{orderNumber(o)}</h2>
            <p className="text-xs text-ink-3">{customerName(o)}</p>
            <p className="mt-1 text-2xs text-ink-4">{t('packed.packedAt', { time: dates.formatDateTime(entry.packed_at), name: nameFor(entry.packed_by) })}</p>
          </div>
          <Link to={`/sales-orders/${encodeURIComponent(o.id)}`} className="flex items-center gap-1 text-xs font-semibold text-accent hover:underline">
            {t('packed.openOrder')} <ExternalLink size={12} aria-hidden />
          </Link>
        </div>

        <section className="rounded-xl border border-line bg-raised px-4 py-3" aria-label={t('packed.label')}>
          {entry.label && (
            <div className="flex flex-wrap items-center gap-3">
              <Tag size={14} className="text-success" aria-hidden />
              <span className="flex-1 text-sm font-medium text-ink">{packedLabelText(entry.label)}</span>
              {entry.label.tracking_url && <a href={entry.label.tracking_url} target="_blank" rel="noreferrer" className="text-xs text-accent hover:underline">{t('packed.track')}</a>}
              <button type="button" onClick={() => label.openLabel(entry.label!.shipment_id)} className={`${BUTTON} bg-fill text-ink-2 hover:bg-hover`}>{t('packed.printLabel')}</button>
            </div>
          )}
          {!entry.label && label.ownDelivery && (
            <p className="flex items-center gap-2 text-sm text-ink-2">
              <Home size={14} className="text-ink-3" aria-hidden />
              {o.local_delivery ? ownDeliveryText(o.local_delivery, i18n.language) : t('packed.ownDelivery')}
            </p>
          )}
          {!entry.label && !label.ownDelivery && (
            <div className="flex flex-wrap items-center gap-3">
              <TriangleAlert size={14} className="text-warning" aria-hidden />
              <span className="flex-1 text-sm text-ink-2">{t('packed.noLabel')}</span>
              {label.shippingConnection && (
                <button type="button" onClick={label.createLabel} className={`${BUTTON} bg-accent-solid text-white hover:bg-accent-solid-hover`}>{t('packed.createLabel')}</button>
              )}
            </div>
          )}
        </section>

        {items.length > 0 && (
          <ul aria-label={t('packed.items')} className="rounded-xl border border-line bg-raised divide-y divide-line">
            {items.map(li => (
              <li key={li.id} className="flex items-center justify-between gap-3 px-4 py-2 text-xs">
                <span className="text-ink">{li.name}</span>
                <span className="text-ink-3 tabular-nums">× {li.quantity}</span>
              </li>
            ))}
          </ul>
        )}
      </div>
      <ShippingLabelFlow token={token} activeOrder={o} label={label} />
    </div>
  )
}
