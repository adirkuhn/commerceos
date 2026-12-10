import { useModules } from '../../modules/ModulesProvider'
import { useQueryString } from '../../routing/useQueryState'
import type { QueueView } from './queueView'

export interface QueueViewState {
  view: QueueView
  // False while the shop has no Deliveries module (no cold chain): the
  // queue is shown whole and there are no tabs.
  split: boolean
  setView: (view: 'regular' | 'frozen') => void
}

// The whole queue, no tabs (a queue shown outside a split page).
export const WHOLE_QUEUE: QueueViewState = { view: 'all', split: false, setView: () => {} }

// Which queue view the picking/packing page shows: ?queue=frozen, else
// regular -- in the URL so refresh and Back keep the tab.
export function useQueueView(): QueueViewState {
  const split = useModules().isOn('deliveries')
  const [param, setParam] = useQueryString('queue', { history: 'push' })
  const view: QueueView = !split ? 'all' : param === 'frozen' ? 'frozen' : 'regular'
  return { view, split, setView: v => setParam(v === 'frozen' ? 'frozen' : null) }
}
