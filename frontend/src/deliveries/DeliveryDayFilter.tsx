import { useTranslation } from 'react-i18next'
import { X } from 'lucide-react'

// The orders list's delivery-day filter: one booked delivery day
// ("YYYY-MM-DD"), or "" for any.
export function DeliveryDayFilter({ day, onChange }: { day: string; onChange: (day: string) => void }) {
  const { t } = useTranslation('deliveries')
  return (
    <label className="flex flex-col gap-1">
      <span aria-hidden className="caps-label-widest text-2xs font-semibold text-ink-4">{t('filter.deliveryDay')}</span>
      <span className="flex items-center gap-1">
        <input
          type="date" aria-label={t('filter.deliveryDay')} value={day}
          onChange={e => onChange(e.target.value)}
          className="h-7 px-2 text-xs font-semibold rounded-md bg-surface border border-line text-ink-2 outline-none focus-visible:ring-2 focus-visible:ring-focus/60"
        />
        {day && (
          <button type="button" onClick={() => onChange('')} aria-label={t('filter.clear')} title={t('filter.clear')} className="p-1 rounded text-ink-4 hover:text-ink">
            <X size={12} />
          </button>
        )}
      </span>
    </label>
  )
}
