import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { ArrowDown, ArrowUp, X } from 'lucide-react'
import { Dialog } from '../../components/common/Dialog'
import { apiErrorText } from '../../api/apiErrorText'
import { ShippingMethodSelect } from '../methods/ShippingMethodSelect'
import { methodTitle } from '../methods/shippingMethods'
import type { UsedShippingMethod } from '../../oms/types'
import { carrierName, carriersFor, moveItem, providerName, providersFor } from './mappings'
import type { Carrier, MethodMapping, MethodMappingInput, ShippingProvider } from './types'

const LABEL = 'block text-2xs font-semibold text-ink-3 mb-1'
const INPUT = 'w-full px-2.5 py-1.5 rounded-lg bg-surface border border-line text-ink text-xs'
const ICON_BUTTON = 'p-1 rounded text-ink-4 hover:text-ink hover:bg-hover disabled:opacity-30 disabled:hover:bg-transparent'

interface Props {
  // The mapping being edited; null adds one (for method when given).
  mapping: MethodMapping | null
  method?: string
  // Adding to this provider: only its carriers, and it is filled in.
  provider?: string
  methods: UsedShippingMethod[]
  // Methods that already have a mapping (not offered again).
  mapped: string[]
  carriers: Carrier[]
  providers: ShippingProvider[]
  onSave: (input: MethodMappingInput) => Promise<void>
  onClose: () => void
}

// Maps one shop shipping method to a carrier and an ordered list of the
// providers that can ship it.
export function MappingDialog({ mapping, method: initialMethod, provider, methods, mapped, carriers, providers, onSave, onClose }: Props) {
  const { t } = useTranslation('shipping')
  const [method, setMethod] = useState(mapping?.shipping_method ?? initialMethod ?? '')
  const [carrier, setCarrier] = useState(mapping?.carrier ?? '')
  const [chosen, setChosen] = useState<string[]>(mapping?.providers ?? [])
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')

  const internalLabel = t('setup.providers.internal')
  const capable = providersFor(carrier, carriers, providers)
  const addable = capable.filter(p => !chosen.includes(p.id))
  const nameOf = (id: string) => providerName(providers.find(p => p.id === id), internalLabel, id)
  const title = mapping ? t('setup.dialog.editTitle', { method: methodTitle(methods, mapping.shipping_method) }) : t('setup.dialog.newTitle')

  function pickCarrier(next: string) {
    setCarrier(next)
    // Keep the providers that can still ship it, in their order; start
    // with the one adding to, else every one that can, when none is left.
    const can = providersFor(next, carriers, providers).map(p => p.id)
    const kept = chosen.filter(id => can.includes(id))
    setChosen(kept.length > 0 ? kept : provider ? [provider] : can)
  }

  async function submit(e: FormEvent) {
    e.preventDefault()
    if (!method) return setError(t('setup.dialog.needsMethod'))
    if (chosen.length === 0) return setError(t('setup.dialog.needsProvider'))
    setSaving(true)
    setError('')
    try {
      await onSave({ shipping_method: method, carrier, providers: chosen })
    } catch (err) {
      setError(apiErrorText(err) ?? t('setup.dialog.failed'))
      setSaving(false)
    }
  }

  const offered = provider ? carriersFor(provider, carriers, providers) : carriers
  const builtIn = offered.filter(c => c.built_in)
  const own = offered.filter(c => !c.built_in)

  return (
    <Dialog onClose={onClose} dismissible={!saving} label={title}>
      <form onSubmit={submit} className="w-full max-w-lg rounded-xl bg-raised border border-line shadow-2xl p-5 space-y-4 text-xs">
        <h3 className="text-sm font-semibold text-ink">{title}</h3>

        <div>
          <span className={LABEL}>{t('setup.dialog.method')}</span>
          {mapping || method
            ? <p className="text-ink font-medium">{methodTitle(methods, method)} <span className="text-2xs text-ink-4">{method}</span></p>
            : <ShippingMethodSelect methods={methods} taken={mapped} onPick={setMethod} label={t('setup.dialog.method')} />}
        </div>

        <label className="block">
          <span className={LABEL}>{t('setup.dialog.carrier')}</span>
          <select value={carrier} onChange={e => pickCarrier(e.target.value)} className={INPUT} required>
            <option value="" disabled>{t('setup.dialog.pickCarrier')}</option>
            <optgroup label={t('setup.dialog.builtIn')}>
              {builtIn.map(c => <option key={c.key} value={c.key}>{c.name}</option>)}
            </optgroup>
            {own.length > 0 && (
              <optgroup label={t('setup.dialog.own')}>
                {own.map(c => <option key={c.key} value={c.key}>{c.name}</option>)}
              </optgroup>
            )}
          </select>
        </label>

        {carrier && (
          <div>
            <span className={LABEL}>{t('setup.dialog.providers')}</span>
            {capable.length === 0
              ? <p className="text-warning">{t('setup.dialog.noProvider', { carrier: carrierName(carriers, carrier) })}</p>
              : (
                <>
                  <ol className="space-y-1.5" aria-label={t('setup.dialog.providers')}>
                    {chosen.map((id, i) => (
                      <li key={id} className="flex items-center gap-2 rounded-lg border border-line bg-surface px-2.5 py-1.5" data-testid="mapping-provider">
                        <span className="flex h-5 w-5 items-center justify-center rounded-full bg-fill text-2xs font-bold text-ink-3">{i + 1}</span>
                        <span className="flex-1 font-medium text-ink">{nameOf(id)}</span>
                        <button type="button" className={ICON_BUTTON} disabled={i === 0} onClick={() => setChosen(moveItem(chosen, i, -1))} aria-label={t('setup.dialog.moveUp', { name: nameOf(id) })}><ArrowUp size={13} /></button>
                        <button type="button" className={ICON_BUTTON} disabled={i === chosen.length - 1} onClick={() => setChosen(moveItem(chosen, i, 1))} aria-label={t('setup.dialog.moveDown', { name: nameOf(id) })}><ArrowDown size={13} /></button>
                        <button type="button" className={ICON_BUTTON} onClick={() => setChosen(chosen.filter(x => x !== id))} aria-label={t('setup.dialog.remove', { name: nameOf(id) })}><X size={13} /></button>
                      </li>
                    ))}
                  </ol>
                  {addable.length > 0 && (
                    <select value="" onChange={e => { if (e.target.value) setChosen([...chosen, e.target.value]) }} className={`${INPUT} mt-1.5`} aria-label={t('setup.dialog.addProvider')}>
                      <option value="">{`+ ${t('setup.dialog.addProvider')}`}</option>
                      {addable.map(p => <option key={p.id} value={p.id}>{nameOf(p.id)}</option>)}
                    </select>
                  )}
                  <p className="mt-1 text-2xs text-ink-4">{t('setup.dialog.providersHint')}</p>
                </>
              )}
          </div>
        )}

        {error && <p role="alert" className="text-danger">{error}</p>}
        <div className="flex justify-end gap-2">
          <button type="button" onClick={onClose} disabled={saving} className="px-3 py-1.5 rounded-lg bg-fill text-ink-2 hover:bg-hover">{t('setup.dialog.cancel')}</button>
          <button type="submit" disabled={saving || !carrier} className="px-3 py-1.5 rounded-lg bg-accent-solid hover:bg-accent-solid-hover font-semibold text-white disabled:opacity-60">
            {saving ? t('setup.dialog.saving') : t('setup.dialog.save')}
          </button>
        </div>
      </form>
    </Dialog>
  )
}
