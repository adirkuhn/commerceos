import { ArrowLeftRight, Ban, CheckCircle } from 'lucide-react'
import clsx from 'clsx'
import { useTranslation } from 'react-i18next'
import type { PackScan, PackScanSKU, PickingSessionLineItem } from '../scanner/types'
import { packLineBreakdown } from '../scanner/packLineBreakdown'
import { ADMIN_CHANGES, PackLineChanges, nothingToPack, showsChanges } from '../scanner/PackLineChanges'
import { ProductThumb, ADMIN_THUMB } from '../pms/ProductThumb'
import { EntityHoverCard } from '../entities/EntityHoverCard'
import { SoldExpiryNote } from '../oms/SoldExpiryNote'
import { ChannelReferenceNote } from '../oms/ChannelReferenceNote'
import { usePackLineOrder, PACK_LINE_HIGHLIGHT_CLASS } from '../scanner/usePackLineOrder'
import { useFlipList } from '../fulfillment/useFlipList'

interface PackLineItemListProps {
  token: string
  // The packing session -- opening another order sorts without effects.
  sessionId: string
  lineItems: PickingSessionLineItem[]
  packedByLineItem: Map<string, number>
  // The session's scans and the SKUs they put in the box -- for what was
  // refunded or replaced on each line.
  scans?: PackScan[]
  skus?: PackScanSKU[]
  readOnly: boolean
  // Opens the line's pack/substitute/refund panel.
  onOpenLine: (lineItem: PickingSessionLineItem, packedSoFar: number) => void
}

// The order's lines with how much of each is packed; tapping one opens it.
// The line just finished sits on top, then partly packed lines, then lines
// not packed yet, then done ones (see usePackLineOrder).
export function PackLineItemList({ token, sessionId, lineItems, packedByLineItem, scans = [], skus = [], readOnly, onOpenLine }: PackLineItemListProps) {
  const { t } = useTranslation('packing')
  const { lines, highlight } = usePackLineOrder(sessionId, lineItems, packedByLineItem)
  const flipRef = useFlipList(lines.map(li => li.id))
  return (
    <div className="flex-1 overflow-y-auto p-4 space-y-2">
      {lines.map(li => {
        const packed = packedByLineItem.get(li.id) ?? 0
        const breakdown = packLineBreakdown(li, scans, skus)
        // A refunded or replaced line is handled, never "packed": no green.
        const changed = showsChanges(breakdown)
        const done = packed >= li.quantity && !changed
        const partial = (!changed && packed > 0 && packed < li.quantity) || (changed && breakdown.open > 0)
        const struck = nothingToPack(breakdown)
        const toBox = breakdown.packed + breakdown.open
        const flash = highlight.get(li.id)
        return (
          <div
            key={li.id}
            ref={flipRef(li.id)}
            data-testid="pack-line" data-line-id={li.id} data-highlight={flash}
            onClick={() => !readOnly && onOpenLine(li, packed)}
            className={clsx(
              'flex items-center gap-4 p-3 rounded-xl border transition-all',
              li.sku_id && !readOnly && 'cursor-pointer',
              done ? 'dark:bg-green-500/5 dark:border-green-500/20 border-green-200 bg-green-50' :
              partial ? 'dark:bg-amber-500/5 dark:border-amber-500/20 border-amber-200 bg-amber-50' :
              'bg-raised border-line',
              flash && PACK_LINE_HIGHLIGHT_CLASS[flash],
            )}
          >
            {done ? (
              <div className="w-10 h-10 rounded-lg bg-green-500/20 flex items-center justify-center shrink-0">
                <CheckCircle size={18} className="text-success" />
              </div>
            ) : changed && breakdown.open === 0 ? (
              <div className="w-10 h-10 rounded-lg bg-hover flex items-center justify-center shrink-0">
                {breakdown.refunded > 0 ? <Ban size={18} className="text-danger" aria-hidden /> : <ArrowLeftRight size={18} className="text-accent" aria-hidden />}
              </div>
            ) : (
              <ProductThumb token={token} productId={li.product_id} mediaId={li.featured_media_id} appearance={ADMIN_THUMB} />
            )}
            <div className="flex-1 min-w-0">
              <p className={clsx('text-sm font-medium', done ? 'dark:text-green-300 text-success' : struck ? 'text-ink-4 line-through' : 'text-ink')}><EntityHoverCard type="product" id={li.product_id}>{li.name}</EntityHoverCard></p>
              <span className="text-2xs font-mono text-ink-4">{li.sku_code}</span>
              <ChannelReferenceNote reference={li.channel_reference} />
              <SoldExpiryNote date={li.sold_expiry_date} />
              {changed && <PackLineChanges token={token} breakdown={breakdown} appearance={ADMIN_CHANGES} />}
            </div>
            {changed ? toBox > 0 && (
              <div className="text-right shrink-0">
                <p className={clsx('text-lg font-bold tabular-nums', breakdown.open > 0 ? 'text-warning' : 'text-ink-3')}>{breakdown.packed}/{toBox}</p>
                <p className="text-2xs text-ink-4">{t('line.packed')}</p>
              </div>
            ) : (
              <div className="text-right shrink-0">
                <p className={clsx('text-lg font-bold tabular-nums', done ? 'text-success' : partial ? 'text-warning' : 'text-ink')}>
                  {packed}/{li.quantity}
                </p>
                <p className="text-2xs text-ink-4">{t('line.packed')}</p>
              </div>
            )}
          </div>
        )
      })}
    </div>
  )
}
