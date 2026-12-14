import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import { EntityHoverCard } from '../../entities/EntityHoverCard'
import clsx from 'clsx'
import { Building2, ChevronRight, Plus, User } from 'lucide-react'
import { useMoneyFormat } from '../../format/amountVisibility'
import { rateText } from '../statement'
import { HEADER_PRIMARY, PageHeader } from '../../components/common/PageHeader'
import type { Courier } from '../courierTypes'

// Every courier with how to reach them, their default rate and whether
// they take orders; owners and admins add new ones.
export function CourierList({ couriers, loading, error, canEdit }: { couriers: Courier[]; loading: boolean; error: string | null; canEdit: boolean }) {
  const { t } = useTranslation('deliveries')
  return (
    <div className="flex flex-col h-full">
      <PageHeader
        title={t('couriers.title')}
        subtitle={<>{!loading && <><span className="font-semibold text-ink-3">{t('couriers.count', { count: couriers.length })}</span> · </>}{t('couriers.listText')}</>}
        actions={canEdit && (
          <Link to="/couriers/new" className={HEADER_PRIMARY}><Plus size={13} /> {t('couriers.new')}</Link>
        )}
      />
      <div className="flex-1 overflow-y-auto">
        <div className="max-w-3xl mx-auto p-6 space-y-3">
          {error && <p role="alert" className="text-xs text-danger bg-danger/10 rounded-lg px-3 py-2">{error}</p>}
          {!loading && !error && couriers.length === 0 && (
            <p className="rounded-xl border border-dashed border-line px-4 py-8 text-center text-xs text-ink-4">{t('couriers.empty')}</p>
          )}
          {couriers.length > 0 && (
            <ul className="divide-y divide-line rounded-xl border border-line bg-raised overflow-hidden">
              {couriers.map(c => <CourierRow key={c.id} courier={c} />)}
            </ul>
          )}
        </div>
      </div>
    </div>
  )
}

function CourierRow({ courier: c }: { courier: Courier }) {
  const { t } = useTranslation('deliveries')
  const money = useMoneyFormat()
  const Icon = c.kind === 'company' ? Building2 : User
  const contact = [t(`couriers.${c.kind}`), c.email, c.phone].filter(Boolean).join(' · ')
  return (
    <li>
      <EntityHoverCard type="courier" id={c.id} block>
      <Link to={`/couriers/${encodeURIComponent(c.id)}`} aria-label={t('couriers.open', { name: c.name })}
        className={clsx('flex items-center gap-3 px-4 py-3 hover:bg-hover/60 transition-colors', !c.active && 'opacity-70')}>
        <span className="flex h-9 w-9 shrink-0 items-center justify-center rounded-full bg-fill text-ink-3"><Icon size={16} /></span>
        <span className="min-w-0 flex-1">
          <span className="block truncate text-sm font-semibold text-ink">{c.name}</span>
          <span className="block truncate text-2xs text-ink-4">{contact}</span>
        </span>
        <span className="text-right">
          <span className="block text-xs font-semibold text-ink-2 tabular-nums">{rateText(c.default_rate, m => money(m, c.currency_code), 'km')}</span>
          {c.method_rates.length > 0 && <span className="block text-2xs text-ink-4">{t('couriers.methodRates', { count: c.method_rates.length })}</span>}
        </span>
        <span className={clsx('shrink-0 px-2 py-0.5 rounded-full text-2xs font-semibold', c.active ? 'bg-success/10 text-success' : 'bg-fill text-ink-4')}>
          {c.active ? t('couriers.active') : t('couriers.archived')}
        </span>
        <ChevronRight size={14} className="shrink-0 text-ink-4" />
      </Link>
      </EntityHoverCard>
    </li>
  )
}
