import { useTranslation } from 'react-i18next'
import { Trash2 } from 'lucide-react'
import { EntityHoverCard } from '../../entities/EntityHoverCard'
import { useDateFormat } from '../../format/DateFormatProvider'
import { ClearanceBatchSelect } from './ClearanceBatchSelect'
import { LinePricePreview } from './LinePricePreview'
import type { PromotionLine, PromotionType } from '../types'

// A line being edited: a saved line, or one just added from a SKU (which
// carries the SKU's prices for the preview).
export interface DraftLine extends PromotionLine {
  product_name: string
}

interface PromotionLineRowProps {
  token: string
  line: DraftLine
  // The promotion's type -- every line is saved with it.
  type: PromotionType
  // The id of the hint describing what the value means for this type.
  hintId: string
  inputClass: string
  onValueChange: (value: string) => void
  onBatchChange: (batchId: string | null) => void
  onRemove: () => void
}

export function PromotionLineRow({ token, line: l, type, hintId, inputClass, onValueChange, onBatchChange, onRemove }: PromotionLineRowProps) {
  const { t } = useTranslation('promotions')
  const { formatDate } = useDateFormat()

  return (
    <div className="py-2 space-y-1">
      <div className="flex flex-wrap sm:flex-nowrap items-center gap-3">
        <div className="flex-1 min-w-0">
          {/* Card only: a link would leave the unsaved form. */}
          <p className="text-xs text-ink truncate"><EntityHoverCard type="sku" id={l.sku_id}>{l.product_name || l.sku_code}</EntityHoverCard></p>
          <p className="text-2xs font-mono text-ink-4">{l.sku_code}</p>
          {l.finished_at && (
            <p className="text-2xs text-ink-4">{t('edit.batchFinished', { date: formatDate(l.finished_at) })}</p>
          )}
        </div>
        <div className="w-56">
          <ClearanceBatchSelect token={token} skuId={l.sku_id} value={l.batch_id ?? null} onChange={onBatchChange} />
        </div>
        <div className="w-28">
          <label htmlFor={`discount-${l.sku_id}`} className="sr-only">{t('edit.discountValue')}</label>
          <input
            id={`discount-${l.sku_id}`} aria-describedby={hintId}
            type="number" min="0" value={l.discount_value === 0 ? '' : l.discount_value}
            onChange={e => onValueChange(e.target.value)}
            placeholder={type === 'percentage' ? t('edit.bps') : t('edit.minorUnits')}
            className={inputClass}
          />
        </div>
        <button aria-label={t('edit.remove')}
          type="button" onClick={onRemove}
          className="w-6 h-6 flex items-center justify-center rounded hover:bg-hover transition-colors shrink-0"
          title={t('edit.remove')}
        >
          <Trash2 size={12} className="text-ink-3 hover:text-danger" />
        </button>
      </div>
      <LinePricePreview
        type={type} value={l.discount_value}
        regular={l.regular_price_minor_units ?? null} cost={l.cost_price_minor_units ?? null} currency={l.currency_code ?? ''}
      />
    </div>
  )
}
