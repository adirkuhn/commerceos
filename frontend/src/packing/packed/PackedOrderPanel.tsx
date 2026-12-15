import { useEffect } from 'react'
import { useTranslation } from 'react-i18next'
import clsx from 'clsx'
import { Check, ExternalLink, Home, Tag, TriangleAlert } from 'lucide-react'
import type { PackedOrder } from '../../oms/types'
import { OrderCustomerLink } from '../../oms/OrderCards'
import { orderNumber } from '../orderDisplay'
import { EntityLink } from '../../entities/EntityLink'
import { useDateFormat } from '../../format/DateFormatProvider'
import { usePackedSession } from './usePackedSession'
import { useShippingLabel } from '../useShippingLabel'
import { ShippingLabelFlow } from '../ShippingLabelFlow'
import { ownDeliveryText } from '../../deliveries/localDelivery'
import { packedLabelText } from './packedLabel'
import { useDeleteLabel } from '../../shipping/useDeleteLabel'
import { DeleteLabelButton, DeleteLabelOutcome } from '../DeleteLabelButton'
import { EntityHoverCard } from '../../entities/EntityHoverCard'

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
// it, or make one through the usual label flow), what packing scanned per
// line, and what it changed.
export function PackedOrderPanel({ token, entry, nameFor, onError, onLabelMade }: Props) {
  const { t, i18n } = useTranslation(['packing', 'common'])
  const dates = useDateFormat()
  const o = entry.sales_order
  const label = useShippingLabel({ token, activeOrder: o, beforeCreate: async () => true, onError })
  const { scans, error: scansError } = usePackedSession(token, entry.packing_session_id)
  const deleteLabel = useDeleteLabel({ token, onDeleted: () => { label.clear(); onLabelMade() } })

  useEffect(() => {
    if (label.createdShipmentId) onLabelMade()
  }, [label.createdShipmentId, onLabelMade])

  return (
    <div className="flex-1 overflow-y-auto p-6">
      <div className="max-w-xl space-y-5">
        <div className="flex items-start justify-between gap-3">
          <div>
            <h2 className="text-base font-semibold text-ink tabular-nums">#{orderNumber(o)}</h2>
            <p className="text-xs text-ink-3"><OrderCustomerLink order={o} className="hover:underline" /></p>
            <p className="mt-1 text-2xs text-ink-4"><EntityHoverCard type="user" id={entry.packed_by}>
              {t('packed.packedAt', { time: dates.formatDateTime(entry.packed_at), name: nameFor(entry.packed_by) })}
            </EntityHoverCard></p>
          </div>
          <EntityLink type="order" id={o.id} className="flex items-center gap-1 text-xs font-semibold text-accent hover:underline">
            {t('packed.openOrder')} <ExternalLink size={12} aria-hidden />
          </EntityLink>
        </div>

        <section className="rounded-xl border border-line bg-raised px-4 py-3" aria-label={t('packed.label')}>
          {entry.label && (
            <div className="flex flex-wrap items-center gap-3">
              <Tag size={14} className="text-success" aria-hidden />
              <span className="flex-1 text-sm font-medium text-ink"><EntityLink type="shipment" id={entry.label.shipment_id} className="hover:underline">{packedLabelText(entry.label)}</EntityLink></span>
              {entry.label.tracking_url && <a href={entry.label.tracking_url} target="_blank" rel="noreferrer" className="text-xs text-accent hover:underline">{t('packed.track')}</a>}
              <button type="button" onClick={() => label.openLabel(entry.label!.shipment_id)} className={`${BUTTON} bg-fill text-ink-2 hover:bg-hover`}>{t('packed.printLabel')}</button>
              <DeleteLabelButton busy={deleteLabel.deleting} className={`${BUTTON} bg-fill text-danger hover:bg-hover`}
                onClick={() => void deleteLabel.deleteLabel({ id: entry.label!.shipment_id, carrier: entry.label!.carrier })} />
            </div>
          )}
          <div className="mt-2 empty:hidden"><DeleteLabelOutcome outcome={deleteLabel.outcome} error={deleteLabel.error} /></div>
          {!entry.label && (
            <div className="flex flex-wrap items-center gap-3">
              {label.ownDelivery
                ? <Home size={14} className="text-ink-3" aria-hidden />
                : <TriangleAlert size={14} className="text-warning" aria-hidden />}
              <span className="flex-1 text-sm text-ink-2">
                {label.ownDelivery
                  ? (o.local_delivery ? ownDeliveryText(o.local_delivery, i18n.language) : t('packed.ownDelivery'))
                  : t('packed.noLabel')}
              </span>
              {label.canCreateLabel && (
                <button type="button" onClick={label.createLabel} className={`${BUTTON} bg-accent-solid text-white hover:bg-accent-solid-hover`}>{t('packed.createLabel')}</button>
              )}
            </div>
          )}
        </section>

        {scansError && <p role="alert" className="text-xs text-danger">{scansError}</p>}
        {scans && scans.lines.length > 0 && (
          <section aria-label={t('packed.items')}>
            <h3 className="caps-label-widest text-2xs font-bold text-ink-3 mb-2">{t('packed.items')}</h3>
            <ul className="rounded-xl border border-line bg-raised divide-y divide-line">
              {scans.lines.map(line => {
                const done = line.scanned >= line.ordered
                return (
                  <li key={line.id} data-testid="packed-line" className="flex items-center justify-between gap-3 px-4 py-2 text-xs">
                    <span className="text-ink">{line.name}</span>
                    <span className={clsx('flex items-center gap-1 tabular-nums', done ? 'text-success' : 'text-warning')}>
                      {done ? <Check size={12} aria-hidden /> : <TriangleAlert size={12} aria-hidden />}
                      {t('packed.scanned', { scanned: line.scanned, ordered: line.ordered })}
                    </span>
                  </li>
                )
              })}
            </ul>
          </section>
        )}
        {scans && scans.changes.length > 0 && (
          <section aria-label={t('packed.changes')}>
            <h3 className="caps-label-widest text-2xs font-bold text-ink-3 mb-2">{t('packed.changes')}</h3>
            <ul className="rounded-xl border border-line bg-raised divide-y divide-line">
              {scans.changes.map(c => (
                <li key={c.id} className="flex items-center justify-between gap-3 px-4 py-2 text-xs">
                  <span className="text-ink">
                    <span className="font-semibold">{t(`packed.change.${c.action}`)}</span>
                    {[c.lineName, c.reason].filter(Boolean).map(text => <span key={text} className="text-ink-3"> · {text}</span>)}
                  </span>
                  <span className="text-ink-3 tabular-nums">× {c.quantity}</span>
                </li>
              ))}
            </ul>
          </section>
        )}
      </div>
      <ShippingLabelFlow token={token} activeOrder={o} label={label} />
      {deleteLabel.confirmDialog}
    </div>
  )
}
