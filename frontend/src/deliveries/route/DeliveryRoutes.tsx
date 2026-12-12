import { CourierRouteSection } from './CourierRouteSection'
import { RoutePlannerPanel } from './RoutePlannerPanel'
import type { CourierGroup } from './courierGroups'
import type { RoutingState } from './useRouting'

// The day's route per courier, then the route planner's connection.
export function DeliveryRoutes({ token, date, groups, routing }: { token: string; date: string; groups: CourierGroup[]; routing: RoutingState }) {
  const start = routing.routing?.start ?? null
  const connected = routing.routing?.connected ?? false
  return (
    <div className="space-y-3">
      {groups.map(g => (
        <CourierRouteSection
          key={`${date}:${g.courier?.id ?? 'none'}:${g.stops.map(s => s.sales_order_id).join(',')}`}
          token={token} date={date} group={g} start={start} connected={connected}
        />
      ))}
      <RoutePlannerPanel token={token} state={routing} />
    </div>
  )
}
