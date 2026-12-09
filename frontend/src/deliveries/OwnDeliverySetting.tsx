import { useEffect, useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Snowflake, X } from 'lucide-react'
import { useDeliverySettings } from './useDeliverySettings'
import { useCategories } from '../pms/hooks/useCategories'
import { sortCategoriesHierarchically } from '../pms/categoryTree'
import { apiErrorText } from '../api/apiErrorText'

// Settings -> Shipping: which shipping methods the shop delivers itself
// (those orders never get a carrier label) and which categories travel
// cold (marked on the deliveries page). Owners and admins change it.
export function OwnDeliverySetting({ token, canEdit }: { token: string; canEdit: boolean }) {
  const { t } = useTranslation('deliveries')
  const { settings, loading, error: loadError, save } = useDeliverySettings(token)
  const { categories } = useCategories(token)
  const [methods, setMethods] = useState<string[]>([])
  const [coldChain, setColdChain] = useState<string[]>([])
  const [newMethod, setNewMethod] = useState('')
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')
  const [saved, setSaved] = useState(false)

  useEffect(() => {
    setMethods(settings.own_delivery_methods)
    setColdChain(settings.cold_chain_category_ids)
  }, [settings])

  function addMethod(e: FormEvent) {
    e.preventDefault()
    const method = newMethod.trim()
    if (method && !methods.includes(method)) setMethods([...methods, method])
    setNewMethod('')
  }

  function toggleCategory(id: string) {
    setColdChain(coldChain.includes(id) ? coldChain.filter(c => c !== id) : [...coldChain, id])
  }

  async function handleSave() {
    setSaving(true)
    setError('')
    setSaved(false)
    try {
      await save({ own_delivery_methods: methods, cold_chain_category_ids: coldChain })
      setSaved(true)
    } catch (err) {
      setError(apiErrorText(err) ?? t('settings.saveFailed'))
    } finally {
      setSaving(false)
    }
  }

  if (loading) return null
  return (
    <section className="px-4 py-3 rounded-xl bg-raised border border-line space-y-4 text-xs">
      <div>
        <h3 className="font-semibold text-ink">{t('settings.title')}</h3>
        <p className="text-2xs text-ink-4">{t('settings.description')}</p>
        {loadError && <p className="text-danger mt-1">{loadError}</p>}
      </div>

      <div className="space-y-1.5">
        <p className="font-semibold text-ink-2">{t('settings.methods')}</p>
        <p className="text-2xs text-ink-4">{t('settings.methodsHint')}</p>
        {methods.length === 0 && <p className="text-ink-4">{t('settings.noMethods')}</p>}
        <ul className="flex flex-wrap gap-1.5">
          {methods.map(m => (
            <li key={m} className="inline-flex items-center gap-1 px-2 py-0.5 rounded-full bg-fill font-mono text-ink">
              <span>{m}</span>
              {canEdit && (
                <button type="button" onClick={() => setMethods(methods.filter(x => x !== m))} aria-label={t('settings.removeMethod', { method: m })} className="text-ink-4 hover:text-ink">
                  <X size={11} />
                </button>
              )}
            </li>
          ))}
        </ul>
        {canEdit && (
          <form onSubmit={addMethod} className="flex gap-2">
            <input
              aria-label={t('settings.methodPlaceholder')} placeholder={t('settings.methodPlaceholder')} value={newMethod}
              onChange={e => setNewMethod(e.target.value)}
              className="flex-1 max-w-xs px-2.5 py-1.5 rounded-lg bg-surface border border-line text-ink font-mono"
            />
            <button type="submit" className="px-3 py-1.5 rounded-lg border border-line bg-surface font-semibold text-ink-2 hover:bg-hover">{t('settings.addMethod')}</button>
          </form>
        )}
      </div>

      <fieldset className="space-y-1.5">
        <legend className="font-semibold text-ink-2 flex items-center gap-1"><Snowflake size={12} className="text-accent" aria-hidden /> {t('settings.coldChain')}</legend>
        <p className="text-2xs text-ink-4">{t('settings.coldChainHint')}</p>
        <ul className="max-h-60 overflow-auto rounded-lg border border-line bg-surface p-2 space-y-0.5">
          {sortCategoriesHierarchically(categories).map(c => (
            <li key={c.id} style={{ paddingLeft: `${c.depth * 16}px` }}>
              <label className="flex items-center gap-2 text-ink">
                <input type="checkbox" checked={coldChain.includes(c.id)} onChange={() => toggleCategory(c.id)} disabled={!canEdit} className="accent-[rgb(var(--accent-solid))]" />
                {c.name}
              </label>
            </li>
          ))}
        </ul>
      </fieldset>

      {canEdit && (
        <button type="button" onClick={handleSave} disabled={saving} className="h-8 px-3 rounded-md bg-accent-solid hover:bg-accent-solid-hover font-semibold text-white disabled:opacity-60">
          {t('settings.save')}
        </button>
      )}
      {error && <p role="alert" className="text-danger">{error}</p>}
      {saved && <p role="status" className="text-success">{t('settings.saved')}</p>}
    </section>
  )
}
