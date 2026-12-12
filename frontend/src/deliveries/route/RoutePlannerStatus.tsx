import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import { Route as RouteIcon } from 'lucide-react'
import clsx from 'clsx'
import { INTEGRATIONS_PATH } from '../../integrations/integrationsPaths'
import type { RoutingState } from './useRouting'

// Whether the route planner is connected (that happens on the Integrations
// page; owners and admins get a link there) and where routes start.
export function RoutePlannerStatus({ state, canManage }: { state: RoutingState; canManage: boolean }) {
  const { t } = useTranslation('deliveries')
  const routing = state.routing
  return (
    <section className="rounded-lg border border-line bg-raised px-4 py-3 text-xs space-y-1 print:hidden" data-testid="route-planner-status">
      <p className="flex flex-wrap items-center gap-x-2 gap-y-1">
        <RouteIcon size={12} className="text-accent" aria-hidden />
        <span className="font-semibold text-ink">{t('planner.title')}:</span>
        {routing && (
          <span className={clsx('font-semibold', routing.connected ? 'text-success' : 'text-ink-3')}>
            {routing.connected ? t('planner.connected') : t('planner.notConnected')}
          </span>
        )}
        {canManage && <Link to={INTEGRATIONS_PATH} className="ml-auto font-semibold text-accent hover:underline">{t('planner.manage')}</Link>}
      </p>
      {state.error && <p role="alert" className="text-danger">{state.error}</p>}
      {routing && (routing.start ? <p className="text-ink-3">{t('planner.start', { address: routing.start })}</p> : <p className="text-warning">{t('route.noStart')}</p>)}
    </section>
  )
}
