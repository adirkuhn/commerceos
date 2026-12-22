import i18next from 'i18next'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Bike } from 'lucide-react'
import { assignDeliveries, unassignDeliveries } from '../courierApi'
import { apiErrorText } from '../../api/apiErrorText'
import type { Courier, SkippedOrder } from '../courierTypes'

const CONTROL = 'px-2 py-1 text-xs rounded-lg bg-surface border border-line text-ink-2 outline-none focus-visible:ring-2 focus-visible:ring-focus/60 disabled:opacity-50'

function skippedText(skipped: SkippedOrder[]): string {
  const reasons = [...new Set(skipped.map(s => i18next.t(`errors:${s.code}` as 'errors:INTERNAL')))].join('; ')
  return i18next.t('deliveries:couriers.assign.skipped', { count: skipped.length, reasons })
}

// The day the date field starts on: the ticked orders' booked day when
// they share one, today when none is booked (the courier plan's default),
// else empty -- each order then keeps its own booked day. Without the
// orders' days (orderDays undefined) it starts empty.
export function defaultAssignDay(orderDays: (string | null | undefined)[] | undefined, today: string): string {
  if (!orderDays || orderDays.length === 0) return ''
  const days = new Set(orderDays.map(d => d || ''))
  if (days.size !== 1) return ''
  const [only] = days
  return only || today
}

function localToday(): string {
  const d = new Date()
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`
}

interface AssignCourierBarProps {
  token: string
  orderIds: string[]
  // Each ticked order's booked delivery day (null: none), for the date
  // field's starting day -- see defaultAssignDay.
  orderDays?: (string | null | undefined)[]
  couriers: Courier[]
  // Called after a change with what to tell the user.
  onDone: (message: string) => void
  // row: one line (a list's bulk bar); stacked: wraps to fit a narrow
  // sidebar.
  layout?: 'row' | 'stacked'
}

// Gives the ticked orders to a courier (optionally on one delivery day),
// or takes them off theirs.
export function AssignCourierBar({ token, orderIds, orderDays, couriers, onDone, layout = 'row' }: AssignCourierBarProps) {
  const { t } = useTranslation('deliveries')
  const [courierId, setCourierId] = useState('')
  // null: not changed by hand, so it follows the ticked orders.
  const [chosenDay, setDay] = useState<string | null>(null)
  const day = chosenDay ?? defaultAssignDay(orderDays?.length === orderIds.length ? orderDays : undefined, localToday())
  const [busy, setBusy] = useState(false)
  const active = couriers.filter(c => c.active)

  async function run(change: () => Promise<string>) {
    setBusy(true)
    try {
      onDone(await change())
    } catch (e) {
      onDone(apiErrorText(e) ?? t('couriers.assign.failed'))
    } finally {
      setBusy(false)
    }
  }

  const assign = () => run(async () => {
    const res = await assignDeliveries(token, orderIds, courierId, day || undefined)
    const parts = [t('couriers.assign.done', { count: res.assigned.length })]
    if (res.skipped.length > 0) parts.push(skippedText(res.skipped))
    return parts.join(' ')
  })

  const unassign = () => run(async () => {
    const res = await unassignDeliveries(token, orderIds)
    const parts = [t('couriers.assign.removed', { count: orderIds.length - res.skipped.length })]
    if (res.skipped.length > 0) parts.push(skippedText(res.skipped))
    return parts.join(' ')
  })

  if (active.length === 0) return null
  return (
    <span className={layout === 'stacked' ? 'flex flex-wrap items-center gap-1.5' : 'flex items-center gap-2'}>
      <Bike size={13} aria-hidden className="text-ink-3" />
      <select aria-label={t('couriers.assign.label')} value={courierId} onChange={e => setCourierId(e.target.value)} disabled={busy}
        className={layout === 'stacked' ? `${CONTROL} flex-1 min-w-40` : CONTROL}>
        <option value="">{t('couriers.assign.choose')}</option>
        {active.map(c => <option key={c.id} value={c.id}>{c.name}</option>)}
      </select>
      <input type="date" aria-label={t('couriers.assign.day')} title={t('couriers.assign.dayHint')} value={day} onChange={e => setDay(e.target.value)} disabled={busy}
        className={layout === 'stacked' ? `${CONTROL} flex-1 min-w-32` : CONTROL} />
      <button type="button" onClick={assign} disabled={busy || !courierId}
        className="px-2.5 py-1 rounded-md text-xs font-medium text-ink-2 hover:bg-hover disabled:opacity-50">{t('couriers.assign.assign')}</button>
      <button type="button" onClick={unassign} disabled={busy}
        className="px-2.5 py-1 rounded-md text-xs font-medium text-ink-3 hover:bg-hover disabled:opacity-50">{t('couriers.assign.unassign')}</button>
    </span>
  )
}
