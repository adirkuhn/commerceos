import { useModules } from '../../modules/ModulesProvider'
import { useQueryString } from '../../routing/useQueryState'
import type { QueueView } from './queueView'

// The tabs above a picking/packing queue: regular/frozen while the shop
// has Deliveries (cold chain), else the whole queue ('all'); packed is the
// packing page's list of orders already packed.
export type QueueTab = 'all' | 'regular' | 'frozen' | 'packed'

export interface QueueViewState {
  tab: QueueTab
  // What the queue endpoint is asked for ('all' on the packed tab).
  view: QueueView
  // Regular/frozen split on (Deliveries on).
  split: boolean
  // The packed tab is offered.
  withPacked: boolean
  setTab: (tab: QueueTab) => void
}

// The whole queue, no tabs (a queue shown outside a split page).
export const WHOLE_QUEUE: QueueViewState = { tab: 'all', view: 'all', split: false, withPacked: false, setTab: () => {} }

// The tabs offered, in order.
export function queueTabs(state: Pick<QueueViewState, 'split' | 'withPacked'>): QueueTab[] {
  const queue: QueueTab[] = state.split ? ['regular', 'frozen'] : ['all']
  return state.withPacked ? [...queue, 'packed'] : queue
}

// Which tab the picking/packing page shows: ?queue=frozen|packed, else the
// queue itself -- in the URL so refresh and Back keep the tab.
export function useQueueView({ withPacked = false }: { withPacked?: boolean } = {}): QueueViewState {
  const split = useModules().isOn('deliveries')
  const [param, setParam] = useQueryString('queue', { history: 'push' })
  const fallback: QueueTab = split ? 'regular' : 'all'
  const tab: QueueTab = queueTabs({ split, withPacked }).includes(param as QueueTab) ? param as QueueTab : fallback
  const view: QueueView = tab === 'regular' || tab === 'frozen' ? tab : 'all'
  return { tab, view, split, withPacked, setTab: t => setParam(t === fallback ? null : t) }
}
