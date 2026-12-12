import { CourierRouteSection } from './CourierRouteSection'
import { RoutePlannerStatus } from './RoutePlannerStatus'
import type { CourierGroup } from './courierGroups'
import type { RoutingState } from './useRouting'

// The day's route per courier, then whether the route planner is connected.
// canManage: the user may connect it (owner or admin).
export function DeliveryRoutes({ token, date, groups, routing, canManage }: {
  token: string; date: string; groups: CourierGroup[]; routing: RoutingState; canManage: boolean
}) {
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
      <RoutePlannerStatus state={routing} canManage={canManage} />
    </div>
  )
}
