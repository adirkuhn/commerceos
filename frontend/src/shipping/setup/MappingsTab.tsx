import { useState } from 'react'
import { useSearchParams } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { AlertTriangle, Home, Plus, Truck } from 'lucide-react'
import { useConfirm } from '../../components/common/useConfirm'
import { apiErrorText } from '../../api/apiErrorText'
import { methodTitle, remainingMethods } from '../methods/shippingMethods'
import type { UsedShippingMethod } from '../../oms/types'
import * as api from './api'
import { MappingDialog } from './MappingDialog'
import { MappingGroup } from './MappingGroup'
import { groupByProvider, providerName } from './mappings'
import type { ShippingSetup } from './useShippingSetup'
import { INTERNAL_PROVIDER, type MethodMapping, type MethodMappingInput } from './types'

const UNMAPPED_SHOWN = 5

// What the dialog is open for: a mapping, a method without one, or a new
// method for provider.
type Editing = { mapping: MethodMapping | null; method?: string; provider?: string }

// The mapped shipping methods per provider, the methods orders came in with
// that have no mapping yet, and the dialog to map one.
export function MappingsTab({ token, setup, methods, canEdit }: { token: string; setup: ShippingSetup; methods: UsedShippingMethod[]; canEdit: boolean }) {
  const { t } = useTranslation('shipping')
  const { confirm, confirmDialog } = useConfirm()
  // ?map=<method> (packing's "map this method" link) opens the dialog for it.
  const [params, setParams] = useSearchParams()
  const linked = params.get('map')
  const [editing, setEditingState] = useState<Editing | null>(null)
  const linkedMapping = linked ? setup.mappings.find(m => m.shipping_method === linked) ?? null : null
  const shown: Editing | null = editing ?? (linked && canEdit && !setup.loading ? { mapping: linkedMapping, method: linked } : null)
  function setEditing(next: Editing | null) {
    setEditingState(next)
    if (linked) setParams(p => { p.delete('map'); return p }, { replace: true })
  }
  const [error, setError] = useState('')
  const { mappings, carriers, providers } = setup
  const mapped = mappings.map(m => m.shipping_method)
  const unmapped = remainingMethods(methods, mapped)
  const groups = groupByProvider(mappings, providers)

  async function save(input: MethodMappingInput) {
    if (editing?.mapping) await api.updateMethodMapping(token, editing.mapping.id, input)
    else await api.createMethodMapping(token, input)
    setEditing(null)
    setup.refresh()
  }

  async function remove(m: MethodMapping) {
    const method = methodTitle(methods, m.shipping_method)
    if (!await confirm({ title: t('setup.methods.deleteConfirm', { method }), message: t('setup.methods.deleteText'), confirmLabel: t('setup.methods.delete'), destructive: true })) return
    try {
      await api.deleteMethodMapping(token, m.id)
      setup.refresh()
    } catch (e) {
      setError(apiErrorText(e) ?? t('setup.methods.deleteFailed'))
    }
  }

  const rows = { methods, carriers, providers, canEdit, onEdit: (mapping: MethodMapping) => setEditing({ mapping }), onRemove: remove }

  return (
    <div className="space-y-4">
      <p className="max-w-xl text-xs text-ink-3">{t('setup.methods.text')}</p>

      {error && <p role="alert" className="text-xs text-danger bg-danger/10 rounded-lg px-3 py-2">{error}</p>}

      {unmapped.length > 0 && (
        <section className="rounded-xl border border-warning/40 bg-warning/5 px-4 py-3" aria-label={t('setup.methods.unmapped', { count: unmapped.length })}>
          <h3 className="flex items-center gap-1.5 text-xs font-semibold text-ink"><AlertTriangle size={13} className="text-warning" /> {t('setup.methods.unmapped', { count: unmapped.length })}</h3>
          <p className="mt-0.5 text-2xs text-ink-4">{t('setup.methods.unmappedText')}</p>
          <ul className="mt-2 flex flex-wrap gap-2">
            {unmapped.slice(0, UNMAPPED_SHOWN).map(m => (
              <li key={m.method} className="flex items-center gap-2 rounded-lg border border-line bg-raised px-2.5 py-1 text-xs">
                <span className="text-ink">{m.title || m.method}</span>
                {m.title && m.title !== m.method && <span className="text-2xs text-ink-4">{m.method}</span>}
                {canEdit && <button type="button" onClick={() => setEditing({ mapping: null, method: m.method })} className="text-2xs font-semibold text-accent hover:underline">{t('setup.methods.map')}</button>}
              </li>
            ))}
          </ul>
        </section>
      )}

      {groups.allOff.length > 0 && (
        <MappingGroup {...rows} warning title={t('setup.methods.allOff')} text={t('setup.methods.allOffText')} icon={<AlertTriangle size={15} />} mappings={groups.allOff} />
      )}
      {groups.active.map(({ provider, mappings }) => {
        const internal = provider.id === INTERNAL_PROVIDER
        const name = providerName(provider, t('setup.providers.internal'))
        return (
          <MappingGroup key={provider.id} {...rows} title={name} detail={provider.store_url} icon={internal ? <Home size={15} /> : <Truck size={15} />}
            mappings={mappings} providerId={provider.id}
            action={canEdit && (
              <button type="button" onClick={() => setEditing({ mapping: null, provider: provider.id })} aria-label={t('setup.methods.addTo', { provider: name })}
                className="flex shrink-0 items-center gap-1.5 px-3 py-1.5 rounded-lg bg-fill text-xs font-semibold text-ink-2 hover:bg-hover hover:text-ink">
                <Plus size={13} /> {t('setup.methods.add')}
              </button>
            )} />
        )
      })}

      {shown && (
        <MappingDialog key={shown.mapping?.id ?? shown.method ?? shown.provider ?? 'new'} mapping={shown.mapping} method={shown.method} provider={shown.provider} methods={methods} mapped={mapped}
          carriers={carriers} providers={providers} onSave={save} onClose={() => setEditing(null)} />
      )}
      {confirmDialog}
    </div>
  )
}
