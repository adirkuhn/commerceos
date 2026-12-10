import clsx from 'clsx'
import { useId, type ReactNode } from 'react'

export const INPUT = 'w-full px-3 py-2 text-xs rounded-lg bg-surface border border-line text-ink outline-none focus-visible:ring-2 focus-visible:ring-focus/60 disabled:opacity-60'
export const LABEL = 'block text-2xs font-semibold text-ink-3 mb-1'

// A labelled field with an optional help line under it.
export function Field({ label, help, children }: { label: string; help?: string; children: (id: string) => ReactNode }) {
  const id = useId()
  return (
    <div>
      <label htmlFor={id} className={LABEL}>{label}</label>
      {children(id)}
      {help && <p className="mt-1 text-2xs text-ink-4">{help}</p>}
    </div>
  )
}

// An amount: the currency before it, the unit ("per km") after it.
export function MoneyInput({ id, value, onChange, currency, unit, disabled, label }: {
  id?: string
  value: string
  onChange: (v: string) => void
  currency: string
  unit?: string
  disabled?: boolean
  label?: string
}) {
  return (
    <div className="flex items-center rounded-lg bg-surface border border-line focus-within:ring-2 focus-within:ring-focus/60">
      <span className="pl-3 text-2xs font-semibold text-ink-4">{currency}</span>
      <input id={id} aria-label={label} inputMode="decimal" value={value} onChange={e => onChange(e.target.value)} disabled={disabled}
        className="min-w-0 flex-1 px-2 py-2 text-xs text-right tabular-nums bg-transparent text-ink outline-none disabled:opacity-60" />
      {unit && <span className="pr-3 text-2xs text-ink-4 whitespace-nowrap">{unit}</span>}
    </div>
  )
}

// A choice between a few options, shown as joined buttons.
export function Segmented<T extends string>({ label, value, options, onChange, disabled }: {
  label: string
  value: T
  options: { value: T; label: string }[]
  onChange: (v: T) => void
  disabled?: boolean
}) {
  return (
    <div role="radiogroup" aria-label={label} className="inline-flex rounded-lg border border-line bg-surface p-0.5">
      {options.map(o => (
        <button key={o.value} type="button" role="radio" aria-checked={value === o.value} disabled={disabled} onClick={() => onChange(o.value)}
          className={clsx('px-3 py-1.5 rounded-md text-xs font-medium transition-colors disabled:opacity-60',
            value === o.value ? 'bg-raised text-ink shadow-sm' : 'text-ink-3 hover:text-ink')}>
          {o.label}
        </button>
      ))}
    </div>
  )
}
