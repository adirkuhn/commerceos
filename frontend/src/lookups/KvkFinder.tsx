import { useState, type FormEvent } from 'react'
import { createPortal } from 'react-dom'
import { Building, Loader2, Search } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../api/apiErrorText'
import { Dialog } from '../components/common/Dialog'
import { getKvkProfile, searchKvk } from './api'
import { useLookupAvailability } from './useLookupAvailability'
import type { KvkProfile, KvkResult } from './types'

const overlay = 'fixed inset-0 z-50 flex items-center justify-center p-4'
const backdrop = 'absolute inset-0 dark:bg-black/60 bg-black/30'
const panel = 'relative w-full max-w-lg bg-raised rounded-xl shadow-2xl border border-line p-5 max-h-[90vh] overflow-auto space-y-3'
const input = 'flex-1 min-w-0 px-3 py-2 text-xs rounded-lg bg-surface border border-line text-ink-2 outline-none focus:ring-1 focus:ring-focus'
const primary = 'inline-flex items-center gap-1.5 px-3 py-2 rounded-lg bg-accent-solid text-white text-xs font-medium hover:bg-accent-solid-hover disabled:opacity-50'

interface Props {
  // What to search for at first: the name or KVK number already typed.
  initial: string
  // Fills the form with the picked business; the form saves it as usual.
  onPick: (profile: KvkProfile) => void
}

// KvkFinder is a "Find in KVK" link that opens a search of the Dutch
// business register, when KVK lookups are on. Picking a result fills the
// form; nothing is kept until the form is saved.
export function KvkFinder({ initial, onPick }: Props) {
  const { t } = useTranslation('lookups')
  const { kvk, kvk_source: source, token } = useLookupAvailability()
  const [open, setOpen] = useState(false)
  if (!kvk) return null
  return (
    <>
      <button type="button" onClick={() => setOpen(true)}
        className="inline-flex items-center gap-1 text-2xs font-medium text-accent hover:underline">
        <Building size={11} aria-hidden /> {t('kvk.find')}
      </button>
      {/* Portalled out of the host form, so its search form isn't nested in it. */}
      {open && createPortal(<KvkDialog token={token} website={source === 'website'} initial={initial} onClose={() => setOpen(false)} onPick={p => { onPick(p); setOpen(false) }} />, document.body)}
    </>
  )
}

function KvkDialog({ token, website, initial, onClose, onPick }: {
  token: string
  // Searches go to the experimental KVK website search.
  website: boolean
  initial: string
  onClose: () => void
  onPick: (p: KvkProfile) => void
}) {
  const { t } = useTranslation('lookups')
  const [query, setQuery] = useState(initial.trim())
  const [results, setResults] = useState<KvkResult[] | null>(null)
  const [busy, setBusy] = useState<'' | 'search' | string>('')
  const [error, setError] = useState('')

  async function search(e: FormEvent) {
    e.preventDefault()
    // React events bubble through portals: keep the host form from
    // submitting too.
    e.stopPropagation()
    setBusy('search')
    setError('')
    try {
      setResults(await searchKvk(token, query))
    } catch (err) {
      setError(apiErrorText(err) ?? t('kvk.failed'))
    } finally {
      setBusy('')
    }
  }

  async function pick(r: KvkResult) {
    const key = r.kvk_number + r.establishment_number
    setBusy(key)
    setError('')
    try {
      onPick(await getKvkProfile(token, r.kvk_number, r.establishment_number || undefined))
    } catch (err) {
      setError(apiErrorText(err) ?? t('kvk.failed'))
      setBusy('')
    }
  }

  return (
    <Dialog onClose={onClose} className={overlay} dismissible={busy === ''} label={t('kvk.title')}>
      <div className={backdrop} onClick={onClose} />
      <div className={panel}>
        <div>
          <h3 className="text-sm font-semibold text-ink">{t('kvk.title')}</h3>
          <p className="text-xs text-ink-4 mt-1">{t('kvk.intro')}</p>
          {website && <p className="text-2xs text-warning mt-1" data-testid="kvk-website-note">{t('kvk.websiteNote')}</p>}
        </div>
        <form onSubmit={e => void search(e)} className="flex gap-2">
          <label htmlFor="kvk-query" className="sr-only">{t('kvk.query')}</label>
          <input id="kvk-query" value={query} onChange={e => setQuery(e.target.value)} placeholder={t('kvk.placeholder')}
            autoComplete="off" className={input} />
          <button type="submit" disabled={busy !== '' || query.trim().length < 2} className={primary}>
            {busy === 'search' ? <Loader2 size={12} className="animate-spin" aria-hidden /> : <Search size={12} aria-hidden />}
            {t('kvk.search')}
          </button>
        </form>
        {error && <p role="alert" className="text-xs text-danger">{error}</p>}
        {results && results.length === 0 && <p role="status" className="text-xs text-ink-3">{t('kvk.none')}</p>}
        {results && results.length > 0 && (
          <ul className="divide-y divide-line border border-line rounded-lg" aria-label={t('kvk.results')}>
            {results.map(r => {
              const key = r.kvk_number + r.establishment_number
              return (
                <li key={key}>
                  <button type="button" onClick={() => void pick(r)} disabled={busy !== ''}
                    className="w-full text-left px-3 py-2 hover:bg-hover disabled:opacity-60 flex items-start gap-2">
                    <span className="flex-1 min-w-0">
                      <span className="block text-xs font-medium text-ink truncate">{r.name}</span>
                      <span className="block text-2xs text-ink-4">
                        {t('kvk.number', { number: r.kvk_number })}
                        {(r.street || r.city) && ` · ${[r.street, r.city].filter(Boolean).join(', ')}`}
                        {r.main && ` · ${t('kvk.main')}`}
                      </span>
                    </span>
                    {busy === key && <Loader2 size={12} className="animate-spin text-ink-4 mt-0.5" aria-label={t('kvk.loading')} />}
                  </button>
                </li>
              )
            })}
          </ul>
        )}
        <div className="flex justify-end">
          <button type="button" onClick={onClose} disabled={busy !== ''}
            className="px-3 py-1.5 rounded-lg border border-line bg-raised text-xs text-ink-2 hover:bg-hover disabled:opacity-50">
            {t('kvk.close')}
          </button>
        </div>
      </div>
    </Dialog>
  )
}
