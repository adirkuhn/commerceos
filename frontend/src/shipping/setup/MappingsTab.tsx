import { useState } from 'react'
import { useSearchParams } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import clsx from 'clsx'
import { AlertTriangle, ArrowRight, Pencil, Plus, Trash2 } from 'lucide-react'
import { useConfirm } from '../../components/common/useConfirm'
import { apiErrorText } from '../../api/apiErrorText'
import { methodTitle, remainingMethods } from '../methods/shippingMethods'
import type { UsedShippingMethod } from '../../oms/types'
import * as api from './api'
import { MappingDialog } from './MappingDialog'
import { carrierName, providerName } from './mappings'
import type { ShippingSetup } from './useShippingSetup'
import type { MethodMapping, MethodMappingInput } from './types'

const UNMAPPED_SHOWN = 5

type Editing = { mapping: MethodMapping | null; method?: string }

// Every mapped shipping method with its carrier and providers, the methods
// orders came in with that have none yet, and the dialog to map one.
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
  const internalLabel = t('setup.providers.internal')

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

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <p className="max-w-xl text-xs text-ink-3">{t('setup.methods.text')}</p>
        {canEdit && (
          <button type="button" onClick={() => setEditing({ mapping: null })} className="flex items-center gap-1.5 px-4 py-2 rounded-lg bg-accent-solid text-white text-xs font-semibold hover:bg-accent-solid-hover">
            <Plus size={13} /> {t('setup.methods.add')}
          </button>
        )}
      </div>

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

      {mappings.length === 0
        ? !setup.loading && <p className="rounded-xl border border-dashed border-line px-4 py-8 text-center text-xs text-ink-4">{t('setup.methods.empty')}</p>
        : (
          <div className="rounded-xl border border-line bg-raised overflow-hidden">
            <table className="w-full text-xs">
              <thead className="border-b border-line text-left">
                <tr className="caps-label-widest text-2xs font-bold text-ink-3">
                  <th className="px-4 py-2.5">{t('setup.methods.colMethod')}</th>
                  <th className="px-4 py-2.5">{t('setup.methods.colCarrier')}</th>
                  <th className="px-4 py-2.5">{t('setup.methods.colProviders')}</th>
                  {canEdit && <th className="px-4 py-2.5" />}
                </tr>
              </thead>
              <tbody className="divide-y divide-line">
                {mappings.map(m => {
                  const title = methodTitle(methods, m.shipping_method)
                  return (
                    <tr key={m.id} data-testid="mapping-row">
                      <td className="px-4 py-3">
                        <span className="block font-semibold text-ink">{title}</span>
                        {title !== m.shipping_method && <span className="block text-2xs text-ink-4">{m.shipping_method}</span>}
                      </td>
                      <td className="px-4 py-3 text-ink-2">{carrierName(carriers, m.carrier)}</td>
                      <td className="px-4 py-3">
                        <span className="flex flex-wrap items-center gap-1">
                          {m.providers.map((id, i) => {
                            const p = providers.find(x => x.id === id)
                            const off = !p?.enabled
                            return (
                              <span key={id} className="flex items-center gap-1">
                                {i > 0 && <ArrowRight size={11} className="text-ink-4" />}
                                <span className={clsx('px-2 py-0.5 rounded-full text-2xs font-semibold', off ? 'bg-fill text-ink-4 line-through' : 'bg-accent/10 text-accent')}>
                                  {providerName(p, internalLabel, id)}{off && <span className="sr-only"> ({t('setup.methods.off')})</span>}
                                </span>
                              </span>
                            )
                          })}
                        </span>
                      </td>
                      {canEdit && (
                        <td className="px-4 py-3 text-right whitespace-nowrap">
                          <button type="button" onClick={() => setEditing({ mapping: m })} className="p-1.5 rounded text-ink-3 hover:bg-hover hover:text-ink" aria-label={t('setup.methods.editFor', { method: title })}><Pencil size={13} /></button>
                          <button type="button" onClick={() => remove(m)} className="p-1.5 rounded text-ink-3 hover:bg-danger/10 hover:text-danger" aria-label={t('setup.methods.deleteFor', { method: title })}><Trash2 size={13} /></button>
                        </td>
                      )}
                    </tr>
                  )
                })}
              </tbody>
            </table>
          </div>
        )}

      {shown && (
        <MappingDialog key={shown.mapping?.id ?? shown.method ?? 'new'} mapping={shown.mapping} method={shown.method} methods={methods} mapped={mapped}
          carriers={carriers} providers={providers} onSave={save} onClose={() => setEditing(null)} />
      )}
      {confirmDialog}
    </div>
  )
}
