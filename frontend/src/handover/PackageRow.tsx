import type { ReactNode } from 'react'
import { EntityHoverCard } from '../entities/EntityHoverCard'
import { shipmentCarrierLabel } from '../shipping/carrierLabel'
import type { HandoverPackage } from './types'

// One package: order number, recipient, where to, label barcode and
// carrier; action at the end. The order number and the label show the
// order's and the shipment's cards (no links: the desk is a scanning flow).
export function PackageRow({ p, meta, action }: { p: HandoverPackage; meta?: string; action: ReactNode }) {
  return (
    <li className="flex items-center gap-3 px-4 py-2.5 border-b border-line last:border-b-0" data-testid="handover-package">
      <div className="min-w-0 flex-1">
        <p className="flex items-center justify-between gap-2">
          <span className="text-xs font-semibold text-ink tabular-nums truncate"><EntityHoverCard type="order" id={p.sales_order_id}>#{p.order_number}</EntityHoverCard></span>
          {meta && <span className="text-2xs text-ink-4 tabular-nums shrink-0">{meta}</span>}
        </p>
        <p className="text-2xs text-ink-3 truncate">{[p.recipient_name, [p.postal_code, p.city].filter(Boolean).join(' ')].filter(Boolean).join(' · ')}</p>
        <p className="text-2xs text-ink-4 font-mono truncate">
          <EntityHoverCard type="shipment" id={p.shipment_id}>{[shipmentCarrierLabel(p.carrier), p.barcode].filter(Boolean).join(' · ')}</EntityHoverCard>
        </p>
      </div>
      {action}
    </li>
  )
}
