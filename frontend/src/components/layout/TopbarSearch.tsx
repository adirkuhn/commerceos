import { useEffect, useId, useMemo, useRef, useState, type ElementType } from 'react'
import { useNavigate } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import clsx from 'clsx'
import { ArrowRight, BookOpen, Factory, FileInput, Landmark, Loader2, Package, Search, ShoppingCart, Users, X } from 'lucide-react'
import { useAuth } from '../../auth/AuthContext'
import { useApp } from '../../context/AppContext'
import { useModules } from '../../modules/ModulesProvider'
import { pageAllowed } from '../../modules/modules'
import { shortcutFor } from '../../shortcuts/pageShortcuts'
import { Highlighted, queryWords } from '../../search/highlight'
import { rowsOf, SEARCH_KINDS, type SearchKind } from '../../search/results'
import { MIN_QUERY_LENGTH, useGlobalSearch } from '../../search/useGlobalSearch'
import { searchPath } from '../../search/searchPath'
import type { NavItem } from '../../types'
import { HOME_LINK, REPORT_SECTIONS, navGroupsForRole, navTitle, type NavLink } from './navConfig'

// How many results of each kind the box shows; the rest are one click away.
// It asks for a few more, to say how many there are (FETCH_PER_KIND or
// more reads as "10+").
const PER_KIND = 3
export const FETCH_PER_KIND = 10
const MAX_PAGES = 4

// The places an empty box offers, when their module is on.
const PLACES: NavItem[] = ['dashboard', 'sales-orders', 'quotes', 'customers', 'products', 'inventory']

export const KIND_ICON: Record<SearchKind, ElementType> = {
  sales_orders: ShoppingCart, customers: Users, products: Package, suppliers: Factory,
  incoming_documents: FileInput, bank_transactions: Landmark, journal_entries: BookOpen,
}

export const KIND_LABEL_KEY = {
  sales_orders: 'ui.sectionSalesOrders', customers: 'ui.sectionCustomers', products: 'ui.sectionProducts', suppliers: 'ui.sectionSuppliers',
  incoming_documents: 'ui.sectionIncoming', bank_transactions: 'ui.sectionBankTransactions', journal_entries: 'ui.sectionJournalEntries',
} as const

const KIND_SHOW_ALL_KEY = {
  sales_orders: 'ui.searchShowAllSalesOrders', customers: 'ui.searchShowAllCustomers', products: 'ui.searchShowAllProducts', suppliers: 'ui.searchShowAllSuppliers',
  incoming_documents: 'ui.searchShowAllIncoming', bank_transactions: 'ui.searchShowAllBankTransactions', journal_entries: 'ui.searchShowAllJournalEntries',
} as const

// countLabel is a group's count as shown: "10+" when the search stopped
// counting.
export function countLabel(n: number, cap = FETCH_PER_KIND): string {
  return n >= cap ? `${cap}+` : String(n)
}

interface Row {
  key: string
  // The row's plain name for screen readers (label may hold <mark>s).
  name: string
  icon: ElementType
  label: React.ReactNode
  sublabel?: React.ReactNode
  hint?: string
  go: () => void
}

const isMac = typeof navigator !== 'undefined' && /Mac|iPhone|iPad/.test(navigator.platform)

function fold(s: string): string {
  return s.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase()
}

