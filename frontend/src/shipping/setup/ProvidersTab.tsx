import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import clsx from 'clsx'
import { Home, Settings2, Truck } from 'lucide-react'
import { apiErrorText } from '../../api/apiErrorText'
import { INTEGRATIONS_PATH } from '../../integrations/integrationsPaths'
import * as api from './api'
import { carrierName, providerName } from './mappings'
import { INTERNAL_PROVIDER, type ShippingProvider } from './types'
import type { ShippingSetup } from './useShippingSetup'

// The shop's providers -- its shipping connections and the internal one --
// with what they ship and a switch to stop offering one in packing.
export function ProvidersTab({ token, setup, canEdit }: { token: string; setup: ShippingSetup; canEdit: boolean }) {
  const { t } = useTranslation('shipping')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState('')
  const connections = setup.providers.filter(p => p.id !== INTERNAL_PROVIDER)

  async function toggle(p: ShippingProvider) {
    setBusy(p.id)
    setError('')
    try {
      await api.setShippingProviderEnabled(token, p.id, !p.enabled)
      setup.refresh()
    } catch (e) {
      setError(apiErrorText(e) ?? t('setup.providers.failed'))
    } finally {
      setBusy('')
    }
  }

  return (
    <div className="space-y-4">
      <p className="max-w-xl text-xs text-ink-3">{t('setup.providers.text')}</p>
      {error && <p role="alert" className="text-xs text-danger bg-danger/10 rounded-lg px-3 py-2">{error}</p>}
      {!setup.loading && connections.length === 0 && (
        <p className="text-xs text-ink-3">
          {t('setup.providers.none')} <Link to={`${INTEGRATIONS_PATH}/connect`} className="text-accent hover:underline">{t('setup.providers.settings')}</Link>
        </p>
      )}
      <ul className="divide-y divide-line rounded-xl border border-line bg-raised overflow-hidden">
        {setup.providers.map(p => {
          const internal = p.id === INTERNAL_PROVIDER
          const name = providerName(p, t('setup.providers.internal'))
          const Icon = internal ? Home : Truck
          const ships = p.carriers.map(k => carrierName(setup.carriers, k)).join(', ')
          return (
            <li key={p.id} className={clsx('flex items-center gap-3 px-4 py-3', !p.enabled && 'opacity-70')} data-testid="provider-row">
              <span className="flex h-9 w-9 shrink-0 items-center justify-center rounded-full bg-fill text-ink-3"><Icon size={16} /></span>
              <span className="min-w-0 flex-1">
                <span className="block text-sm font-semibold text-ink">{name}{p.store_url && <span className="ml-1.5 text-2xs font-normal text-ink-4">{p.store_url}</span>}</span>
                <span className="block text-2xs text-ink-4">{internal ? t('setup.providers.internalText') : t('setup.providers.ships', { carriers: ships })}</span>
              </span>
              {!internal && (
                <Link to={INTEGRATIONS_PATH} className="flex items-center gap-1 px-2.5 py-1 rounded-lg text-2xs font-semibold text-ink-3 hover:bg-hover hover:text-ink">
                  <Settings2 size={12} /> {t('setup.providers.settings')}
                </Link>
              )}
              <button type="button" role="switch" aria-checked={p.enabled} aria-label={t('setup.providers.toggle', { name })}
                disabled={!canEdit || busy === p.id} onClick={() => toggle(p)}
                className={clsx('relative h-5 w-9 shrink-0 rounded-full transition-colors disabled:opacity-50', p.enabled ? 'bg-accent-solid' : 'bg-fill border border-line')}>
                <span className={clsx('absolute top-0.5 h-4 w-4 rounded-full bg-white shadow transition-all', p.enabled ? 'left-[18px]' : 'left-0.5')} />
              </button>
            </li>
          )
        })}
      </ul>
    </div>
  )
}
