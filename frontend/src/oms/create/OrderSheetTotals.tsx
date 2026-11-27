import { useTranslation } from 'react-i18next'
import { SheetTotals, TotalRow, paperInput } from '../../documents/DocumentSheet'
import { Money } from '../../format/amountVisibility'
import { MoneyField } from './MoneyField'
import type { DraftTotals } from './orderDraft'

const AMOUNT = 'w-24 px-2 py-1 text-sm text-right tabular-nums rounded-md bg-transparent border border-transparent hover:border-line focus:border-line focus:bg-raised text-ink-2 outline-none focus:ring-1 focus:ring-focus'

// The order's totals under its lines: subtotal, shipping and an extra fee
// typed in place, VAT and the total.
export function OrderSheetTotals({ totals, currency, pricesIncludeTax, shipping, feeLabel, fee, onShipping, onFeeLabel, onFee }: {
  totals: DraftTotals
  currency: string
  pricesIncludeTax: boolean
  shipping: number
  feeLabel: string
  fee: number
  onShipping: (minor: number) => void
  onFeeLabel: (label: string) => void
  onFee: (minor: number) => void
}) {
  const { t } = useTranslation('orders')
  return (
    <SheetTotals>
      <TotalRow label={t('form.subtotal')} testId="order-subtotal"><Money minor={totals.subtotal} currency={currency} /></TotalRow>
      <TotalRow label={t('form.shipping')}><MoneyField value={shipping} onChange={onShipping} label={t('form.shipping')} className={AMOUNT} /></TotalRow>
      <TotalRow label={
        <input value={feeLabel} onChange={e => onFeeLabel(e.target.value)} placeholder={t('form.feeLabelPlaceholder')} aria-label={t('form.feeLabel')} maxLength={100}
          className={paperInput} />
      }>
        <MoneyField value={fee} onChange={onFee} label={t('form.fee')} className={AMOUNT} />
      </TotalRow>
      <TotalRow label={pricesIncludeTax ? t('form.vatIncluded') : t('form.vatAdded')} testId="order-tax"><Money minor={totals.tax} currency={currency} /></TotalRow>
      <TotalRow label={t('form.total')} grand testId="order-total"><Money minor={totals.total} currency={currency} /></TotalRow>
    </SheetTotals>
  )
}
