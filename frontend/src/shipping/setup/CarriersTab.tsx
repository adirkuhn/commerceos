import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Check, Pencil, Plus, Trash2, X } from 'lucide-react'
import { useConfirm } from '../../components/common/useConfirm'
import { apiErrorText } from '../../api/apiErrorText'
import * as api from './api'
import type { Carrier } from './types'
import type { ShippingSetup } from './useShippingSetup'

const INPUT = 'h-8 px-2.5 rounded-lg bg-surface border border-line text-ink text-xs'

// The built-in carriers and the shop's own: add, rename or delete its own.
export function CarriersTab({ token, setup, canEdit }: { token: string; setup: ShippingSetup; canEdit: boolean }) {
  const { t } = useTranslation('shipping')
  const { confirm, confirmDialog } = useConfirm()
  const [name, setName] = useState('')
  const [renaming, setRenaming] = useState<{ key: string; name: string } | null>(null)
  const [error, setError] = useState('')
  const builtIn = setup.carriers.filter(c => c.built_in)
  const own = setup.carriers.filter(c => !c.built_in)

  async function run(action: () => Promise<unknown>): Promise<boolean> {
    setError('')
    try {
      await action()
      setup.refresh()
      return true
    } catch (e) {
      setError(apiErrorText(e) ?? t('setup.carriers.failed'))
      return false
    }
  }

  async function add(e: FormEvent) {
    e.preventDefault()
    if (await run(() => api.createCarrier(token, name))) setName('')
  }

  async function rename(e: FormEvent) {
    e.preventDefault()
    if (renaming && await run(() => api.renameCarrier(token, renaming.key, renaming.name))) setRenaming(null)
  }

  async function remove(c: Carrier) {
    if (!await confirm({ title: t('setup.carriers.deleteConfirm', { name: c.name }), confirmLabel: t('setup.carriers.delete', { name: c.name }), destructive: true })) return
    await run(() => api.deleteCarrier(token, c.key))
  }

  return (
    <div className="space-y-4">
      <p className="max-w-xl text-xs text-ink-3">{t('setup.carriers.text')}</p>
      {error && <p role="alert" className="text-xs text-danger bg-danger/10 rounded-lg px-3 py-2">{error}</p>}

      <section className="rounded-xl border border-line bg-raised px-4 py-3">
        <h3 className="caps-label-widest text-2xs font-bold text-ink-3 mb-2">{t('setup.carriers.builtIn')}</h3>
        <ul className="flex flex-wrap gap-1.5">
          {builtIn.map(c => <li key={c.key} className="px-2.5 py-1 rounded-full bg-fill text-xs font-medium text-ink-2">{c.name}</li>)}
        </ul>
      </section>

      <section className="rounded-xl border border-line bg-raised px-4 py-3" aria-label={t('setup.carriers.own')}>
        <h3 className="caps-label-widest text-2xs font-bold text-ink-3 mb-2">{t('setup.carriers.own')}</h3>
        {own.length === 0 && <p className="text-xs text-ink-4">{t('setup.carriers.ownEmpty')}</p>}
        <ul className="divide-y divide-line">
          {own.map(c => (
            <li key={c.key} className="flex items-center gap-2 py-2 text-xs" data-testid="own-carrier">
              {renaming?.key === c.key
                ? (
                  <form onSubmit={rename} className="flex flex-1 items-center gap-1.5">
                    <input autoFocus value={renaming.name} onChange={e => setRenaming({ key: c.key, name: e.target.value })} maxLength={100} required
                      aria-label={t('setup.carriers.name')} className={`${INPUT} flex-1`} />
                    <button type="submit" className="p-1.5 rounded text-success hover:bg-success/10" aria-label={t('setup.carriers.save')}><Check size={13} /></button>
                    <button type="button" onClick={() => setRenaming(null)} className="p-1.5 rounded text-ink-3 hover:bg-hover" aria-label={t('setup.carriers.cancel')}><X size={13} /></button>
                  </form>
                )
                : (
                  <>
                    <span className="flex-1 font-medium text-ink">{c.name}</span>
                    {canEdit && (
                      <>
                        <button type="button" onClick={() => setRenaming({ key: c.key, name: c.name })} className="p-1.5 rounded text-ink-3 hover:bg-hover hover:text-ink" aria-label={t('setup.carriers.rename', { name: c.name })}><Pencil size={13} /></button>
                        <button type="button" onClick={() => remove(c)} className="p-1.5 rounded text-ink-3 hover:bg-danger/10 hover:text-danger" aria-label={t('setup.carriers.delete', { name: c.name })}><Trash2 size={13} /></button>
                      </>
                    )}
                  </>
                )}
            </li>
          ))}
        </ul>
        {canEdit && (
          <form onSubmit={add} className="mt-2 flex items-center gap-2">
            <input value={name} onChange={e => setName(e.target.value)} maxLength={100} required placeholder={t('setup.carriers.name')}
              aria-label={t('setup.carriers.name')} className={`${INPUT} flex-1 max-w-xs`} />
            <button type="submit" className="flex items-center gap-1.5 h-8 px-3 rounded-lg border border-line bg-raised text-xs font-semibold text-ink-2 hover:bg-hover hover:text-ink">
              <Plus size={13} /> {t('setup.carriers.add')}
            </button>
          </form>
        )}
      </section>
      {confirmDialog}
    </div>
  )
}
