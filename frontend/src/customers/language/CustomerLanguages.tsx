import { useState } from 'react'
import { Link } from 'react-router-dom'
import { Languages } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../../api/apiErrorText'
import { customerName } from '../identity/customerIdentity'
import type { Customer, DocumentLanguage } from '../types'
import { hasNoLanguage, SET_LANGUAGES } from './customerLanguage'

const button = 'flex items-center gap-1.5 px-2.5 py-1 rounded-lg border border-line bg-raised text-xs font-medium text-ink-2 hover:bg-hover disabled:opacity-50'

// CustomerLanguages gives many customers their language at once (#297):
// "No language set (n)" above the list, opening to the customers shown
// that have none. Staff untick any to leave, pick the language and set
// it. Their invoices, quotes and messages are then written in it. Nothing
// shows while every customer shown has one.
export function CustomerLanguages({ customers, set, linkTo, onSet }: {
  // customers: the list as shown (search applied).
  customers: Customer[]
  set: (ids: string[], language: DocumentLanguage) => Promise<unknown>
  linkTo: (id: string) => string
  onSet: () => void
}) {
  const { t } = useTranslation(['customers', 'common'])
  const [skipped, setSkipped] = useState<Set<string>>(new Set())
  const [open, setOpen] = useState(false)
  const [language, setLanguage] = useState<DocumentLanguage>('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  const without = customers.filter(hasNoLanguage)
  if (without.length === 0 && !error) return null
  const chosen = without.filter(c => !skipped.has(c.id)).map(c => c.id)

  function toggle(id: string) {
    setSkipped(s => {
      const next = new Set(s)
      if (next.has(id)) next.delete(id)
      else next.add(id)
      return next
    })
  }

  async function apply() {
    setBusy(true)
    setError('')
    try {
      await set(chosen, language)
      setSkipped(new Set())
      onSet()
    } catch (e) {
      setError(apiErrorText(e) ?? t('language.failed'))
    } finally {
      setBusy(false)
    }
  }

  return (
    <section className="border-b border-line bg-sunken px-5 py-2 text-xs shrink-0" aria-label={t('language.title')}>
      <div className="flex flex-wrap items-center gap-2">
        <Languages size={13} className="text-ink-4" />
        <span className="font-medium text-ink">{t('language.titleCount', { count: without.length })}</span>
        <span className="text-ink-4">{t('language.intro')}</span>
        {without.length > 0 && (
          <button type="button" onClick={() => setOpen(o => !o)} aria-expanded={open} className="ml-auto text-accent hover:underline">
            {open ? t('language.hide') : t('language.review')}
          </button>
        )}
      </div>
      {error && <p role="alert" className="mt-1 text-danger">{error}</p>}
      {open && without.length > 0 && (
        <div className="mt-2 space-y-2">
          <div className="max-h-[40vh] overflow-auto rounded-md border border-line bg-raised">
            <table className="w-full">
              <thead className="sticky top-0 bg-sunken">
                <tr className="text-left text-ink-4">
                  <th className="w-8 px-2 py-1.5" />
                  <th className="px-2 py-1.5 font-medium">{t('common:fields.customer')}</th>
                  <th className="px-2 py-1.5 font-medium">{t('list.colLocation')}</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-line/60">
                {without.map(c => (
                  <tr key={c.id}>
                    <td className="px-2 py-1.5">
                      <input type="checkbox" aria-label={customerName(c) || c.email || c.id} checked={!skipped.has(c.id)} onChange={() => toggle(c.id)} />
                    </td>
                    <td className="px-2 py-1.5">
                      <Link to={linkTo(c.id)} className="text-ink hover:underline">{customerName(c) || c.email || c.id}</Link>
                      {c.client_number && <span className="ml-1.5 text-2xs text-ink-4 tabular-nums">#{c.client_number}</span>}
                    </td>
                    <td className="px-2 py-1.5 text-ink-3">{[c.billing?.city, c.billing?.country].filter(Boolean).join(', ') || '—'}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          <p className="text-ink-4">{t('language.notFromCountry')}</p>
          <div className="flex flex-wrap items-center justify-end gap-2">
            <label htmlFor="customer-languages-language" className="text-ink-3">{t('language.choose')}</label>
            <select id="customer-languages-language" value={language} onChange={e => setLanguage(e.target.value as DocumentLanguage)}
              className="px-2 py-1 rounded-lg bg-raised border border-line text-ink-2">
              <option value="">{t('language.pick')}</option>
              {SET_LANGUAGES.map(l => <option key={l.value} value={l.value}>{t(`edit.invoicing.languages.${l.key}`)}</option>)}
            </select>
            <button type="button" className={button} disabled={busy || chosen.length === 0 || language === ''} onClick={apply}>
              <Languages size={12} /> {t('language.set', { count: chosen.length })}
            </button>
          </div>
        </div>
      )}
    </section>
  )
}
