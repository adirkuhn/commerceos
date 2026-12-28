import { Gift, Plus, X } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import type { PackScan, PackScanSKU } from '../scanner/types'
import { ProductThumb, ADMIN_THUMB } from '../pms/ProductThumb'
import { EntityHoverCard } from '../entities/EntityHoverCard'
import { Money } from '../format/amountVisibility'

interface Props {
  token: string
  scans: PackScan[]
  skus: PackScanSKU[]
  currency: string
  readOnly: boolean
  onRemove: (scanId: string) => void
}

// The items added to the box while packing (#335): photo, name, SKU,
// quantity and Free or the price, each removable until packing is
// finished. Renders nothing without added items.
export function PackAddedItemsList({ token, scans, skus, currency, readOnly, onRemove }: Props) {
  const { t } = useTranslation('packing')
  const added = scans.filter(s => (s.action_type === 'freebie' || s.action_type === 'new_item') && !s.shipped_without)
  if (added.length === 0) return null
  const bySKU = new Map(skus.map(s => [s.sku_id, s]))
  return (
    <section aria-label={t('added.title')} className="px-4 pb-4 space-y-2">
      <p className="text-xs font-medium text-ink-2">{t('added.title')}</p>
      <ul className="space-y-2">
        {added.map(s => {
          const sku = bySKU.get(s.sku_id)
          const name = s.reason || sku?.product_name || t('changes.extraItem')
          const free = s.action_type === 'freebie' || !s.price_minor_units
          return (
            <li key={s.id} data-testid="added-item" className="flex items-center gap-4 p-3 rounded-xl border bg-raised border-line">
              <ProductThumb token={token} productId={sku?.product_id} mediaId={sku?.featured_media_id ?? null} appearance={ADMIN_THUMB} />
              <div className="flex-1 min-w-0">
                <p className="text-sm font-medium text-ink flex items-center gap-1.5">
                  {free ? <Gift size={14} className="text-success shrink-0" aria-hidden /> : <Plus size={14} className="text-success shrink-0" aria-hidden />}
                  {sku?.product_id ? <EntityHoverCard type="product" id={sku.product_id}>{name}</EntityHoverCard> : name}
                </p>
                {sku?.sku_code && <span className="text-2xs font-mono text-ink-4">{sku.sku_code}</span>}
              </div>
              <div className="text-right shrink-0">
                <p className="text-sm font-semibold tabular-nums text-ink">{s.quantity} ×</p>
                <p className="text-2xs text-ink-4">
                  {free ? t('added.free') : <><Money minor={s.price_minor_units ?? 0} currency={currency} /> {t('changes.perUnit')}</>}
                </p>
              </div>
              {!readOnly && (
                <button type="button" aria-label={t('added.remove', { name })} title={t('added.remove', { name })} onClick={() => onRemove(s.id)}
                  className="shrink-0 w-9 h-9 flex items-center justify-center rounded-lg text-ink-4 hover:text-danger hover:bg-hover">
                  <X size={14} aria-hidden />
                </button>
              )}
            </li>
          )
        })}
      </ul>
    </section>
  )
}
