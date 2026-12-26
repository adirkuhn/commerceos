import i18next from 'i18next'

// The refund routes a refund can be paid back through (#295 part 2), as
// the backend names them (RefundRoute.Key), in the order the settings and
// the filter list them.
export const REFUND_ROUTES = ['woocommerce', 'stripe', 'revolut'] as const
export type RefundRoute = typeof REFUND_ROUTES[number]

// The Refunds to pay filter's value for refunds without a route.
export const NO_ROUTE = 'none'

export function isRefundRoute(route: string): route is RefundRoute {
  return (REFUND_ROUTES as readonly string[]).includes(route)
}

/** A route as staff read it ("WooCommerce"), never the raw key. */
export function refundRouteLabel(route: string): string {
  if (isRefundRoute(route)) return i18next.t(`orders:refunds.route.${route}`)
  if (route === '') return i18next.t('orders:refunds.route.none')
  return route
}

// Refunds changed (paid, dismissed, sent again…): the menu's count reads
// them again.
const REFUNDS_CHANGED = 'commerceos:refunds-changed'

export function notifyRefundsChanged(): void {
  window.dispatchEvent(new Event(REFUNDS_CHANGED))
}

export function onRefundsChanged(fn: () => void): () => void {
  window.addEventListener(REFUNDS_CHANGED, fn)
  return () => window.removeEventListener(REFUNDS_CHANGED, fn)
}
