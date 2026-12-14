import clsx from 'clsx'
import { ChevronDown, Plus } from 'lucide-react'
import { useEffect, useId, useMemo, useRef, useState, type KeyboardEvent } from 'react'

export interface SearchOption {
  // '' stands for "none chosen" when the picker offers it.
  id: string
  label: string
  // A second, smaller line under the label (e.g. a translation); it is
  // searched as well.
  hint?: string
}

// A group of options shown first, before the full list (e.g. the most
// used), while nothing is searched for.
export interface FeaturedOptions {
  label: string
  ids: string[]
}

// An entry after the options that does something instead of picking one
// (e.g. adding a new choice).
export interface SearchAction {
  label: string
  onSelect: () => void
}

type Entry = { key: string; option: SearchOption; action?: undefined } | { key: string; option?: undefined; action: SearchAction }

// A choice from a list that can be searched: a button showing the value
// (role combobox) opens a panel with a search field and the options
// (role listbox). Arrow keys move, Enter picks, Escape closes. featured
// options come first under their own heading; action comes last.
export function SearchSelect({ value, options, onChange, label, searchLabel, placeholder, invalid, className, noMatches, featured, action }: {
  value: string | null
  options: SearchOption[]
  onChange: (id: string) => void
  // The accessible name of the button and the list.
  label: string
  searchLabel: string
  // Shown when nothing is chosen.
  placeholder?: string
  invalid?: boolean
  className?: string
  noMatches: string
  featured?: FeaturedOptions
  action?: SearchAction
}) {
  const id = useId()
  const listId = `${id}-list`
  const [open, setOpen] = useState(false)
  const [query, setQuery] = useState('')
  const [active, setActive] = useState(0)
  const root = useRef<HTMLDivElement>(null)
  const button = useRef<HTMLButtonElement>(null)

  const top = useMemo(() => {
    if (!featured || query.trim() !== '') return []
    return featured.ids.flatMap(f => options.filter(o => o.id === f)).map(o => ({ key: `top-${o.id}`, option: o }))
  }, [featured, options, query])
  const rest = useMemo(() => {
    const q = query.trim().toLowerCase()
    return (q === '' ? options : options.filter(o => o.label.toLowerCase().includes(q) || !!o.hint?.toLowerCase().includes(q))).map(o => ({ key: `all-${o.id}`, option: o }))
  }, [options, query])
  const entries: Entry[] = useMemo(() => [...top, ...rest, ...(action ? [{ key: 'action', action }] : [])], [top, rest, action])
  const current = options.find(o => o.id === (value ?? ''))

  useEffect(() => {
    if (!open) return
    const close = (e: MouseEvent) => { if (!root.current?.contains(e.target as Node)) setOpen(false) }
    document.addEventListener('mousedown', close)
    return () => document.removeEventListener('mousedown', close)
  }, [open])

  function show() {
    setQuery('')
    setActive(Math.max(0, entries.findIndex(e => e.option?.id === (value ?? ''))))
    setOpen(true)
  }

  function choose(e: Entry) {
    setOpen(false)
    if (e.action) {
      e.action.onSelect()
      return
    }
    button.current?.focus()
    if (e.option.id !== (value ?? '')) onChange(e.option.id)
  }

  function onKey(e: KeyboardEvent<HTMLInputElement>) {
    switch (e.key) {
      case 'ArrowDown':
        e.preventDefault()
        setActive(a => Math.min(entries.length - 1, a + 1))
        break
      case 'ArrowUp':
        e.preventDefault()
        setActive(a => Math.max(0, a - 1))
        break
      case 'Enter':
        e.preventDefault()
        if (entries[active]) choose(entries[active])
        break
      case 'Escape':
        e.preventDefault()
        setOpen(false)
        button.current?.focus()
        break
      case 'Tab':
        setOpen(false)
        break
    }
  }

  const row = (e: Entry, i: number) => {
    const picked = !!e.option && e.option.id === (value ?? '')
    return (
      <div key={e.key} id={`${id}-o-${i}`} role="option" aria-selected={picked}
        onMouseDown={ev => ev.preventDefault()} onClick={() => choose(e)} onMouseEnter={() => setActive(i)}
        className={clsx('cursor-pointer px-2.5 py-1.5 text-sm', i === active && 'bg-hover', picked && 'font-medium text-accent',
          e.action && 'flex items-center gap-1.5 border-t border-line text-accent')}>
        {e.action
          ? <><Plus size={13} aria-hidden />{e.action.label}</>
          : <>{e.option.label}{e.option.hint && <span className="block text-2xs font-normal text-ink-4">{e.option.hint}</span>}</>}
      </div>
    )
  }

  return (
    <div ref={root} className="relative min-w-0">
      <button ref={button} type="button" role="combobox" aria-label={label} aria-haspopup="listbox" aria-expanded={open}
        aria-controls={listId} aria-invalid={invalid || undefined}
        onClick={() => (open ? setOpen(false) : show())}
        onKeyDown={e => { if (e.key === 'ArrowDown' && !open) { e.preventDefault(); show() } }}
        className={clsx('flex w-full items-center justify-between gap-1 text-left', className, !current && 'text-ink-4', invalid && 'text-danger border-danger/40')}>
        <span className="truncate">{current?.label ?? placeholder ?? ''}</span>
        <ChevronDown size={12} aria-hidden className="shrink-0 text-ink-4" />
      </button>
      {open && (
        <div className="absolute z-20 mt-1 w-56 max-w-[80vw] rounded-lg border border-line bg-raised shadow-lg">
          <input type="search" autoFocus value={query} aria-label={searchLabel} placeholder={searchLabel} autoComplete="off"
            aria-controls={listId} aria-autocomplete="list" aria-activedescendant={entries[active] ? `${id}-o-${active}` : undefined}
            onChange={e => { setQuery(e.target.value); setActive(0) }} onKeyDown={onKey}
            className="w-full rounded-t-lg border-b border-line bg-transparent px-2.5 py-1.5 text-sm outline-none" />
          <div id={listId} role="listbox" aria-label={label} className="max-h-60 overflow-y-auto py-1">
            {rest.length === 0 && <p className="px-2.5 py-1.5 text-xs text-ink-4">{noMatches}</p>}
            {top.length > 0 && featured && (
              <div role="group" aria-labelledby={`${id}-top`} className="border-b border-line pb-1 mb-1">
                <div id={`${id}-top`} role="presentation" className="px-2.5 pt-1 pb-0.5 text-2xs font-semibold uppercase tracking-wide text-ink-4">{featured.label}</div>
                {top.map((e, i) => row(e, i))}
              </div>
            )}
            {rest.map((e, i) => row(e, top.length + i))}
            {action && row(entries[entries.length - 1], entries.length - 1)}
          </div>
        </div>
      )}
    </div>
  )
}
