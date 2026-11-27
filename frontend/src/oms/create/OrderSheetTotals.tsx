import { useTranslation } from 'react-i18next'
import { SummaryBlock } from '../../documents/DocumentBlocks'
import { TotalRow, paperInput } from '../../documents/DocumentSheet'
import { MoneyField } from './MoneyField'
import type { DraftTotals } from './orderDraft'

const AMOUNT = 'w-24 px-2 py-1 text-sm text-right tabular-nums rounded-md bg-transparent border border-transparent hover:border-line focus:border-line focus:bg-raised text-ink-2 outline-none focus:ring-1 focus:ring-focus'

// The order's summary under its lines: shipping and an extra fee typed in
// place, then the subtotal excluding VAT, VAT per rate, the total, and
// whether the prices include VAT.
export function OrderSheetTotals({ totals, currency, pricesIncludeTax, onPricesIncludeTax, shipping, feeLabel, fee, onShipping, onFeeLabel, onFee }: {
  totals: DraftTotals
  currency: string
  pricesIncludeTax: boolean
  onPricesIncludeTax: (on: boolean) => void
  shipping: number
  feeLabel: string
  fee: number
  onShipping: (minor: number) => void
  onFeeLabel: (label: string) => void
  onFee: (minor: number) => void
}) {
  const { t } = useTranslation('orders')
  return (
    <SummaryBlock currency={currency} net={totals.net} byRate={totals.byRate} gross={totals.total}
      inclusive={pricesIncludeTax} onInclusive={onPricesIncludeTax}
      testIds={{ net: 'order-subtotal', vat: 'order-tax', total: 'order-total' }}
      extra={<>
        <TotalRow label={t('form.shipping')}><MoneyField value={shipping} onChange={onShipping} label={t('form.shipping')} className={AMOUNT} /></TotalRow>
        <TotalRow label={
          <input value={feeLabel} onChange={e => onFeeLabel(e.target.value)} placeholder={t('form.feeLabelPlaceholder')} aria-label={t('form.feeLabel')} maxLength={100}
            className={paperInput} />
        }>
          <MoneyField value={fee} onChange={onFee} label={t('form.fee')} className={AMOUNT} />
        </TotalRow>
      </>}
    />
  )
}
