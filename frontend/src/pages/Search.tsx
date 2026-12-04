import { useEffect, useMemo, useState } from 'react'
import { Link, useSearchParams } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import clsx from 'clsx'
import { Search as SearchIcon } from 'lucide-react'
import { useAuth } from '../auth/AuthContext'
import { Highlighted, queryWords } from '../search/highlight'
import { KIND_ENTITY, rowsOf, SEARCH_KINDS, type SearchKind } from '../search/results'
import { MIN_QUERY_LENGTH, useGlobalSearch } from '../search/useGlobalSearch'
import { KIND_ICON, KIND_LABEL_KEY, countLabel } from '../components/layout/TopbarSearch'
import { EntityHoverCard } from '../entities/EntityHoverCard'

// The most results of each kind the page shows (the API's maximum).
const LIMIT = 50

function isKind(v: string | null): v is SearchKind {
  return v !== null && (SEARCH_KINDS as readonly string[]).includes(v)
}

// All results for a query (/search?q=...&type=...): every kind, or one,
// with the matched words marked. The URL holds the query and the filter,
// so refresh and Back keep them.
export default function Search() {
  const { t } = useTranslation('layout')
  const { token } = useAuth()
  const [params, setParams] = useSearchParams()
  const query = params.get('q') ?? ''
  const type = params.get('type')
  const kind = isKind(type) ? type : null
  const [draft, setDraft] = useState(query)
  useEffect(() => setDraft(query), [query])

  const found = useGlobalSearch(token ?? '', query, LIMIT)
  const words = useMemo(() => queryWords(query), [query])

  const update = (next: { q?: string; type?: SearchKind | null }) => {
    const p = new URLSearchParams(params)
    if (next.q !== undefined) p.set('q', next.q)
    if (next.type !== undefined) {
      if (next.type) p.set('type', next.type)
      else p.delete('type')
    }
    setParams(p, { replace: true })
  }

  const groups = found.result
    ? SEARCH_KINDS.filter(k => kind === null || k === kind).map(k => ({ kind: k, rows: rowsOf(k, found.result!, t) }))
    : []
  const total = groups.reduce((n, g) => n + g.rows.length, 0)
  const counts = found.result ? Object.fromEntries(SEARCH_KINDS.map(k => [k, rowsOf(k, found.result!, t).length])) as Record<SearchKind, number> : null

  return (
    <div className="max-w-3xl mx-auto px-4 sm:px-6 py-6 space-y-5">
      <form role="search" onSubmit={e => { e.preventDefault(); update({ q: draft.trim() }) }}
        className="flex items-center gap-2 h-10 px-3 rounded-md border border-line bg-surface focus-within:border-accent focus-within:ring-2 focus-within:ring-accent/20">
        <SearchIcon size={16} className="text-ink-4" aria-hidden />
        <input type="search" value={draft} onChange={e => setDraft(e.target.value)} aria-label={t('ui.searchEverything')}
          placeholder={t('ui.searchPlaceholder')} className="flex-1 bg-transparent text-sm text-ink outline-none" />
      </form>

      <div role="group" aria-label={t('ui.searchFilter')} className="flex flex-wrap gap-1.5">
        {([null, ...SEARCH_KINDS] as (SearchKind | null)[]).map(k => {
          const on = k === kind
          const label = k ? t(KIND_LABEL_KEY[k]) : t('ui.searchAllKinds')
          const n = counts ? (k ? counts[k] : Object.values(counts).reduce((a, b) => a + b, 0)) : null
          return (
            <button key={k ?? 'all'} type="button" aria-pressed={on} onClick={() => update({ type: k })}
              className={clsx('h-7 px-2.5 rounded-md border text-xs font-semibold transition-colors',
                on ? 'bg-accent-solid border-accent-solid text-white' : 'border-line text-ink-3 hover:bg-hover hover:text-ink')}>
              {label}{n !== null && <span className="ml-1.5 tabular-nums opacity-80">{n}</span>}
            </button>
          )
        })}
      </div>

      {found.error && <p role="alert" className="text-sm text-danger">{found.error}</p>}
      {query.trim().length < MIN_QUERY_LENGTH && <p className="text-sm text-ink-4">{t('ui.searchTypeMore')}</p>}
      {found.loading && <p className="text-sm text-ink-4">{t('ui.searching')}</p>}
      {found.result && !found.loading && total === 0 && <p className="text-sm text-ink-4">{t('ui.searchNothing', { query: query.trim() })}</p>}

      {!found.loading && groups.filter(g => g.rows.length > 0).map(g => {
        const Icon = KIND_ICON[g.kind]
        return (
          <section key={g.kind} aria-label={t(KIND_LABEL_KEY[g.kind])}>
            <h2 className="flex items-center gap-1.5 caps-label-widest text-2xs font-semibold text-ink-4 mb-1.5">
              <Icon size={12} aria-hidden className="text-ink-3" />
              <span>{t(KIND_LABEL_KEY[g.kind])}</span>
              <span data-testid="search-group-count" className="tabular-nums font-medium normal-case tracking-normal rounded-full bg-sunken px-1.5 text-ink-3">
                {countLabel(g.rows.length, LIMIT)}
              </span>
            </h2>
            <ul className="rounded-lg border border-line bg-raised divide-y divide-line">
              {g.rows.map(r => (
                <li key={r.id}>
                  <Link to={r.to} className="flex items-center gap-3 px-3 py-2 hover:bg-hover">
                    <Icon size={15} className="text-ink-3 shrink-0" aria-hidden />
                    <span className="flex-1 min-w-0">
                      <span className="block truncate text-sm text-ink-2">
                        {(() => {
                          const entity = KIND_ENTITY[r.kind]
                          const label = <Highlighted text={r.label} words={words} />
                          return entity ? <EntityHoverCard type={entity} id={r.id}>{label}</EntityHoverCard> : label
                        })()}
                      </span>
                      {r.sublabel && <span className="block truncate text-2xs text-ink-4"><Highlighted text={r.sublabel} words={words} /></span>}
                    </span>
                  </Link>
                </li>
              ))}
            </ul>
          </section>
        )
      })}
    </div>
  )
}
