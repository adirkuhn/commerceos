import { useTranslation } from 'react-i18next'
import { ChevronLeft, ChevronRight, Printer, Snowflake, Truck } from 'lucide-react'
import clsx from 'clsx'
import { useAuth } from '../auth/AuthContext'
import { useDateFormat } from '../format/DateFormatProvider'
import { addDays } from '../format/calendarDay'
import { useQueryString } from '../routing/useQueryState'
import { LIST_TOOLBAR, LIST_TOOLBAR_ROW, LIST_TOOLBAR_TITLE } from '../components/common/listToolbar'
import { useDeliveryDay } from '../deliveries/useDeliveryDay'
import { DeliveryStopCard } from '../deliveries/DeliveryStopCard'
import { deliveryDayText } from '../deliveries/localDelivery'
import { packingTotals } from '../deliveries/deliveryDay'
import { useOrderCouriers } from '../deliveries/couriers/useOrderCouriers'
import { courierGroups } from '../deliveries/route/courierGroups'
import { CourierFilter } from '../deliveries/route/CourierFilter'
import { DeliveryRoutes } from '../deliveries/route/DeliveryRoutes'
import { useRouting } from '../deliveries/route/useRouting'
import { isTenantAdmin } from '../auth/roles'
import { EntityLink } from '../entities/EntityLink'

const BUTTON = 'flex items-center gap-1.5 h-8 px-3 rounded-md border border-line bg-raised text-xs font-semibold text-ink-2 hover:bg-hover hover:text-ink transition-colors'

// One day's own deliveries (/deliveries?date=YYYY-MM-DD, today when
// absent; &courier= one courier's, or "none" for the unassigned): each
// courier's route, the packing list (each item's total, cold first) and
// the driver's list of stops in time order. Prints as is.
export default function Deliveries() {
  const { token, user } = useAuth()
  const { t, i18n } = useTranslation('deliveries')
  const { today } = useDateFormat()
  const [dateParam, setDateParam] = useQueryString('date', { history: 'push' })
  const date = dateParam || today()
  const [courierParam, setCourierParam] = useQueryString('courier', { history: 'push' })
  const { day, loading, error } = useDeliveryDay(token ?? '', date)
  const dayStops = day?.stops ?? []
  const orderCouriers = useOrderCouriers(token ?? '', dayStops.map(s => s.sales_order_id), true)
  const routing = useRouting(token ?? '')
  const groups = courierGroups(dayStops, orderCouriers.courierOf, orderCouriers.couriers, courierParam ?? '')
  const shown = new Set(groups.flatMap(g => g.stops.map(s => s.sales_order_id)))
  const stops = dayStops.filter(s => shown.has(s.sales_order_id))
  const totals = packingTotals(stops)

  return (
    <div className="flex flex-col h-full">
      <div className={clsx(LIST_TOOLBAR, 'print:hidden')}>
        <div className={clsx('flex items-center gap-2', LIST_TOOLBAR_TITLE)}>
          <Truck size={14} className="text-accent" />
          <h1 className="text-sm font-semibold text-ink">{t('day.title')}</h1>
        </div>
        <div className={clsx('flex items-center gap-2 flex-wrap', LIST_TOOLBAR_ROW)}>
          <button type="button" className={BUTTON} onClick={() => setDateParam(addDays(date, -1))} aria-label={t('day.previous')} title={t('day.previous')}><ChevronLeft size={13} /></button>
          <input
            type="date" aria-label={t('day.pick')} value={date} onChange={e => e.target.value && setDateParam(e.target.value)}
            className="h-8 px-2 text-xs font-semibold rounded-md bg-surface border border-line text-ink-2 outline-none focus-visible:ring-2 focus-visible:ring-focus/60"
          />
          <button type="button" className={BUTTON} onClick={() => setDateParam(addDays(date, 1))} aria-label={t('day.next')} title={t('day.next')}><ChevronRight size={13} /></button>
          <button type="button" className={BUTTON} onClick={() => setDateParam(null)}>{t('day.today')}</button>
          <CourierFilter value={courierParam ?? ''} couriers={orderCouriers.couriers} onChange={setCourierParam} />
          <button type="button" className={clsx(BUTTON, 'ml-auto')} onClick={() => window.print()}><Printer size={13} /> {t('day.print')}</button>
        </div>
      </div>

      <div className="flex-1 overflow-auto p-5 space-y-5">
        <header data-testid="day-summary">
          <h2 className="text-base font-semibold text-ink">{deliveryDayText(date, i18n.language)}</h2>
          <p className="text-xs text-ink-4">{t('day.stops', { count: stops.length })}</p>
        </header>
        {error && <p role="alert" className="text-xs text-danger">{error}</p>}
        {!loading && !error && stops.length === 0 && <p className="text-xs text-ink-4">{t('day.empty')}</p>}

        {groups.length > 0 && <DeliveryRoutes token={token ?? ''} date={date} groups={groups} routing={routing} canManage={isTenantAdmin(user?.role)} />}

        {totals.length > 0 && (
          <section className="rounded-lg border border-line bg-raised p-4 text-xs break-inside-avoid">
            <h3 className="caps-label-widest text-2xs font-bold text-ink mb-2">{t('day.items')}</h3>
            <ul className="space-y-0.5">
              {totals.map(l => (
                <li key={`${l.sku_code}-${l.name}`} className="flex gap-2">
                  <span className="tabular-nums font-semibold w-10 text-right shrink-0">{l.quantity}×</span>
                  <span className="text-ink flex-1"><EntityLink type="sku" id={l.sku_id} className="hover:underline">{l.name}</EntityLink></span>
                  {l.sku_code && <span className="text-ink-4 font-mono">{l.sku_code}</span>}
                  {l.cold_chain && <span className="inline-flex items-center gap-1 text-accent font-semibold"><Snowflake size={11} aria-hidden /> {t('day.coldChain')}</span>}
                </li>
              ))}
            </ul>
          </section>
        )}

        {stops.length > 0 && (
          <ol className="space-y-3">
            {stops.map((s, i) => (
              <DeliveryStopCard key={s.sales_order_id} stop={s} index={i} courier={orderCouriers.names.get(s.sales_order_id) ?? t('couriers.assign.none')} courierId={orderCouriers.courierOf.get(s.sales_order_id)} />
            ))}
          </ol>
        )}
      </div>
    </div>
  )
}
