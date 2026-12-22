import { useEffect, useId, useRef, useState, type KeyboardEvent } from 'react'
import { Loader2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { CodedApiError } from '../api/codedApiError'
import { getKvkProfile, searchKvk } from './api'
import { useLookupAvailability } from './useLookupAvailability'
import type { KvkProfile, KvkResult } from './types'

// Searches wait for a pause in typing and a few characters, so a name typed
// costs one or two lookups: KVK (and the website search above all) allows
// only so many a minute, for the shop and the server.
const MIN_CHARS = 3
const DELAY_MS = 300
const MAX_SHOWN = 8
// After KVK says "too many" or blocks a search, suggestions stop for a while
// instead of asking again on every key.
const PAUSE_MS = 60_000
const QUIET_CODES = new Set(['KVK_RATE_LIMITED', 'KVK_BLOCKED', 'KVK_UNAVAILABLE'])

// Shared by every name field on the page: a text searched once is not asked
// again, and a pause holds for all of them.
const answers = new Map<string, KvkResult[]>()
let pausedUntil = 0

/** Forgets the kept suggestions and any pause; for tests. */
export function forgetKvkSuggestions() {
  answers.clear()
  pausedUntil = 0
}

interface Props {
  id: string
  value: string
  onChange: (value: string) => void
  // The business chosen from the suggestions, with its details.
  onPick: (profile: KvkProfile) => void
  className?: string
  autoFocus?: boolean
}

// KvkNameInput is a company name field that suggests businesses from the
// KVK register while typing, when KVK lookups are on; otherwise a plain
// field. Choosing one fills the form; nothing is kept until it is saved.
export function KvkNameInput({ id, value, onChange, onPick, className, autoFocus }: Props) {
  const { t } = useTranslation('lookups')
  const { kvk, token } = useLookupAvailability()
  const listId = useId()
  // Only what someone types is searched, not the name a form opened with
  // or the one just chosen.
  const [typed, setTyped] = useState(false)
  const [results, setResults] = useState<KvkResult[]>([])
  const [open, setOpen] = useState(false)
  const [active, setActive] = useState(0)
  const [note, setNote] = useState<'' | 'paused' | 'searchFailed' | 'pickFailed'>('')
  const [picking, setPicking] = useState(false)
  // Bumped by every new search and choice: an older answer is dropped.
  const seq = useRef(0)
  // Bumped by every choice: only the latest one shows as loading.
  const pickSeq = useRef(0)
  const term = value.trim()

  useEffect(() => {
    if (!kvk || !typed) return
    const mine = ++seq.current
    const show = (r: KvkResult[]) => { setResults(r); setActive(0) }
    if (term.length < MIN_CHARS) { show([]); return }
    const key = `${token}\n${term.toLowerCase()}`
    const kept = answers.get(key)
    if (kept) { show(kept); return }
    if (Date.now() < pausedUntil) { show([]); return }
    const timer = setTimeout(() => {
      searchKvk(token, term).then(found => {
        const top = found.slice(0, MAX_SHOWN)
        answers.set(key, top)
        if (seq.current !== mine) return
        show(top)
        setNote('')
      }, err => {
        const quiet = err instanceof CodedApiError && QUIET_CODES.has(err.code)
        if (quiet) pausedUntil = Date.now() + PAUSE_MS
        if (seq.current !== mine) return
        show([])
        setNote(quiet ? 'paused' : 'searchFailed')
      })
    }, DELAY_MS)
    return () => clearTimeout(timer)
  }, [kvk, typed, term, token])

  const shown = kvk && open ? results : []

  async function choose(r: KvkResult) {
    const mine = ++seq.current
    const pick = ++pickSeq.current
    setOpen(false)
    setTyped(false)
    setPicking(true)
    setNote('')
    try {
      const profile = await getKvkProfile(token, r.kvk_number, r.establishment_number || undefined)
      // Dropped when the name was changed or another business chosen meanwhile.
      if (seq.current === mine && pickSeq.current === pick) onPick(profile)
    } catch {
      if (seq.current === mine && pickSeq.current === pick) setNote('pickFailed')
    } finally {
      if (pickSeq.current === pick) setPicking(false)
    }
  }

  function onKeyDown(e: KeyboardEvent<HTMLInputElement>) {
    if (shown.length === 0) return
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault()
      setActive(a => (a + (e.key === 'ArrowDown' ? 1 : shown.length - 1)) % shown.length)
    } else if (e.key === 'Enter') {
      // Choosing, not submitting the form around it.
      e.preventDefault()
      const r = shown[active]
      if (r) void choose(r)
    } else if (e.key === 'Escape') {
      e.preventDefault()
      e.stopPropagation()
      setOpen(false)
    }
  }

  const combobox = kvk ? {
    role: 'combobox' as const, 'aria-autocomplete': 'list' as const, 'aria-expanded': shown.length > 0, 'aria-controls': listId,
    ...(shown.length > 0 ? { 'aria-activedescendant': `${listId}-${active}` } : {}),
  } : {}

  return (
    <div className="relative">
      <input id={id} type="text" value={value} autoFocus={autoFocus} autoComplete="off" className={className} {...combobox}
        onChange={e => { onChange(e.target.value); setTyped(true); setOpen(true) }}
        onKeyDown={onKeyDown} onBlur={() => setOpen(false)} />
      {picking && <Loader2 size={12} className="absolute right-2.5 top-2.5 animate-spin text-ink-4" aria-label={t('kvk.loading')} />}
      {shown.length > 0 && (
        <ul id={listId} role="listbox" aria-label={t('kvk.suggestions')}
          className="absolute z-20 left-0 right-0 mt-1 max-h-72 overflow-auto rounded-lg border border-line bg-raised shadow-lg py-1">
          {shown.map((r, i) => (
            <li key={r.kvk_number + r.establishment_number} id={`${listId}-${i}`} role="option" aria-selected={i === active}
              // On mouse down, so the field keeps its focus and the list stays until chosen.
              onMouseDown={e => { e.preventDefault(); void choose(r) }}
              onMouseEnter={() => setActive(i)}
              className={`px-3 py-1.5 cursor-pointer ${i === active ? 'bg-hover' : ''}`}>
              <span className="block text-xs font-medium text-ink truncate">{r.name}</span>
              <span className="block text-2xs text-ink-4 truncate">
                {t('kvk.number', { number: r.kvk_number })}
                {(r.street || r.city) && ` · ${[r.street, r.city].filter(Boolean).join(', ')}`}
                {r.main && ` · ${t('kvk.main')}`}
              </span>
            </li>
          ))}
        </ul>
      )}
      {note && <p role="status" className="mt-1 text-2xs text-ink-4">{t(note === 'paused' ? 'kvk.suggestionsPaused' : note === 'searchFailed' ? 'kvk.failed' : 'kvk.suggestionFailed')}</p>}
    </div>
  )
}