// The search box in the top bar: Ctrl K (⌘K on a Mac) jumps to it from
// anywhere; an empty box offers places to go; typing shows matching pages
// and a few results of each kind, with a link to all of them. Arrows move,
// Enter opens, Escape closes. On a phone it opens over the top bar.
export default function TopbarSearch() {
  const { t } = useTranslation('layout')
  const { token, user } = useAuth()
  const { setActiveNav } = useApp()
  const { isOn } = useModules()
  const navigate = useNavigate()
  const input = useRef<HTMLInputElement>(null)
  const box = useRef<HTMLDivElement>(null)
  const listId = useId()
  const [query, setQuery] = useState('')
  const [open, setOpen] = useState(false)
  const [expanded, setExpanded] = useState(false) // phone: box over the top bar
  const [selected, setSelected] = useState(0)
  const found = useGlobalSearch(open ? token ?? '' : '', query, FETCH_PER_KIND)
  const words = useMemo(() => queryWords(query), [query])

  // Ctrl K / ⌘K from anywhere.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && !e.altKey && !e.shiftKey && e.key.toLowerCase() === 'k') {
        e.preventDefault()
        setExpanded(true)
        setOpen(true)
        requestAnimationFrame(() => { input.current?.focus(); input.current?.select() })
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [])

  // A click outside closes the box.
  useEffect(() => {
    if (!open) return
    const onDown = (e: MouseEvent) => { if (!box.current?.contains(e.target as Node)) close() }
    document.addEventListener('mousedown', onDown)
    return () => document.removeEventListener('mousedown', onDown)
  }, [open])

  function close() {
    setOpen(false)
    setExpanded(false)
    setSelected(0)
  }

  function finish() {
    close()
    setQuery('')
    input.current?.blur()
  }

  const goPage = (nav: NavItem) => () => { setActiveNav(nav); finish() }
  const goTo = (to: string) => () => { navigate(to); finish() }

  const pageLink = (link: NavLink): Row => ({
    key: `page-${link.id}`, name: navTitle(link.id), icon: link.icon, label: <Highlighted text={navTitle(link.id)} words={words} />,
    hint: shortcutFor(link.id), go: goPage(link.id),
  })

  const allLinks = [HOME_LINK, ...navGroupsForRole(user?.role, isOn).flatMap(g => g.items), ...(isOn('reports') ? REPORT_SECTIONS.flatMap(s => s.items).filter(i => pageAllowed(i.id, isOn)) : [])]
    .filter((l, i, all) => all.findIndex(o => o.id === l.id) === i)

  const trimmed = query.trim()
  // A section is a group of rows under a heading; kind and count are set
  // for a kind of record.
  const sections: { title: string; rows: Row[]; kind?: SearchKind; count?: number }[] = []
  if (trimmed === '') {
    const places = PLACES.filter(p => pageAllowed(p, isOn)).map(p => allLinks.find(l => l.id === p)).filter((l): l is NavLink => !!l)
    sections.push({ title: t('ui.searchPlaces'), rows: places.map(pageLink) })
  } else {
    const q = fold(trimmed)
    const pages = allLinks.filter(l => fold(navTitle(l.id)).includes(q)).slice(0, MAX_PAGES)
    if (pages.length) sections.push({ title: t('ui.searchPages'), rows: pages.map(pageLink) })
    if (found.result) {
      for (const kind of SEARCH_KINDS) {
        const all = rowsOf(kind, found.result, t)
        const rows: Row[] = all.slice(0, PER_KIND).map(r => ({
          key: `${kind}-${r.id}`, name: [r.label, r.sublabel].filter(Boolean).join(', '), icon: KIND_ICON[kind],
          label: <Highlighted text={r.label} words={words} />,
          sublabel: r.sublabel ? <Highlighted text={r.sublabel} words={words} /> : undefined,
          go: goTo(r.to),
        }))
        if (all.length > PER_KIND) {
          const name = t(KIND_SHOW_ALL_KEY[kind], { count: countLabel(all.length) })
          rows.push({ key: `${kind}-all`, name, icon: ArrowRight, label: <span className="text-accent">{name}</span>, go: goTo(searchPath(trimmed, kind)) })
        }
        if (rows.length) sections.push({ title: t(KIND_LABEL_KEY[kind]), rows, kind, count: all.length })
      }
    }
    if (trimmed.length >= MIN_QUERY_LENGTH) {
      sections.push({ title: '', rows: [{ key: 'all', name: t('ui.searchShowAll', { query: trimmed }), icon: ArrowRight, label: t('ui.searchShowAll', { query: trimmed }), go: goTo(searchPath(trimmed)) }] })
    }
  }
  const rows = sections.flatMap(s => s.rows)
  const recordCount = found.result ? SEARCH_KINDS.reduce((n, k) => n + rowsOf(k, found.result!, t).length, 0) : 0
  const active = Math.min(selected, Math.max(rows.length - 1, 0))
  const optionId = (i: number) => `${listId}-${i}`

  function onKeyDown(e: React.KeyboardEvent) {
    if (e.key === 'Escape') {
      e.preventDefault()
      finish()
    } else if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault()
      setOpen(true)
      const step = e.key === 'ArrowDown' ? 1 : -1
      setSelected(i => (rows.length === 0 ? 0 : (Math.min(i, rows.length - 1) + step + rows.length) % rows.length))
    } else if (e.key === 'Enter') {
      e.preventDefault()
      rows[active]?.go()
    }
  }

  useEffect(() => {
    if (open) document.getElementById(optionId(active))?.scrollIntoView?.({ block: 'nearest' })
  })

  let index = -1
  return (
    <>
      {/* Phone: a button opens the box over the top bar. */}
      <button type="button" onClick={() => { setExpanded(true); setOpen(true); requestAnimationFrame(() => input.current?.focus()) }}
        aria-label={t('ui.searchOpen')}
        className="sm:hidden w-9 h-9 flex items-center justify-center rounded-md hover:bg-hover">
        <Search size={18} className="text-ink-2" aria-hidden />
      </button>
      <div
        ref={box}
        className={clsx(
          'relative min-w-0 sm:flex-1 sm:max-w-md',
          expanded ? 'max-sm:absolute max-sm:inset-x-0 max-sm:top-0 max-sm:h-14 max-sm:z-50 max-sm:flex max-sm:items-center max-sm:gap-2 max-sm:px-3 max-sm:bg-surface' : 'max-sm:hidden',
        )}
      >
        <div className="flex-1 flex items-center gap-2 h-9 px-3 rounded-md border border-line bg-sunken focus-within:bg-surface focus-within:border-accent focus-within:ring-2 focus-within:ring-accent/20">
          {found.loading ? <Loader2 size={14} className="text-ink-4 shrink-0 animate-spin" aria-hidden /> : <Search size={14} className="text-ink-4 shrink-0" aria-hidden />}
          <input
            ref={input}
            type="search"
            role="combobox"
            aria-label={t('ui.searchEverything')}
            aria-expanded={open && rows.length > 0}
            aria-controls={listId}
            aria-autocomplete="list"
            aria-activedescendant={open && rows.length > 0 ? optionId(active) : undefined}
            aria-keyshortcuts={isMac ? 'Meta+K' : 'Control+K'}
            value={query}
            placeholder={t('ui.searchPlaceholder')}
            onFocus={() => setOpen(true)}
            onChange={e => { setQuery(e.target.value); setSelected(0); setOpen(true) }}
            onKeyDown={onKeyDown}
            className="flex-1 min-w-0 bg-transparent text-sm text-ink placeholder-ink-4 outline-none [&::-webkit-search-cancel-button]:hidden"
          />
          {!open && <kbd className="hidden sm:inline text-2xs text-ink-4 font-mono border border-line bg-surface px-1.5 py-0.5 rounded">{isMac ? '⌘K' : 'Ctrl K'}</kbd>}
        </div>
        {expanded && (
          <button type="button" onClick={finish} aria-label={t('ui.searchClose')} className="sm:hidden w-9 h-9 flex items-center justify-center rounded-md hover:bg-hover">
            <X size={18} className="text-ink-2" aria-hidden />
          </button>
        )}

        {open && (
          <div className="absolute left-0 right-0 sm:right-auto sm:w-[max(100%,28rem)] top-full mt-1 max-sm:mx-3 z-50 rounded-lg border border-line bg-raised shadow-popover overflow-hidden">
            <div id={listId} role="listbox" aria-label={t('ui.results')} className="max-h-[min(28rem,70vh)] overflow-y-auto py-1">
              {found.error && <p role="alert" className="px-3 py-2 text-xs text-danger">{found.error}</p>}
              {trimmed.length >= MIN_QUERY_LENGTH && !found.loading && found.result && recordCount === 0 && (
                <p className="px-3 py-2 text-xs text-ink-4">{t('ui.searchNothing', { query: trimmed })}</p>
              )}
              {sections.map(section => (
                <div key={section.title || 'all'} role="group" aria-label={section.title || undefined} className={clsx(!section.title && 'border-t border-line mt-1 pt-1')}>
                  {section.title && <GroupHeading title={section.title} kind={section.kind} count={section.count} />}
                  {section.rows.map(row => {
                    index += 1
                    const i = index
                    const Icon = row.icon
                    return (
                      <div
                        key={row.key}
                        id={optionId(i)}
                        role="option"
                        aria-label={row.hint ? `${row.name} (${row.hint})` : row.name}
                        aria-selected={i === active}
                        onMouseDown={e => e.preventDefault()}
                        onClick={row.go}
                        onMouseMove={() => setSelected(i)}
                        className={clsx('flex items-center gap-2.5 px-3 py-1.5 cursor-pointer text-sm', i === active ? 'bg-hover' : '')}
                      >
                        <Icon size={15} className="text-ink-3 shrink-0" aria-hidden />
                        <span className="flex-1 min-w-0">
                          <span className="block truncate text-ink-2">{row.label}</span>
                          {row.sublabel && <span className="block truncate text-2xs text-ink-4">{row.sublabel}</span>}
                        </span>
                        {row.hint && <kbd className="text-2xs text-ink-4 font-mono shrink-0">{row.hint}</kbd>}
                      </div>
                    )
                  })}
                </div>
              ))}
            </div>
            <p className="flex items-center gap-1.5 px-3 py-1.5 border-t border-line text-2xs text-ink-4" aria-hidden="true">
              <kbd className="font-mono">↑</kbd><kbd className="font-mono">↓</kbd><span className="mr-2">{t('ui.searchKeysMove')}</span>
              <kbd className="font-mono">{t('ui.keyEnter')}</kbd><span className="mr-2">{t('ui.searchKeysOpen')}</span>
              <kbd className="font-mono">{t('ui.keyEsc')}</kbd><span>{t('ui.searchKeysClose')}</span>
            </p>
          </div>
        )}
      </div>
    </>
  )
}

// The heading over a group of results: the kind's icon, its name and how
// many were found.
function GroupHeading({ title, kind, count }: { title: string; kind?: SearchKind; count?: number }) {
  const Icon = kind ? KIND_ICON[kind] : null
  return (
    <p className="flex items-center gap-1.5 px-3 pt-2.5 pb-1 caps-label-widest text-2xs font-semibold text-ink-4">
      {Icon && <Icon size={12} aria-hidden className="text-ink-3" />}
      <span className="flex-1 min-w-0 truncate">{title}</span>
      {count !== undefined && (
        <span data-testid="search-group-count" className="tabular-nums font-medium normal-case tracking-normal rounded-full bg-sunken px-1.5 text-ink-3">
          {countLabel(count)}
        </span>
      )}
    </p>
  )
}
