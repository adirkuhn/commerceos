import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Copy, Gauge, MapPinned, MessageCircle, Sparkles } from 'lucide-react'
import { fillDeliveryRouteKm, planDeliveryRoute } from '../routeApi'
import type { DeliveryRoute } from '../routeTypes'
import { apiErrorText } from '../../api/apiErrorText'
import { deliveryDayText, deliverySlotText } from '../localDelivery'
import { addressLine, isInternationalPhone, mapsLinks, plannedOrder, slotOrder, whatsappLink } from './routeLinks'
import type { CourierGroup } from './courierGroups'
import { EntityHoverCard } from '../../entities/EntityHoverCard'
import { EntityLink } from '../../entities/EntityLink'

const BUTTON = 'inline-flex items-center gap-1.5 h-8 px-3 rounded-md border border-line bg-surface text-xs font-semibold text-ink-2 hover:bg-hover hover:text-ink disabled:opacity-50'

interface CourierRouteSectionProps {
  token: string
  date: string
  group: CourierGroup
  // The shop's sender address on one line; routes start there.
  start: string | null
  // A route planner is connected: the route can be planned and its km used.
  connected: boolean
  // Called after the route's km were filled in.
  onKmFilled?: () => void
}

const km = (n: number) => n.toFixed(1)

// One courier's route for the day: the stops in time-slot order (or the
// planned order), Google Maps links of at most 10 stops, to copy or send
// on WhatsApp; with a route planner, the best order and its km.
export function CourierRouteSection({ token, date, group, start, connected, onKmFilled }: CourierRouteSectionProps) {
  const { t, i18n } = useTranslation('deliveries')
  const [route, setRoute] = useState<DeliveryRoute | null>(null)
  const [busy, setBusy] = useState(false)
  const [notice, setNotice] = useState('')
  const [error, setError] = useState('')
  const courier = group.courier
  const name = courier?.name ?? t('couriers.assign.none')

  const ordered = route ? plannedOrder(group.stops, route) : slotOrder(group.stops)
  const links = mapsLinks(start ?? '', ordered.map(s => addressLine(s.recipient)))
  const message = [t('route.message', { date: deliveryDayText(date, i18n.language), count: ordered.length }), ...links].join('\n')
  const legOf = new Map(route?.stops.map(s => [s.sales_order_id, s.leg_km]) ?? [])
  const notPlaced = new Set(route?.not_placed.map(s => s.sales_order_id) ?? [])
  const phone = courier?.phone ?? ''

  async function run(work: () => Promise<string>) {
    setBusy(true)
    setNotice('')
    setError('')
    try {
      setNotice(await work())
    } catch (e) {
      setError(apiErrorText(e) ?? t('route.failed'))
    } finally {
      setBusy(false)
    }
  }

  const plan = () => run(async () => {
    setRoute(await planDeliveryRoute(token, date, courier?.id ?? null))
    return ''
  })

  const fillKm = () => run(async () => {
    const res = await fillDeliveryRouteKm(token, date, courier!.id)
    setRoute(res.route)
    onKmFilled?.()
    return t('route.kmDone', { filled: res.filled.length, kept: res.kept.length })
  })

  async function copy() {
    try {
      await navigator.clipboard.writeText(message)
      setError('')
      setNotice(t('route.copied'))
    } catch {
      setError(t('route.copyFailed'))
    }
  }

  return (
    <section className="rounded-lg border border-line bg-raised p-4 text-xs space-y-3 break-inside-avoid" data-testid="courier-route">
      <header className="flex flex-wrap items-baseline justify-between gap-2">
        <h3 className="text-sm font-semibold text-ink"><EntityHoverCard type="courier" id={courier?.id}>{t('route.title', { name })}</EntityHoverCard></h3>
        <p className="text-ink-4">
          {t('route.stops', { count: ordered.length })}
          {route && route.stops.length > 0 && <> · <span className="tabular-nums">{t('route.total', { km: km(route.total_km) })}</span></>}
        </p>
      </header>
      <p className="text-ink-3">
        {route ? t('route.planned') : t('route.slotOrder')}
        {start ? <> {t('route.from', { address: start })}</> : <span className="text-warning"> {t('route.noStart')}</span>}
      </p>

      <ol className="space-y-1">
        {ordered.map((s, i) => {
          const leg = legOf.get(s.sales_order_id)
          return (
            <li key={s.sales_order_id} className="flex items-baseline gap-2">
              <span className="w-5 text-right tabular-nums text-ink-4 shrink-0">{i + 1}.</span>
              <span className="font-semibold text-ink tabular-nums shrink-0"><EntityLink type="order" id={s.sales_order_id} className="hover:underline">#{s.number}</EntityLink></span>
              <span className="text-ink-2 min-w-0 truncate">{[s.recipient.name, addressLine(s.recipient)].filter(Boolean).join(' · ')}</span>
              <span className="ml-auto shrink-0 text-ink-4 tabular-nums">{deliverySlotText(s) || t('day.anyTime')}</span>
              {leg != null && <span className="shrink-0 w-14 text-right text-ink-3 tabular-nums">{t('route.legKm', { km: km(leg) })}</span>}
              {notPlaced.has(s.sales_order_id) && <span className="shrink-0 text-2xs font-semibold text-warning">{t('route.notPlaced')}</span>}
            </li>
          )
        })}
      </ol>
      {notPlaced.size > 0 && <p className="text-warning">{t('route.notPlacedHint')}</p>}

      <div className="flex flex-wrap items-center gap-2 print:hidden">
        {links.map((href, i) => (
          <a key={href} href={href} target="_blank" rel="noopener noreferrer" className={BUTTON}>
            <MapPinned size={13} aria-hidden /> {links.length > 1 ? t('route.mapsPart', { n: i + 1, total: links.length }) : t('route.maps')}
          </a>
        ))}
        <button type="button" className={BUTTON} onClick={copy} disabled={links.length === 0}><Copy size={13} aria-hidden /> {t('route.copy')}</button>
        {links.length > 0 && (
          <a href={whatsappLink(phone, message)} target="_blank" rel="noopener noreferrer" className={BUTTON}
            title={isInternationalPhone(phone) ? t('route.whatsappTo', { phone }) : t('route.whatsappPick')}>
            <MessageCircle size={13} aria-hidden /> {t('route.whatsapp')}
          </a>
        )}
        {connected && (
          <button type="button" className={BUTTON} onClick={plan} disabled={busy || ordered.length === 0}>
            <Sparkles size={13} aria-hidden /> {busy ? t('route.planning') : t('route.plan')}
          </button>
        )}
        {connected && courier && route && (
          <button type="button" className={BUTTON} onClick={fillKm} disabled={busy} title={t('route.useKmHint')}>
            <Gauge size={13} aria-hidden /> {t('route.useKm')}
          </button>
        )}
      </div>
      {!connected && <p className="text-ink-4 print:hidden">{t('route.connectHint')}</p>}
      {notice && <p role="status" className="text-success">{notice}</p>}
      {error && <p role="alert" className="text-danger">{error}</p>}
    </section>
  )
}
