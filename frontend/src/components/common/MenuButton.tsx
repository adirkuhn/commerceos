import clsx from 'clsx'
import { ChevronDown } from 'lucide-react'
import { useEffect, useId, useRef, useState, type KeyboardEvent, type ReactNode } from 'react'

export interface MenuItem {
  label: string
  onSelect: () => void
  icon?: ReactNode
  disabled?: boolean
  // A short line under the label.
  hint?: string
}

// A button that opens a short list of actions (a menu button): arrow keys
// move through the items, Enter picks one, Escape or a click elsewhere
// closes it and focus goes back to the button.
export function MenuButton({ label, icon, items, primary = false, align = 'end' }: {
  label: string
  icon?: ReactNode
  items: MenuItem[]
  primary?: boolean
  align?: 'start' | 'end'
}) {
  const [open, setOpen] = useState(false)
  const button = useRef<HTMLButtonElement>(null)
  const menu = useRef<HTMLDivElement>(null)
  const id = useId()
  const enabled = items.filter(i => !i.disabled)

  useEffect(() => {
    if (!open) return
    menu.current?.querySelector<HTMLElement>('[role="menuitem"]:not([disabled])')?.focus()
    const away = (e: MouseEvent) => {
      if (!menu.current?.contains(e.target as Node) && !button.current?.contains(e.target as Node)) setOpen(false)
    }
    document.addEventListener('mousedown', away)
    return () => document.removeEventListener('mousedown', away)
  }, [open])

  const close = () => {
    setOpen(false)
    button.current?.focus()
  }

  const onKey = (e: KeyboardEvent) => {
    const all = Array.from(menu.current?.querySelectorAll<HTMLElement>('[role="menuitem"]:not([disabled])') ?? [])
    const at = all.indexOf(document.activeElement as HTMLElement)
    if (e.key === 'Escape') {
      e.preventDefault()
      e.stopPropagation()
      close()
    } else if (e.key === 'ArrowDown') {
      e.preventDefault()
      all[(at + 1) % all.length]?.focus()
    } else if (e.key === 'ArrowUp') {
      e.preventDefault()
      all[(at - 1 + all.length) % all.length]?.focus()
    } else if (e.key === 'Home') {
      e.preventDefault()
      all[0]?.focus()
    } else if (e.key === 'End') {
      e.preventDefault()
      all[all.length - 1]?.focus()
    } else if (e.key === 'Tab') {
      setOpen(false)
    }
  }

  if (enabled.length === 0) return null
  return (
    <div className="relative">
      <button ref={button} type="button" aria-haspopup="menu" aria-expanded={open} aria-controls={open ? id : undefined}
        onClick={() => setOpen(o => !o)}
        onKeyDown={e => { if (e.key === 'ArrowDown' && !open) { e.preventDefault(); setOpen(true) } }}
        className={clsx('flex items-center gap-1.5 px-3 py-2 rounded-lg text-xs font-semibold',
          primary ? 'bg-accent-solid text-white hover:bg-accent-solid-hover' : 'border border-line bg-raised text-ink-2 hover:bg-hover')}>
        {icon}{label}<ChevronDown size={12} aria-hidden />
      </button>
      {open && (
        <div ref={menu} id={id} role="menu" aria-label={label} onKeyDown={onKey}
          className={clsx('absolute z-30 mt-1 min-w-48 rounded-lg border border-line bg-raised shadow-lg py-1', align === 'end' ? 'right-0' : 'left-0')}>
          {items.map(item => (
            <button key={item.label} type="button" role="menuitem" disabled={item.disabled} tabIndex={-1}
              onClick={() => { setOpen(false); button.current?.focus(); item.onSelect() }}
              className="flex w-full items-start gap-2 px-3 py-2 text-left text-xs text-ink-2 hover:bg-hover focus:bg-hover focus:outline-none disabled:opacity-40">
              {item.icon && <span aria-hidden className="mt-0.5 text-ink-4">{item.icon}</span>}
              <span>
                <span className="block font-medium text-ink">{item.label}</span>
                {item.hint && <span className="block text-2xs text-ink-4">{item.hint}</span>}
              </span>
            </button>
          ))}
        </div>
      )}
    </div>
  )
}
