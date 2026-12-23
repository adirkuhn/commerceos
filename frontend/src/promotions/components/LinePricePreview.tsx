import { useTranslation } from 'react-i18next'
import { AlertTriangle } from 'lucide-react'
import { Money } from '../../format/amountVisibility'
import { previewSalePrice, salePriceWarnings } from '../salePrice'
import type { PromotionType } from '../types'

interface LinePricePreviewProps {
  type: PromotionType
  // The line's discount value as typed (basis points or minor units).
  value: number
  // The SKU's regular and cost price; null when unknown.
  regular: number | null
  cost: number | null
  currency: string
}

// What a promotion line does to its SKU's price -- "11.99 → 6.00" -- with
// non-blocking warnings for a price that looks like a mistake (#285: a
// sale price typed as an amount off). Nothing until there is a value and a
// known regular price.
export function LinePricePreview({ type, value, regular, cost, currency }: LinePricePreviewProps) {
  const { t } = useTranslation('promotions')
  if (regular === null || value <= 0) return null

  const sale = previewSalePrice(regular, { discount_type: type, discount_value: value })
  const warnings = salePriceWarnings({ regular, sale, cost, amountOff: type === 'fixed_amount' ? value : undefined })

  return (
    <div className="space-y-0.5">
      <p data-testid="line-price-preview" title={t('edit.preview')} className="text-2xs text-ink-3 tabular-nums">
        <span className="sr-only">{t('edit.preview')}: </span>
        <Money minor={regular} currency={currency} /> → <Money minor={sale} currency={currency} className="font-semibold text-ink-2" />
      </p>
      {warnings.map(w => (
        <p key={w} className="flex items-center gap-1 text-2xs text-warning">
          <AlertTriangle size={11} className="shrink-0" aria-hidden /> {t(`edit.warn.${w}`)}
        </p>
      ))}
    </div>
  )
}
