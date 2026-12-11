import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import clsx from 'clsx'
import { Pencil, Trash2 } from 'lucide-react'
import { methodTitle } from '../methods/shippingMethods'
import type { UsedShippingMethod } from '../../oms/types'
import { carrierName, providerName } from './mappings'
import type { Carrier, MethodMapping, ShippingProvider } from './types'

interface MappingGroupProps {
  title: string
  // Next to the title: which of two accounts of one provider this is.
  detail?: string
  icon: ReactNode
  text?: string
  warning?: boolean
  // The header's button (add a method to this provider).
  action?: ReactNode
  mappings: MethodMapping[]
  // The provider this block is for: not repeated on its rows.
  providerId?: string
  methods: UsedShippingMethod[]
  carriers: Carrier[]
  providers: ShippingProvider[]
  canEdit: boolean
  onEdit: (m: MethodMapping) => void
  onRemove: (m: MethodMapping) => void
}

// One provider's shipping methods, each with its carrier and the other
// providers that can take over.
export function MappingGroup({ title, detail, icon, text, warning = false, action, mappings, providerId, methods, carriers, providers, canEdit, onEdit, onRemove }: MappingGroupProps) {
  const { t } = useTranslation('shipping')
  return (
    <section aria-label={title} className={clsx('rounded-xl border overflow-hidden', warning ? 'border-warning/40 bg-warning/5' : 'border-line bg-raised')}>
      <header className="flex items-center gap-3 px-4 py-3">
        <span className={clsx('flex h-8 w-8 shrink-0 items-center justify-center rounded-full bg-fill', warning ? 'text-warning' : 'text-ink-3')} aria-hidden>{icon}</span>
        <div className="min-w-0 flex-1">
          <h3 className="text-sm font-semibold text-ink">{title}{detail && <span className="ml-1.5 text-2xs font-normal text-ink-4">{detail}</span>}</h3>
          {text && <p className="text-2xs text-ink-4">{text}</p>}
        </div>
        {action}
      </header>
      {mappings.length === 0
        ? <p className="border-t border-line px-4 py-3 text-xs text-ink-4">{t('setup.methods.groupEmpty')}</p>
        : (
          <ul className="border-t border-line divide-y divide-line text-xs">
            {mappings.map(m => {
              const name = methodTitle(methods, m.shipping_method)
              // The ones ahead of this provider are off, or it would not be here.
              const at = providerId ? m.providers.indexOf(providerId) : m.providers.length
              const [before, after] = [m.providers.slice(0, at), m.providers.slice(at + 1)]
              return (
                <li key={m.id} data-testid="mapping-row" className="flex items-center gap-3 px-4 py-2.5">
                  <div className="grid min-w-0 flex-1 gap-x-4 gap-y-1 sm:grid-cols-3 sm:items-center">
                    <span className="min-w-0">
                      <span className="block font-semibold text-ink">{name}</span>
                      {name !== m.shipping_method && <span className="block text-2xs text-ink-4 break-all">{m.shipping_method}</span>}
                    </span>
                    <span className="text-ink-2"><span className="text-2xs text-ink-4">{t('setup.methods.carrier')}</span> {carrierName(carriers, m.carrier)}</span>
                    <span className="flex flex-wrap items-center gap-x-3 gap-y-1">
                      <ProviderChips label={providerId && t('setup.methods.insteadOf')} ids={before} providers={providers} />
                      <ProviderChips label={t('setup.methods.otherwise')} ids={after} providers={providers} />
                    </span>
                  </div>
                  {canEdit && (
                    <span className="shrink-0 whitespace-nowrap">
                      <button type="button" onClick={() => onEdit(m)} className="p-1.5 rounded text-ink-3 hover:bg-hover hover:text-ink" aria-label={t('setup.methods.editFor', { method: name })}><Pencil size={13} /></button>
                      <button type="button" onClick={() => onRemove(m)} className="p-1.5 rounded text-ink-3 hover:bg-danger/10 hover:text-danger" aria-label={t('setup.methods.deleteFor', { method: name })}><Trash2 size={13} /></button>
                    </span>
                  )}
                </li>
              )
            })}
          </ul>
        )}
    </section>
  )
}

function ProviderChips({ label, ids, providers }: { label?: string; ids: string[]; providers: ShippingProvider[] }) {
  if (ids.length === 0) return null
  return (
    <span className="flex flex-wrap items-center gap-1">
      {label && <span className="text-2xs text-ink-4">{`${label} `}</span>}
      {ids.map(id => <ProviderChip key={id} id={id} providers={providers} />)}
    </span>
  )
}

function ProviderChip({ id, providers }: { id: string; providers: ShippingProvider[] }) {
  const { t } = useTranslation('shipping')
  const provider = providers.find(p => p.id === id)
  const off = !provider?.enabled
  return (
    <span className={clsx('px-2 py-0.5 rounded-full text-2xs font-semibold', off ? 'bg-fill text-ink-4' : 'bg-accent/10 text-accent')}>
      <span className={clsx(off && 'line-through')}>{providerName(provider, t('setup.providers.internal'), id)}</span>
      {off && ` (${t('setup.methods.off')})`}
    </span>
  )
}
