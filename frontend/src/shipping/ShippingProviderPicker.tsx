import clsx from 'clsx'
import { Link } from 'react-router-dom'
import { AlertTriangle, Info } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import type { ShippingConnection } from './types'
import { shippingConnectionLabel } from './shippingProviders'
import { INTERNAL_PROVIDER } from './setup/types'
import { connectionReady, missingSetupTexts } from './connectionReadiness'
import { SHIPPING_ADDRESSES_PATH, SHIPPING_SETUP_PATH, mapMethodPath } from './shippingSetupPaths'
import type { LabelConnection, LabelInsurance } from './useLabelConnection'

interface ShippingProviderPickerProps {
  connections: readonly ShippingConnection[]
  selectedId: string | undefined
  // Gets INTERNAL_PROVIDER for own delivery.
  onSelect: (providerId: string) => void
  // Whether own delivery is one of the choices.
  offersOwnDelivery?: boolean
}

// Which shipping provider this label goes through. A dropdown when the
// tenant has several providers (own delivery counts); with just one there is nothing
// to choose, so it only names the provider (staff still see who ships it).
export function ShippingProviderPicker({ connections, selectedId, onSelect, offersOwnDelivery = false }: ShippingProviderPickerProps) {
  const { t } = useTranslation('shipping')
  const options = connections.map(c => ({ id: c.id, label: shippingConnectionLabel(c, connections) }))
  if (offersOwnDelivery) options.push({ id: INTERNAL_PROVIDER, label: t('setup.providers.internal') })
  if (options.length === 0) return null
  if (options.length === 1) {
    return (
      <p className="text-2xs text-ink-3">
        {t('provider.via', { provider: options[0].label })}
      </p>
    )
  }
  return (
    <div>
      <label htmlFor="ship-provider" className="block text-2xs font-medium text-ink-3 mb-1">{t('provider.label')}</label>
      <select
        id="ship-provider" value={selectedId ?? ''} onChange={e => onSelect(e.target.value)}
        className="w-full px-2.5 py-1.5 text-xs rounded-lg bg-surface border border-line text-ink"
      >
        {options.map(o => <option key={o.id} value={o.id}>{o.label}</option>)}
      </select>
    </div>
  )
}

// Why the selected connection can't create labels yet, with a link to fix
// it; nothing when it is ready.
export function ConnectionNotReadyNotice({ connection }: { connection: ShippingConnection | null }) {
  const { t } = useTranslation('shipping')
  if (!connection || connectionReady(connection)) return null
  return (
    <div role="alert" className="flex items-start gap-2 mt-2 px-2.5 py-2 rounded-lg bg-amber-50 dark:bg-amber-500/10 text-xs text-warning">
      <AlertTriangle size={14} className="shrink-0 mt-0.5" />
      <div>
        {missingSetupTexts(t, connection).map(text => <p key={text}>{text}</p>)}
        <Link to={SHIPPING_ADDRESSES_PATH} className="font-medium underline-offset-2 hover:underline">{t('readiness.fixLink')}</Link>
      </div>
    </div>
  )
}

// The order's shipping method has no mapping in the Shipping setup yet:
// the label still goes through the default provider; this asks to map it.
export function UnmappedMethodNotice({ method }: { method: string | undefined }) {
  const { t } = useTranslation('shipping')
  return (
    <div role="status" className="flex items-start gap-2 mb-2 px-2.5 py-2 rounded-lg bg-fill text-xs text-ink-2">
      <Info size={14} className="shrink-0 mt-0.5 text-ink-3" />
      <div>
        <p>{method ? t('routing.unmapped', { method }) : t('routing.noMethod')}</p>
        <Link to={method ? mapMethodPath(method) : SHIPPING_SETUP_PATH} className="font-medium text-accent underline-offset-2 hover:underline">{t('routing.mapLink')}</Link>
      </div>
    </div>
  )
}

// Insurance on or off for this one label; starts on the provider's (or
// carrier's) setting. Off and locked, with the reason, for a package type
// that can't be insured.
export function InsuranceSwitch({ insurance, onChange }: { insurance: LabelInsurance; onChange: (insure: boolean) => void }) {
  const { t } = useTranslation('shipping')
  return (
    <div>
      <label className={clsx('flex items-center gap-2 text-xs', insurance.possible ? 'text-ink-2 cursor-pointer' : 'text-ink-4')}>
        <input type="checkbox" checked={insurance.insured} disabled={!insurance.possible} onChange={e => onChange(e.target.checked)} className="accent-[rgb(var(--accent-solid))]" />
        {t('routing.insure')}
      </label>
      {!insurance.possible && <p className="mt-0.5 text-2xs text-ink-4">{t('routing.mailboxNotInsured')}</p>}
    </div>
  )
}

// The picker wired to a label flow's useLabelConnection, plus the warning
// when the selected connection isn't ready and the note when the order's
// method isn't mapped.
export function LabelConnectionPicker({ shipping }: { shipping: LabelConnection }) {
  return (
    <>
      {shipping.routing === 'unmapped' && !shipping.viaOwnDelivery && <UnmappedMethodNotice method={shipping.shippingMethod} />}
      <ShippingProviderPicker
        connections={shipping.connections} offersOwnDelivery={shipping.offersOwnDelivery} onSelect={shipping.selectConnection}
        selectedId={shipping.viaOwnDelivery ? INTERNAL_PROVIDER : shipping.connection?.id}
      />
      <ConnectionNotReadyNotice connection={shipping.connection} />
    </>
  )
}
