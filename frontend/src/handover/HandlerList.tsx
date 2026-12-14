import { useTranslation } from 'react-i18next'
import { Bike, ChevronRight, Truck } from 'lucide-react'
import { courierIdOf, type HandoverHandler } from './handlers'
import { EntityHoverCard } from '../entities/EntityHoverCard'

interface Props {
  handlers: HandoverHandler[]
  loading: boolean
  error: string | null
  onOpen: (value: string) => void
}

// The couriers and carriers packages can be handed over to; opening one
// starts its handover desk.
export function HandlerList({ handlers, loading, error, onOpen }: Props) {
  const { t } = useTranslation(['shipping', 'common'])
  const couriers = handlers.filter(h => h.kind === 'courier')
  const carriers = handlers.filter(h => h.kind === 'carrier')
  return (
    <div className="flex-1 overflow-y-auto p-4 sm:p-6">
      <p className="text-xs text-ink-3 mb-5 max-w-prose">{t('handover.intro')}</p>
      {loading && <p className="text-2xs text-ink-4">{t('common:status.loading')}</p>}
      {error && <p role="alert" className="text-xs text-danger">{error}</p>}
      {!loading && !error && handlers.length === 0 && <p className="text-xs text-ink-3">{t('handover.noHandlers')}</p>}
      <Section title={t('handover.couriers')} handlers={couriers} icon={<Bike size={16} aria-hidden />} onOpen={onOpen} />
      <Section title={t('handover.carriers')} handlers={carriers} icon={<Truck size={16} aria-hidden />} onOpen={onOpen} />
    </div>
  )
}

function Section({ title, handlers, icon, onOpen }: { title: string; handlers: HandoverHandler[]; icon: JSX.Element; onOpen: (v: string) => void }) {
  if (handlers.length === 0) return null
  return (
    <section className="mb-6" aria-label={title}>
      <h2 className="text-2xs font-semibold uppercase tracking-wide text-ink-4 mb-2">{title}</h2>
      <ul className="grid gap-2 sm:grid-cols-2 lg:grid-cols-3">
        {handlers.map(h => (
          <li key={h.value}>
            <EntityHoverCard type="courier" id={courierIdOf(h)} block>
            <button type="button" onClick={() => onOpen(h.value)} data-testid="handover-handler"
              className="w-full min-h-11 flex items-center gap-3 px-4 py-3 rounded-lg border border-line bg-surface text-left hover:bg-raised transition-colors focus-visible:ring-2 focus-visible:ring-focus/60 outline-none">
              <span className="text-accent">{icon}</span>
              <span className="flex-1 text-sm font-semibold text-ink truncate">{h.name}</span>
              <ChevronRight size={14} className="text-ink-4" aria-hidden />
            </button>
            </EntityHoverCard>
          </li>
        ))}
      </ul>
    </section>
  )
}
