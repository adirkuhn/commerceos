import { useTranslation } from 'react-i18next'
import { Money } from '../format/amountVisibility'
import { formatRate } from '../bookkeeping/format'
import type { Totals } from './types'

// Subtotal, VAT per rate and the total, right-aligned under the lines.
export function InvoiceTotals({ totals, currency }: { totals: Totals; currency: string }) {
  const { t, i18n } = useTranslation('invoices')
  return (
    <dl className="ml-auto w-full max-w-xs space-y-1 text-sm">
      <div className="flex justify-between text-ink-2">
        <dt>{t('totals.net')}</dt>
        <dd className="tabular-nums"><Money minor={totals.net_minor} currency={currency} /></dd>
      </div>
      {totals.by_rate.map(r => (
        <div key={r.rate_basis_points} className="flex justify-between text-ink-3">
          <dt>{t('totals.vat', { rate: formatRate(r.rate_basis_points, i18n.language) })}</dt>
          <dd className="tabular-nums"><Money minor={r.vat_minor} currency={currency} /></dd>
        </div>
      ))}
      <div className="flex justify-between border-t border-line pt-1.5 font-semibold text-ink">
        <dt>{t('totals.gross')}</dt>
        <dd className="tabular-nums"><Money minor={totals.gross_minor} currency={currency} /></dd>
      </div>
    </dl>
  )
}
