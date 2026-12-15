import { useTranslation } from 'react-i18next'
import { Snowflake } from 'lucide-react'
import clsx from 'clsx'
import { EntityHoverCard } from '../entities/EntityHoverCard'
import { EntityLink } from '../entities/EntityLink'
import { entityPath } from '../entities/entityTypes'
import { Link } from 'react-router-dom'
import { deliverySlotText } from './localDelivery'
import { stopAddress } from './deliveryDay'
import type { DeliveryStop } from './types'

// One stop on the driver's list: when, who, where, whether someone will
// be home, who drives it (courier), and what goes in the bag (cold items
// marked).
export function DeliveryStopCard({ stop, index, courier, courierId }: { stop: DeliveryStop; index: number; courier?: string; courierId?: string | null }) {
  const { t } = useTranslation('deliveries')
  const r = stop.recipient
  return (
    <li className="rounded-lg border border-line bg-raised p-4 text-xs break-inside-avoid space-y-2" data-testid="delivery-stop">
      <div className="flex items-start justify-between gap-3">
        <div className="min-w-0">
          <p className="text-sm font-semibold text-ink">
            <span className="tabular-nums text-ink-4 mr-2">{index + 1}.</span>
            {deliverySlotText(stop) || t('day.anyTime')}
          </p>
          <p className="font-semibold text-ink">{[r.name, r.company].filter(Boolean).join(' · ')}</p>
          {stopAddress(r).map(line => <p key={line} className="text-ink-2">{line}</p>)}
          {r.phone && <p className="text-ink-3">{t('day.phone')} <a href={`tel:${r.phone}`} className="text-ink">{r.phone}</a></p>}
          {courier && <p className="text-ink-3" data-testid="stop-courier">{t('day.courier')}: <span className="font-semibold text-ink-2">{courierId ? <EntityLink type="courier" id={courierId} className="hover:underline">{courier}</EntityLink> : courier}</span></p>}
        </div>
        <div className="flex flex-col items-end gap-1 shrink-0">
          <EntityHoverCard type="order" id={stop.sales_order_id}>
            <Link to={entityPath('order', stop.sales_order_id)} className="font-semibold text-accent tabular-nums" aria-label={t('day.openOrder', { number: stop.number })}>
              #{stop.number}
            </Link>
          </EntityHoverCard>
          <span className={clsx('px-1.5 py-0.5 rounded-sm text-2xs font-semibold', stop.presence_confirmed_at ? 'bg-success/10 text-success' : 'bg-warning/10 text-warning')}>
            {stop.presence_confirmed_at ? t('day.presenceConfirmed') : t('day.presenceMissing')}
          </span>
          {stop.has_cold_chain && (
            <span className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded-sm text-2xs font-semibold bg-accent/10 text-accent">
              <Snowflake size={11} aria-hidden /> {t('day.coldChainStop')}
            </span>
          )}
        </div>
      </div>
      {stop.customer_note && <p className="text-ink-2"><span className="text-ink-4">{t('day.note')}</span> {stop.customer_note}</p>}
      <ul className="border-t border-line pt-2 space-y-0.5">
        {stop.lines.map((l, i) => (
          <li key={`${l.sku_code}-${i}`} className="flex gap-2">
            <span className="tabular-nums font-semibold w-8 text-right shrink-0">{l.quantity}×</span>
            <span className="text-ink flex-1"><EntityLink type="sku" id={l.sku_id} className="hover:underline">{l.name}</EntityLink></span>
            {l.cold_chain && <span className="inline-flex items-center gap-1 text-accent font-semibold"><Snowflake size={11} aria-hidden /> {t('day.coldChain')}</span>}
          </li>
        ))}
      </ul>
    </li>
  )
}
