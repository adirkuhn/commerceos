import { useTranslation } from 'react-i18next'
import clsx from 'clsx'
import { useMoneyFormat } from '../../format/amountVisibility'
import { useDateFormat } from '../../format/DateFormatProvider'
import type { Payout } from '../courierTypes'

// The courier's payouts, newest first; an owner or admin can void one so
// its deliveries can be paid again.
export function PayoutList({ payouts, canEdit, onVoid }: { payouts: Payout[]; canEdit: boolean; onVoid: (p: Payout) => void }) {
  const { t } = useTranslation('deliveries')
  const money = useMoneyFormat()
  const { formatDate, formatDateTime } = useDateFormat()
  return (
    <section className="rounded-xl border border-line bg-raised px-4 py-3 text-xs space-y-2 print:hidden">
      <h3 className="caps-label-widest text-2xs font-bold text-ink">{t('couriers.payouts.title')}</h3>
      {payouts.length === 0 && <p className="text-ink-4">{t('couriers.payouts.empty')}</p>}
      <ul className="divide-y divide-line">
        {payouts.map(p => (
          <li key={p.id} className={clsx('flex items-center gap-3 py-2', p.status === 'voided' && 'opacity-60')} data-testid="payout">
            <span className="tabular-nums text-ink-3">{formatDateTime(p.paid_at)}</span>
            <span className="text-ink-2">{t('couriers.payouts.period', { from: formatDate(p.period_from), to: formatDate(p.period_to) })}</span>
            {p.invoice_reference && <span className="text-ink-3">{t('couriers.payouts.invoice', { ref: p.invoice_reference })}</span>}
            <span className="ml-auto tabular-nums font-semibold">{money(p.totals.total_minor, p.currency_code)}</span>
            {p.status === 'voided'
              ? <span className="px-1.5 py-0.5 rounded-sm bg-fill text-2xs font-semibold text-ink-4">{t('couriers.payouts.voided')}</span>
              : canEdit && <button type="button" onClick={() => onVoid(p)} className="px-2 py-1 rounded text-danger hover:bg-danger/10">{t('couriers.payouts.void')}</button>}
          </li>
        ))}
      </ul>
    </section>
  )
}
