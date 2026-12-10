import { useTranslation } from 'react-i18next'
import clsx from 'clsx'
import { Package, Snowflake } from 'lucide-react'
import type { QueueViewState } from './useQueueView'

// Regular / Frozen tabs above a picking or packing queue; nothing while
// the queue isn't split.
export function QueueViewTabs({ state }: { state: QueueViewState }) {
  const { t } = useTranslation('orders')
  if (!state.split) return null
  const tabs = [
    { id: 'regular' as const, label: t('queueView.regular'), Icon: Package },
    { id: 'frozen' as const, label: t('queueView.frozen'), Icon: Snowflake },
  ]
  return (
    <div role="tablist" aria-label={t('queueView.label')} className="flex gap-1 px-3 pt-2 border-b border-line">
      {tabs.map(({ id, label, Icon }) => (
        <button key={id} type="button" role="tab" aria-selected={state.view === id} onClick={() => state.setView(id)}
          className={clsx('flex flex-1 items-center justify-center gap-1.5 px-2 py-1.5 -mb-px border-b-2 text-xs font-semibold transition-colors',
            state.view === id ? 'border-accent text-ink' : 'border-transparent text-ink-4 hover:text-ink-2')}>
          <Icon size={12} aria-hidden /> {label}
        </button>
      ))}
    </div>
  )
}
