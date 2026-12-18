import { useTranslation } from 'react-i18next'
import clsx from 'clsx'
import { CheckCircle2, Package, Snowflake, type LucideIcon } from 'lucide-react'
import { queueTabs, type QueueTab, type QueueViewState } from './useQueueView'
import type { QueueTabCounts } from '../types'

const ICONS: Record<QueueTab, LucideIcon> = { all: Package, regular: Package, frozen: Snowflake, packed: CheckCircle2 }

// The tabs above a picking or packing queue; nothing when there is only
// one. counts: the regular / frozen tabs' orders, from the server.
export function QueueViewTabs({ state, counts }: { state: QueueViewState; counts?: QueueTabCounts | null }) {
  const { t } = useTranslation('orders')
  const tabs = queueTabs(state)
  if (tabs.length < 2) return null
  return (
    <div role="tablist" aria-label={t('queueView.label')} className="flex gap-1 px-3 pt-2 border-b border-line">
      {tabs.map(id => {
        const Icon = ICONS[id]
        return (
          <button key={id} type="button" role="tab" aria-selected={state.tab === id} onClick={() => state.setTab(id)}
            className={clsx('flex flex-1 items-center justify-center gap-1.5 px-2 py-1.5 -mb-px border-b-2 text-xs font-semibold transition-colors',
              state.tab === id ? 'border-accent text-ink' : 'border-transparent text-ink-4 hover:text-ink-2')}>
            <Icon size={12} aria-hidden /> {t(`queueView.${id}`)}
            {counts && (id === 'regular' || id === 'frozen') && <span className="font-medium text-ink-4 tabular-nums">{counts[id]}</span>}
          </button>
        )
      })}
    </div>
  )
}
