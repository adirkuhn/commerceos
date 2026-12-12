import { useTranslation } from 'react-i18next'
import type { Courier } from '../courierTypes'
import { NO_COURIER } from './courierGroups'

// The delivery day's courier filter: '' every courier, NO_COURIER the
// stops without one, else a courier's id.
export function CourierFilter({ value, couriers, onChange }: { value: string; couriers: readonly Courier[]; onChange: (value: string) => void }) {
  const { t } = useTranslation('deliveries')
  return (
    <select
      aria-label={t('day.courier')} value={value} onChange={e => onChange(e.target.value)}
      className="h-8 px-2 text-xs font-semibold rounded-md bg-surface border border-line text-ink-2 outline-none focus-visible:ring-2 focus-visible:ring-focus/60"
    >
      <option value="">{t('day.allCouriers')}</option>
      {couriers.map(c => <option key={c.id} value={c.id}>{c.name}</option>)}
      <option value={NO_COURIER}>{t('couriers.assign.none')}</option>
    </select>
  )
}
