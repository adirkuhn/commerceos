import { useSearchParams } from 'react-router-dom'
import { useModules } from '../../modules/ModulesProvider'
import { useQueryString } from '../../routing/useQueryState'
import { DATE_PARAM, NEXT_DAY, QUEUE_PARAM, type QueueView } from './queueView'

// The tabs above a picking/packing queue: regular/frozen while the shop
// has Deliveries (own delivery on appointments), else the whole queue
// ('all'); packed is the packing page's list of orders already packed.
export type QueueTab = 'all' | 'regular' | 'frozen' | 'packed'

export interface QueueViewState {
  tab: QueueTab
  // What the queue endpoint is asked for ('all' on the packed tab).
  view: QueueView
  // Regular/frozen split on (Deliveries on).
  split: boolean
  // The packed tab is offered.
  withPacked: boolean
  // The Frozen tab's delivery day: "YYYY-MM-DD", NOT_SCHEDULED, ALL_DAYS,
  // or NEXT_DAY (the default: the next delivery day). Always null on the
  // other tabs.
  day: string | null
  setTab: (tab: QueueTab) => void
  setDay: (day: string | null) => void
}

// The whole queue, no tabs (a queue shown outside a split page).
export const WHOLE_QUEUE: QueueViewState = { tab: 'all', view: 'all', split: false, withPacked: false, day: null, setTab: () => {}, setDay: () => {} }

// The tabs offered, in order.
export function queueTabs(state: Pick<QueueViewState, 'split' | 'withPacked'>): QueueTab[] {
  const queue: QueueTab[] = state.split ? ['regular', 'frozen'] : ['all']
  return state.withPacked ? [...queue, 'packed'] : queue
}

// Which tab the picking/packing page shows: ?queue=frozen|packed, else the
// queue itself; on Frozen, ?date= picks a delivery day -- in the URL so
// refresh and Back keep them.
export function useQueueView({ withPacked = false }: { withPacked?: boolean } = {}): QueueViewState {
  const split = useModules().isOn('deliveries')
  const [, setSearchParams] = useSearchParams()
  const [param] = useQueryString(QUEUE_PARAM)
  const [dateParam, setDay] = useQueryString(DATE_PARAM, { history: 'push' })
  const fallback: QueueTab = split ? 'regular' : 'all'
  const tab: QueueTab = queueTabs({ split, withPacked }).includes(param as QueueTab) ? param as QueueTab : fallback
  const view: QueueView = tab === 'regular' || tab === 'frozen' ? tab : 'all'
  // One URL step: the day belongs to the Frozen tab, so switching drops it.
  const setTab = (t: QueueTab) => setSearchParams(prev => {
    const next = new URLSearchParams(prev)
    if (t === fallback) next.delete(QUEUE_PARAM)
    else next.set(QUEUE_PARAM, t)
    next.delete(DATE_PARAM)
    return next
  })
  return { tab, view, split, withPacked, day: tab === 'frozen' ? dateParam ?? NEXT_DAY : null, setTab, setDay }
}
