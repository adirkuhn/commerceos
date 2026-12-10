import { useTranslation } from 'react-i18next'
import { NavLink, useLocation } from 'react-router-dom'
import clsx from 'clsx'
import { useAuth } from '../auth/AuthContext'
import { isTenantAdmin } from '../auth/roles'
import { subPathSegments } from '../routes'
import { PageHeader } from '../components/common/PageHeader'
import { useShippingSetup } from '../shipping/setup/useShippingSetup'
import { useUsedShippingMethods } from '../shipping/methods/useUsedShippingMethods'
import { MappingsTab } from '../shipping/setup/MappingsTab'
import { ProvidersTab } from '../shipping/setup/ProvidersTab'
import { CarriersTab } from '../shipping/setup/CarriersTab'

const TABS = ['methods', 'providers', 'carriers'] as const
type Tab = typeof TABS[number]

function tabPath(tab: Tab): string {
  return tab === 'methods' ? '/shipping' : `/shipping/${tab}`
}

// The Shipping module: which carrier and providers each shop shipping
// method uses (/shipping), the providers and their on/off switch
// (/shipping/providers) and the carriers (/shipping/carriers).
export default function Shipping() {
  const { t } = useTranslation('shipping')
  const { token, user } = useAuth()
  const canEdit = isTenantAdmin(user?.role)
  const [segment] = subPathSegments(useLocation().pathname, '/shipping')
  const tab: Tab = (TABS as readonly string[]).includes(segment ?? '') ? segment as Tab : 'methods'
  const setup = useShippingSetup(token ?? '')
  const { methods } = useUsedShippingMethods(token ?? '')

  return (
    <div className="flex flex-col h-full">
      <PageHeader title={t('setup.title')} subtitle={t('setup.subtitle')} />
      <nav className="flex gap-1 px-6 border-b border-line bg-sunken shrink-0" aria-label={t('setup.title')}>
        {TABS.map(id => (
          <NavLink key={id} to={tabPath(id)} end
            className={clsx('px-3 py-2.5 -mb-px border-b-2 text-xs font-semibold transition-colors',
              tab === id ? 'border-accent text-ink' : 'border-transparent text-ink-4 hover:text-ink-2')}>
            {t(`setup.tabs.${id}`)}
          </NavLink>
        ))}
      </nav>
      <div className="flex-1 overflow-y-auto">
        <div className="max-w-4xl mx-auto p-6">
          {setup.error && <p role="alert" className="mb-4 text-xs text-danger bg-danger/10 rounded-lg px-3 py-2">{setup.error}</p>}
          {tab === 'methods' && <MappingsTab token={token ?? ''} setup={setup} methods={methods} canEdit={canEdit} />}
          {tab === 'providers' && <ProvidersTab token={token ?? ''} setup={setup} canEdit={canEdit} />}
          {tab === 'carriers' && <CarriersTab token={token ?? ''} setup={setup} canEdit={canEdit} />}
        </div>
      </div>
    </div>
  )
}
