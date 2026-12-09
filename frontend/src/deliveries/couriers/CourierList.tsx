import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import { Plus } from 'lucide-react'
import { useMoneyFormat } from '../../format/amountVisibility'
import { rateText } from '../statement'
import type { Courier } from '../courierTypes'

// Every courier with its default rate; owners and admins add new ones.
export function CourierList({ couriers, loading, error, canEdit }: { couriers: Courier[]; loading: boolean; error: string | null; canEdit: boolean }) {
  const { t } = useTranslation('deliveries')
  const money = useMoneyFormat()
  return (
    <div className="p-5 space-y-4 max-w-3xl">
      <div className="flex items-center justify-between">
        <h2 className="text-base font-semibold text-ink">{t('couriers.title')}</h2>
        {canEdit && (
          <Link to="/couriers/new" className="flex items-center gap-1.5 h-8 px-3 rounded-md bg-accent-solid hover:bg-accent-solid-hover text-xs font-semibold text-white">
            <Plus size={13} /> {t('couriers.new')}
          </Link>
        )}
      </div>
      {error && <p role="alert" className="text-xs text-danger">{error}</p>}
      {!loading && !error && couriers.length === 0 && <p className="text-xs text-ink-4">{t('couriers.empty')}</p>}
      <ul className="divide-y divide-line rounded-lg border border-line bg-raised">
        {couriers.map(c => (
          <li key={c.id}>
            <Link to={`/couriers/${encodeURIComponent(c.id)}`} aria-label={t('couriers.open', { name: c.name })} className="flex items-center gap-3 px-4 py-3 text-xs hover:bg-hover/60">
              <span className="font-semibold text-ink flex-1">{c.name}</span>
              <span className="text-ink-4">{t(`couriers.${c.kind}`)}</span>
              <span className="text-ink-3 tabular-nums">{rateText(c.default_rate, m => money(m, c.currency_code), 'km')}</span>
              {!c.active && <span className="px-1.5 py-0.5 rounded-sm bg-fill text-2xs font-semibold text-ink-4">{t('couriers.archived')}</span>}
            </Link>
          </li>
        ))}
      </ul>
    </div>
  )
}
