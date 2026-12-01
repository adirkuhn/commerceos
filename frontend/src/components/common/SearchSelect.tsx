import clsx from 'clsx'
import { ChevronDown } from 'lucide-react'
import { useEffect, useId, useMemo, useRef, useState, type KeyboardEvent } from 'react'

export interface SearchOption {
  // '' stands for "none chosen" when the picker offers it.
  id: string
  label: string
}

// A choice from a list that can be searched: a button showing the value
// (role combobox) opens a panel with a search field and the options
// (role listbox). Arrow keys move, Enter picks, Escape closes.
export function SearchSelect({ value, options, onChange, label, searchLabel, placeholder, invalid, className, noMatches }: {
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
}) {
  const id = useId()
  const listId = `${id}-list`
  const [open, setOpen] = useState(false)
  const [query, setQuery] = useState('')
  const [active, setActive] = useState(0)
  const root = useRef<HTMLDivElement>(null)
  const button = useRef<HTMLButtonElement>(null)

  const shown = useMemo(() => {
    const q = query.trim().toLowerCase()
    return q === '' ? options : options.filter(o => o.label.toLowerCase().includes(q))
  }, [options, query])
  const current = options.find(o => o.id === (value ?? ''))

  useEffect(() => {
    if (!open) return
    const close = (e: MouseEvent) => { if (!root.current?.contains(e.target as Node)) setOpen(false) }
    document.addEventListener('mousedown', close)
    return () => document.removeEventListener('mousedown', close)
  }, [open])

  function show() {
    setQuery('')
    setActive(Math.max(0, options.findIndex(o => o.id === (value ?? ''))))
    setOpen(true)
  }

  function pick(o: SearchOption) {
    setOpen(false)
    button.current?.focus()
    if (o.id !== (value ?? '')) onChange(o.id)
  }

  function onKey(e: KeyboardEvent<HTMLInputElement>) {
    switch (e.key) {
      case 'ArrowDown':
        e.preventDefault()
        setActive(a => Math.min(shown.length - 1, a + 1))
        break
      case 'ArrowUp':
        e.preventDefault()
        setActive(a => Math.max(0, a - 1))
        break
      case 'Enter':
        e.preventDefault()
        if (shown[active]) pick(shown[active])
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
            aria-controls={listId} aria-autocomplete="list" aria-activedescendant={shown[active] ? `${id}-o-${active}` : undefined}
            onChange={e => { setQuery(e.target.value); setActive(0) }} onKeyDown={onKey}
            className="w-full rounded-t-lg border-b border-line bg-transparent px-2.5 py-1.5 text-sm outline-none" />
          <div id={listId} role="listbox" aria-label={label} className="max-h-60 overflow-y-auto py-1">
            {shown.length === 0 && <p className="px-2.5 py-1.5 text-xs text-ink-4">{noMatches}</p>}
            {shown.map((o, i) => (
              <div key={o.id || '-'} id={`${id}-o-${i}`} role="option" aria-selected={o.id === (value ?? '')}
                onMouseDown={e => e.preventDefault()} onClick={() => pick(o)} onMouseEnter={() => setActive(i)}
                className={clsx('cursor-pointer px-2.5 py-1.5 text-sm', i === active && 'bg-hover', o.id === (value ?? '') && 'font-medium text-accent')}>
                {o.label}
              </div>
            ))}
          </div>
        </div>
      )}
    </div>
  )
}
