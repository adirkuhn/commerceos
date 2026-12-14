import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import clsx from 'clsx'
import { Money } from '../../format/amountVisibility'
import { useDateFormat } from '../../format/DateFormatProvider'
import Pagination from '../../components/common/Pagination'
import { PAYOUTS_PER_PAGE } from '../payout'
import type { Payout, PayoutStatus } from '../courierTypes'

interface PayoutListProps {
  courierId: string
  payouts: Payout[]
  total: number
  page: number
  onPage: (page: number) => void
  canEdit: boolean
  onMarkPaid: (p: Payout) => void
}

export const payoutPath = (courierId: string, payoutId: string) =>
  `/couriers/${encodeURIComponent(courierId)}/payouts/${encodeURIComponent(payoutId)}`

// The courier's payments, newest first, a page at a time: each opens its
// own page; one still to pay can be marked paid from here.
export function PayoutList({ courierId, payouts, total, page, onPage, canEdit, onMarkPaid }: PayoutListProps) {
  const { t } = useTranslation('deliveries')
  const { formatDate } = useDateFormat()
  return (
    <section className="rounded-xl border border-line bg-raised overflow-hidden text-xs print:hidden">
      <h2 className="px-4 py-3 border-b border-line caps-label-widest text-2xs font-bold text-ink">{t('couriers.payouts.title')}</h2>
      {payouts.length === 0 && <p className="px-4 py-6 text-center text-ink-4">{t('couriers.payouts.empty')}</p>}
      <ul className="divide-y divide-line">
        {payouts.map(p => (
          <li key={p.id} data-testid="payout"
            className={clsx('flex flex-wrap items-center gap-x-3 gap-y-1 px-4 py-2.5', p.status === 'voided' && 'opacity-60')}>
            <Link to={payoutPath(courierId, p.id)} aria-label={t('couriers.payouts.view', { date: formatDate(p.created_at) })}
              className="text-accent font-medium tabular-nums hover:underline">
              {formatDate(p.created_at)}
            </Link>
            <PayoutStatusBadge status={p.status} />
            <span className="text-ink-2">{t('couriers.payouts.period', { from: formatDate(p.period_from), to: formatDate(p.period_to) })}</span>
            <span className="text-ink-3">{t('couriers.payouts.count', { count: p.deliveries })}</span>
            {p.invoice_reference && <span className="text-ink-3">{t('couriers.payouts.invoice', { ref: p.invoice_reference })}</span>}
            {p.status === 'paid' && p.paid_on && <span className="text-ink-4">{t('couriers.payouts.paidOn', { date: formatDate(p.paid_on) })}</span>}
            <Money minor={p.totals.total_minor} currency={p.currency_code} className="ml-auto tabular-nums font-semibold" />
            {canEdit && p.status === 'open' && (
              <button type="button" onClick={() => onMarkPaid(p)}
                className="px-2.5 py-1 rounded-lg bg-accent-solid hover:bg-accent-solid-hover font-semibold text-white">
                {t('couriers.payouts.markPaid')}
              </button>
            )}
          </li>
        ))}
      </ul>
      <Pagination page={page} pageSize={PAYOUTS_PER_PAGE} totalItems={total} onPageChange={onPage} />
    </section>
  )
}

const STATUS_TONE: Record<PayoutStatus, string> = {
  open: 'bg-warning/10 text-warning',
  paid: 'bg-success/10 text-success',
  voided: 'bg-fill text-ink-4',
}

export function PayoutStatusBadge({ status }: { status: PayoutStatus }) {
  const { t } = useTranslation('deliveries')
  return (
    <span data-testid="payout-status" className={clsx('px-1.5 py-0.5 rounded-sm text-2xs font-semibold', STATUS_TONE[status])}>
      {t(`couriers.payouts.status.${status}`)}
    </span>
  )
}
