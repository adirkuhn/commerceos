import { useTranslation } from 'react-i18next'
import { formatRate } from '../bookkeeping/format'
import { Money } from '../format/amountVisibility'
import type { IncomingTotals } from './totals'

// A document's totals at the right: net, VAT per rate and what it comes to.
// A credit note's are as printed, positive; its total is what the supplier
// pays back, and says so.
export function TotalsList({ totals, currency, creditNote = false }: { totals: IncomingTotals; currency: string; creditNote?: boolean }) {
  const { t, i18n } = useTranslation('incoming')
  return (
    <dl className="ml-auto w-64 max-w-full text-xs space-y-1">
      <div className="flex justify-between gap-3"><dt className="text-ink-3">{t('lines.net')}</dt><dd className="tabular-nums whitespace-nowrap" data-testid="incoming-net"><Money minor={totals.net_minor} currency={currency} /></dd></div>
      {totals.by_rate.map(r => (
        <div key={`${r.rate_basis_points}:${!!r.self_assessed}`} className="flex justify-between gap-3" data-testid={r.self_assessed ? 'incoming-self-assessed' : undefined}>
          <dt className="text-ink-3 min-w-0" title={r.self_assessed ? t('lines.selfAssessedHint') : undefined}>
            {t(r.self_assessed ? 'lines.selfAssessedVat' : 'lines.vatTotal', { rate: formatRate(r.rate_basis_points, i18n.language) })}
          </dt>
          <dd className={`tabular-nums whitespace-nowrap ${r.self_assessed ? 'text-ink-3' : ''}`} data-testid={r.self_assessed ? undefined : `incoming-vat-${r.rate_basis_points}`}><Money minor={r.vat_minor} currency={currency} /></dd>
        </div>
      ))}
      <div className="flex justify-between gap-3 font-semibold border-t border-line pt-1"><dt>{t(creditNote ? 'lines.grossCredit' : 'lines.gross')}</dt><dd className="tabular-nums whitespace-nowrap" data-testid="incoming-gross"><Money minor={totals.gross_minor} currency={currency} /></dd></div>
    </dl>
  )
}
