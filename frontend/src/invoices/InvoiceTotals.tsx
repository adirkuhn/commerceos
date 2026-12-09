import { useTranslation } from 'react-i18next'
import { Money } from '../format/amountVisibility'
import { formatRate } from '../bookkeeping/format'
import { SheetTotals, TotalRow } from '../documents/DocumentSheet'
import type { Totals } from './types'

// Subtotal, VAT per rate and the total on its band, under the lines.
export function InvoiceTotals({ totals, currency }: { totals: Totals; currency: string }) {
  const { t, i18n } = useTranslation('invoices')
  return (
    <SheetTotals>
      <TotalRow label={t('totals.net')}><Money minor={totals.net_minor} currency={currency} /></TotalRow>
      {totals.by_rate.map(r => (
        <TotalRow key={r.rate_basis_points} label={t('totals.vat', { rate: formatRate(r.rate_basis_points, i18n.language) })}>
          <Money minor={r.vat_minor} currency={currency} />
        </TotalRow>
      ))}
      <TotalRow label={t('totals.gross')} grand><Money minor={totals.gross_minor} currency={currency} /></TotalRow>
    </SheetTotals>
  )
}
